package service

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// fakeAIInstructionsStore is an in-memory AIInstructionsStore; writes honor the version predicate like the repository.
type fakeAIInstructionsStore struct {
	scopes  map[string]types.MessagingScope // tenant/actor
	values  map[string]types.AIInstructions
	audits  []string
	readErr *apperrors.Error
}

func (f *fakeAIInstructionsStore) WithinAIInstructions(_ context.Context, fn func(repository.AIInstructionsStore) *apperrors.Error) *apperrors.Error {
	return fn(f)
}
func (f *fakeAIInstructionsStore) Scope(_ context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error) {
	return f.scopes[tenant+"/"+actor], nil
}
func (f *fakeAIInstructionsStore) AIInstructions(_ context.Context, tenant string, _ bool) (types.AIInstructions, *apperrors.Error) {
	if f.readErr != nil {
		return types.AIInstructions{}, f.readErr
	}
	if value, ok := f.values[tenant]; ok {
		return value, nil
	}
	return types.AIInstructions{TenantID: tenant}, nil
}
func (f *fakeAIInstructionsStore) SaveAIInstructions(ctx context.Context, value types.AIInstructions, create bool) *apperrors.Error {
	current, exists := f.values[value.TenantID]
	if create == exists || (exists && current.Version != value.Version-1) {
		return apperrors.ErrConflict(ctx, "AI instructions", "changed; refresh before retrying")
	}
	f.values[value.TenantID] = value
	return nil
}
func (f *fakeAIInstructionsStore) Audit(_ context.Context, _, _, action, _, _ string, _ any) *apperrors.Error {
	f.audits = append(f.audits, action)
	return nil
}

func TestAIInstructionsRulesWithoutDatabase(t *testing.T) {
	ctx := context.Background()
	tenant := uuid.NewString()
	store := &fakeAIInstructionsStore{scopes: map[string]types.MessagingScope{
		tenant + "/owner":    {Active: true, Member: true, Owner: true},
		tenant + "/sale":     {Active: true, Member: true},
		tenant + "/inactive": {Member: true, Owner: true},
	}, values: map[string]types.AIInstructions{}}
	svc := NewAIInstructionsService(store)
	at := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return at }

	t.Run("authorization", func(t *testing.T) {
		_, err := svc.Get(ctx, tenant, "")
		requireSalesStatus(t, err, http.StatusUnauthorized)
		_, err = svc.Get(ctx, "not-a-uuid", "owner")
		requireSalesStatus(t, err, http.StatusBadRequest)
		_, err = svc.Get(ctx, tenant, "stranger")
		requireSalesStatus(t, err, http.StatusForbidden)
		_, err = svc.Get(ctx, tenant, "inactive")
		requireSalesStatus(t, err, http.StatusForbidden)
		_, err = svc.Update(ctx, tenant, "sale", types.AIInstructionsUpdate{Instructions: "Xưng em"})
		requireSalesStatus(t, err, http.StatusForbidden)
		if value, err := svc.Get(ctx, tenant, "sale"); err != nil || value.Version != 0 || value.Instructions != "" || !value.UpdatedAt.IsZero() {
			t.Fatalf("a member reads the empty default: %+v %v", value, err)
		}
	})

	t.Run("validation", func(t *testing.T) {
		for name, text := range map[string]string{
			"too long":       strings.Repeat("ữ", types.AIInstructionsMaxRunes+1),
			"invalid utf-8":  "x\xff",
			"carriage":       "a\r\nb",
			"escape":         "a\x1bb",
			"nul":            "a\x00b",
			"template open":  "Chào {name}",
			"template close": "Chào }",
		} {
			_, err := svc.Update(ctx, tenant, "owner", types.AIInstructionsUpdate{Instructions: text})
			if err == nil || err.GetHttpStatus() != http.StatusBadRequest {
				t.Fatalf("%s must be rejected: %v", name, err)
			}
		}
		_, err := svc.Update(ctx, tenant, "owner", types.AIInstructionsUpdate{Instructions: "x", ExpectedVersion: -1})
		requireSalesStatus(t, err, http.StatusBadRequest)
		if len(store.values) != 0 || len(store.audits) != 0 {
			t.Fatal("rejected input must not write")
		}
	})

	t.Run("save, no-op, conflict and clear", func(t *testing.T) {
		// Exactly the limit after trimming, with newlines and tabs.
		text := "Xưng em, gọi khách là anh/chị.\n\t- Chào: Dạ shop chào ạ\n" + strings.Repeat("ạ", types.AIInstructionsMaxRunes-50)
		text = string([]rune(text)[:types.AIInstructionsMaxRunes])
		saved, err := svc.Update(ctx, tenant, "owner", types.AIInstructionsUpdate{Instructions: "  " + text + "\n\n"})
		if err != nil || saved.Instructions != text || saved.Version != 1 || saved.UpdatedBy != "owner" || !saved.UpdatedAt.Equal(at) {
			t.Fatalf("first save: %+v %v", saved, err)
		}
		_, err = svc.Update(ctx, tenant, "owner", types.AIInstructionsUpdate{Instructions: "other", ExpectedVersion: 0})
		requireSalesStatus(t, err, http.StatusConflict)
		same, err := svc.Update(ctx, tenant, "owner", types.AIInstructionsUpdate{Instructions: text, ExpectedVersion: 1})
		if err != nil || same.Version != 1 || len(store.audits) != 1 {
			t.Fatalf("saving unchanged text keeps the version: %+v %v %v", same, err, store.audits)
		}
		cleared, err := svc.Update(ctx, tenant, "owner", types.AIInstructionsUpdate{Instructions: " \n ", ExpectedVersion: 1})
		if err != nil || cleared.Instructions != "" || cleared.Version != 2 || len(store.audits) != 2 || store.audits[1] != "ai_instructions.updated" {
			t.Fatalf("an empty text clears the instructions: %+v %v %v", cleared, err, store.audits)
		}
		read, err := svc.TenantInstructions(ctx, tenant)
		if err != nil || read != "" {
			t.Fatalf("router read: %q %v", read, err)
		}
	})

	t.Run("router read failure", func(t *testing.T) {
		store.readErr = apperrors.ErrSystemError(ctx, "boom")
		defer func() { store.readErr = nil }()
		if _, err := svc.TenantInstructions(ctx, tenant); err == nil {
			t.Fatal("a failed read must be returned")
		}
	})
}

