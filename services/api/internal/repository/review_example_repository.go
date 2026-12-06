package repository

import (
	"context"
	stderrors "errors"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/knowledge/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/knowledgemodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// InsertReviewExample records a staff review in the caller's transaction; a second review of the same proposal is
// ignored (reported as false), so a replayed send never duplicates its example.
func (r *SalesRepository) InsertReviewExample(ctx context.Context, value types.ReviewExample) (bool, *apperrors.Error) {
	row := persistencemap.ReviewExampleRow(value)
	result := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if result.Error != nil {
		return false, salesDBError(ctx, result.Error)
	}
	return result.RowsAffected == 1, nil
}

// ReviewExamples lists a tenant's live examples, optionally of one outcome, newest first or by priority (high first,
// then newest).
func (r *KnowledgeRepository) ReviewExamples(ctx context.Context, tenant string, query types.ReviewExampleQuery, limit, offset int) ([]types.ReviewExample, int64, *apperrors.Error) {
	db := r.db.WithContext(ctx)
	scope := func(q *gorm.DB, prefix string) *gorm.DB {
		q = q.Where(prefix+"tenant_id = ? AND "+prefix+"deleted_at IS NULL", tenant)
		if query.Outcome != "" {
			q = q.Where(prefix+"outcome = ?", query.Outcome)
		}
		return q
	}
	var total int64
	if err := scope(db.Model(&knowledgemodel.ReviewExample{}), "").Count(&total).Error; err != nil {
		return nil, 0, salesDBError(ctx, err)
	}
	order := "e.id DESC"
	if query.Sort == "priority" {
		order = "e.priority DESC, e.id DESC"
	}
	rows := []knowledgemodel.ReviewExampleSync{}
	if err := scope(db.Table("reply_review_examples AS e").Select("e.*, j.state AS sync_state, j.last_error AS sync_error").
		Joins("LEFT JOIN knowledge_sync_jobs j ON j.tenant_id = e.tenant_id AND j.source_type = ? AND j.source_id = e.id", types.KnowledgeSourceReview), "e.").
		Order(order).Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
		return nil, 0, salesDBError(ctx, err)
	}
	result := make([]types.ReviewExample, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.ReviewExampleWithSync(row)
	}
	return result, total, nil
}

// ReviewExample returns a live example, locked when lock is true.
func (r *KnowledgeRepository) ReviewExample(ctx context.Context, tenant, id string, lock bool) (*types.ReviewExample, *apperrors.Error) {
	var row knowledgemodel.ReviewExample
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ? AND deleted_at IS NULL", tenant, id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&row).Error; err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound(ctx, "review example", "not found")
		}
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.ReviewExample(row)
	return &value, nil
}

// SaveReviewExample updates priority or the tombstone only if the example is still at value.Revision-1.
func (r *KnowledgeRepository) SaveReviewExample(ctx context.Context, value types.ReviewExample) *apperrors.Error {
	row := persistencemap.ReviewExampleRow(value)
	result := r.db.WithContext(ctx).Model(&knowledgemodel.ReviewExample{}).
		Where("tenant_id = ? AND id = ? AND revision = ? AND deleted_at IS NULL", value.TenantID, value.ID, value.Revision-1).
		Select("priority", "revision", "updated_at", "deleted_at").Updates(&row)
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "review example", "changed; refresh before retrying")
	}
	return nil
}

// KnowledgeReviewExample returns the example (tombstones included) for the sync job; nil when it does not exist.
func (r *KnowledgeRepository) KnowledgeReviewExample(ctx context.Context, tenant, id string) (*types.ReviewExample, *apperrors.Error) {
	var rows []knowledgemodel.ReviewExample
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).Limit(1).Find(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	value := persistencemap.ReviewExample(rows[0])
	return &value, nil
}
