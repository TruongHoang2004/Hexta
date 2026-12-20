package repository

import (
	"context"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/agent/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/agentmodel"
	"gorm.io/gorm"
)

// AgentStore reads the tenant's agents, teams and inboxes. Writes happen only through agentSync, inside the
// transactions of the member, connection and reply-mode changes they mirror. Authorization stays in the service.
type AgentStore interface {
	WithinAgents(context.Context, func(AgentStore) *apperrors.Error) *apperrors.Error
	Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error)
	// Agents lists the tenant's agents, bot agents first, then by creation time and ID (bounded by AgentListLimit).
	Agents(ctx context.Context, tenant string) ([]types.Agent, *apperrors.Error)
	// Teams lists the tenant's teams, the default first, then by name and ID (bounded by TeamListLimit).
	Teams(ctx context.Context, tenant string) ([]types.Team, *apperrors.Error)
	// Inboxes lists the tenant's inboxes, the default first, then by name and ID (bounded by InboxListLimit).
	Inboxes(ctx context.Context, tenant string) ([]types.Inbox, *apperrors.Error)
	// Bots lists the tenant's bots with the inboxes each serves (P7b). See bot_inbox_repository.go.
	Bots(ctx context.Context, tenant string) ([]types.Bot, *apperrors.Error)
}

type AgentRepository struct{ *SalesRepository }

func NewAgentRepository(db *gorm.DB) *AgentRepository {
	return &AgentRepository{NewSalesRepository(db)}
}

func agentDBError(ctx context.Context, _ error) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "agent persistence operation failed")
}

func (r *AgentRepository) WithinAgents(ctx context.Context, fn func(AgentStore) *apperrors.Error) *apperrors.Error {
	var failure *apperrors.Error
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if failure = fn(NewAgentRepository(tx)); failure != nil {
			return failure
		}
		return nil
	})
	if failure != nil {
		return failure
	}
	if err != nil {
		return agentDBError(ctx, err)
	}
	return nil
}

func (r *AgentRepository) Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error) {
	workspace, err := r.Tenant(ctx, tenant)
	if err != nil {
		return types.MessagingScope{}, err
	}
	member, err := r.Member(ctx, tenant, actor)
	if err != nil {
		return types.MessagingScope{}, err
	}
	return types.MessagingScope{Active: workspace.Status == model.TenantStatusActive, Member: member != nil, Owner: workspace.OwnerID == actor}, nil
}

func (r *AgentRepository) Agents(ctx context.Context, tenant string) ([]types.Agent, *apperrors.Error) {
	var rows []agentmodel.Agent
	if err := r.db.WithContext(ctx).Where("tenant_id = ?", tenant).Order("type, created_at, id").Limit(types.AgentListLimit).Find(&rows).Error; err != nil {
		return nil, agentDBError(ctx, err)
	}
	result := make([]types.Agent, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.Agent(row)
	}
	return result, nil
}

func (r *AgentRepository) Teams(ctx context.Context, tenant string) ([]types.Team, *apperrors.Error) {
	var rows []agentmodel.Team
	if err := r.db.WithContext(ctx).Where("tenant_id = ?", tenant).Order("is_default DESC, name, id").Limit(types.TeamListLimit).Find(&rows).Error; err != nil {
		return nil, agentDBError(ctx, err)
	}
	agents, members := map[string][]string{}, map[string][]string{}
	if len(rows) > 0 {
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		var links []agentmodel.TeamAgent
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND team_id IN ?", tenant, ids).Order("team_id, agent_id").Find(&links).Error; err != nil {
			return nil, agentDBError(ctx, err)
		}
		for _, link := range links {
			agents[link.TeamID] = append(agents[link.TeamID], link.AgentID)
		}
		var people []agentmodel.TeamMember
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND team_id IN ?", tenant, ids).Order("team_id, member_id").Find(&people).Error; err != nil {
			return nil, agentDBError(ctx, err)
		}
		for _, person := range people {
			members[person.TeamID] = append(members[person.TeamID], person.MemberID)
		}
	}
	result := make([]types.Team, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.Team(row, agents[row.ID], members[row.ID])
	}
	return result, nil
}

func (r *AgentRepository) Inboxes(ctx context.Context, tenant string) ([]types.Inbox, *apperrors.Error) {
	var rows []agentmodel.Inbox
	if err := r.db.WithContext(ctx).Where("tenant_id = ?", tenant).Order("is_default DESC, name, id").Limit(types.InboxListLimit).Find(&rows).Error; err != nil {
		return nil, agentDBError(ctx, err)
	}
	connections := map[string][]string{}
	if len(rows) > 0 {
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		var links []agentmodel.InboxConnection
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND inbox_id IN ?", tenant, ids).Order("inbox_id, connection_id").Find(&links).Error; err != nil {
			return nil, agentDBError(ctx, err)
		}
		for _, link := range links {
			connections[link.InboxID] = append(connections[link.InboxID], link.ConnectionID)
		}
	}
	result := make([]types.Inbox, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.Inbox(row, connections[row.ID])
	}
	return result, nil
}

var _ AgentStore = (*AgentRepository)(nil)
