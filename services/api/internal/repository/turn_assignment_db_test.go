package repository

import (
	"context"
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
// written before the agent-model columns existed.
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

func storedAssignment(t *testing.T, db *gorm.DB, turn string) [3]string {
	t.Helper()
	var row struct{ Agent, Team, Inbox string }
	require.NoError(t, db.Raw(`SELECT COALESCE(assignee_agent_id::text, '') AS agent, COALESCE(team_id::text, '') AS team, COALESCE(inbox_id::text, '') AS inbox
		FROM messaging_turns WHERE id = ?`, turn).Scan(&row).Error)
	return [3]string{row.Agent, row.Team, row.Inbox}
}

// The P3 backfill runs over data that predates the agent model: after the P2 and P3 migrations every turn carries
// the mapped assignment and the checker agrees, except a turn whose assignee has no human agent (unresolved).
func TestTurnAssignmentBackfillMapsExistingTurns(t *testing.T) {
	db, applyRest := testutil.DatabaseBefore(t, agentFoundationMigration)
	tenant := seedTenant(t, db, model.TenantStatusActive, "owner", "sale")
	seedReplyMode(t, db, tenant, types.ReplyModeSuggest)
	other := seedTenant(t, db, model.TenantStatusActive, "owner")
	active := seedConnection(t, db, tenant, types.ChannelStatusActive)
	gone := seedConnection(t, db, tenant, types.ChannelStatusDisconnected)
	sale, ghost := "sale", "ghost"

	bot := seedTurn(t, db, tenant, active, types.TurnOpen, "system", nil, false, nil)
	waiting := seedTurn(t, db, tenant, gone, types.TurnOpen, "sales", nil, true, &sale)
	staffed := seedTurn(t, db, tenant, "", types.TurnOpen, "sales", &sale, true, &sale)
	unknown := seedTurn(t, db, tenant, "", types.TurnOpen, "system", nil, true, nil)
	orphan := seedTurn(t, db, tenant, "", types.TurnOpen, "sales", &ghost, false, &ghost)
	handled := seedTurn(t, db, tenant, "", types.TurnClosed, "system", nil, false, &sale)
	never := seedTurn(t, db, tenant, "", types.TurnClosed, "system", nil, false, nil)
	otherBot := seedTurn(t, db, other, "", types.TurnOpen, "system", nil, false, nil)

	applyRest()

	ids := func(tenant string) (botAgent, team, inbox, saleAgent string) {
		require.NoError(t, db.Raw(`SELECT a.id FROM agents a JOIN bots b ON b.id = a.bot_id AND b.is_default WHERE a.tenant_id = ?`, tenant).Scan(&botAgent).Error)
		require.NoError(t, db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, tenant).Scan(&team).Error)
		require.NoError(t, db.Raw(`SELECT id FROM inboxes WHERE tenant_id = ? AND is_default`, tenant).Scan(&inbox).Error)
		require.NoError(t, db.Raw(`SELECT id FROM agents WHERE tenant_id = ? AND member_id = 'sale'`, tenant).Scan(&saleAgent).Error)
		return
	}
	botAgent, team, inbox, saleAgent := ids(tenant)
	otherBotAgent, _, otherInbox, _ := ids(other)
	require.NotEmpty(t, saleAgent)
	want := map[string][3]string{
		bot:      {botAgent, "", inbox},
		waiting:  {"", team, inbox}, // disconnected connection: not in an inbox, so the default inbox
		staffed:  {saleAgent, team, inbox},
		unknown:  {"", team, inbox},
		orphan:   {"", team, inbox},
		handled:  {saleAgent, "", inbox},
		never:    {"", "", inbox},
		otherBot: {otherBotAgent, "", otherInbox},
	}
	for turn, assignment := range want {
		require.Equal(t, assignment, storedAssignment(t, db, turn), turn)
	}

	report, err := NewTurnAssignmentRepository(db).TurnAssignmentCheck(context.Background(), "", 10)
	require.Nil(t, err)
	require.EqualValues(t, 8, report.Turns)
	require.Zero(t, report.Mismatched)
	require.EqualValues(t, 1, report.Unresolved)
	require.Len(t, report.Samples, 1)
	require.Equal(t, orphan, report.Samples[0].TurnID)
	require.Equal(t, map[string]int64{"BOT_ACTIVE": 2, "WAITING_STAFF": 1, "STAFF_ACTIVE": 2, "UNKNOWN": 1, "closed": 2},
		map[string]int64{"BOT_ACTIVE": report.ByState["BOT_ACTIVE"].Turns, "WAITING_STAFF": report.ByState["WAITING_STAFF"].Turns,
			"STAFF_ACTIVE": report.ByState["STAFF_ACTIVE"].Turns, "UNKNOWN": report.ByState["UNKNOWN"].Turns, "closed": report.ByState["closed"].Turns})

	scoped, err := NewTurnAssignmentRepository(db).TurnAssignmentCheck(context.Background(), other, 0)
	require.Nil(t, err)
	require.EqualValues(t, 1, scoped.Turns)
	require.Empty(t, scoped.Samples)
}
