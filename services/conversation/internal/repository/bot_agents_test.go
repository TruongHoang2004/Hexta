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
	// A new bot agent joins the tenant's default team (EPIC-013 R3); without one the event is retried.
	team := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO teams (id, tenant_id, name, is_default, created_at, updated_at) VALUES (?, ?, 'Sales', true, now(), now())`, team, tenant).Error)
	event := bots.BotChanged{TenantID: tenant, BotID: bot, AgentID: agent, Name: "Bot", Enabled: true, Version: 10}

	changed, err := store.Apply(ctx, event)
	require.NoError(t, err)
	require.True(t, changed)
	row := loadAgent(t, store, tenant, bot)
	require.Equal(t, agent, row.ID, "the announced agent id is kept")
	require.Equal(t, "active", row.Status)
	require.Equal(t, "none", row.ReviewPolicy)
	require.Equal(t, "bot", row.Kind, "EPIC-013 R4: kind ai is renamed bot")
	var stored struct{ Name, TeamID string }
	require.NoError(t, db.Raw(`SELECT name, team_id::text AS team_id FROM agents WHERE id = ?`, agent).Scan(&stored).Error)
	require.Equal(t, "Bot", stored.Name)
	require.Equal(t, team, stored.TeamID)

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

	// An update never moves the agent to another team, even when the default team changed meanwhile (the team belongs
	// to the agent, E1).
	require.NoError(t, db.Exec(`UPDATE teams SET is_default = false WHERE id = ?`, team).Error)
	require.NoError(t, db.Exec(`INSERT INTO teams (id, tenant_id, name, is_default, created_at, updated_at) VALUES (?, ?, 'Support', true, now(), now())`, uuid.NewString(), tenant).Error)
	renamed := disabled
	renamed.Name, renamed.Version = "Renamed", 21
	changed, err = store.Apply(ctx, renamed)
	require.NoError(t, err)
	require.True(t, changed)
	require.NoError(t, db.Raw(`SELECT name, team_id::text AS team_id FROM agents WHERE id = ?`, agent).Scan(&stored).Error)
	require.Equal(t, "Renamed", stored.Name)
	require.Equal(t, team, stored.TeamID, "bot.changed never changes the agent's team")
	disabled = renamed

	// A replay of the same version and an older snapshot are both ignored.
	for _, stale := range []bots.BotChanged{disabled, event} {
		changed, err = store.Apply(ctx, stale)
		require.NoError(t, err)
		require.False(t, changed)
	}
	require.Equal(t, "disabled", loadAgent(t, store, tenant, bot).Status)

	// An event without an agent id gets a fresh agent; an invalid event is refused and writes nothing.
	other := bots.BotChanged{TenantID: tenant, BotID: uuid.NewString(), Name: "Second", Enabled: true, Version: 1}
	changed, err = store.Apply(ctx, other)
	require.NoError(t, err)
	require.True(t, changed)
	require.NotEmpty(t, loadAgent(t, store, tenant, other.BotID).ID)
	_, err = store.Apply(ctx, bots.BotChanged{TenantID: tenant})
	require.Error(t, err)
	// A tenant without a default team cannot take a bot agent yet: Apply fails (the consumer retries) and writes nothing.
	orphan := bots.BotChanged{TenantID: uuid.NewString(), BotID: uuid.NewString(), Name: "Bot", Version: 1}
	_, err = store.Apply(ctx, orphan)
	require.Error(t, err)
	var count int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM agents WHERE tenant_id = ?`, tenant).Scan(&count).Error)
	require.EqualValues(t, 2, count)
}
