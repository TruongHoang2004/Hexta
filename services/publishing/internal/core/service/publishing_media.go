package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
	"github.com/google/uuid"
)

// PublishingMedia is what publishing needs from the media service. No call is made inside a database transaction.
type PublishingMedia interface {
	Media(ctx context.Context, tenant string, ids, variants []string) (map[string]types.MediaView, error)
	CreateUpload(ctx context.Context, tenant, kind, key, filename, contentType string, size int64) (types.MediaUpload, error)
	CompleteUpload(ctx context.Context, tenant, id string) (types.MediaView, error)
	// SetPinned holds objects against retention, or releases them; it returns how many still exist.
	SetPinned(ctx context.Context, tenant string, ids []string, pinned bool) (int, error)
}

const publishingMaxPhotoQuery = 100

// WithMedia enables photos.
func (s *PublishingPostService) WithMedia(media PublishingMedia) *PublishingPostService {
	s.media = media
	return s
}

// canAuthor reports whether the person may write posts anywhere.
func canAuthor(access map[string]types.ChannelAccess) bool {
	for _, a := range access {
		if a.CanCreate() {
			return true
		}
	}
	return false
}

// CreatePhoto presigns one image or video upload. A retry with the same client_upload_id returns the same object.
func (s *PublishingPostService) CreatePhoto(ctx context.Context, tenant, actor string, input types.AttachmentUploadInput) (types.MediaUpload, *apperrors.Error) {
	input.Filename, input.ContentType = strings.TrimSpace(input.Filename), strings.TrimSpace(input.ContentType)
	if input.Filename == "" || utf8.RuneCountInString(input.Filename) > 255 || !utf8.ValidString(input.Filename) || input.SizeBytes < 1 {
		return types.MediaUpload{}, apperrors.ErrBadRequest(ctx).SetDetail("filename (1–255) and a positive size_bytes required")
	}
	kind := types.AttachmentKind(input.ContentType)
	if len(input.ContentType) > 100 || kind == "file" {
		return types.MediaUpload{}, apperrors.ErrBadRequest(ctx).SetDetail("only JPEG, PNG, WebP or GIF images and videos can be posted")
	}
	if input.SizeBytes > types.MaxAttachmentBytes(kind) {
		return types.MediaUpload{}, mediaError(ctx, types.ErrMediaTooLarge)
	}
	if _, err := uuid.Parse(input.ClientUploadID); err != nil {
		return types.MediaUpload{}, apperrors.ErrBadRequest(ctx).SetDetail("client_upload_id must be a UUID")
	}
	if s.media == nil {
		return types.MediaUpload{}, mediaUnavailable(ctx)
	}
	if err := s.within(ctx, tenant, actor, func(_ repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		if !canAuthor(access) {
			return apperrors.ErrForbidden(ctx).SetDetail("you cannot post to any channel")
		}
		return nil
	}); err != nil {
		return types.MediaUpload{}, err
	}
	upload, mediaErr := s.media.CreateUpload(ctx, tenant, kind, events.Hash("publishing-upload", actor, input.ClientUploadID), input.Filename, input.ContentType, input.SizeBytes)
	if mediaErr != nil {
		return types.MediaUpload{}, mediaError(ctx, mediaErr)
	}
	err := s.store.WithinPosts(ctx, func(r repository.PublishingPostStore) *apperrors.Error {
		return r.InsertUpload(ctx, types.PublishingUpload{TenantID: tenant, MediaID: upload.MediaID, ActorID: actor, Kind: kind, CreatedAt: s.now()})
	})
	return upload, err
}

// CompletePhoto confirms the actor's upload reached storage and queues its processing.
func (s *PublishingPostService) CompletePhoto(ctx context.Context, tenant, actor, id string) (types.PublishingPhoto, *apperrors.Error) {
	if err := s.ownPhotos(ctx, tenant, actor, mediaHolder{}, []string{id}); err != nil {
		return types.PublishingPhoto{}, err
	}
	if s.media == nil {
		return types.PublishingPhoto{}, mediaUnavailable(ctx)
	}
	view, err := s.media.CompleteUpload(ctx, tenant, id)
	if err != nil {
		return types.PublishingPhoto{}, mediaError(ctx, err)
	}
	return types.PublishingPhoto{MediaID: id, Status: view.Status}, nil
}

