package repository

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/connections"
	"github.com/TruongHoang2004/Hexta/services/conversation/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type connectionRow struct {
	Status, AccountName string
	Enabled             bool
	Version             int64
	LastErrorCode       *string
}

func loadConnection(t *testing.T, store *Connections, id string) connectionRow {
	t.Helper()
	var row connectionRow
	require.NoError(t, store.db.Raw(`SELECT status, account_name, enabled, version, last_error_code FROM messaging_connections WHERE id::text = ?`, id).Scan(&row).Error)
	return row
}

// The conversation context only projects connections: newer snapshots replace older ones, replays and reordering never
// roll a connection back, another tenant cannot overwrite it, and invalid events write nothing.
func TestConnectionsFollowConnectionChangedByVersion(t *testing.T) {
	db := testutil.Database(t)
	store := NewConnections(db)
	ctx := context.Background()
	tenant, id, channel := uuid.NewString(), uuid.NewString(), uuid.NewString()
	event := connections.ConnectionChanged{TenantID: tenant, ConnectionID: id, ChannelID: channel, Platform: "facebook", AccountID: "page",
		AccountName: "Shop", Enabled: true, Status: connections.StatusActive, Version: 1}

	changed, err := store.Apply(ctx, event)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, "active", loadConnection(t, store, id).Status)

	paused := event
	paused.Enabled, paused.Status, paused.Version = false, connections.StatusPaused, 2
	changed, err = store.Apply(ctx, paused)
	require.NoError(t, err)
	require.True(t, changed)

	expired := paused
	expired.Status, expired.LastErrorCode, expired.Version = connections.StatusAuthExpired, "token_expired", 3
	_, err = store.Apply(ctx, expired)
	require.NoError(t, err)
	row := loadConnection(t, store, id)
	require.Equal(t, "auth_expired", row.Status)
	require.NotNil(t, row.LastErrorCode)
	require.EqualValues(t, 3, row.Version)

	// Replays and older snapshots are ignored.
	for _, stale := range []connections.ConnectionChanged{expired, paused, event} {
		changed, err = store.Apply(ctx, stale)
		require.NoError(t, err)
		require.False(t, changed)
	}
	require.Equal(t, "auth_expired", loadConnection(t, store, id).Status)

	// Another tenant cannot take over a connection id, and an invalid event writes nothing.
	hijack := expired
	hijack.TenantID, hijack.Version, hijack.AccountName = uuid.NewString(), 99, "Evil"
	changed, err = store.Apply(ctx, hijack)
	require.NoError(t, err)
	require.False(t, changed)
	require.Equal(t, "Shop", loadConnection(t, store, id).AccountName)
	_, err = store.Apply(ctx, connections.ConnectionChanged{TenantID: tenant})
	require.Error(t, err)

	// Disconnecting keeps the row so conversations that used it stay resolvable.
	gone := expired
	gone.Status, gone.Enabled, gone.Version = connections.StatusDisconnected, false, 4
	_, err = store.Apply(ctx, gone)
	require.NoError(t, err)
	require.Equal(t, "disconnected", loadConnection(t, store, id).Status)
}
