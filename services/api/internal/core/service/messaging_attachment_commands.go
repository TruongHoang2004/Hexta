package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// WithMedia enables staff attachments (uploads and media sends) through the media service.
func (s *MessagingCommandService) WithMedia(media MediaCatalog) *MessagingCommandService {
	s.media = media
	return s
}

// canReply is the staff send rule: only the assigned sale under sales control may reply on the turn.
func canReply(turn types.MessagingTurn, actor string) bool {
	return turn.AssigneeID != nil && *turn.AssigneeID == actor && turn.HandlingState() == "STAFF_ACTIVE"
}

func mediaUnavailable(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "media service is unavailable").SetHTTPStatus(http.StatusServiceUnavailable)
}

// mediaError maps a media catalog failure to the API error a caller can act on.
func mediaError(ctx context.Context, err error) *apperrors.Error {
	switch {
	case errors.Is(err, types.ErrMediaTooLarge):
		return apperrors.ErrBadRequest(ctx).SetDetail("attachment is over the size limit for its kind").SetHTTPStatus(http.StatusRequestEntityTooLarge)
	case errors.Is(err, types.ErrMediaNotFound):
		return apperrors.ErrNotFound(ctx, "attachment", "not found")
	case errors.Is(err, types.ErrMediaPrecondition):
		return apperrors.ErrConflict(ctx, "attachment", "is not ready to complete; upload the file first")
	}
	return mediaUnavailable(ctx)
}

// CreateAttachment registers a staff upload on a turn the actor may reply on and returns its presigned PUT. A retry
// with the same client_upload_id returns the same media object.
func (s *MessagingCommandService) CreateAttachment(ctx context.Context, tenant, actor, turnID string, input types.AttachmentUploadInput) (types.MediaUpload, *apperrors.Error) {
	input.Filename, input.ContentType = strings.TrimSpace(input.Filename), strings.TrimSpace(input.ContentType)
	if input.Filename == "" || utf8.RuneCountInString(input.Filename) > 255 || !utf8.ValidString(input.Filename) || len(input.ContentType) > 100 || input.SizeBytes < 1 {
		return types.MediaUpload{}, apperrors.ErrBadRequest(ctx).SetDetail("filename (1–255), content_type (≤100) and a positive size_bytes required")
	}
	if _, err := uuid.Parse(input.ClientUploadID); err != nil {
		return types.MediaUpload{}, apperrors.ErrBadRequest(ctx).SetDetail("client_upload_id must be a UUID")
	}
	if _, err := uuid.Parse(turnID); err != nil {
		return types.MediaUpload{}, apperrors.ErrBadRequest(ctx).SetDetail("valid turn ID required")
	}
	kind := types.AttachmentKind(input.ContentType)
	if input.SizeBytes > types.MaxAttachmentBytes(kind) {
		return types.MediaUpload{}, mediaError(ctx, types.ErrMediaTooLarge)
	}
	if s.media == nil {
		return types.MediaUpload{}, mediaUnavailable(ctx)
	}
	if err := s.replyableTurn(ctx, tenant, actor, turnID); err != nil {
		return types.MediaUpload{}, err
	}
	// Network I/O happens between the authorization read and the record write, never inside a transaction.
	upload, err := s.media.CreateUpload(ctx, tenant, kind, events.Hash("staff-upload", actor, input.ClientUploadID), input.Filename, input.ContentType, input.SizeBytes)
	if err != nil {
		return types.MediaUpload{}, mediaError(ctx, err)
	}
	record := types.MessagingUpload{TenantID: tenant, MediaID: upload.MediaID, TurnID: turnID, ActorID: actor, Kind: kind, CreatedAt: time.Now().UTC()}
	if err := s.repo.Within(ctx, func(r repository.MessagingStore) *apperrors.Error { return r.InsertUpload(ctx, record) }); err != nil {
		return types.MediaUpload{}, err
	}
	return upload, nil
}

// CompleteAttachment confirms the actor's upload reached storage and queues its processing.
func (s *MessagingCommandService) CompleteAttachment(ctx context.Context, tenant, actor, turnID, mediaID string) (types.MessageAttachment, *apperrors.Error) {
	upload, err := s.ownUpload(ctx, tenant, actor, turnID, mediaID)
	if err != nil {
		return types.MessageAttachment{}, err
	}
	if s.media == nil {
		return types.MessageAttachment{}, mediaUnavailable(ctx)
	}
	view, mediaErr := s.media.CompleteUpload(ctx, tenant, upload.MediaID)
	if mediaErr != nil {
		return types.MessageAttachment{}, mediaError(ctx, mediaErr)
	}
	return types.MessageAttachment{MediaID: upload.MediaID, Kind: upload.Kind, Media: &view}, nil
}