// Photos returns thumbnails of the actor's own uploads and of photos on posts they can see; other ids are left out.
func (s *PublishingPostService) Photos(ctx context.Context, tenant, actor string, ids []string) ([]types.PublishingPhoto, *apperrors.Error) {
	if len(ids) == 0 || len(ids) > publishingMaxPhotoQuery {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("ask for 1–100 photos")
	}
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid photo ID")
		}
	}
	visible := []string{}
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		uploads, err := r.Uploads(ctx, tenant, ids)
		if err != nil {
			return err
		}
		channels, err := r.MediaChannels(ctx, tenant, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			seen := uploads[id].ActorID == actor && canAuthor(access)
			for _, channel := range channels[id] {
				seen = seen || types.LibraryVisible(types.LibraryItem{ChannelID: channel}, access)
			}
			if seen {
				visible = append(visible, id)
			}
		}
		return nil
	})
	if err != nil || len(visible) == 0 {
		return []types.PublishingPhoto{}, err
	}
	if s.media == nil {
		return nil, mediaUnavailable(ctx)
	}
	views, mediaErr := s.media.Media(ctx, tenant, visible, []string{types.MediaVariantThumb, types.MediaVariantPoster})
	if mediaErr != nil {
		return nil, mediaUnavailable(ctx)
	}
	result := []types.PublishingPhoto{}
	for _, id := range visible {
		view, ok := views[id]
		if !ok {
			view.Status = types.MediaDeleted
		}
		// A video's picture is its poster, which may be missing.
		url := view.URLs[types.MediaVariantThumb]
		if url == "" {
			url = view.URLs[types.MediaVariantPoster]
		}
		result = append(result, types.PublishingPhoto{MediaID: id, Status: view.Status, URL: url})
	}
	return result, nil
}

// mediaHolder names what already holds media the actor may reuse without having uploaded it.
type mediaHolder struct{ post, item string }

// ownPhotos checks every id is the actor's upload, or already on the holder.
func (s *PublishingPostService) ownPhotos(ctx context.Context, tenant, actor string, holder mediaHolder, ids []string) *apperrors.Error {
	return s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		for _, id := range ids {
			if _, err := uuid.Parse(id); err != nil {
				return apperrors.ErrBadRequest(ctx).SetDetail("invalid photo ID")
			}
		}
		attached := map[string]bool{}
		if holder.post != "" {
			current, _, err := visiblePost(ctx, r, access, tenant, holder.post, false)
			if err != nil {
				return err
			}
			for _, id := range current.MediaIDs {
				attached[id] = true
			}
		}
		if holder.item != "" {
			item, err := visibleItem(ctx, r, access, tenant, holder.item, false)
			if err != nil {
				return err
			}
			for _, id := range item.MediaIDs {
				attached[id] = true
			}
		}
		uploads, err := r.Uploads(ctx, tenant, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if !attached[id] && uploads[id].ActorID != actor {
				return apperrors.ErrNotFound(ctx, "photo", "not found among your uploads")
			}
		}
		return nil
	})
}

// holdMedia checks the media can be posted and pins them before the post is saved, so none can expire while it
// waits. It returns their kind. A save that then fails leaves a pin the worker releases.
func (s *PublishingPostService) holdMedia(ctx context.Context, tenant, actor string, holder mediaHolder, ids []string, reel bool) (string, *apperrors.Error) {
	if len(ids) == 0 {
		if reel {
			return "", apperrors.ErrBadRequest(ctx).SetDetail("a Reel needs a video")
		}
		return "", nil
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return "", apperrors.ErrBadRequest(ctx).SetDetail("each file can be used once")
		}
		seen[id] = true
	}
	if err := s.ownPhotos(ctx, tenant, actor, holder, ids); err != nil {
		return "", err
	}
	kinds := make([]string, len(ids))
	if err := s.store.WithinPosts(ctx, func(r repository.PublishingPostStore) *apperrors.Error {
		uploads, err := r.Uploads(ctx, tenant, ids)
		for i, id := range ids {
			kinds[i] = uploads[id].Kind
		}
		return err
	}); err != nil {
		return "", err
	}
	kind, kindErr := types.PostMediaKind(kinds, reel)
	if kindErr != nil {
		return "", apperrors.ErrBadRequest(ctx).SetDetail(kindErr.Error())
	}
	if s.media == nil {
		return "", mediaUnavailable(ctx)
	}
	views, err := s.media.Media(ctx, tenant, ids, []string{types.MediaVariantThumb})
	if err != nil {
		return "", mediaUnavailable(ctx)
	}
	for _, id := range ids {
		view := views[id]
		switch view.Status {
		case types.MediaReady:
		case types.MediaPending, types.MediaProcessing:
			return "", apperrors.ErrConflict(ctx, "photo", "is still processing; try again when it is ready")
		default:
			return "", apperrors.ErrConflict(ctx, "photo", "is no longer available; upload it again")
		}
		if reel && view.DurationMs > 0 && (view.DurationMs < types.ReelMinMillis || view.DurationMs > types.ReelMaxMillis) {
			return "", apperrors.ErrBadRequest(ctx).SetDetail("a Reel must be 3 to 90 seconds long")
		}
	}
	held, err := s.media.SetPinned(ctx, tenant, ids, true)
	if err != nil {
		return "", mediaUnavailable(ctx)
	}
	if held != len(ids) {
		return "", apperrors.ErrConflict(ctx, "photo", "is no longer available; upload it again")
	}
	return kind, nil
}

// publishingPinGrace keeps a fresh upload pinned long enough for its post to be saved.
const publishingPinGrace = 24 * time.Hour
