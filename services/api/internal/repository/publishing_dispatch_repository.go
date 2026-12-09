package repository

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/publishing/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/publishingmodel"
	"gorm.io/gorm"
)

// PublishingDispatchStore is what the publishing worker needs. Posts are always locked before their attempts.
type PublishingDispatchStore interface {
	WithinDispatch(context.Context, func(PublishingDispatchStore) *apperrors.Error) *apperrors.Error
	// NextDue locks the earliest due post no other dispatcher holds; nil when none is due.
	NextDue(ctx context.Context, now time.Time) (*types.Post, *apperrors.Error)
	Target(ctx context.Context, tenant, channel string) (types.PublishTarget, *apperrors.Error)
	PublishingScope(ctx context.Context, tenant, actor string) (active, member, admin bool, err *apperrors.Error)
	Groups(ctx context.Context, tenant string) ([]types.PublishingGroup, *apperrors.Error)
	Post(ctx context.Context, tenant, id string, lock bool) (*types.Post, *apperrors.Error)
	SavePost(context.Context, types.Post) *apperrors.Error
	InsertAttempt(context.Context, types.PostAttempt) *apperrors.Error
	// Attempt returns nil when the tenant has no such attempt.
	Attempt(ctx context.Context, tenant, id string) (*types.PostAttempt, *apperrors.Error)
	SaveAttempt(context.Context, types.PostAttempt) *apperrors.Error
	// OverdueAttempts lists attempts still without a final result whose deadline passed before the time.
	OverdueAttempts(ctx context.Context, before time.Time, limit int) ([]types.PostAttempt, *apperrors.Error)
	// IdlePins lists photos pinned before the time that no unfinished post uses.
	IdlePins(ctx context.Context, before time.Time, limit int) ([]types.PublishingUpload, *apperrors.Error)
	PublishingUploads
	RecordLibraryPublish(ctx context.Context, tenant, id string, archive bool, at time.Time) *apperrors.Error
	// EnqueuePublish writes the intent to the outbox of the current transaction.
	EnqueuePublish(context.Context, publishing.PublishRequested) *apperrors.Error
}

type PublishingDispatchRepository struct{ *PublishingPostRepository }

func NewPublishingDispatchRepository(db *gorm.DB) *PublishingDispatchRepository {
	return &PublishingDispatchRepository{NewPublishingPostRepository(db)}
}

func (r *PublishingDispatchRepository) WithinDispatch(ctx context.Context, fn func(PublishingDispatchStore) *apperrors.Error) *apperrors.Error {
	var failure *apperrors.Error
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if failure = fn(NewPublishingDispatchRepository(tx)); failure != nil {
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

func (r *PublishingDispatchRepository) NextDue(ctx context.Context, now time.Time) (*types.Post, *apperrors.Error) {
	var rows []publishingmodel.Post
	if err := r.db.WithContext(ctx).Raw(`SELECT * FROM publishing_posts WHERE status='scheduled' AND COALESCE(retry_at,scheduled_at)<=?
		ORDER BY COALESCE(retry_at,scheduled_at) FOR UPDATE SKIP LOCKED LIMIT 1`, now).Scan(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	result, err := r.withMedia(ctx, rows[0].TenantID, []types.Post{persistencemap.Post(rows[0])})
	if err != nil {
		return nil, err
	}
	return &result[0], nil
}

func (r *PublishingDispatchRepository) Target(ctx context.Context, tenant, channel string) (types.PublishTarget, *apperrors.Error) {
	var row struct{ TenantStatus, Platform, AccountID, GrantedScopes, Connection string }
	if err := r.db.WithContext(ctx).Raw(`SELECT t.status AS tenant_status, c.platform, c.account_id, c.granted_scopes, COALESCE(m.status,'') AS connection
		FROM channels c JOIN tenants t ON t.id=c.tenant_id
		LEFT JOIN messaging_connections m ON m.tenant_id=c.tenant_id AND m.channel_id=c.id AND m.status<>'disconnected'
		WHERE c.tenant_id=? AND c.id=? LIMIT 1`, tenant, channel).Scan(&row).Error; err != nil {
		return types.PublishTarget{}, postDBError(ctx)
	}
	return types.PublishTarget{TenantActive: row.TenantStatus == string(model.TenantStatusActive), Platform: row.Platform, AccountID: row.AccountID,
		Connection: row.Connection, Scopes: strings.Split(row.GrantedScopes, ",")}, nil
}

func attempt(r publishingmodel.Attempt) types.PostAttempt {
	return types.PostAttempt{ID: r.ID, TenantID: r.TenantID, PostID: r.PostID, Status: r.Status, ErrorCategory: r.ErrorCategory, ErrorCode: r.ErrorCode,
		ExternalPostID: r.ExternalPostID, ExpiresAt: r.ExpiresAt, CreatedAt: r.CreatedAt, CompletedAt: r.CompletedAt}
}

func (r *PublishingDispatchRepository) InsertAttempt(ctx context.Context, v types.PostAttempt) *apperrors.Error {
	row := publishingmodel.Attempt{ID: v.ID, TenantID: v.TenantID, PostID: v.PostID, Status: v.Status, ExpiresAt: v.ExpiresAt, CreatedAt: v.CreatedAt}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return postDBError(ctx)
	}
	return nil
}

func (r *PublishingDispatchRepository) Attempt(ctx context.Context, tenant, id string) (*types.PostAttempt, *apperrors.Error) {
	var row publishingmodel.Attempt
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error; err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, postDBError(ctx)
	}
	value := attempt(row)
	return &value, nil
}

func (r *PublishingDispatchRepository) SaveAttempt(ctx context.Context, v types.PostAttempt) *apperrors.Error {
	if err := r.db.WithContext(ctx).Exec(`UPDATE publishing_attempts SET status=?,error_category=?,error_code=?,external_post_id=?,completed_at=?
		WHERE tenant_id=? AND id=?`, v.Status, v.ErrorCategory, v.ErrorCode, v.ExternalPostID, v.CompletedAt, v.TenantID, v.ID).Error; err != nil {
		return postDBError(ctx)
	}
	return nil
}

func (r *PublishingDispatchRepository) OverdueAttempts(ctx context.Context, before time.Time, limit int) ([]types.PostAttempt, *apperrors.Error) {
	var rows []publishingmodel.Attempt
	if err := r.db.WithContext(ctx).Where("status IN ? AND expires_at < ?", []string{types.AttemptSent, types.AttemptProcessing}, before).
		Order("expires_at").Limit(limit).Find(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	result := make([]types.PostAttempt, len(rows))
	for i, row := range rows {
		result[i] = attempt(row)
	}
	return result, nil
}

func (r *PublishingDispatchRepository) EnqueuePublish(ctx context.Context, intent publishing.PublishRequested) *apperrors.Error {
	payload, err := json.Marshal(intent)
	if err != nil {
		return postDBError(ctx)
	}
	event := model.DomainEvent{ID: intent.EventID, TenantID: intent.TenantID, EventType: publishing.PublishRequestedEventType, AggregateID: intent.PostID,
		Payload: string(payload), State: model.DomainEventStatePending}
	if err := r.db.WithContext(ctx).Table(event.OutboxTable()).Create(&event).Error; err != nil {
		return postDBError(ctx)
	}
	return nil
}

var _ PublishingDispatchStore = (*PublishingDispatchRepository)(nil)
