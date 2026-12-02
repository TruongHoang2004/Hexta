package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/quickreplymodel"
	"github.com/google/uuid"
)

// fakeQuickReplyStore is an in-memory QuickReplyStore for the business rules; uniqueness mirrors the
// (tenant_id, title_key) index and writes honor the version predicate like the repository.
type fakeQuickReplyStore struct {
	scopes  map[string]types.MessagingScope // tenant/actor
	replies map[string]types.QuickReply
	audits  []string
}

func newFakeQuickReplyStore() *fakeQuickReplyStore {
	return &fakeQuickReplyStore{scopes: map[string]types.MessagingScope{}, replies: map[string]types.QuickReply{}}
}

func (f *fakeQuickReplyStore) WithinQuickReplies(_ context.Context, fn func(repository.QuickReplyStore) *apperrors.Error) *apperrors.Error {
	return fn(f)
}
func (f *fakeQuickReplyStore) Scope(_ context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error) {
	return f.scopes[tenant+"/"+actor], nil
}
func (f *fakeQuickReplyStore) QuickReplies(_ context.Context, tenant string) ([]types.QuickReply, *apperrors.Error) {
	var result []types.QuickReply
	for _, reply := range f.replies {
		if reply.TenantID == tenant {
			result = append(result, reply)
		}
	}
	return result, nil
}
func (f *fakeQuickReplyStore) QuickReply(ctx context.Context, tenant, id string, _ bool) (*types.QuickReply, *apperrors.Error) {
	reply, ok := f.replies[id]
	if !ok || reply.TenantID != tenant {
		return nil, apperrors.ErrNotFound(ctx, "quick reply", "not found")
	}
	return &reply, nil
}
func (f *fakeQuickReplyStore) LockedQuickReplyCount(ctx context.Context, tenant string) (int64, *apperrors.Error) {
	items, _ := f.QuickReplies(ctx, tenant)
	return int64(len(items)), nil
}
func (f *fakeQuickReplyStore) duplicate(value types.QuickReply) bool {
	for _, reply := range f.replies {
		if reply.TenantID == value.TenantID && reply.ID != value.ID && types.QuickReplyTitleKey(reply.Title) == types.QuickReplyTitleKey(value.Title) {
			return true
		}
	}
	return false
}
func (f *fakeQuickReplyStore) InsertQuickReply(ctx context.Context, value types.QuickReply) *apperrors.Error {
	if f.duplicate(value) {
		return apperrors.ErrConflict(ctx, "quick reply", "with this title already exists")
	}
	f.replies[value.ID] = value
	return nil
}
func (f *fakeQuickReplyStore) SaveQuickReply(ctx context.Context, value types.QuickReply) *apperrors.Error {
	current, ok := f.replies[value.ID]
	if !ok || current.TenantID != value.TenantID || current.Version != value.Version-1 {
		return apperrors.ErrConflict(ctx, "quick reply", "changed; refresh before retrying")
	}
	if f.duplicate(value) {
		return apperrors.ErrConflict(ctx, "quick reply", "with this title already exists")
	}
	f.replies[value.ID] = value
	return nil
}
func (f *fakeQuickReplyStore) DeleteQuickReply(ctx context.Context, tenant, id string, version int64) *apperrors.Error {
	current, ok := f.replies[id]
	if !ok || current.TenantID != tenant || current.Version != version {
		return apperrors.ErrConflict(ctx, "quick reply", "changed; refresh before retrying")
	}
	delete(f.replies, id)
	return nil
}
func (f *fakeQuickReplyStore) Audit(_ context.Context, _, _, action, _, _ string, _ any) *apperrors.Error {
	f.audits = append(f.audits, action)
	return nil
}

