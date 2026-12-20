package repository

import (
	"context"
	stderrors "errors"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/publishing/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/publishingmodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PostFilter narrows a post list to channels the caller may see.
type PostFilter struct {
	Channels []string
	Status   string
	From, To *time.Time
}

// PublishingPostStore persists posts. It also reads the standing and groups access is resolved from, so every check
// happens in the transaction that makes the change.
type PublishingPostStore interface {
	WithinPosts(context.Context, func(PublishingPostStore) *apperrors.Error) *apperrors.Error
	PublishingScope(ctx context.Context, tenant, actor string) (active, member, admin bool, err *apperrors.Error)
	Groups(ctx context.Context, tenant string) ([]types.PublishingGroup, *apperrors.Error)
	Channels(ctx context.Context, tenant string, platforms []string) ([]types.PublishingChannel, *apperrors.Error)
	Posts(ctx context.Context, tenant string, filter PostFilter) ([]types.Post, *apperrors.Error)
	// Post returns one post, locked when lock is true.
	Post(ctx context.Context, tenant, id string, lock bool) (*types.Post, *apperrors.Error)
	// Requested returns the posts one create request already made, after serializing that request key.
	Requested(ctx context.Context, tenant, actor, request string) ([]types.Post, *apperrors.Error)
	// TakenTimes lists when the channels already have posts waiting or going out, in the window.
	TakenTimes(ctx context.Context, tenant string, channels []string, from, to time.Time) (types.Occupancy, *apperrors.Error)
	// InsertPost stores a post with its photos.
	InsertPost(context.Context, types.Post) *apperrors.Error
	// SetPostMedia replaces a post's photos.
	SetPostMedia(ctx context.Context, tenant, post string, media []string) *apperrors.Error
	PublishingUploads
	PublishingLibrary
	// SavePost updates a post still at value.Version-1.
	SavePost(context.Context, types.Post) *apperrors.Error
	InsertReview(context.Context, types.PostReview) *apperrors.Error
	Audit(ctx context.Context, tenant, actor, action, kind, id string, state any) *apperrors.Error
}

type PublishingPostRepository struct{ *PublishingGroupRepository }

func NewPublishingPostRepository(db *gorm.DB) *PublishingPostRepository {
	return &PublishingPostRepository{NewPublishingGroupRepository(db)}
}

// NewPublishingPostRepositoryWith reads other contexts through dir (standalone publishing service).
func NewPublishingPostRepositoryWith(db *gorm.DB, dir PublishingDirectory) *PublishingPostRepository {
	return &PublishingPostRepository{NewPublishingGroupRepositoryWith(db, dir)}
}

func postDBError(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "publishing persistence operation failed")
}

func (r *PublishingPostRepository) WithinPosts(ctx context.Context, fn func(PublishingPostStore) *apperrors.Error) *apperrors.Error {
	var failure *apperrors.Error
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if failure = fn(NewPublishingPostRepositoryWith(tx, r.dir.Within(tx))); failure != nil {
			return failure
		}
		return nil
	})
	if failure != nil {
		return failure
	}
	if err != nil {
		return postDBError(ctx)
	}
	return nil
}

func posts(rows []publishingmodel.Post) []types.Post {
	result := make([]types.Post, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.Post(row)
	}
	return result
}

func (r *PublishingPostRepository) Posts(ctx context.Context, tenant string, filter PostFilter) ([]types.Post, *apperrors.Error) {
	if len(filter.Channels) == 0 {
		return []types.Post{}, nil
	}
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND channel_id IN ?", tenant, filter.Channels)
	if filter.Status != "" {
		q = q.Where("status = ?", filter.Status)
	}
	if filter.From != nil {
		q = q.Where("scheduled_at >= ?", *filter.From)
	}
	if filter.To != nil {
		q = q.Where("scheduled_at < ?", *filter.To)
	}
	var rows []publishingmodel.Post
	if err := q.Order("scheduled_at DESC NULLS FIRST, created_at DESC, id").Limit(types.PostMaxList).Find(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	return r.withMedia(ctx, tenant, posts(rows))
}

func (r *PublishingPostRepository) Post(ctx context.Context, tenant, id string, lock bool) (*types.Post, *apperrors.Error) {
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var row publishingmodel.Post
	if err := q.First(&row).Error; err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound(ctx, "post", "not found")
		}
		return nil, postDBError(ctx)
	}
	result, appErr := r.withMedia(ctx, tenant, []types.Post{persistencemap.Post(row)})
	if appErr != nil {
		return nil, appErr
	}
	return &result[0], nil
}

func (r *PublishingPostRepository) Requested(ctx context.Context, tenant, actor, request string) ([]types.Post, *apperrors.Error) {
	db := r.db.WithContext(ctx)
	if err := db.Exec("SELECT pg_advisory_xact_lock(hashtextextended('publishing_post:' || ? || ':' || ? || ':' || ?, 0))", tenant, actor, request).Error; err != nil {
		return nil, postDBError(ctx)
	}
	var rows []publishingmodel.Post
	if err := db.Where("tenant_id = ? AND created_by = ? AND client_request_id = ?", tenant, actor, request).Order("bulk_index, channel_id").Find(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	return r.withMedia(ctx, tenant, posts(rows))
}

func (r *PublishingPostRepository) TakenTimes(ctx context.Context, tenant string, channels []string, from, to time.Time) (types.Occupancy, *apperrors.Error) {
	var rows []struct {
		ChannelID   string
		ScheduledAt time.Time
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT channel_id, scheduled_at FROM publishing_posts WHERE tenant_id = ? AND channel_id IN ?
		AND status NOT IN ('cancelled','rejected') AND scheduled_at BETWEEN ? AND ?`, tenant, channels, from, to).Scan(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	result := types.Occupancy{}
	for _, row := range rows {
		result[row.ChannelID] = append(result[row.ChannelID], row.ScheduledAt)
	}
	return result, nil
}

func (r *PublishingPostRepository) InsertPost(ctx context.Context, value types.Post) *apperrors.Error {
	row := persistencemap.PostRow(value)
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return postDBError(ctx)
	}
	return r.SetPostMedia(ctx, value.TenantID, value.ID, value.MediaIDs)
}

func (r *PublishingPostRepository) SavePost(ctx context.Context, value types.Post) *apperrors.Error {
	row := persistencemap.PostRow(value)
	result := r.db.WithContext(ctx).Model(&publishingmodel.Post{}).Where("tenant_id = ? AND id = ? AND version = ?", value.TenantID, value.ID, value.Version-1).
		Select("content", "link_url", "media_kind", "reel", "status", "scheduled_at", "version", "content_revision", "approved_revision", "scheduled_by", "reviewed_by", "review_note", "reviewed_at", "updated_at",
			"attempt_id", "external_post_id", "error_category", "error_code", "retry_count", "retry_at").Updates(&row)
	if result.Error != nil {
		return postDBError(ctx)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "post", "changed; refresh before retrying")
	}
	return nil
}

func (r *PublishingPostRepository) InsertReview(ctx context.Context, value types.PostReview) *apperrors.Error {
	row := persistencemap.ReviewRow(value)
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return postDBError(ctx)
	}
	return nil
}

var _ PublishingPostStore = (*PublishingPostRepository)(nil)
