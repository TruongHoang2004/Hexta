package repository

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/bots"
	"github.com/TruongHoang2004/Hexta/services/conversation/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type agentRow struct {
	ID, Status, ReviewPolicy, Kind string
	BotSourceVersion               int64
}

func loadAgent(t *testing.T, store *BotAgents, tenant, bot string) agentRow {
	t.Helper()
	var row agentRow
	require.NoError(t, store.db.Raw(`SELECT id::text AS id, status, review_policy, kind, bot_source_version FROM agents WHERE tenant_id = ? AND bot_id::text = ?`, tenant, bot).Scan(&row).Error)
	return row
}

// The conversation context's bot agents follow bot.changed by version: the announced agent id is kept, newer snapshots
// replace older ones, and replays and reordering never roll an agent back.
func TestBotAgentsFollowBotChangedByVersion(t *testing.T) {
	db := testutil.Database(t)
	store := NewBotAgents(db)
	ctx := context.Background()
	tenant, bot, agent := uuid.NewString(), uuid.NewString(), uuid.NewString()
	event := bots.BotChanged{TenantID: tenant, BotID: bot, AgentID: agent, Name: "Bot", Brain: bots.BrainAI, Enabled: true, Version: 10}

	changed, err := store.Apply(ctx, event)
	require.NoError(t, err)
	require.True(t, changed)
	row := loadAgent(t, store, tenant, bot)
	require.Equal(t, agent, row.ID, "the announced agent id is kept")
	require.Equal(t, "active", row.Status)
	require.Equal(t, "none", row.ReviewPolicy)
	require.Equal(t, "ai", row.Kind)

	disabled := event
	disabled.Enabled, disabled.ReviewRequired, disabled.Version = false, true, 20
	changed, err = store.Apply(ctx, disabled)
	require.NoError(t, err)
	require.True(t, changed)
	row = loadAgent(t, store, tenant, bot)
	require.Equal(t, agent, row.ID, "an update never changes the agent id")
	require.Equal(t, "disabled", row.Status)
	require.Equal(t, "required", row.ReviewPolicy)
	require.EqualValues(t, 20, row.BotSourceVersion)

	// A replay of the same version and an older snapshot are both ignored.
	for _, stale := range []bots.BotChanged{disabled, event} {
		changed, err = store.Apply(ctx, stale)
		require.NoError(t, err)
		require.False(t, changed)
	}
	require.Equal(t, "disabled", loadAgent(t, store, tenant, bot).Status)

	// An event without an agent id gets a fresh agent; an invalid event is refused and writes nothing.
	other := bots.BotChanged{TenantID: tenant, BotID: uuid.NewString(), Name: "Second", Brain: bots.BrainScript, Enabled: true, Version: 1}
	changed, err = store.Apply(ctx, other)
	require.NoError(t, err)
	require.True(t, changed)
	require.NotEmpty(t, loadAgent(t, store, tenant, other.BotID).ID)
	_, err = store.Apply(ctx, bots.BotChanged{TenantID: tenant})
	require.Error(t, err)
	var count int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM agents WHERE tenant_id = ?`, tenant).Scan(&count).Error)
	require.EqualValues(t, 2, count)
}
