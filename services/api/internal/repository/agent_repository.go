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

// AgentStore reads the tenant's agents, teams and bots. Writes happen through the agent settings service and agentSync.
// Authorization stays in the service.
type AgentStore interface {
	WithinAgents(context.Context, func(AgentStore) *apperrors.Error) *apperrors.Error
	Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error)
	// Agents lists the tenant's agents, bot agents first, then by creation time and ID (bounded by AgentListLimit), each
	// routing agent with the connections routed to it (a connection without a row counts for the default agent).
	Agents(ctx context.Context, tenant string) ([]types.Agent, *apperrors.Error)
	// Teams lists the tenant's teams, the default first, then by name and ID (bounded by TeamListLimit).
	Teams(ctx context.Context, tenant string) ([]types.Team, *apperrors.Error)
	// Bots lists the tenant's AI bots. See agent_settings_repository.go.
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
	// Connections that are not disconnected, each with its agent (its row, else the default agent).
	var links []struct{ ConnectionID, AgentID string }
	if err := r.db.WithContext(ctx).Raw(`SELECT c.id AS connection_id, COALESCE(ca.agent_id, d.id)::text AS agent_id
		FROM messaging_connections c
		LEFT JOIN connection_agents ca ON ca.tenant_id = c.tenant_id AND ca.connection_id = c.id
		LEFT JOIN agents d ON d.tenant_id = c.tenant_id AND d.is_default
		WHERE c.tenant_id = ? AND c.status <> ? ORDER BY c.id`, tenant, types.ChannelStatusDisconnected).Scan(&links).Error; err != nil {
		return nil, agentDBError(ctx, err)
	}
	connections := map[string][]string{}
	for _, link := range links {
		connections[link.AgentID] = append(connections[link.AgentID], link.ConnectionID)
	}
	result := make([]types.Agent, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.Agent(row)
		if ids := connections[row.ID]; ids != nil {
			result[i].ConnectionIDs = ids
		}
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

var _ AgentStore = (*AgentRepository)(nil)
