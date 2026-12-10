package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/channels"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/stretchr/testify/require"
)

func channelEvents(t *testing.T, f salesFixture) []channels.ChannelChanged {
	t.Helper()
	var rows []struct{ Payload string }
	require.NoError(t, f.db.Raw(`SELECT payload::text AS payload FROM core_outbox WHERE tenant_id = ? AND event_type = ? ORDER BY created_at, id`, f.tenant, channels.ChannelChangedEventType).Scan(&rows).Error)
	events := make([]channels.ChannelChanged, len(rows))
	for i, row := range rows {
		require.NoError(t, json.Unmarshal([]byte(row.Payload), &events[i]))
		require.NoError(t, events[i].Validate(), "the relay never publishes an invalid payload")
	}
	return events
}

// The channel registry is core-platform's; publishing keeps a read model from channel.changed events written in the same
// transaction as the registry change, with a version that only grows per channel.
func TestChannelRegistryChangesEmitChannelChanged(t *testing.T) {
	f, s, _ := channelServiceFixture(t)
	ctx := context.Background()
	connected, _ := connectPages(t, s, f.tenant, f.owner, "page-a")
	events := channelEvents(t, f)
	require.NotEmpty(t, events)
	first := events[len(events)-1]
	require.Equal(t, "facebook", first.Platform)
	require.Equal(t, "page-a", first.AccountID)
	require.True(t, first.Active, "a connected channel is active")
	require.Equal(t, f.tenant, first.TenantID)

	// Pausing keeps the channel connected; disconnecting retires it and the version moves forward.
	_, err := s.UpdateFacebookConnection(ctx, f.tenant, f.owner, connected[0].ID, "disconnect")
	require.Nil(t, err)
	events = channelEvents(t, f)
	last := events[len(events)-1]
	require.Equal(t, first.ChannelID, last.ChannelID)
	require.False(t, last.Active, "a disconnected channel is inactive but stays resolvable")
	require.Greater(t, last.Version, first.Version)
	require.Empty(t, last.GrantedScopes, "a disconnect deletes the token, so nothing remains granted")

	// The event travels in core_outbox, never in another context's outbox.
	var elsewhere int64
	require.NoError(t, f.db.Raw(`SELECT (SELECT count(*) FROM conversation_outbox WHERE event_type = ?) + (SELECT count(*) FROM publishing_outbox WHERE event_type = ?)`,
		channels.ChannelChangedEventType, channels.ChannelChangedEventType).Scan(&elsewhere).Error)
	require.Zero(t, elsewhere)
}

// The backfill seeds the read model of a service that goes live after the channels already exist.
func TestChannelBackfillEmitsOneEventPerChannel(t *testing.T) {
	f, s, _ := channelServiceFixture(t)
	connectPages(t, s, f.tenant, f.owner, "page-a")
	before := len(channelEvents(t, f))

	repo := repository.NewChannelRepository(f.db)
	count, err := repo.EmitAllChannelEvents(context.Background(), f.tenant)
	require.Nil(t, err)
	require.Equal(t, 1, count)
	after := channelEvents(t, f)
	require.Len(t, after, before+1)
	require.Equal(t, after[len(after)-1].Version, after[before-1].Version, "an unchanged channel keeps its version, so replays are no-ops")

	none, err := repo.EmitAllChannelEvents(context.Background(), "00000000-0000-4000-8000-000000000000")
	require.Nil(t, err)
	require.Zero(t, none)
}
