package repository

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/channels"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The publishing database holds channels only as a projection of channel.changed: newer snapshots replace older ones,
// replays and reordered events never roll a channel back, and an inactive channel stays resolvable.
func TestPublishingChannelRefsFollowChannelChangedByVersion(t *testing.T) {
	db := testutil.PublishingDatabase(t)
	repo := NewPublishingChannelRefRepository(db)
	ctx := context.Background()
	tenant, channel := uuid.NewString(), uuid.NewString()
	event := channels.ChannelChanged{TenantID: tenant, ChannelID: channel, Platform: "facebook", AccountID: "page", AccountName: "Shop", GrantedScopes: "pages_manage_posts", Active: true, Version: 10}

	unknown, failure := repo.Get(ctx, tenant, channel)
	require.Nil(t, failure)
	require.Nil(t, unknown)

	changed, failure := repo.Apply(ctx, event)
	require.Nil(t, failure)
	require.True(t, changed)

	renamed := event
	renamed.AccountName, renamed.Version = "Shop VN", 20
	changed, failure = repo.Apply(ctx, renamed)
	require.Nil(t, failure)
	require.True(t, changed)

	// A replay of the same version and an older snapshot are both ignored.
	for _, stale := range []channels.ChannelChanged{renamed, event} {
		changed, failure = repo.Apply(ctx, stale)
		require.Nil(t, failure)
		require.False(t, changed)
	}
	got, failure := repo.Get(ctx, tenant, channel)
	require.Nil(t, failure)
	require.Equal(t, "Shop VN", got.AccountName)
	require.EqualValues(t, 20, got.SourceVersion)

	// A disconnect keeps the row and marks it inactive.
	gone := renamed
	gone.Active, gone.GrantedScopes, gone.Version = false, "", 30
	changed, failure = repo.Apply(ctx, gone)
	require.Nil(t, failure)
	require.True(t, changed)
	got, _ = repo.Get(ctx, tenant, channel)
	require.False(t, got.Active)
	require.Empty(t, got.GrantedScopes)

	// Another tenant never sees the channel, and an invalid event is refused without touching the table.
	other, _ := repo.Get(ctx, uuid.NewString(), channel)
	require.Nil(t, other)
	_, failure = repo.Apply(ctx, channels.ChannelChanged{TenantID: tenant, ChannelID: channel})
	require.NotNil(t, failure)
}
