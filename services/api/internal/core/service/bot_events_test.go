package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/bots"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/stretchr/testify/require"
)

func botEvents(t *testing.T, b botFixture) []bots.BotChanged {
	t.Helper()
	var rows []struct{ Payload string }
	require.NoError(t, b.db.Raw(`SELECT payload::text AS payload FROM bot_outbox WHERE tenant_id = ? AND event_type = ? ORDER BY created_at, id`, b.tenant, bots.BotChangedEventType).Scan(&rows).Error)
	events := make([]bots.BotChanged, len(rows))
	for i, row := range rows {
		require.NoError(t, json.Unmarshal([]byte(row.Payload), &events[i]))
		require.NoError(t, events[i].Validate(), "the relay never publishes an invalid payload")
		// EPIC-013 R4 (design 6.2): every bot is an AI bot without a team of its own; the payload names neither.
		require.NotContains(t, row.Payload, `"brain"`)
		require.NotContains(t, row.Payload, `"team_id"`)
	}
	return events
}

// The bot registry belongs to the bot runtime context; the conversation context keeps its bot agents from bot.changed
// events written in the same transaction as the registry change, with a version that only grows per bot.
func TestBotRegistryChangesEmitBotChanged(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotAuto)
	before := len(botEvents(t, b))

	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	createdAgent, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindBot, Name: "Telegram AI", TeamID: team, Enabled: true})
	require.Nil(t, err)
	created := types.Bot{ID: createdAgent.BotID}
	events := botEvents(t, b)
	require.Len(t, events, before+1)
	first := events[len(events)-1]
	require.Equal(t, created.ID, first.BotID)
	require.Equal(t, "Telegram AI", first.Name)
	require.True(t, first.Enabled)
	require.False(t, first.ReviewRequired)
	// The event carries the bot's conversation agent, which the registry also records on the bot itself.
	var agent string
	require.NoError(t, b.db.Raw(`SELECT id::text FROM agents WHERE tenant_id = ? AND bot_id = ?`, b.tenant, created.ID).Scan(&agent).Error)
	require.NotEmpty(t, agent)
	require.Equal(t, agent, first.AgentID)
	var recorded string
	require.NoError(t, b.db.Raw(`SELECT agent_id::text FROM bots WHERE tenant_id = ? AND id = ?`, b.tenant, created.ID).Scan(&recorded).Error)
	require.Equal(t, agent, recorded)

	// Disabling and requiring review is reflected, and the version moves forward.
	_, err = b.settings.UpdateBot(ctx, b.tenant, b.owner, created.ID, types.BotInput{Name: "Renamed", Enabled: false, ReviewRequired: true})
	require.Nil(t, err)
	events = botEvents(t, b)
	last := events[len(events)-1]
	require.Equal(t, created.ID, last.BotID)
	require.Equal(t, "Renamed", last.Name)
	require.False(t, last.Enabled)
	require.True(t, last.ReviewRequired)
	require.Greater(t, last.Version, first.Version)

	// A change through the agent settings (the bot agent's name, enabled and review) is announced the same way.
	_, err = b.settings.UpdateAgent(ctx, b.tenant, b.owner, createdAgent.ID, types.AgentInput{Name: "Agent name", TeamID: team, Enabled: true, ReviewRequired: false})
	require.Nil(t, err)
	events = botEvents(t, b)
	agentChange := events[len(events)-1]
	require.Equal(t, created.ID, agentChange.BotID)
	require.Equal(t, "Agent name", agentChange.Name)
	require.True(t, agentChange.Enabled)
	require.False(t, agentChange.ReviewRequired)
	require.Greater(t, agentChange.Version, last.Version)

	// The event travels in bot_outbox only, never in another context's outbox.
	var elsewhere int64
	require.NoError(t, b.db.Raw(`SELECT (SELECT count(*) FROM core_outbox WHERE event_type = ?) + (SELECT count(*) FROM conversation_outbox WHERE event_type = ?)`,
		bots.BotChangedEventType, bots.BotChangedEventType).Scan(&elsewhere).Error)
	require.Zero(t, elsewhere)
}

func TestBotBackfillEmitsOneEventPerBot(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotAuto)
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	_, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindBot, Name: "Second", TeamID: team, Enabled: true})
	require.Nil(t, err)
	// Every bot is an AI bot (D9): the default one and the second one are both announced.
	var bots int64
	require.NoError(t, b.db.Raw(`SELECT count(*) FROM bots WHERE tenant_id = ?`, b.tenant).Scan(&bots).Error)
	require.EqualValues(t, 2, bots)
	before := len(botEvents(t, b))

	count, failure := repository.NewMessagingRepository(b.db).EmitAllBotEvents(ctx, b.tenant)
	require.Nil(t, failure)
	require.EqualValues(t, bots, count)
	require.Len(t, botEvents(t, b), before+int(bots))
	none, failure := repository.NewMessagingRepository(b.db).EmitAllBotEvents(ctx, "00000000-0000-4000-8000-000000000000")
	require.Nil(t, failure)
	require.Zero(t, none)
}
