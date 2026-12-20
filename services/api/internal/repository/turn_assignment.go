package repository

import (
	"context"
	"database/sql"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"gorm.io/gorm"
)

// Turn assignment dual write (agent conversation migration P3). turnAssignmentColumns is the only place that writes
// a turn's assignment: the legacy fields (control, assignee_id, needs_human, needs_human_reason) together with the
// agent-model fields derived from them by types.TurnAssignmentFor (assignee_agent_id, team_id). Since EPIC-013 R3 the
// team is the thread agent's team and inbox_id is no longer written (NULL). Every turn
// write (SaveTurn create and update, CloseTurn) merges these columns into its single INSERT or UPDATE, so both sets
// commit together. The agent-model IDs are resolved by subqueries inside the tenant in that same statement; a
// reference that does not resolve is written as NULL rather than failing the write, so behavior is unchanged and the
// checker below reports it. Reads and decisions still use the legacy fields.

const (
	defaultBotAgentSQL = `(SELECT a.id FROM agents a JOIN bots b ON b.tenant_id = a.tenant_id AND b.id = a.bot_id
		WHERE a.tenant_id = ? AND b.is_default)`
	memberAgentSQL = `(SELECT a.id FROM agents a WHERE a.tenant_id = ? AND a.member_id = ?)`
	// threadTeamSQL is the team of the thread's agent (EPIC-013 R3). Parameters: tenant, then threadAgentIDSQL's
	// (tenant, thread, tenant).
	threadTeamSQL = `(SELECT a.team_id FROM agents a WHERE a.tenant_id = ? AND a.id = ` + threadAgentIDSQL + `)`
	// threadBotAgentSQL is the bot agent of a bot-handled turn: the thread's agent when it is a bot agent (enabled or
	// not), else the tenant's default bot agent. Parameters: tenant, then threadAgentIDSQL's (tenant, thread, tenant),
	// then defaultBotAgentSQL's (tenant).
	threadBotAgentSQL = `COALESCE((SELECT a.id FROM agents a WHERE a.tenant_id = ? AND a.type = 'bot' AND a.id = ` + threadAgentIDSQL + `), ` + defaultBotAgentSQL + `)`
)

// turnAssignmentColumns returns the assignment columns of a turn as it will be stored: value is the turn after the
// change (closed turns with needs_human already cleared and the last handler recorded).
func turnAssignmentColumns(value types.MessagingTurn) map[string]any {
	reason := (*string)(nil)
	if value.NeedsHumanReason != "" {
		reason = &value.NeedsHumanReason
	}
	columns := map[string]any{
		"control": value.Control, "assignee_id": value.AssigneeID, "needs_human": value.NeedsHuman, "needs_human_reason": reason,
		"assignee_agent_id": nil, "team_id": nil, "inbox_id": nil,
	}
	target := types.TurnAssignmentFor(value)
	switch {
	case target.BotAgent:
		columns["assignee_agent_id"] = gorm.Expr(threadBotAgentSQL, value.TenantID, value.TenantID, value.ThreadID, value.TenantID, value.TenantID)
	case target.MemberID != nil:
		columns["assignee_agent_id"] = gorm.Expr(memberAgentSQL, value.TenantID, *target.MemberID)
	}
	if target.SalesTeam {
		columns["team_id"] = gorm.Expr(threadTeamSQL, value.TenantID, value.TenantID, value.ThreadID, value.TenantID)
	}
	return columns
}

// TurnAssignmentRepository checks the dual-written assignment for operator tooling (cmd/turn-assignment-check) and
// tests. It only reads, inside one read-only REPEATABLE READ transaction.
type TurnAssignmentRepository struct{ db *gorm.DB }

func NewTurnAssignmentRepository(db *gorm.DB) *TurnAssignmentRepository {
	return &TurnAssignmentRepository{db: db}
}

