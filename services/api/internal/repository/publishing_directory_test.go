package repository

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/channels"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type fakeWorkspace struct {
	active  bool
	members map[string]bool
	admin   string
}

func (w fakeWorkspace) Scope(_ context.Context, _, actor string) (bool, bool, bool, *apperrors.Error) {
	return w.active, w.members[actor], actor == w.admin, nil
}

func (w fakeWorkspace) CurrentMembers(_ context.Context, _ string, users []string) ([]string, *apperrors.Error) {
	var kept []string
	for _, u := range users {
		if w.members[u] {
			kept = append(kept, u)
		}
	}
	return kept, nil
}

func (w fakeWorkspace) TenantActive(context.Context, string) (bool, *apperrors.Error) {
	return w.active, nil
}

// The standalone publishing service reads channels from its own projection and workspace standing from core: the same
// questions the monolith answers from core tables, answered without any foreign table.
func TestRefsDirectoryAnswersFromTheProjectionAndTheWorkspacePort(t *testing.T) {
	db := testutil.PublishingDatabase(t)
	refs := NewPublishingChannelRefRepository(db)
	ctx := context.Background()
	tenant, page, paused, gone := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, e := range []channels.ChannelChanged{
		{TenantID: tenant, ChannelID: page, Platform: "facebook", AccountID: "p1", AccountName: "Beta", GrantedScopes: "pages_manage_posts", Active: true, ConnectionStatus: "active", Version: 1},
		{TenantID: tenant, ChannelID: paused, Platform: "facebook", AccountID: "p2", AccountName: "Alpha", GrantedScopes: "", Active: true, ConnectionStatus: "auth_expired", Version: 1},
		{TenantID: tenant, ChannelID: gone, Platform: "facebook", AccountID: "p3", AccountName: "Gone", Active: false, Version: 1},
	} {
		_, failure := refs.Apply(ctx, e)
		require.Nil(t, failure)
	}
	dir := NewRefsPublishingDirectory(db, fakeWorkspace{active: true, members: map[string]bool{"owner": true, "sale": true}, admin: "owner"})

	// Only connected channels are offered, ordered by name; a disconnected one is still a known channel.
	list, failure := dir.Channels(ctx, tenant, []string{"facebook"})
	require.Nil(t, failure)
	require.Equal(t, []types.PublishingChannel{{ID: paused, Platform: "facebook", Name: "Alpha"}, {ID: page, Platform: "facebook", Name: "Beta"}}, list)
	known, failure := dir.KnownChannels(ctx, tenant, []string{page, paused, gone})
	require.Nil(t, failure)
	require.EqualValues(t, 3, known)
	foreign, _ := dir.KnownChannels(ctx, uuid.NewString(), []string{page})
	require.Zero(t, foreign, "channels are tenant scoped")

	// Dispatch sees the connection status the registry reported, so an expired authorization is told apart.
	target, failure := dir.Target(ctx, tenant, paused)
	require.Nil(t, failure)
	require.Equal(t, types.PublishTarget{TenantActive: true, Platform: "facebook", AccountID: "p2", Connection: "auth_expired", Scopes: []string{""}}, target)
	target, _ = dir.Target(ctx, tenant, gone)
	require.Empty(t, target.Connection, "a disconnected channel has no connection")
	missing, _ := dir.Target(ctx, tenant, uuid.NewString())
	require.Empty(t, missing.Platform)

	active, member, admin, failure := dir.Scope(ctx, tenant, "owner")
	require.Nil(t, failure)
	require.True(t, active && member && admin)
	_, member, _, _ = dir.Scope(ctx, tenant, "stranger")
	require.False(t, member)
	current, _ := dir.CurrentMembers(ctx, tenant, []string{"owner", "stranger"})
	require.Equal(t, []string{"owner"}, current)

	// The transaction-scoped copy reads the same data.
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		inTx, failure := dir.Within(tx).Channels(ctx, tenant, []string{"facebook"})
		require.Nil(t, failure)
		require.Len(t, inTx, 2)
		return nil
	}))
}
