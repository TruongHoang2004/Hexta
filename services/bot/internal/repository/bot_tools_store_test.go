package repository

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/bot/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The tool service's data comes from the bot's own database: the decision that owns a run, and the published
// playbook of the bot behind an agent, found through bots.agent_id and never through the conversation's agents table.
func TestToolStoreReadsDecisionsAndPublishedPlaybookPolicy(t *testing.T) {
	db := testutil.Database(t)
	store := NewToolStore(db)
	ctx := context.Background()
	tenant, other := uuid.NewString(), uuid.NewString()
	bot, agent, version, run := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	thread, turn, message, event := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()

	require.NoError(t, db.Exec(`INSERT INTO bots (id, tenant_id, agent_id, brain, is_default, settings, name, created_at, updated_at) VALUES (?, ?, ?, 'ai', false, '{}', 'Bot', now(), now())`, bot, tenant, agent).Error)
	require.NoError(t, db.Exec(`INSERT INTO bot_runtime_decisions (id, tenant_id, event_id, turn_id, thread_id, trigger_message_id, bot_agent_id, mode, status, turn_version, control_generation, context_revision, available_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'act', 'waiting', 1, 1, 1, now(), now(), now())`, run, tenant, event, turn, thread, message, agent).Error)

	decision, failure := store.BotDecision(ctx, tenant, run)
	require.Nil(t, failure)
	require.NotNil(t, decision)
	require.Equal(t, thread, decision.ThreadID)
	require.Equal(t, agent, decision.BotAgentID)
	require.Equal(t, "act", decision.Mode)
	other1, failure := store.BotDecision(ctx, other, run)
	require.Nil(t, failure)
	require.Nil(t, other1, "a decision is scoped to its tenant")
	missing, failure := store.BotDecision(ctx, tenant, uuid.NewString())
	require.Nil(t, failure)
	require.Nil(t, missing)

	// No published playbook: nothing is turned off.
	policy, failure := store.ToolPolicy(ctx, tenant, agent)
	require.Nil(t, failure)
	require.Nil(t, policy)

	// The playbook row comes first (its versions refer to it); publishing then points it at the version.
	require.NoError(t, db.Exec(`INSERT INTO bot_playbooks (tenant_id, bot_id, version, updated_by, created_at, updated_at) VALUES (?, ?, 1, 'owner', now(), now())`, tenant, bot).Error)
	require.NoError(t, db.Exec(`INSERT INTO bot_playbook_versions (id, tenant_id, bot_id, number, content, content_hash, created_by, updated_by, created_at, updated_at, published_at, published_by)
		VALUES (?, ?, ?, 1, '{"disabled_tools":["get_stock"],"knowledge_tags":["Giày"]}'::jsonb, 'h', 'owner', 'owner', now(), now(), now(), 'owner')`, version, tenant, bot).Error)
	require.NoError(t, db.Exec(`UPDATE bot_playbooks SET active_version_id = ? WHERE tenant_id = ? AND bot_id = ?`, version, tenant, bot).Error)

	policy, failure = store.ToolPolicy(ctx, tenant, agent)
	require.Nil(t, failure)
	require.NotNil(t, policy)
	require.True(t, policy.ToolDisabled("get_stock"))
	require.False(t, policy.ToolDisabled("search_products"))
	require.Equal(t, []string{"giày"}, policy.KnowledgeTagKeys())

	// Another tenant, or an agent the registry does not know, gets no policy.
	for _, c := range []struct{ tenant, agent string }{{other, agent}, {tenant, uuid.NewString()}} {
		got, failure := store.ToolPolicy(ctx, c.tenant, c.agent)
		require.Nil(t, failure)
		require.Nil(t, got)
	}
}
