package repository

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The EPIC-013 R4 migrations (20261220143651 and the three after it) run over a database as the R3 model left it:
// an AI bot, a script bot, a human agent, a team agent, an inbox whose first agent is the human agent, a thread with an
// open turn, messages, a proposal, a read-model row, an order linked to the conversation and the statistics rollup.
// The reset deletes every conversation row and keeps the settings: the AI bot's agent (renamed to kind bot, same id),
// the team agent, team_members, connection_agents of routing agents, the order without its link. Inboxes, team_agents,
// tenant_reply_settings and human and script bot agents are gone. The result passes the agent foundation and thread
// state checks, and the routing reads of the target model work on it.
func TestR4ResetKeepsSettingsAndDeletesConversations(t *testing.T) {
	db, applyRest := testutil.DatabaseBefore(t, r4ResetMigration)
	exec := func(query string, args ...any) {
		t.Helper()
		require.NoError(t, db.Exec(query, args...).Error)
	}
	tenant := seedTenant(t, db, model.TenantStatusActive, "owner", "sale")
	team := uuid.NewString()
	exec(`INSERT INTO teams (id, tenant_id, name, is_default, created_at, updated_at) VALUES (?, ?, 'Sales', true, now(), now())`, team, tenant)
	for _, member := range []string{"owner", "sale"} {
		exec(`INSERT INTO team_members (tenant_id, team_id, member_id, created_at) VALUES (?, ?, ?, now())`, tenant, team, member)
	}
	aiBot, aiAgent := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO bots (id, tenant_id, brain, is_default, settings, name, agent_id, created_at, updated_at) VALUES (?, ?, 'ai', true, '{}', 'Shop AI', ?, now(), now())`,
		aiBot, tenant, aiAgent)
	exec(`INSERT INTO agents (id, tenant_id, type, kind, bot_id, status, review_policy, name, team_id, is_default, session_inactivity_minutes, created_at, updated_at)
		VALUES (?, ?, 'bot', 'ai', ?, 'active', 'required', 'Shop AI', ?, true, 2880, now(), now())`, aiAgent, tenant, aiBot, team)
	scriptBot, scriptAgent := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO bots (id, tenant_id, brain, settings, name, agent_id, created_at, updated_at) VALUES (?, ?, 'script', '{}', 'Script', ?, now(), now())`,
		scriptBot, tenant, scriptAgent)
	exec(`INSERT INTO agents (id, tenant_id, type, kind, bot_id, status, review_policy, name, team_id, created_at, updated_at)
		VALUES (?, ?, 'bot', 'script', ?, 'active', 'none', 'Script', ?, now(), now())`, scriptAgent, tenant, scriptBot, team)
	human := uuid.NewString()
	exec(`INSERT INTO agents (id, tenant_id, type, kind, member_id, status, review_policy, team_id, created_at, updated_at)
		VALUES (?, ?, 'human', 'person', 'sale', 'active', 'none', ?, now(), now())`, human, tenant, team)
	teamAgent := uuid.NewString()
	exec(`INSERT INTO agents (id, tenant_id, type, kind, status, review_policy, name, team_id, created_at, updated_at)
		VALUES (?, ?, 'team', 'team', 'active', 'none', 'Sales', ?, now(), now())`, teamAgent, tenant, team)
	exec(`INSERT INTO team_agents (tenant_id, team_id, agent_id, created_at) VALUES (?, ?, ?, now())`, tenant, team, human)

	routedToBot, routedToScript, routedToTeam := seedConnection(t, db, tenant, types.ChannelStatusActive),
		seedConnection(t, db, tenant, types.ChannelStatusActive), seedConnection(t, db, tenant, types.ChannelStatusActive)
	for connection, agent := range map[string]string{routedToBot: aiAgent, routedToScript: scriptAgent, routedToTeam: teamAgent} {
		exec(`INSERT INTO connection_agents (connection_id, tenant_id, agent_id, created_at, updated_at) VALUES (?, ?, ?, now(), now())`, connection, tenant, agent)
	}
	inbox := uuid.NewString()
	exec(`INSERT INTO inboxes (id, tenant_id, name, is_default, first_agent_id, fallback_team_id, created_at, updated_at)
		VALUES (?, ?, 'Inbox', true, ?, ?, now(), now())`, inbox, tenant, human, team)
	exec(`INSERT INTO inbox_connections (tenant_id, inbox_id, connection_id, created_at) VALUES (?, ?, ?, now())`, tenant, inbox, routedToBot)
	exec(`INSERT INTO tenant_reply_settings (tenant_id, version, updated_by, updated_at) VALUES (?, 1, 'owner', now())`, tenant)

	thread, turn := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO messaging_threads (id, tenant_id, external_key, display_name, created_at, updated_at, connection_id, recipient_id, last_seq)
		VALUES (?, ?, ?, 'Customer', now(), now(), ?, 'psid-1', 2)`, thread, tenant, "facebook:"+routedToBot+":psid-1", routedToBot)
	exec(`INSERT INTO messaging_turns (id, tenant_id, thread_id, lifecycle, control, context_revision, control_generation, version, last_activity_at,
		assignee_agent_id, team_id, inbox_id, first_seq, opened_at) VALUES (?, ?, ?, 'open', 'system', 1, 1, 1, now(), ?, ?, ?, 1, now())`,
		turn, tenant, thread, aiAgent, team, inbox)
	inbound, reply := uuid.NewString(), uuid.NewString()
	for i, message := range []struct{ id, direction, actor string }{{inbound, "inbound", "customer"}, {reply, "outbound", types.BotActorID}} {
		exec(`INSERT INTO messaging_messages (id, tenant_id, thread_id, turn_id, direction, actor_id, body, request_key, request_hash, status, created_at, thread_seq)
			VALUES (?, ?, ?, ?, ?, ?, 'text', ?, 'h', 'simulated', now(), ?)`, message.id, tenant, thread, turn, message.direction, message.actor, uuid.NewString(), i+1)
	}
	exec(`INSERT INTO messaging_reply_proposals (id, tenant_id, thread_id, turn_id, trigger_message_id, control_generation, context_revision, status, route, source, text,
		sent_message_id, bot_agent_id, version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, 1, 'sent', 'answer', 'ai', 'reply', ?, ?, 2, now(), now())`,
		uuid.NewString(), tenant, thread, turn, inbound, reply, aiAgent)
	exec(`INSERT INTO messaging_conversation_views (tenant_id, thread_id, external_key, display_name, thread_created_at, thread_updated_at, turn_id, lifecycle,
		control, context_revision, control_generation, turn_version, last_activity_at) VALUES (?, ?, 'key', 'Customer', now(), now(), ?, 'open', 'system', 1, 1, 1, now())`,
		tenant, thread, turn)
	exec(`INSERT INTO bot_runtime_decisions (id, tenant_id, event_id, turn_id, thread_id, trigger_message_id, bot_agent_id, mode, status, turn_version,
		control_generation, context_revision, available_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, 'act', 'done', 1, 1, 1, now(), now(), now())`,
		uuid.NewString(), tenant, uuid.NewString(), turn, thread, inbound, aiAgent)
	exec(`INSERT INTO conversation_outbox (id, tenant_id, event_type, aggregate_id, payload) VALUES (?, ?, 'agent.event', ?, '{}')`, uuid.NewString(), tenant, turn)
	order := uuid.NewString()
	exec(`INSERT INTO orders (id, tenant_id, order_number, created_at, updated_at, messaging_thread_id, messaging_turn_id) VALUES (?, ?, 'ORD-1', now(), now(), ?, ?)`,
		order, tenant, thread, turn)
	exec(`INSERT INTO stats_hourly (tenant_id, bucket_hour, inbound_messages) VALUES (?, date_trunc('hour', now()), 1)`, tenant)
	exec(`INSERT INTO stats_active_customers (tenant_id, bucket_hour, thread_id) VALUES (?, date_trunc('hour', now()), ?)`, tenant, thread)
	exec(`INSERT INTO stats_rollup_state (name, rolled_through, updated_at) VALUES ('hourly', now(), now())`)

	applyRest()

	// Conversation data is gone, every table of it.
	for _, table := range []string{"messaging_threads", "messaging_turns", "messaging_messages", "messaging_reply_proposals", "messaging_conversation_views",
		"bot_runtime_decisions", "conversation_outbox", "stats_hourly", "stats_active_customers", "stats_rollup_state", "messaging_message_attachments",
		"messaging_uploads", "messaging_ingress", "messaging_ingress_quarantine", "outbound_intents", "outbound_attempts"} {
		require.Zero(t, count(t, db, `SELECT count(*) FROM `+table), table)
	}
	var link struct{ Thread, Turn *string }
	require.NoError(t, db.Raw(`SELECT messaging_thread_id::text AS thread, messaging_turn_id::text AS turn FROM orders WHERE id = ?`, order).Scan(&link).Error)
	require.Nil(t, link.Thread, "the order stays without its conversation")
	require.Nil(t, link.Turn)
	require.Zero(t, count(t, db, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename IN ('inboxes', 'inbox_connections', 'team_agents', 'tenant_reply_settings')`))

	// Settings stay: the AI bot and its agent (kind bot, same id and window), the team agent, the team and its members.
	var agents []struct{ ID, Kind string }
	require.NoError(t, db.Raw(`SELECT id::text AS id, kind FROM agents WHERE tenant_id = ? ORDER BY kind`, tenant).Scan(&agents).Error)
	require.Equal(t, []struct{ ID, Kind string }{{aiAgent, types.AgentKindBot}, {teamAgent, types.AgentKindTeam}}, agents)
	var bots []string
	require.NoError(t, db.Raw(`SELECT id::text FROM bots WHERE tenant_id = ?`, tenant).Scan(&bots).Error)
	require.Equal(t, []string{aiBot}, bots, "script bots go (D9)")
	require.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM team_members WHERE tenant_id = ? AND team_id = ?`, tenant, team))
	require.Equal(t, aiAgent, connectionAgent(t, db, routedToBot))
	require.Equal(t, teamAgent, connectionAgent(t, db, routedToTeam))
	require.Empty(t, connectionAgent(t, db, routedToScript), "a connection of a removed agent falls back to the default agent")
	testutil.RequireAgentFoundation(t, db)
	requireConsistentConversations(t, db)

	// The target model reads the kept settings.
	ctx := context.Background()
	repo := NewMessagingRepository(db)
	routing, err := repo.DefaultRouting(ctx, tenant)
	require.Nil(t, err)
	require.Equal(t, aiAgent, routing.AgentID)
	require.True(t, routing.BotAgent())
	for connection, want := range map[string]string{routedToBot: aiAgent, routedToScript: aiAgent, routedToTeam: teamAgent} {
		got, err := repo.ConnectionAgentID(ctx, tenant, connection)
		require.Nil(t, err)
		require.Equal(t, want, got, connection)
	}
	agent := defaultAgent(t, db, tenant)
	require.Equal(t, 2880, agent.InactivityMinutes)
	require.Equal(t, types.ReviewPolicyRequired, agent.ReviewPolicy)
}