// turnAssignmentExpected derives every turn's expected agent-model assignment from its legacy fields, in SQL, with
// the same mapping as types.TurnAssignmentFor and turnAssignmentColumns (a bot-handled turn belongs to its thread
// agent's bot, else the default bot; a turn in a queue belongs to the thread agent's team; inbox_id is no longer
// written or compared). It also flags turns whose state needs an
// agent or team that does not exist (unresolved). Parameters: tenant, tenant (” = every tenant).
const turnAssignmentExpected = `WITH expected AS (
	SELECT t.tenant_id, t.id AS turn_id, t.lifecycle,
		CASE
			WHEN t.lifecycle = 'closed' THEN 'closed'
			WHEN t.control = 'system' AND t.assignee_id IS NULL AND NOT t.needs_human THEN 'BOT_ACTIVE'
			WHEN t.control = 'sales' AND t.assignee_id IS NULL THEN 'WAITING_STAFF'
			WHEN t.control = 'sales' THEN 'STAFF_ACTIVE'
			ELSE 'UNKNOWN'
		END AS state,
		t.assignee_agent_id, t.team_id, t.inbox_id,
		CASE
			WHEN t.lifecycle = 'closed' THEN ha.id
			WHEN t.control = 'system' AND t.assignee_id IS NULL AND NOT t.needs_human THEN COALESCE(ia.id, ba.id)
			WHEN t.control = 'sales' AND t.assignee_id IS NOT NULL THEN ma.id
		END AS want_agent,
		CASE
			WHEN t.lifecycle = 'open' AND NOT (t.control = 'system' AND t.assignee_id IS NULL AND NOT t.needs_human) THEN ra.team_id
		END AS want_team,
		t.inbox_id AS want_inbox,
		(t.lifecycle = 'closed' AND t.last_handler_id IS NOT NULL AND ha.id IS NULL)
			OR (t.lifecycle = 'open' AND t.control = 'system' AND t.assignee_id IS NULL AND NOT t.needs_human AND COALESCE(ia.id, ba.id) IS NULL)
			OR (t.lifecycle = 'open' AND t.control = 'sales' AND t.assignee_id IS NOT NULL AND ma.id IS NULL)
			OR (t.lifecycle = 'open' AND NOT (t.control = 'system' AND t.assignee_id IS NULL AND NOT t.needs_human) AND ra.team_id IS NULL) AS unresolved
	FROM messaging_turns t
	JOIN messaging_threads th ON th.tenant_id = t.tenant_id AND th.id = t.thread_id
	LEFT JOIN connection_agents ca ON ca.tenant_id = th.tenant_id AND ca.connection_id = th.connection_id
	LEFT JOIN agents da ON da.tenant_id = t.tenant_id AND da.is_default
	LEFT JOIN agents ra ON ra.tenant_id = t.tenant_id AND ra.id = COALESCE(ca.agent_id, da.id)
	LEFT JOIN agents ia ON ia.tenant_id = t.tenant_id AND ia.id = ra.id AND ia.type = 'bot'
	LEFT JOIN bots b ON b.tenant_id = t.tenant_id AND b.is_default
	LEFT JOIN agents ba ON ba.tenant_id = t.tenant_id AND ba.bot_id = b.id
	LEFT JOIN agents ma ON ma.tenant_id = t.tenant_id AND ma.member_id = t.assignee_id
	LEFT JOIN agents ha ON ha.tenant_id = t.tenant_id AND ha.member_id = t.last_handler_id
	WHERE (? = '' OR t.tenant_id = ?)
), compared AS (
	SELECT *, assignee_agent_id IS DISTINCT FROM want_agent AS agent_mismatch, team_id IS DISTINCT FROM want_team AS team_mismatch,
		inbox_id IS DISTINCT FROM want_inbox AS inbox_mismatch
	FROM expected
)`

// TurnAssignmentCheck compares the stored agent-model assignment of every turn (of one tenant, or every tenant when
// tenant is empty) with the assignment derived from its legacy fields. Samples lists at most sampleLimit mismatched
// or unresolved turns by ID only.
func (r *TurnAssignmentRepository) TurnAssignmentCheck(ctx context.Context, tenant string, sampleLimit int) (types.TurnAssignmentReport, *apperrors.Error) {
	report := types.TurnAssignmentReport{Tenant: tenant, ByState: map[string]types.TurnAssignmentCounts{}, Samples: []types.TurnAssignmentSample{}}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []struct {
			State                                             string
			Turns, Agent, Team, Inbox, Mismatched, Unresolved int64
		}
		if err := tx.Raw(turnAssignmentExpected+` SELECT state, count(*) AS turns, count(*) FILTER (WHERE agent_mismatch) AS agent,
			count(*) FILTER (WHERE team_mismatch) AS team, count(*) FILTER (WHERE inbox_mismatch) AS inbox,
			count(*) FILTER (WHERE agent_mismatch OR team_mismatch OR inbox_mismatch) AS mismatched,
			count(*) FILTER (WHERE unresolved) AS unresolved
			FROM compared GROUP BY state`, tenant, tenant).Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			counts := types.TurnAssignmentCounts{Turns: row.Turns, Mismatched: row.Mismatched, AgentMismatch: row.Agent, TeamMismatch: row.Team, InboxMismatch: row.Inbox, Unresolved: row.Unresolved}
			report.ByState[row.State] = counts
			report.Turns += row.Turns
			report.Mismatched += row.Mismatched
			report.Unresolved += row.Unresolved
		}
		if sampleLimit <= 0 {
			return nil
		}
		return tx.Raw(turnAssignmentExpected+` SELECT tenant_id, turn_id, state, agent_mismatch, team_mismatch, inbox_mismatch, unresolved
			FROM compared WHERE agent_mismatch OR team_mismatch OR inbox_mismatch OR unresolved ORDER BY tenant_id, turn_id LIMIT ?`,
			tenant, tenant, sampleLimit).Scan(&report.Samples).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return report, salesDBError(ctx, err)
	}
	return report, nil
}
