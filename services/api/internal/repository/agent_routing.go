package repository

import (
	"context"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/agentmodel"
)

// Agent routing (EPIC-013, design sections 4.3 and 5). A thread's routing rule is its own agent's
// (messaging_threads.agent_id): the agent is fixed for the thread's life (D11), so a change of a connection's agent
// never touches an existing thread, and a change of the agent's team or state applies to its threads at once (D14).
// A connection resolves to its connection_agents row, else the tenant's default agent (ConnectionAgentID). Reads take
// no locks: callers that must serialize with a rule change hold the default agent's row lock, which every agent
// settings change takes first (AgentSettingsService), and ingress holds the connection row's share lock.

// threadAgentIDSQL is a thread's agent. Parameters: tenant, thread.
const threadAgentIDSQL = `(SELECT th.agent_id FROM messaging_threads th WHERE th.tenant_id = ? AND th.id = ?)`

// defaultAgentIDSQL is the tenant's default agent. Parameter: tenant.
const defaultAgentIDSQL = `(SELECT d.id FROM agents d WHERE d.tenant_id = ? AND d.is_default)`

// agentRoutingSQL selects one agent's routing rule. Parameters: tenant, then those of the agent ID expression appended
// to it.
const agentRoutingSQL = `SELECT a.id AS agent_id, a.kind, a.name, a.status, a.team_id, a.is_default, a.review_policy,
		a.session_inactivity_minutes, b.auto_send_answers, b.auto_send_written_answers
	FROM agents a LEFT JOIN bots b ON b.tenant_id = a.tenant_id AND b.id = a.bot_id
	WHERE a.tenant_id = ? AND a.id = `

func (r *MessagingRepository) agentRouting(ctx context.Context, idSQL string, args ...any) (types.AgentRouting, *apperrors.Error) {
	var rows []struct {
		AgentID, Kind, Name, Status, TeamID, ReviewPolicy string
		IsDefault                                         bool
		SessionInactivityMinutes                          int
		AutoSendAnswers                                   *bool
		AutoSendWritten                                   *bool `gorm:"column:auto_send_written_answers"`
	}
	if err := r.db.WithContext(ctx).Raw(agentRoutingSQL+idSQL, args...).Scan(&rows).Error; err != nil {
		return types.AgentRouting{}, salesDBError(ctx, err)
	}
	if len(rows) == 0 {
		// No such agent: no bot takes the conversation (fail closed to staff).
		return types.AgentRouting{}, nil
	}
	row := rows[0]
	routing := types.AgentRouting{AgentID: row.AgentID, AgentKind: row.Kind, AgentName: row.Name, TeamID: row.TeamID, Default: row.IsDefault,
		InactivityMinutes: row.SessionInactivityMinutes}
	// Only an enabled bot agent takes conversations; a team agent and a disabled bot agent leave them to the agent's
	// team (fail closed).
	if row.Kind == types.AgentKindBot && row.Status == types.AgentStatusActive {
		routing.BotAgentID, routing.ReviewPolicy = row.AgentID, row.ReviewPolicy
		routing.AutoSendAnswers = row.AutoSendAnswers != nil && *row.AutoSendAnswers
		routing.AutoSendWrittenAnswers = row.AutoSendWritten != nil && *row.AutoSendWritten
	}
	return routing, nil
}

// ThreadRouting returns the routing rule of the thread's own agent.
func (r *MessagingRepository) ThreadRouting(ctx context.Context, tenant, thread string) (types.AgentRouting, *apperrors.Error) {
	return r.agentRouting(ctx, threadAgentIDSQL, tenant, tenant, thread)
}

// DefaultRouting returns the routing rule of the tenant's default agent.
func (r *MessagingRepository) DefaultRouting(ctx context.Context, tenant string) (types.AgentRouting, *apperrors.Error) {
	return r.agentRouting(ctx, defaultAgentIDSQL, tenant, tenant)
}

// AgentRouting returns the routing rule of one agent of the tenant (the zero value when it does not exist).
func (r *MessagingRepository) AgentRouting(ctx context.Context, tenant, agent string) (types.AgentRouting, *apperrors.Error) {
	return r.agentRouting(ctx, "?", tenant, agent)
}

// TeamExists reports whether the team belongs to the tenant.
func (r *MessagingRepository) TeamExists(ctx context.Context, tenant, id string) (bool, *apperrors.Error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&agentmodel.Team{}).Where("tenant_id = ? AND id = ?", tenant, id).Count(&count).Error; err != nil {
		return false, salesDBError(ctx, err)
	}
	return count == 1, nil
}
