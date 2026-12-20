package repository

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
)

// PublishingUploads records who uploaded each publishing photo and whether it is pinned.
type PublishingUploads interface {
	InsertUpload(context.Context, types.PublishingUpload) *apperrors.Error
	// Uploads returns the tenant's uploads among ids.
	Uploads(ctx context.Context, tenant string, ids []string) (map[string]types.PublishingUpload, *apperrors.Error)
	SetUploadPinned(ctx context.Context, tenant string, ids []string, pinned bool) *apperrors.Error
	// UsedMedia reports which of ids an unfinished post or a library item uses.
	UsedMedia(ctx context.Context, tenant string, ids []string) (map[string]bool, *apperrors.Error)
	// MediaChannels lists the channels of posts and library items using each of ids; "" is an item for any channel.
	MediaChannels(ctx context.Context, tenant string, ids []string) (map[string][]string, *apperrors.Error)
}

// withMedia fills the photos of posts that all belong to tenant.
func (r *PublishingPostRepository) withMedia(ctx context.Context, tenant string, values []types.Post) ([]types.Post, *apperrors.Error) {
	if len(values) == 0 {
		return values, nil
	}
	ids := make([]string, len(values))
	index := map[string]int{}
	for i, p := range values {
		ids[i], index[p.ID] = p.ID, i
	}
	var rows []struct{ PostID, MediaID string }
	if err := r.db.WithContext(ctx).Raw("SELECT post_id, media_id FROM publishing_post_media WHERE tenant_id = ? AND post_id IN ? ORDER BY post_id, position", tenant, ids).Scan(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	for _, row := range rows {
		if i, ok := index[row.PostID]; ok {
			values[i].MediaIDs = append(values[i].MediaIDs, row.MediaID)
		}
	}
	return values, nil
}

func (r *PublishingPostRepository) SetPostMedia(ctx context.Context, tenant, post string, media []string) *apperrors.Error {
	db := r.db.WithContext(ctx)
	if err := db.Exec("DELETE FROM publishing_post_media WHERE tenant_id = ? AND post_id = ?", tenant, post).Error; err != nil {
		return postDBError(ctx)
	}
	for position, id := range media {
		if err := db.Exec("INSERT INTO publishing_post_media(tenant_id,post_id,position,media_id) VALUES(?,?,?,?)", tenant, post, position, id).Error; err != nil {
			return postDBError(ctx)
		}
	}
	return nil
}

func (r *PublishingPostRepository) InsertUpload(ctx context.Context, v types.PublishingUpload) *apperrors.Error {
	if err := r.db.WithContext(ctx).Exec("INSERT INTO publishing_uploads(tenant_id,media_id,actor_id,kind,created_at) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING",
		v.TenantID, v.MediaID, v.ActorID, v.Kind, v.CreatedAt).Error; err != nil {
		return postDBError(ctx)
	}
	return nil
}

type uploadRow struct {
	TenantID, MediaID, ActorID, Kind string
	Pinned                           bool
	CreatedAt                        time.Time
}

func (r *PublishingPostRepository) Uploads(ctx context.Context, tenant string, ids []string) (map[string]types.PublishingUpload, *apperrors.Error) {
	result := map[string]types.PublishingUpload{}
	if len(ids) == 0 {
		return result, nil
	}
	var rows []uploadRow
	if err := r.db.WithContext(ctx).Raw("SELECT * FROM publishing_uploads WHERE tenant_id = ? AND media_id IN ?", tenant, ids).Scan(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	for _, row := range rows {
		result[row.MediaID] = types.PublishingUpload(row)
	}
	return result, nil
}

func (r *PublishingPostRepository) SetUploadPinned(ctx context.Context, tenant string, ids []string, pinned bool) *apperrors.Error {
	if len(ids) == 0 {
		return nil
	}
	if err := r.db.WithContext(ctx).Exec("UPDATE publishing_uploads SET pinned = ? WHERE tenant_id = ? AND media_id IN ?", pinned, tenant, ids).Error; err != nil {
		return postDBError(ctx)
	}
	return nil
}

// unfinished posts may still need their photos.
const unfinished = "p.status NOT IN ('published','cancelled')"

func (r *PublishingPostRepository) UsedMedia(ctx context.Context, tenant string, ids []string) (map[string]bool, *apperrors.Error) {
	var used []string
	if len(ids) > 0 {
		if err := r.db.WithContext(ctx).Raw(`SELECT m.media_id FROM publishing_post_media m JOIN publishing_posts p ON p.tenant_id = m.tenant_id AND p.id = m.post_id
			WHERE m.tenant_id = ? AND m.media_id IN ? AND `+unfinished+`
			UNION SELECT media_id FROM publishing_library_media WHERE tenant_id = ? AND media_id IN ?`, tenant, ids, tenant, ids).Scan(&used).Error; err != nil {
			return nil, postDBError(ctx)
		}
	}
	result := map[string]bool{}
	for _, id := range used {
		result[id] = true
	}
	return result, nil
}

func (r *PublishingPostRepository) MediaChannels(ctx context.Context, tenant string, ids []string) (map[string][]string, *apperrors.Error) {
	var rows []struct{ MediaID, ChannelID string }
	if len(ids) > 0 {
		if err := r.db.WithContext(ctx).Raw(`SELECT m.media_id, p.channel_id::text AS channel_id FROM publishing_post_media m JOIN publishing_posts p ON p.tenant_id = m.tenant_id AND p.id = m.post_id
			WHERE m.tenant_id = ? AND m.media_id IN ?
			UNION SELECT l.media_id, COALESCE(i.channel_id::text, '') FROM publishing_library_media l JOIN publishing_library_items i ON i.tenant_id = l.tenant_id AND i.id = l.item_id
			WHERE l.tenant_id = ? AND l.media_id IN ?`, tenant, ids, tenant, ids).Scan(&rows).Error; err != nil {
			return nil, postDBError(ctx)
		}
	}
	result := map[string][]string{}
	for _, row := range rows {
		result[row.MediaID] = append(result[row.MediaID], row.ChannelID)
	}
	return result, nil
}

func (r *PublishingDispatchRepository) IdlePins(ctx context.Context, before time.Time, limit int) ([]types.PublishingUpload, *apperrors.Error) {
	var rows []uploadRow
	if err := r.db.WithContext(ctx).Raw(`SELECT u.* FROM publishing_uploads u WHERE u.pinned AND u.created_at < ? AND NOT EXISTS(
		SELECT 1 FROM publishing_post_media m JOIN publishing_posts p ON p.tenant_id = m.tenant_id AND p.id = m.post_id
		WHERE m.tenant_id = u.tenant_id AND m.media_id = u.media_id AND `+unfinished+`)
		AND NOT EXISTS(SELECT 1 FROM publishing_library_media l WHERE l.tenant_id = u.tenant_id AND l.media_id = u.media_id) ORDER BY u.created_at LIMIT ?`, before, limit).Scan(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	result := make([]types.PublishingUpload, len(rows))
	for i, row := range rows {
		result[i] = types.PublishingUpload(row)
	}
	return result, nil
}
