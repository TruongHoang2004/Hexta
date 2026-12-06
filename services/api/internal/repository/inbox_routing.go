package repository

import (
	"context"
	stderrors "errors"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	agentmap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/agent/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/agentmodel"
	"gorm.io/gorm"
)

// Inbox routing (agent conversation migration P4). The routing rule of a conversation is read from its inbox and the
// inbox's first agent instead of the tenant reply mode. Reads take no locks: callers that must serialize with a rule
// change hold the tenant_reply_settings row lock, which every rule change takes first (ReplySettingsService).

// inboxRoutingSQL selects one inbox's routing rule; the bot agent columns are NULL unless the first agent is an
// active bot agent. Parameters: tenant, then those of the inbox ID expression appended to it.
const inboxRoutingSQL = `SELECT i.tenant_id, i.id AS inbox_id, i.fallback_team_id, i.is_default, i.turn_inactivity_minutes, a.id AS bot_agent_id, a.kind AS bot_kind,
		a.member_id, a.review_policy, b.team_id, b.auto_send_answers, b.auto_send_written_answers
	FROM inboxes i
	LEFT JOIN agents a ON a.tenant_id = i.tenant_id AND a.id = i.first_agent_id AND a.status = ?
	LEFT JOIN bots b ON b.tenant_id = a.tenant_id AND b.id = a.bot_id
	WHERE i.tenant_id = ? AND i.id = `

// threadInboxIDSQL resolves a thread's inbox: the inbox holding its connection, else the default inbox. It matches
// the inbox the turn assignment dual write stores (turn_assignment.go threadInboxSQL).
const threadInboxIDSQL = `COALESCE((SELECT ic.inbox_id FROM messaging_threads th
		JOIN inbox_connections ic ON ic.tenant_id = th.tenant_id AND ic.connection_id = th.connection_id
		WHERE th.tenant_id = ? AND th.id = ?), (SELECT d.id FROM inboxes d WHERE d.tenant_id = ? AND d.is_default))`

const defaultInboxIDSQL = `(SELECT d.id FROM inboxes d WHERE d.tenant_id = ? AND d.is_default)`

func (r *MessagingRepository) inboxRouting(ctx context.Context, idSQL string, args ...any) (types.InboxRouting, *apperrors.Error) {
	var rows []struct {
		TenantID, InboxID     string
		FallbackTeamID        string
		IsDefault             bool
		TurnInactivityMinutes int
		BotAgentID, BotKind   *string
		MemberID, TeamID      *string
		ReviewPolicy          *string
		AutoSendAnswers       *bool
		AutoSendWritten       *bool `gorm:"column:auto_send_written_answers"`
	}
	params := append([]any{types.AgentStatusActive}, args...)
	if err := r.db.WithContext(ctx).Raw(inboxRoutingSQL+idSQL, params...).Scan(&rows).Error; err != nil {
		return types.InboxRouting{}, salesDBError(ctx, err)
	}
	if len(rows) == 0 {
		// No inbox: the tenant has no agent model foundation. No bot takes the conversation (fail closed to staff).
		return types.InboxRouting{}, nil
	}
	row := rows[0]
	routing := types.InboxRouting{InboxID: row.InboxID, FallbackTeamID: row.FallbackTeamID, DefaultInbox: row.IsDefault, InactivityMinutes: row.TurnInactivityMinutes}
	// The first agent is active (joined above). A worker bot takes new turns; a person bot gets them assigned; any
	// other kind takes none: they go to the team (fail closed).
	switch {
	case row.BotAgentID == nil || row.BotKind == nil:
	case *row.BotKind == types.BotKindPerson && row.MemberID != nil:
		routing.PersonMemberID = *row.MemberID
	case *row.BotKind == types.BotKindTeam && row.TeamID != nil:
		member, err := r.teamMember(ctx, row.TenantID, *row.TeamID)
		if err != nil {
			return types.InboxRouting{}, err
		}
		// A team without an active member takes nothing: the conversation waits in the queue (fail closed).
		routing.PersonMemberID = member
	case types.WorkerBotKind(*row.BotKind):
		routing.BotAgentID, routing.BotKind = *row.BotAgentID, *row.BotKind
		if row.ReviewPolicy != nil {
			routing.ReviewPolicy = *row.ReviewPolicy
		}
		routing.AutoSendAnswers = row.AutoSendAnswers != nil && *row.AutoSendAnswers
		routing.AutoSendWrittenAnswers = row.AutoSendWritten != nil && *row.AutoSendWritten
	}
	return routing, nil
}

// ThreadRouting returns the routing rule of the thread's inbox (the inbox holding its connection, else the default
// inbox). It reads the thread in the caller's transaction, so a thread bound to a connection earlier in it resolves
// to that connection's inbox.
func (r *MessagingRepository) ThreadRouting(ctx context.Context, tenant, thread string) (types.InboxRouting, *apperrors.Error) {
	return r.inboxRouting(ctx, threadInboxIDSQL, tenant, tenant, thread, tenant)
}

// DefaultInboxRouting returns the routing rule of the tenant's default inbox, which the reply-mode facade reads.
func (r *MessagingRepository) DefaultInboxRouting(ctx context.Context, tenant string) (types.InboxRouting, *apperrors.Error) {
	return r.inboxRouting(ctx, defaultInboxIDSQL, tenant, tenant)
}

// Inbox reads one inbox of the tenant with its connection IDs; a missing inbox is not found.
func (r *MessagingRepository) Inbox(ctx context.Context, tenant, id string) (*types.Inbox, *apperrors.Error) {
	var row agentmodel.Inbox
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.ErrNotFound(ctx, "inbox", "not found")
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	var connections []string
	if err := r.db.WithContext(ctx).Model(&agentmodel.InboxConnection{}).Where("tenant_id = ? AND inbox_id = ?", tenant, id).
		Order("connection_id").Pluck("connection_id", &connections).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := agentmap.Inbox(row, connections)
	return &value, nil
}

// TeamExists reports whether the team belongs to the tenant.
func (r *MessagingRepository) TeamExists(ctx context.Context, tenant, id string) (bool, *apperrors.Error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&agentmodel.Team{}).Where("tenant_id = ? AND id = ?", tenant, id).Count(&count).Error; err != nil {
		return false, salesDBError(ctx, err)
	}
	return count == 1, nil
}

// teamMemberSQL picks the active member of a team bot's team with the fewest open conversations (ties: agent ID), so
// a team of one member always gets the conversation and a larger team shares them. Parameters: tenant, team, tenant.
const teamMemberSQL = `SELECT a.member_id FROM team_agents ta
	JOIN agents a ON a.tenant_id = ta.tenant_id AND a.id = ta.agent_id
	WHERE ta.tenant_id = ? AND ta.team_id = ? AND a.kind = 'person' AND a.status = 'active' AND a.member_id IS NOT NULL
	ORDER BY (SELECT count(*) FROM messaging_turns t WHERE t.tenant_id = ? AND t.lifecycle = 'open' AND t.assignee_agent_id = a.id), a.id
	LIMIT 1`

// teamMember returns the member a team bot assigns the next new conversation to; empty when the team has no active
// member. Concurrent new conversations may pick the same member; the next one sees the updated counts.
func (r *MessagingRepository) teamMember(ctx context.Context, tenant, team string) (string, *apperrors.Error) {
	var members []string
	if err := r.db.WithContext(ctx).Raw(teamMemberSQL, tenant, team, tenant).Scan(&members).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	if len(members) == 0 {
		return "", nil
	}
	return members[0], nil
}
