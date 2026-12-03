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

// Agent lookups for the agent actions (agent conversation migration P5). They read without locks: the actions take
// the target member's membership lock and then the thread lock, as the legacy turn commands do.

// Agent reads one agent of the tenant; nil when the tenant has no such agent.
func (r *MessagingRepository) Agent(ctx context.Context, tenant, id string) (*types.Agent, *apperrors.Error) {
	return r.agentWhere(ctx, "tenant_id = ? AND id = ?", tenant, id)
}

// MemberAgent reads the human agent of a member; nil when the member has none.
func (r *MessagingRepository) MemberAgent(ctx context.Context, tenant, member string) (*types.Agent, *apperrors.Error) {
	return r.agentWhere(ctx, "tenant_id = ? AND type = ? AND member_id = ?", tenant, types.AgentTypeHuman, member)
}

func (r *MessagingRepository) agentWhere(ctx context.Context, query string, args ...any) (*types.Agent, *apperrors.Error) {
	var row agentmodel.Agent
	err := r.db.WithContext(ctx).Where(query, args...).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := agentmap.Agent(row)
	return &value, nil
}

// DefaultTeamID returns the tenant's default team; empty when the tenant has none.
func (r *MessagingRepository) DefaultTeamID(ctx context.Context, tenant string) (string, *apperrors.Error) {
	var ids []string
	if err := r.db.WithContext(ctx).Model(&agentmodel.Team{}).Where("tenant_id = ? AND is_default", tenant).Limit(1).Pluck("id", &ids).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}
