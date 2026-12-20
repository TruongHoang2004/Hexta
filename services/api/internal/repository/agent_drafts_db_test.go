package repository

import (
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// seedTurn stores a thread (bound to connection when not empty) with one turn in the given legacy state, as rows
// written before the agent-model columns existed (before agentFoundationMigration).
func seedTurn(t *testing.T, db *gorm.DB, tenant, connection, lifecycle, control string, assignee *string, needsHuman bool, lastHandler *string) string {
	t.Helper()
	thread, turn := uuid.NewString(), uuid.NewString()
	var conn, recipient any
	if connection != "" {
		conn, recipient = connection, "psid-"+thread
	}
	require.NoError(t, db.Exec(`INSERT INTO messaging_threads (id, tenant_id, external_key, display_name, created_at, updated_at, connection_id, recipient_id)
		VALUES (?, ?, ?, 'Customer', now(), now(), ?, ?)`, thread, tenant, "key-"+thread, conn, recipient).Error)
	var closedAt, cause any
	if lifecycle == types.TurnClosed {
		closedAt, cause = time.Now().UTC(), types.TurnCloseExpired
	}
	require.NoError(t, db.Exec(`INSERT INTO messaging_turns (id, tenant_id, thread_id, lifecycle, assignee_id, control, needs_human, context_revision,
		control_generation, version, last_activity_at, closed_at, close_cause, last_handler_id) VALUES (?, ?, ?, ?, ?, ?, ?, 1, 1, 1, now(), ?, ?, ?)`,
		turn, tenant, thread, lifecycle, assignee, control, needsHuman, closedAt, cause, lastHandler).Error)
	return turn
}

func seedMessage(t *testing.T, db *gorm.DB, tenant, turn, direction, actor, body string) string {
	t.Helper()
	id := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO messaging_messages (id, tenant_id, thread_id, turn_id, direction, actor_id, body, request_key, request_hash, status, created_at)
		SELECT ?, tenant_id, thread_id, id, ?, ?, ?, ?, 'h', 'simulated', now() FROM messaging_turns WHERE id = ?`,
		id, direction, actor, body, uuid.NewString(), turn).Error)
	return id
}

func seedProposal(t *testing.T, db *gorm.DB, tenant, turn, trigger, status string, sentMessage *string) string {
	t.Helper()
	id := uuid.NewString()
	var sent any
	if sentMessage != nil {
		sent = *sentMessage
	}
	require.NoError(t, db.Exec(`INSERT INTO messaging_reply_proposals (id, tenant_id, thread_id, turn_id, trigger_message_id, control_generation,
		context_revision, status, route, source, text, sent_message_id, cited_source_ids, available_at, version, created_at, updated_at)
		SELECT ?, tenant_id, thread_id, id, ?, 1, 1, ?, 'clarify', 'ai', ?, ?, ?::jsonb, now(), 2, now(), now() FROM messaging_turns WHERE id = ?`,
		id, trigger, status, "Bạn cần gì ạ?", sent, `["fact:a"]`, turn).Error)
	return id
}

// The P6 backfill runs over data that predates drafts (seeded before the agent foundation, so P2 creates the agents):
// outbound messages get their author agent, every pending proposal gets its pending draft once, and decided
// proposals stay history without a draft. It is observed right before the R4 reset, which then deletes these
// conversation rows and the member's agent.
func TestAgentDraftsBackfill(t *testing.T) {
	db, applyUntil := testutil.DatabaseSteps(t, agentFoundationMigration)
	tenant := seedTenant(t, db, model.TenantStatusActive, "owner", "sale")
	seedReplyMode(t, db, tenant, "suggest")
	turn := seedTurn(t, db, tenant, "", types.TurnOpen, "system", nil, false, nil)
	inbound := seedMessage(t, db, tenant, turn, "inbound", "sale", "alo")
	botReply := seedMessage(t, db, tenant, turn, "outbound", types.BotActorID, "Dạ")
	saleReply := seedMessage(t, db, tenant, turn, "outbound", "sale", "Chào bạn")
	ghostReply := seedMessage(t, db, tenant, turn, "outbound", "ghost", "?")
	sent := seedProposal(t, db, tenant, turn, inbound, types.ProposalSent, &saleReply)
	pending := seedProposal(t, db, tenant, turn, inbound, types.ProposalPending, nil)

	applyUntil(r4ResetMigration)

	var botAgent, saleAgent string
	require.NoError(t, db.Raw(`SELECT a.id FROM agents a JOIN bots b ON b.id = a.bot_id AND b.is_default WHERE a.tenant_id = ?`, tenant).Scan(&botAgent).Error)
	require.NoError(t, db.Raw(`SELECT id FROM agents WHERE tenant_id = ? AND member_id = 'sale'`, tenant).Scan(&saleAgent).Error)
	require.NotEmpty(t, botAgent)
	require.NotEmpty(t, saleAgent)
	author := func(id string) string {
		var value *string
		require.NoError(t, db.Raw(`SELECT author_agent_id::text FROM messaging_messages WHERE id = ?`, id).Scan(&value).Error)
		if value == nil {
			return ""
		}
		return *value
	}
	require.Equal(t, "", author(inbound))
	require.Equal(t, botAgent, author(botReply))
	require.Equal(t, saleAgent, author(saleReply))
	require.Equal(t, "", author(ghostReply))

	var drafts []struct {
		ID, TurnID, Status, DraftState, ActorID, Body, CitedSourceIDs, AuthorAgentID string
	}
	require.NoError(t, db.Raw(`SELECT id, turn_id, status, draft_state, actor_id, body, cited_source_ids::text AS cited_source_ids, author_agent_id::text AS author_agent_id
		FROM messaging_messages WHERE draft_state <> 'none'`).Scan(&drafts).Error)
	require.Len(t, drafts, 1)
	require.Equal(t, pending, drafts[0].ID)
	require.Equal(t, turn, drafts[0].TurnID)
	require.Equal(t, types.MessageStatusDraft, drafts[0].Status)
	require.Equal(t, types.DraftPending, drafts[0].DraftState)
	require.Equal(t, types.BotActorID, drafts[0].ActorID)
	require.Equal(t, "Bạn cần gì ạ?", drafts[0].Body)
	require.Equal(t, `["fact:a"]`, drafts[0].CitedSourceIDs)
	require.Equal(t, botAgent, drafts[0].AuthorAgentID)

	links := map[string]*string{}
	var rows []struct {
		ID             string
		DraftMessageID *string
	}
	require.NoError(t, db.Raw(`SELECT id, draft_message_id::text AS draft_message_id FROM messaging_reply_proposals`).Scan(&rows).Error)
	for _, row := range rows {
		links[row.ID] = row.DraftMessageID
	}
	require.Nil(t, links[sent])
	require.NotNil(t, links[pending])
	require.Equal(t, pending, *links[pending])

	applyUntil("")
	require.Zero(t, count(t, db, `SELECT count(*) FROM messaging_messages`))
	require.Zero(t, count(t, db, `SELECT count(*) FROM messaging_reply_proposals`))
	require.Zero(t, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ? AND id = ?`, tenant, saleAgent))
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ? AND id = ? AND kind = 'bot'`, tenant, botAgent),
		"the bot agent keeps its id")
}
