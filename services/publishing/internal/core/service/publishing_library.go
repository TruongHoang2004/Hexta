package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
	"github.com/google/uuid"
)

// visibleItem reads an item the person may see; anything else reads as missing.
func visibleItem(ctx context.Context, r repository.PublishingPostStore, access map[string]types.ChannelAccess, tenant, id string, lock bool) (*types.LibraryItem, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid library item ID")
	}
	item, err := r.LibraryItem(ctx, tenant, id, lock)
	if err != nil {
		return nil, err
	}
	if !types.LibraryVisible(*item, access) {
		return nil, apperrors.ErrNotFound(ctx, "library item", "not found")
	}
	return item, nil
}

// Library lists the items the actor can see, most recently changed first, at most 200.
func (s *PublishingPostService) Library(ctx context.Context, tenant, actor string, archived bool, search string) ([]types.LibraryItem, *apperrors.Error) {
	search = strings.TrimSpace(search)
	if !utf8.ValidString(search) || utf8.RuneCountInString(search) > 100 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("search text must be at most 100 characters")
	}
	result := []types.LibraryItem{}
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		channels := make([]string, 0, len(access))
		for id := range access {
			channels = append(channels, id)
		}
		var err *apperrors.Error
		result, err = r.LibraryItems(ctx, tenant, repository.LibraryFilter{Channels: channels, Archived: archived, Search: search})
		return err
	})
	return result, err
}

func normalizeItem(ctx context.Context, input types.LibraryInput) (types.LibraryInput, *apperrors.Error) {
	input.Title, input.LinkURL = strings.TrimSpace(input.Title), strings.TrimSpace(input.LinkURL)
	if !input.Valid() {
		return input, apperrors.ErrBadRequest(ctx).SetDetail("an item needs a title of at most 255 characters and content like a post")
	}
	return input, nil
}

func fillItem(item *types.LibraryItem, input types.LibraryInput, kind string, now time.Time) {
	item.ChannelID, item.Title, item.Content, item.LinkURL = input.ChannelID, input.Title, input.Content, input.LinkURL
	item.MediaIDs, item.MediaKind, item.Reel, item.UpdatedAt = input.MediaIDs, kind, input.Reel, now
}

// requireAuthor: the actor may write items for the channel.
func requireAuthor(ctx context.Context, channel string, access map[string]types.ChannelAccess) *apperrors.Error {
	if !types.LibraryAuthor(channel, access) {
		return apperrors.ErrForbidden(ctx).SetDetail("your role does not allow changing this library item")
	}
	return nil
}

// CreateLibraryItem saves reusable content.
func (s *PublishingPostService) CreateLibraryItem(ctx context.Context, tenant, actor string, input types.LibraryInput) (*types.LibraryItem, *apperrors.Error) {
	input, appErr := normalizeItem(ctx, input)
	if appErr != nil {
		return nil, appErr
	}
	kind, appErr := s.holdMedia(ctx, tenant, actor, mediaHolder{}, input.MediaIDs, input.Reel)
	if appErr != nil {
		return nil, appErr
	}
	now := s.now().Truncate(time.Microsecond)
	item := types.LibraryItem{ID: uuid.NewString(), TenantID: tenant, Version: 1, CreatedBy: actor, CreatedAt: now}
	fillItem(&item, input, kind, now)
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		if err := requireAuthor(ctx, input.ChannelID, access); err != nil {
			return err
		}
		if err := r.InsertLibraryItem(ctx, item); err != nil {
			return err
		}
		if err := r.SetUploadPinned(ctx, tenant, input.MediaIDs, true); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "library.created", "library_item", item.ID, map[string]any{"channel_id": input.ChannelID})
	})
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// changeItem applies one change to an item the actor may edit, at the version they saw.
func (s *PublishingPostService) changeItem(ctx context.Context, tenant, actor, action, id string, version int64,
	apply func(repository.PublishingPostStore, map[string]types.ChannelAccess, *types.LibraryItem) *apperrors.Error) (*types.LibraryItem, *apperrors.Error) {
	var result *types.LibraryItem
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		item, err := visibleItem(ctx, r, access, tenant, id, true)
		if err != nil {
			return err
		}
		if err := requireAuthor(ctx, item.ChannelID, access); err != nil {
			return err
		}
		if item.Version != version {
			return apperrors.ErrConflict(ctx, "library item", "changed; refresh before retrying")
		}
		item.Version++
		if err := apply(r, access, item); err != nil {
			return err
		}
		result = item
		return r.Audit(ctx, tenant, actor, action, "library_item", id, map[string]any{"version": item.Version})
	})
	return result, err
}

// UpdateLibraryItem edits an active item. Posts already made from it keep their own copy.
func (s *PublishingPostService) UpdateLibraryItem(ctx context.Context, tenant, actor, id string, version int64, input types.LibraryInput) (*types.LibraryItem, *apperrors.Error) {
	input, appErr := normalizeItem(ctx, input)
	if appErr != nil {
		return nil, appErr
	}
	kind, appErr := s.holdMedia(ctx, tenant, actor, mediaHolder{item: id}, input.MediaIDs, input.Reel)
	if appErr != nil {
		return nil, appErr
	}
	return s.changeItem(ctx, tenant, actor, "library.edited", id, version, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess, item *types.LibraryItem) *apperrors.Error {
		if item.ArchivedAt != nil {
			return apperrors.ErrConflict(ctx, "library item", "is archived; restore it first")
		}
		if err := requireAuthor(ctx, input.ChannelID, access); err != nil {
			return err
		}
		fillItem(item, input, kind, s.now().Truncate(time.Microsecond))
		if err := r.SaveLibraryItem(ctx, *item); err != nil {
			return err
		}
		return r.SetUploadPinned(ctx, tenant, input.MediaIDs, true)
	})
}

// RestoreLibraryItem brings an archived item back.
func (s *PublishingPostService) RestoreLibraryItem(ctx context.Context, tenant, actor, id string, version int64) (*types.LibraryItem, *apperrors.Error) {
	return s.changeItem(ctx, tenant, actor, "library.restored", id, version, func(r repository.PublishingPostStore, _ map[string]types.ChannelAccess, item *types.LibraryItem) *apperrors.Error {
		item.ArchivedAt, item.UpdatedAt = nil, s.now().Truncate(time.Microsecond)
		return r.SaveLibraryItem(ctx, *item)
	})
}

// DeleteLibraryItem removes an item for good; posts made from it stay.
func (s *PublishingPostService) DeleteLibraryItem(ctx context.Context, tenant, actor, id string, version int64) *apperrors.Error {
	_, err := s.changeItem(ctx, tenant, actor, "library.deleted", id, version, func(r repository.PublishingPostStore, _ map[string]types.ChannelAccess, _ *types.LibraryItem) *apperrors.Error {
		return r.DeleteLibraryItem(ctx, tenant, id, version)
	})
	return err
}
