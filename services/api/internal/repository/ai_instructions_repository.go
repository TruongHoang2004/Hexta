package repository

import (
	"context"
	stderrors "errors"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/aiinstructions/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/aiinstructionsmodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AIInstructionsStore persists the tenant owner's AI instructions. Authorization stays in the service.
type AIInstructionsStore interface {
	WithinAIInstructions(context.Context, func(AIInstructionsStore) *apperrors.Error) *apperrors.Error
	Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error)
	// AIInstructions reads the tenant's instructions, locked when lock is true; a missing row is empty at version 0.
	AIInstructions(ctx context.Context, tenant string, lock bool) (types.AIInstructions, *apperrors.Error)
	// SaveAIInstructions inserts the first row (create) or updates the row whose version is value.Version-1.
	SaveAIInstructions(ctx context.Context, value types.AIInstructions, create bool) *apperrors.Error
	Audit(ctx context.Context, tenant, actor, action, kind, id string, state any) *apperrors.Error
}

// AIInstructionsRepository stores the tenant's AI instructions.
type AIInstructionsRepository struct{ *SalesRepository }

func NewAIInstructionsRepository(db *gorm.DB) *AIInstructionsRepository {
	return &AIInstructionsRepository{NewSalesRepository(db)}
}

// aiInstructionsDBError never echoes driver details.
func aiInstructionsDBError(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "AI instructions persistence operation failed")
}

func aiInstructionsStale(ctx context.Context) *apperrors.Error {
	return apperrors.ErrConflict(ctx, "AI instructions", "changed; refresh before retrying")
}

func (r *AIInstructionsRepository) WithinAIInstructions(ctx context.Context, fn func(AIInstructionsStore) *apperrors.Error) *apperrors.Error {
	var failure *apperrors.Error
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if failure = fn(NewAIInstructionsRepository(tx)); failure != nil {
			return failure
		}
		return nil
	})
	if failure != nil {
		return failure
	}
	if err != nil {
		return aiInstructionsDBError(ctx)
	}
	return nil
}

func (r *AIInstructionsRepository) Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error) {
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

func (r *AIInstructionsRepository) AIInstructions(ctx context.Context, tenant string, lock bool) (types.AIInstructions, *apperrors.Error) {
	var row aiinstructionsmodel.Instructions
	q := r.db.WithContext(ctx).Where("tenant_id = ?", tenant)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return types.AIInstructions{TenantID: tenant}, nil
	}
	if err != nil {
		return types.AIInstructions{}, aiInstructionsDBError(ctx)
	}
	return persistencemap.Instructions(row), nil
}

func (r *AIInstructionsRepository) SaveAIInstructions(ctx context.Context, value types.AIInstructions, create bool) *apperrors.Error {
	row := persistencemap.InstructionsRow(value)
	if create {
		// A concurrent first save inserts the row first: this one then affects nothing and is stale.
		result := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if result.Error != nil {
			return aiInstructionsDBError(ctx)
		}
		if result.RowsAffected != 1 {
			return aiInstructionsStale(ctx)
		}
		return nil
	}
	result := r.db.WithContext(ctx).Model(&aiinstructionsmodel.Instructions{}).Where("tenant_id = ? AND version = ?", value.TenantID, value.Version-1).
		Select("instructions", "version", "updated_by", "updated_at").Updates(&row)
	if result.Error != nil {
		return aiInstructionsDBError(ctx)
	}
	if result.RowsAffected != 1 {
		return aiInstructionsStale(ctx)
	}
	return nil
}

var _ AIInstructionsStore = (*AIInstructionsRepository)(nil)
