package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/connections"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/stretchr/testify/require"
)

func connectionEvents(t *testing.T, f salesFixture) []connections.ConnectionChanged {
	t.Helper()
	var rows []struct{ Payload string }
	require.NoError(t, f.db.Raw(`SELECT payload::text AS payload FROM core_outbox WHERE tenant_id = ? AND event_type = ? ORDER BY created_at, id`, f.tenant, connections.ConnectionChangedEventType).Scan(&rows).Error)
	events := make([]connections.ConnectionChanged, len(rows))
	for i, row := range rows {
		require.NoError(t, json.Unmarshal([]byte(row.Payload), &events[i]))
		require.NoError(t, events[i].Validate(), "the relay never publishes an invalid payload")
	}
	return events
}

// The conversation context projects connections from connection.changed events written in the same transaction as the
// change, with a version that only grows per connection and no credentials.
func TestConnectionChangesEmitConnectionChanged(t *testing.T) {
	f, s, _ := channelServiceFixture(t)
	ctx := context.Background()
	connected, _ := connectPages(t, s, f.tenant, f.owner, "page-a")
	events := connectionEvents(t, f)
	require.NotEmpty(t, events)
	first := events[len(events)-1]
	require.Equal(t, connected[0].ID, first.ConnectionID)
	require.Equal(t, "facebook", first.Platform)
	require.Equal(t, "page-a", first.AccountID)
	require.True(t, first.Enabled)
	require.Equal(t, connections.StatusActive, first.Status)
	require.NotEmpty(t, first.ChannelID)

	_, err := s.UpdateFacebookConnection(ctx, f.tenant, f.owner, connected[0].ID, "pause")
	require.Nil(t, err)
	events = connectionEvents(t, f)
	paused := events[len(events)-1]
	require.Equal(t, connections.StatusPaused, paused.Status)
	require.False(t, paused.Enabled)
	require.Greater(t, paused.Version, first.Version)

	// The event travels in core_outbox only, never in another context's outbox.
	var elsewhere int64
	require.NoError(t, f.db.Raw(`SELECT (SELECT count(*) FROM conversation_outbox WHERE event_type = ?) + (SELECT count(*) FROM bot_outbox WHERE event_type = ?) + (SELECT count(*) FROM publishing_outbox WHERE event_type = ?)`,
		connections.ConnectionChangedEventType, connections.ConnectionChangedEventType, connections.ConnectionChangedEventType).Scan(&elsewhere).Error)
	require.Zero(t, elsewhere)
}

func TestConnectionBackfillEmitsOneEventPerConnection(t *testing.T) {
	f, s, _ := channelServiceFixture(t)
	connectPages(t, s, f.tenant, f.owner, "page-a", "page-b")
	before := len(connectionEvents(t, f))
	repo := repository.NewChannelRepository(f.db)
	count, err := repo.EmitAllConnectionEvents(context.Background(), f.tenant)
	require.Nil(t, err)
	require.Equal(t, 2, count)
	require.Len(t, connectionEvents(t, f), before+2)
	none, err := repo.EmitAllConnectionEvents(context.Background(), "00000000-0000-4000-8000-000000000000")
	require.Nil(t, err)
	require.Zero(t, none)
}
