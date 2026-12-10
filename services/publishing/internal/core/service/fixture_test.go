package service

import (
	"context"
	"sync"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/channels"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/testutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// fakeWorkspace stands for core-platform's workspace directory: which users belong to which workspace, and who
// administers it.
type fakeWorkspace struct {
	mu      sync.Mutex
	members map[string]map[string]string // tenant -> user -> role (owner, admin or member)
}

func (w *fakeWorkspace) add(tenant, user, role string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.members[tenant] == nil {
		w.members[tenant] = map[string]string{}
	}
	w.members[tenant][user] = role
}

func (w *fakeWorkspace) remove(tenant, user string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.members[tenant], user)
}

func (w *fakeWorkspace) Scope(_ context.Context, tenant, actor string) (bool, bool, bool, *apperrors.Error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	role, ok := w.members[tenant][actor]
	return true, ok, role == "owner" || role == "admin", nil
}

func (w *fakeWorkspace) CurrentMembers(_ context.Context, tenant string, users []string) ([]string, *apperrors.Error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var kept []string
	seen := map[string]bool{}
	for _, u := range users {
		if _, ok := w.members[tenant][u]; ok && !seen[u] {
			seen[u] = true
			kept = append(kept, u)
		}
	}
	return kept, nil
}

func (w *fakeWorkspace) TenantActive(context.Context, string) (bool, *apperrors.Error) {
	return true, nil
}

// publishingFixture is a publishing database with two workspaces, three users and two Facebook pages in the first.
type publishingFixture struct {
	db                               *gorm.DB
	workspace                        *fakeWorkspace
	tenant, other, owner, sale, peer string
}

func newPublishingFixture(t *testing.T) publishingFixture {
	t.Helper()
	db := testutil.Database(t)
	f := publishingFixture{db: db, workspace: &fakeWorkspace{members: map[string]map[string]string{}},
		tenant: uuid.NewString(), other: uuid.NewString(), owner: "owner", sale: "sale", peer: "peer"}
	for _, tenant := range []string{f.tenant, f.other} {
		f.workspace.add(tenant, f.owner, "owner")
	}
	f.workspace.add(f.tenant, f.sale, "member")
	f.workspace.add(f.tenant, f.peer, "member")
	return f
}

// page connects (projects) a Facebook page into the first workspace and returns its channel ID.
func (f publishingFixture) page(t *testing.T, account string) string {
	t.Helper()
	id := events.ChannelID(f.tenant, types.ChannelPlatformFacebook, account)
	_, failure := repository.NewPublishingChannelRefRepository(f.db).Apply(context.Background(), channels.ChannelChanged{TenantID: f.tenant, ChannelID: id,
		Platform: types.ChannelPlatformFacebook, AccountID: account, AccountName: account, Active: true, ConnectionStatus: "active", Version: 1})
	if failure != nil {
		t.Fatal(failure)
	}
	return id
}

func (f publishingFixture) directory(db *gorm.DB) repository.PublishingDirectory {
	return repository.NewRefsPublishingDirectory(db, f.workspace)
}

func (f publishingFixture) groupRepo() *repository.PublishingGroupRepository {
	return repository.NewPublishingGroupRepositoryWith(f.db, f.directory(f.db))
}

func (f publishingFixture) postRepo() *repository.PublishingPostRepository {
	return repository.NewPublishingPostRepositoryWith(f.db, f.directory(f.db))
}

func requireSalesStatus(t *testing.T, err *apperrors.Error, status int) {
	t.Helper()
	if err == nil || err.GetHttpStatus() != status {
		t.Fatalf("expected status %d, got %v", status, err)
	}
}