func TestAIInstructionsAgainstPostgres(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	repo := repository.NewAIInstructionsRepository(f.db)
	svc := NewAIInstructionsService(repo)

	empty, err := svc.Get(ctx, f.tenant, f.sale)
	if err != nil || empty.Version != 0 || empty.Instructions != "" {
		t.Fatalf("a missing row is empty at version 0: %+v %v", empty, err)
	}
	_, err = svc.Update(ctx, f.tenant, f.sale, types.AIInstructionsUpdate{Instructions: "x"})
	requireSalesStatus(t, err, http.StatusForbidden)

	// Concurrent first saves: exactly one wins, the other is a conflict.
	var wg sync.WaitGroup
	results := make([]*apperrors.Error, 2)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, results[i] = svc.Update(ctx, f.tenant, f.owner, types.AIInstructionsUpdate{Instructions: []string{"Xưng em", "Xưng shop"}[i]})
		}(i)
	}
	wg.Wait()
	if (results[0] == nil) == (results[1] == nil) {
		t.Fatalf("exactly one first save wins: %v", results)
	}
	for _, err := range results {
		if err != nil {
			requireSalesStatus(t, err, http.StatusConflict)
		}
	}
	first, err := svc.Get(ctx, f.tenant, f.sale)
	if err != nil || first.Version != 1 || first.UpdatedAt.IsZero() {
		t.Fatalf("first save: %+v %v", first, err)
	}
	second, err := svc.Update(ctx, f.tenant, f.owner, types.AIInstructionsUpdate{Instructions: "Dạ shop chào anh/chị\n\tLuôn cảm ơn khách", ExpectedVersion: 1})
	if err != nil || second.Version != 2 {
		t.Fatalf("update: %+v %v", second, err)
	}
	_, err = svc.Update(ctx, f.tenant, f.owner, types.AIInstructionsUpdate{Instructions: "x", ExpectedVersion: 1})
	requireSalesStatus(t, err, http.StatusConflict)
	// A writer holding an older version loses at the persistence predicate too.
	stale := second
	stale.Version = 2
	requireSalesStatus(t, repo.SaveAIInstructions(ctx, stale, false), http.StatusConflict)

	if other, err := svc.Get(ctx, f.other, f.owner); err != nil || other.Version != 0 {
		t.Fatalf("instructions are per tenant: %+v %v", other, err)
	}
	if text, err := svc.TenantInstructions(ctx, f.tenant); err != nil || text != second.Instructions {
		t.Fatalf("router read: %q %v", text, err)
	}
	if got := auditCount(t, f.db, f.tenant, f.tenant, "ai_instructions.updated"); got != 2 {
		t.Fatalf("audits: %d", got)
	}
}
