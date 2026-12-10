package repository

import (
	"context"
	stderrors "errors"
	"strings"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/mapper/publishing/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository/publishingmodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LibraryFilter narrows a library list to items the caller may see.
type LibraryFilter struct {
	Channels []string
	Archived bool
	Search   string
}

// PublishingLibrary persists reusable content.
type PublishingLibrary interface {
	LibraryItems(ctx context.Context, tenant string, filter LibraryFilter) ([]types.LibraryItem, *apperrors.Error)
	// LibraryItem returns one item, locked when lock is true.
	LibraryItem(ctx context.Context, tenant, id string, lock bool) (*types.LibraryItem, *apperrors.Error)
	InsertLibraryItem(context.Context, types.LibraryItem) *apperrors.Error
	// SaveLibraryItem updates an item still at value.Version-1, replacing its media.
	SaveLibraryItem(context.Context, types.LibraryItem) *apperrors.Error
	DeleteLibraryItem(ctx context.Context, tenant, id string, version int64) *apperrors.Error
	// RecordLibraryPublish counts a published copy and archives the item when asked.
	RecordLibraryPublish(ctx context.Context, tenant, id string, archive bool, at time.Time) *apperrors.Error
}

func staleItem(ctx context.Context) *apperrors.Error {
	return apperrors.ErrConflict(ctx, "library item", "changed; refresh before retrying")
}

func (r *PublishingPostRepository) libraryMedia(ctx context.Context, tenant string, items []types.LibraryItem) ([]types.LibraryItem, *apperrors.Error) {
	if len(items) == 0 {
		return items, nil
	}
	ids := make([]string, len(items))
	index := map[string]int{}
	for i, item := range items {
		ids[i], index[item.ID] = item.ID, i
	}
	var rows []struct{ ItemID, MediaID string }
	if err := r.db.WithContext(ctx).Raw("SELECT item_id, media_id FROM publishing_library_media WHERE tenant_id = ? AND item_id IN ? ORDER BY item_id, position", tenant, ids).Scan(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	for _, row := range rows {
		if i, ok := index[row.ItemID]; ok {
			items[i].MediaIDs = append(items[i].MediaIDs, row.MediaID)
		}
	}
	return items, nil
}

func (r *PublishingPostRepository) LibraryItems(ctx context.Context, tenant string, filter LibraryFilter) ([]types.LibraryItem, *apperrors.Error) {
	q := r.db.WithContext(ctx).Where("tenant_id = ?", tenant)
	if len(filter.Channels) > 0 {
		q = q.Where("(channel_id IS NULL OR channel_id IN ?)", filter.Channels)
	} else {
		return []types.LibraryItem{}, nil
	}
	if filter.Archived {
		q = q.Where("archived_at IS NOT NULL")
	} else {
		q = q.Where("archived_at IS NULL")
	}
	if filter.Search != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(filter.Search) + "%"
		q = q.Where("(title ILIKE ? OR content ILIKE ?)", like, like)
	}
	var rows []publishingmodel.LibraryItem
	if err := q.Order("updated_at DESC, id").Limit(types.LibraryMaxList).Find(&rows).Error; err != nil {
		return nil, postDBError(ctx)
	}
	result := make([]types.LibraryItem, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.LibraryItem(row)
	}
	return r.libraryMedia(ctx, tenant, result)
}

func (r *PublishingPostRepository) LibraryItem(ctx context.Context, tenant, id string, lock bool) (*types.LibraryItem, *apperrors.Error) {
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var row publishingmodel.LibraryItem
	if err := q.First(&row).Error; err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound(ctx, "library item", "not found")
		}
		return nil, postDBError(ctx)
	}
	result, err := r.libraryMedia(ctx, tenant, []types.LibraryItem{persistencemap.LibraryItem(row)})
	if err != nil {
		return nil, err
	}
	return &result[0], nil
}

func (r *PublishingPostRepository) setLibraryMedia(ctx context.Context, v types.LibraryItem) *apperrors.Error {
	db := r.db.WithContext(ctx)
	if err := db.Exec("DELETE FROM publishing_library_media WHERE tenant_id = ? AND item_id = ?", v.TenantID, v.ID).Error; err != nil {
		return postDBError(ctx)
	}
	for position, id := range v.MediaIDs {
		if err := db.Exec("INSERT INTO publishing_library_media(tenant_id,item_id,position,media_id) VALUES(?,?,?,?)", v.TenantID, v.ID, position, id).Error; err != nil {
			return postDBError(ctx)
		}
	}
	return nil
}

func (r *PublishingPostRepository) InsertLibraryItem(ctx context.Context, v types.LibraryItem) *apperrors.Error {
	row := persistencemap.LibraryRow(v)
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return postDBError(ctx)
	}
	return r.setLibraryMedia(ctx, v)
}

func (r *PublishingPostRepository) SaveLibraryItem(ctx context.Context, v types.LibraryItem) *apperrors.Error {
	row := persistencemap.LibraryRow(v)
	result := r.db.WithContext(ctx).Model(&publishingmodel.LibraryItem{}).Where("tenant_id = ? AND id = ? AND version = ?", v.TenantID, v.ID, v.Version-1).
		Select("channel_id", "title", "content", "link_url", "media_kind", "reel", "archived_at", "version", "updated_at").Updates(&row)
	if result.Error != nil {
		return postDBError(ctx)
	}
	if result.RowsAffected != 1 {
		return staleItem(ctx)
	}
	return r.setLibraryMedia(ctx, v)
}

func (r *PublishingPostRepository) DeleteLibraryItem(ctx context.Context, tenant, id string, version int64) *apperrors.Error {
	result := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ? AND version = ?", tenant, id, version).Delete(&publishingmodel.LibraryItem{})
	if result.Error != nil {
		return postDBError(ctx)
	}
	if result.RowsAffected != 1 {
		return staleItem(ctx)
	}
	return nil
}

// RecordLibraryPublish does not move version: counting a publication must not reject someone's open edit.
func (r *PublishingPostRepository) RecordLibraryPublish(ctx context.Context, tenant, id string, archive bool, at time.Time) *apperrors.Error {
	if err := r.db.WithContext(ctx).Exec(`UPDATE publishing_library_items SET publish_count = publish_count + 1, last_published_at = ?,
		archived_at = CASE WHEN ? THEN COALESCE(archived_at, ?) ELSE archived_at END WHERE tenant_id = ? AND id = ?`, at, archive, at, tenant, id).Error; err != nil {
		return postDBError(ctx)
	}
	return nil
}