// replyableTurn checks, in a short read, that the actor may reply on the turn now.
func (s *MessagingCommandService) replyableTurn(ctx context.Context, tenant, actor, turnID string) *apperrors.Error {
	return s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, _ bool) *apperrors.Error {
		turn, err := r.Turn(ctx, tenant, turnID)
		if err != nil {
			return err
		}
		if turn.Lifecycle != types.TurnOpen || !canReply(*turn, actor) {
			return apperrors.ErrForbidden(ctx).SetDetail("only the assigned sale under sales control may attach files")
		}
		return nil
	})
}

// ownUpload returns the actor's upload record for the turn; another member's or another turn's upload is not found.
func (s *MessagingCommandService) ownUpload(ctx context.Context, tenant, actor, turnID, mediaID string) (types.MessagingUpload, *apperrors.Error) {
	if _, err := uuid.Parse(mediaID); err != nil {
		return types.MessagingUpload{}, apperrors.ErrBadRequest(ctx).SetDetail("valid attachment ID required")
	}
	var upload types.MessagingUpload
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, _ bool) *apperrors.Error {
		uploads, err := r.Uploads(ctx, tenant, []string{mediaID})
		if err != nil {
			return err
		}
		found, ok := uploads[mediaID]
		if !ok || found.ActorID != actor || found.TurnID != turnID {
			return apperrors.ErrNotFound(ctx, "attachment", "not found")
		}
		upload = found
		return nil
	})
	return upload, err
}

// attachmentIDs canonicalizes 0–10 distinct attachment UUIDs, keeping their order.
func attachmentIDs(values []string) ([]string, bool) {
	if len(values) > types.MaxMessageAttachments {
		return nil, false
	}
	ids := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		parsed, err := uuid.Parse(value)
		if err != nil || seen[parsed.String()] {
			return nil, false
		}
		seen[parsed.String()] = true
		ids = append(ids, parsed.String())
	}
	return ids, true
}

// readyAttachments checks, before the send transaction, that every attachment is the actor's upload on this turn,
// is ready in the media service and fits the channel. The send transaction rechecks the turn itself.
func (s *MessagingCommandService) readyAttachments(ctx context.Context, tenant, actor, turnID string, ids []string) ([]types.MessageAttachment, *apperrors.Error) {
	if s.media == nil {
		return nil, mediaUnavailable(ctx)
	}
	var uploads map[string]types.MessagingUpload
	platform := ""
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, _ bool) *apperrors.Error {
		turn, err := r.Turn(ctx, tenant, turnID)
		if err != nil {
			return err
		}
		thread, err := r.Thread(ctx, tenant, turn.ThreadID, false)
		if err != nil {
			return err
		}
		platform = types.ChannelThreadPlatform(thread.ExternalKey)
		uploads, err = r.Uploads(ctx, tenant, ids)
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if upload, ok := uploads[id]; !ok || upload.ActorID != actor || upload.TurnID != turnID {
			return nil, apperrors.ErrNotFound(ctx, "attachment", "not found among your uploads for this conversation")
		}
	}
	views, mediaErr := s.media.Media(ctx, tenant, ids, []string{types.MediaVariantFull, types.MediaVariantOriginal})
	if mediaErr != nil {
		return nil, mediaUnavailable(ctx)
	}
	result := make([]types.MessageAttachment, len(ids))
	for i, id := range ids {
		view, ok := views[id]
		switch {
		case !ok || view.Status == types.MediaDeleted:
			return nil, apperrors.ErrConflict(ctx, "attachment", "is no longer available; upload it again")
		case view.Status == types.MediaFailed:
			return nil, apperrors.ErrConflict(ctx, "attachment", "could not be processed; remove it and upload another file")
		case view.Status != types.MediaReady:
			return nil, apperrors.ErrConflict(ctx, "attachment", "is still processing; send it when it is ready")
		}
		kind := uploads[id].Kind
		if limit := types.ChannelPlatforms[platform].AttachmentLimits[kind]; limit > 0 && view.SizeBytes > limit {
			return nil, apperrors.ErrConflict(ctx, "attachment", fmt.Sprintf("is over this channel's %d MB limit for this kind of file", limit>>20))
		}
		result[i] = types.MessageAttachment{MediaID: id, Kind: kind}
	}
	return result, nil
}
