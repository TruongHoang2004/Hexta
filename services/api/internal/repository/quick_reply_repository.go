package repository

import (
	"context"
	stderrors "errors"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/quickreply/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/quickreplymodel"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// QuickReplyStore persists owner-managed quick replies. Authorization stays in the service.
type QuickReplyStore interface {
	WithinQuickReplies(context.Context, func(QuickReplyStore) *apperrors.Error) *apperrors.Error
	Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error)
	// QuickReplies lists the tenant's quick replies by case-insensitive title, then id (bounded by the per-tenant cap).
	QuickReplies(ctx context.Context, tenant string) ([]types.QuickReply, *apperrors.Error)
	// QuickReply returns one quick reply of the tenant, locked when lock is true.
	QuickReply(ctx context.Context, tenant, id string, lock bool) (*types.QuickReply, *apperrors.Error)
	// LockedQuickReplyCount serializes creations per tenant for the rest of the transaction and counts its quick
	// replies, so concurrent creates cannot exceed the cap.
	LockedQuickReplyCount(ctx context.Context, tenant string) (int64, *apperrors.Error)
	InsertQuickReply(context.Context, types.QuickReply) *apperrors.Error
	// SaveQuickReply updates the quick reply only if it is still at value.Version-1.
	SaveQuickReply(context.Context, types.QuickReply) *apperrors.Error
	// DeleteQuickReply removes the quick reply only if it is still at version.
	DeleteQuickReply(ctx context.Context, tenant, id string, version int64) *apperrors.Error
	Audit(ctx context.Context, tenant, actor, action, kind, id string, state any) *apperrors.Error
}

// QuickReplyRepository stores tenant quick replies.
type QuickReplyRepository struct{ *SalesRepository }

func NewQuickReplyRepository(db *gorm.DB) *QuickReplyRepository {
	return &QuickReplyRepository{NewSalesRepository(db)}
}

// quickReplyDBError maps the per-tenant title uniqueness to a stable conflict and never echoes driver details.
func quickReplyDBError(ctx context.Context, err error) *apperrors.Error {
	var pg *pgconn.PgError
	if stderrors.As(err, &pg) && pg.Code == "23505" {
		if pg.ConstraintName == "uq_quick_replies_tenant_title_key" {
			return apperrors.ErrConflict(ctx, "quick reply", "with this title already exists")
		}
		return apperrors.ErrConflict(ctx, "quick reply", "changed; refresh before retrying")
	}
	return apperrors.ErrSystemError(ctx, "quick reply persistence operation failed")
}

func quickReplyNotFound(ctx context.Context) *apperrors.Error {
	return apperrors.ErrNotFound(ctx, "quick reply", "not found")
}

func quickReplyStale(ctx context.Context) *apperrors.Error {
	return apperrors.ErrConflict(ctx, "quick reply", "changed; refresh before retrying")
}

func (r *QuickReplyRepository) WithinQuickReplies(ctx context.Context, fn func(QuickReplyStore) *apperrors.Error) *apperrors.Error {
	var failure *apperrors.Error
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if failure = fn(NewQuickReplyRepository(tx)); failure != nil {
			return failure
		}
		return nil
	})
	if failure != nil {
		return failure
	}
	if err != nil {
		return quickReplyDBError(ctx, err)
	}
	return nil
}

func (r *QuickReplyRepository) Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error) {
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

func (r *QuickReplyRepository) QuickReplies(ctx context.Context, tenant string) ([]types.QuickReply, *apperrors.Error) {
	var rows []quickreplymodel.QuickReply
	if err := r.db.WithContext(ctx).Where("tenant_id = ?", tenant).Order("title_key, id").Limit(types.QuickReplyMaxPerTenant).Find(&rows).Error; err != nil {
		return nil, quickReplyDBError(ctx, err)
	}
	result := make([]types.QuickReply, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.QuickReply(row)
	}
	return result, nil
}

func (r *QuickReplyRepository) QuickReply(ctx context.Context, tenant, id string, lock bool) (*types.QuickReply, *apperrors.Error) {
	var row quickreplymodel.QuickReply
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&row).Error; err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, quickReplyNotFound(ctx)
		}
		return nil, quickReplyDBError(ctx, err)
	}
	value := persistencemap.QuickReply(row)
	return &value, nil
}

func (r *QuickReplyRepository) LockedQuickReplyCount(ctx context.Context, tenant string) (int64, *apperrors.Error) {
	db := r.db.WithContext(ctx)
	if err := db.Exec("SELECT pg_advisory_xact_lock(hashtextextended('quick_replies:' || ?, 0))", tenant).Error; err != nil {
		return 0, quickReplyDBError(ctx, err)
	}
	var count int64
	if err := db.Model(&quickreplymodel.QuickReply{}).Where("tenant_id = ?", tenant).Count(&count).Error; err != nil {
		return 0, quickReplyDBError(ctx, err)
	}
	return count, nil
}

func (r *QuickReplyRepository) InsertQuickReply(ctx context.Context, value types.QuickReply) *apperrors.Error {
	row := persistencemap.QuickReplyRow(value)
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return quickReplyDBError(ctx, err)
	}
	return nil
}

func (r *QuickReplyRepository) SaveQuickReply(ctx context.Context, value types.QuickReply) *apperrors.Error {
	row := persistencemap.QuickReplyRow(value)
	result := r.db.WithContext(ctx).Model(&quickreplymodel.QuickReply{}).
		Where("tenant_id = ? AND id = ? AND version = ?", value.TenantID, value.ID, value.Version-1).
		Select("title", "title_key", "body", "version", "updated_by", "updated_at").Updates(&row)
	if result.Error != nil {
		return quickReplyDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return quickReplyStale(ctx)
	}
	return nil
}

func (r *QuickReplyRepository) DeleteQuickReply(ctx context.Context, tenant, id string, version int64) *apperrors.Error {
	result := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ? AND version = ?", tenant, id, version).Delete(&quickreplymodel.QuickReply{})
	if result.Error != nil {
		return quickReplyDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return quickReplyStale(ctx)
	}
	return nil
}

var _ QuickReplyStore = (*QuickReplyRepository)(nil)