func TestQuickReplyRulesWithoutDatabase(t *testing.T) {
	ctx := context.Background()
	tenant, other := uuid.NewString(), uuid.NewString()
	store := newFakeQuickReplyStore()
	store.scopes[tenant+"/owner"] = types.MessagingScope{Active: true, Member: true, Owner: true}
	store.scopes[tenant+"/sale"] = types.MessagingScope{Active: true, Member: true}
	store.scopes[other+"/owner"] = types.MessagingScope{Active: true, Member: true, Owner: true}
	svc := NewQuickReplyService(store)
	at := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return at }

	t.Run("authorization", func(t *testing.T) {
		_, err := svc.Create(ctx, tenant, "", types.QuickReplyInput{Title: "a", Body: "b"})
		requireSalesStatus(t, err, http.StatusUnauthorized)
		_, err = svc.List(ctx, "not-a-uuid", "owner")
		requireSalesStatus(t, err, http.StatusBadRequest)
		_, err = svc.List(ctx, tenant, "stranger")
		requireSalesStatus(t, err, http.StatusForbidden)
		_, err = svc.Create(ctx, tenant, "sale", types.QuickReplyInput{Title: "a", Body: "b"})
		requireSalesStatus(t, err, http.StatusForbidden)
		store.scopes[tenant+"/inactive"] = types.MessagingScope{Member: true, Owner: true}
		_, err = svc.List(ctx, tenant, "inactive")
		requireSalesStatus(t, err, http.StatusForbidden)
	})

	t.Run("validation counts trimmed characters", func(t *testing.T) {
		for _, input := range []types.QuickReplyInput{
			{Title: "   ", Body: "x"},
			{Title: "x", Body: " \n\t "},
			{Title: strings.Repeat("ấ", types.QuickReplyMaxTitle+1), Body: "x"},
			{Title: "x", Body: strings.Repeat("ữ", types.QuickReplyMaxBody+1)},
			{Title: "x\xff", Body: "x"},
		} {
			_, err := svc.Create(ctx, tenant, "owner", input)
			requireSalesStatus(t, err, http.StatusBadRequest)
		}
		reply, err := svc.Create(ctx, tenant, "owner", types.QuickReplyInput{Title: "  " + strings.Repeat("ấ", types.QuickReplyMaxTitle) + "  ", Body: strings.Repeat("ữ", types.QuickReplyMaxBody)})
		if err != nil || reply.Title != strings.Repeat("ấ", types.QuickReplyMaxTitle) || reply.Version != 1 || !reply.CreatedAt.Equal(at) || reply.CreatedBy != "owner" {
			t.Fatalf("the maximum Vietnamese lengths are accepted after trimming: %+v %v", reply, err)
		}
		if err := svc.Delete(ctx, tenant, "owner", reply.ID, 1); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("versions, duplicates and isolation", func(t *testing.T) {
		greeting, err := svc.Create(ctx, tenant, "owner", types.QuickReplyInput{Title: "Chào khách", Body: "Dạ em chào anh/chị ạ."})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.Create(ctx, tenant, "owner", types.QuickReplyInput{Title: "CHÀO KHÁCH", Body: "x"})
		requireSalesStatus(t, err, http.StatusConflict)
		if _, err := svc.Create(ctx, other, "owner", types.QuickReplyInput{Title: "Chào khách", Body: "x"}); err != nil {
			t.Fatal("another tenant may reuse the title", err)
		}
		_, err = svc.Update(ctx, tenant, "owner", "bad", types.QuickReplyInput{Title: "x", Body: "y", ExpectedVersion: 1})
		requireSalesStatus(t, err, http.StatusBadRequest)
		_, err = svc.Update(ctx, other, "owner", greeting.ID, types.QuickReplyInput{Title: "x", Body: "y", ExpectedVersion: 1})
		requireSalesStatus(t, err, http.StatusNotFound)
		_, err = svc.Update(ctx, tenant, "sale", greeting.ID, types.QuickReplyInput{Title: "x", Body: "y", ExpectedVersion: 1})
		requireSalesStatus(t, err, http.StatusForbidden)
		_, err = svc.Update(ctx, tenant, "owner", greeting.ID, types.QuickReplyInput{Title: "x", Body: "y", ExpectedVersion: 2})
		requireSalesStatus(t, err, http.StatusConflict)
		same, err := svc.Update(ctx, tenant, "owner", greeting.ID, types.QuickReplyInput{Title: " Chào khách ", Body: "Dạ em chào anh/chị ạ.", ExpectedVersion: 1})
		if err != nil || same.Version != 1 {
			t.Fatalf("unchanged content keeps the version: %+v %v", same, err)
		}
		updated, err := svc.Update(ctx, tenant, "owner", greeting.ID, types.QuickReplyInput{Title: "chào KHÁCH", Body: "Dạ em chào ạ.", ExpectedVersion: 1})
		if err != nil || updated.Version != 2 || updated.Title != "chào KHÁCH" {
			t.Fatalf("a case-only title change of the same reply is allowed: %+v %v", updated, err)
		}
		thanks, err := svc.Create(ctx, tenant, "owner", types.QuickReplyInput{Title: "Cảm ơn", Body: "Cảm ơn anh/chị."})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.Update(ctx, tenant, "owner", thanks.ID, types.QuickReplyInput{Title: "CHÀO khách", Body: "x", ExpectedVersion: 1})
		requireSalesStatus(t, err, http.StatusConflict)

		requireSalesStatus(t, svc.Delete(ctx, tenant, "owner", greeting.ID, 1), http.StatusConflict)
		requireSalesStatus(t, svc.Delete(ctx, tenant, "sale", greeting.ID, 2), http.StatusForbidden)
		requireSalesStatus(t, svc.Delete(ctx, other, "owner", greeting.ID, 2), http.StatusNotFound)
		if err := svc.Delete(ctx, tenant, "owner", greeting.ID, 2); err != nil {
			t.Fatal(err)
		}
		requireSalesStatus(t, svc.Delete(ctx, tenant, "owner", greeting.ID, 2), http.StatusNotFound)
		if items, err := svc.List(ctx, tenant, "sale"); err != nil || len(items) != 1 || items[0].ID != thanks.ID {
			t.Fatalf("members read the remaining replies: %+v %v", items, err)
		}
	})

	t.Run("per-tenant limit", func(t *testing.T) {
		limited := uuid.NewString()
		store.scopes[limited+"/owner"] = types.MessagingScope{Active: true, Member: true, Owner: true}
		for i := 0; i < types.QuickReplyMaxPerTenant; i++ {
			if _, err := svc.Create(ctx, limited, "owner", types.QuickReplyInput{Title: fmt.Sprintf("Mẫu %03d", i), Body: "x"}); err != nil {
				t.Fatal(i, err)
			}
		}
		_, err := svc.Create(ctx, limited, "owner", types.QuickReplyInput{Title: "Một mẫu nữa", Body: "x"})
		requireSalesStatus(t, err, http.StatusConflict)
	})
}

func TestQuickRepliesAgainstPostgres(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	repo := repository.NewQuickReplyRepository(f.db)
	svc := NewQuickReplyService(repo)

	_, err := svc.Create(ctx, f.tenant, f.sale, types.QuickReplyInput{Title: "Chào", Body: "Xin chào"})
	requireSalesStatus(t, err, http.StatusForbidden)
	_, err = svc.Create(ctx, f.tenant, f.owner, types.QuickReplyInput{Title: "  ", Body: "x"})
	requireSalesStatus(t, err, http.StatusBadRequest)

	beta, err := svc.Create(ctx, f.tenant, f.owner, types.QuickReplyInput{Title: " beta ", Body: "Giao hàng 2-3 ngày."})
	if err != nil || beta.Title != "beta" || beta.Version != 1 {
		t.Fatalf("create: %+v %v", beta, err)
	}
	alpha, err := svc.Create(ctx, f.tenant, f.owner, types.QuickReplyInput{Title: "Đổi trả", Body: "Đổi trả trong 7 ngày."})
	if err != nil {
		t.Fatal(err)
	}
	gamma, err := svc.Create(ctx, f.tenant, f.owner, types.QuickReplyInput{Title: "Alpha", Body: "a"})
	if err != nil {
		t.Fatal(err)
	}
	// The unique (tenant_id, title_key) index rejects a case-insensitive duplicate, including Vietnamese capitals.
	_, err = svc.Create(ctx, f.tenant, f.owner, types.QuickReplyInput{Title: "ĐỔI TRẢ", Body: "x"})
	requireSalesStatus(t, err, http.StatusConflict)
	_, err = svc.Update(ctx, f.tenant, f.owner, beta.ID, types.QuickReplyInput{Title: "alpha", Body: "x", ExpectedVersion: 1})
	requireSalesStatus(t, err, http.StatusConflict)
	if _, err := svc.Create(ctx, f.other, f.owner, types.QuickReplyInput{Title: "Alpha", Body: "other tenant"}); err != nil {
		t.Fatal("titles are unique per tenant only", err)
	}

	items, err := svc.List(ctx, f.tenant, f.sale)
	if err != nil || len(items) != 3 || items[0].ID != gamma.ID || items[1].ID != beta.ID || items[2].ID != alpha.ID {
		t.Fatalf("members list the tenant's replies by case-insensitive title: %+v %v", items, err)
	}
	_, err = svc.List(ctx, f.other, f.sale)
	requireSalesStatus(t, err, http.StatusForbidden)
	_, err = svc.Update(ctx, f.other, f.owner, beta.ID, types.QuickReplyInput{Title: "x", Body: "y", ExpectedVersion: 1})
	requireSalesStatus(t, err, http.StatusNotFound)
	requireSalesStatus(t, svc.Delete(ctx, f.other, f.owner, beta.ID, 1), http.StatusNotFound)

	updated, err := svc.Update(ctx, f.tenant, f.owner, beta.ID, types.QuickReplyInput{Title: "Beta", Body: "Giao hàng 1-2 ngày.", ExpectedVersion: 1})
	if err != nil || updated.Version != 2 || updated.Title != "Beta" {
		t.Fatalf("update: %+v %v", updated, err)
	}
	_, err = svc.Update(ctx, f.tenant, f.owner, beta.ID, types.QuickReplyInput{Title: "x", Body: "y", ExpectedVersion: 1})
	requireSalesStatus(t, err, http.StatusConflict)
	// A writer holding an older version loses at the persistence predicate too.
	stale := *updated
	stale.Version = 2
	requireSalesStatus(t, repo.SaveQuickReply(ctx, stale), http.StatusConflict)
	requireSalesStatus(t, repo.DeleteQuickReply(ctx, f.tenant, beta.ID, 1), http.StatusConflict)

	requireSalesStatus(t, svc.Delete(ctx, f.tenant, f.owner, beta.ID, 1), http.StatusConflict)
	requireSalesStatus(t, svc.Delete(ctx, f.tenant, f.sale, beta.ID, 2), http.StatusForbidden)
	if err := svc.Delete(ctx, f.tenant, f.owner, beta.ID, 2); err != nil {
		t.Fatal(err)
	}
	requireSalesStatus(t, svc.Delete(ctx, f.tenant, f.owner, beta.ID, 2), http.StatusNotFound)
	for action, count := range map[string]int64{"quick_reply.created": 1, "quick_reply.updated": 1, "quick_reply.deleted": 1} {
		if got := auditCount(t, f.db, f.tenant, beta.ID, action); got != count {
			t.Fatalf("%s audits: %d", action, got)
		}
	}

	// The cap holds under concurrent creates: the per-tenant advisory lock serializes the count and the insert.
	// Fill the tenant to three below the cap; six concurrent creates must leave exactly the cap.
	remaining, err := svc.List(ctx, f.tenant, f.owner)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rows := make([]quickreplymodel.QuickReply, 0, types.QuickReplyMaxPerTenant)
	for i := len(remaining); i < types.QuickReplyMaxPerTenant-3; i++ {
		title := fmt.Sprintf("Mẫu %03d", i)
		rows = append(rows, quickreplymodel.QuickReply{ID: uuid.NewString(), TenantID: f.tenant, Title: title, TitleKey: types.QuickReplyTitleKey(title),
			Body: "x", Version: 1, CreatedBy: f.owner, UpdatedBy: f.owner, CreatedAt: now, UpdatedAt: now})
	}
	if err := f.db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan *apperrors.Error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := svc.Create(ctx, f.tenant, f.owner, types.QuickReplyInput{Title: fmt.Sprintf("Song song %d", i), Body: "x"})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	created, rejected := 0, 0
	for err := range results {
		switch {
		case err == nil:
			created++
		case err.GetHttpStatus() == http.StatusConflict:
			rejected++
		default:
			t.Fatal(err)
		}
	}
	all, err := svc.List(ctx, f.tenant, f.owner)
	if err != nil || len(all) != types.QuickReplyMaxPerTenant || created != 3 || rejected != 3 {
		t.Fatalf("the cap is %d: %d listed, %d created, %d rejected, %v", types.QuickReplyMaxPerTenant, len(all), created, rejected, err)
	}
}
