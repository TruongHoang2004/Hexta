package service

import (
	"context"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// mediaVariants are the variants the Desk shows: image full and thumb, video original and poster, file original.
// Avatars use thumb. Naming them avoids signing URLs (such as the avatar's small variant) nobody reads.
var mediaVariants = []string{types.MediaVariantFull, types.MediaVariantThumb, types.MediaVariantPoster, types.MediaVariantOriginal}

// resolveMedia fills attachment status and URLs and thread avatar URLs with one batched media read. The caller has
// already authorized the reader for these conversations; whoever may read them gets the URLs. A media failure
// never fails the read: attachments become unavailable and avatars stay empty (the Desk falls back to initials).
func (s *MessagingQueryService) resolveMedia(ctx context.Context, tenant string, threads []*types.MessagingThread, messages []types.MessagingMessage) {
	ids := []string{}
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, thread := range threads {
		add(thread.AvatarMediaID)
	}
	for _, message := range messages {
		for _, attachment := range message.Attachments {
			add(attachment.MediaID)
		}
	}
	if len(ids) == 0 {
		return
	}
	var found map[string]types.MediaView
	if s.media != nil {
		// A failed read leaves found nil: every attachment below becomes unavailable.
		found, _ = s.media.Media(ctx, tenant, ids, mediaVariants)
	}
	for _, thread := range threads {
		if view, ok := found[thread.AvatarMediaID]; ok && view.Status == types.MediaReady {
			thread.AvatarURL = view.URLs[types.MediaVariantThumb]
		}
	}
	for i := range messages {
		for j := range messages[i].Attachments {
			attachment := &messages[i].Attachments[j]
			view, ok := found[attachment.MediaID]
			if !ok {
				view = types.MediaView{Status: types.MediaUnavailable}
			}
			attachment.Media = &view
		}
	}
}

// Attachment reads the status of the actor's own upload on a turn (the composer polls it until ready). Another
// member's or another turn's upload is not found.
func (s *MessagingQueryService) Attachment(ctx context.Context, tenant, actor, turnID, mediaID string) (types.MessageAttachment, *apperrors.Error) {
	if _, err := uuid.Parse(mediaID); err != nil {
		return types.MessageAttachment{}, apperrors.ErrBadRequest(ctx).SetDetail("valid attachment ID required")
	}
	var upload types.MessagingUpload
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingQueryStore) *apperrors.Error {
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
	if err != nil {
		return types.MessageAttachment{}, err
	}
	result := []types.MessagingMessage{{Attachments: []types.MessageAttachment{{MediaID: upload.MediaID, Kind: upload.Kind}}}}
	s.resolveMedia(ctx, tenant, nil, result)
	return result[0].Attachments[0], nil
}
