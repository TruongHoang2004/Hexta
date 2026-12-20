package service

import (
	"context"
	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
	"time"
)

type IngressService struct {
	store     repository.IngressStore
	publisher RealtimePublisher
	media     MediaCatalog
}

func NewIngressService(store repository.IngressStore) *IngressService {
	return &IngressService{store: store}
}

// WithPublisher pushes each newly stored customer message to connected clients after its transaction commits.
func (s *IngressService) WithPublisher(publisher RealtimePublisher) *IngressService {
	s.publisher = publisher
	return s
}

// WithMedia deletes a customer's replaced avatar object after the new one is committed (best effort).
func (s *IngressService) WithMedia(media MediaCatalog) *IngressService {
	s.media = media
	return s
}

func (s *IngressService) Consume(ctx context.Context, e messaging.MessageReceived) *apperrors.Error {
	if e.Validate() != nil {
		return apperrors.ErrForbidden(ctx).SetDetail("invalid ingress")
	}
	var stored *types.MessagingMessage
	var replacedAvatar string
	err := s.store.Apply(ctx, e, func(tx repository.MessagingStore, b repository.IngressBinding, duplicate bool) *apperrors.Error {
		// Disabled/version-stale events are durably ignored, never reassigned to another tenant.
		if duplicate || !b.Enabled || !b.Active || b.Version != e.ConnectionVersion || b.Platform != e.Platform || b.AccountID != e.AccountID {
			return nil
		}
		// History, echo and receipts cannot create active turns or schedule AI.
		if e.Direction != messaging.DirectionInbound || e.Purpose != "live" {
			return nil
		}
		message := inboundContent(e)
		name, ok := types.ChannelThreadNames[e.Platform]
		if !ok {
			return nil
		}
		// The customer's provider name titles the thread; without one the platform name stays (older events,
		// failed Facebook profile lookups).
		if e.SenderName != "" {
			name = e.SenderName
		}
		thread, err := tx.UpsertThread(ctx, types.MessagingThread{ID: messagingID(), TenantID: e.TenantID, ExternalKey: e.Platform + ":" + e.Key(), DisplayName: name, CreatedAt: e.OccurredAt, UpdatedAt: e.OccurredAt, ConnectionID: e.ConnectionID, RecipientID: e.ConversationKey})
		if err != nil {
			return err
		}
		// An existing thread follows the customer's current name; an event without a name never renames it.
		if e.SenderName != "" && thread.DisplayName != e.SenderName {
			if err = tx.RenameThread(ctx, e.TenantID, thread.ID, e.SenderName); err != nil {
				return err
			}
			thread.DisplayName = e.SenderName
		}
		// The thread follows the customer's latest avatar; an event without one never clears it. The replaced object
		// is deleted from the media service after commit.
		if e.SenderAvatarMediaID != "" && thread.AvatarMediaID != e.SenderAvatarMediaID {
			if err = tx.SetThreadAvatar(ctx, e.TenantID, thread.ID, e.SenderAvatarMediaID); err != nil {
				return err
			}
			replacedAvatar, thread.AvatarMediaID = thread.AvatarMediaID, e.SenderAvatarMediaID
		}
		// Threads created before channel binding existed are bound on their next inbound message.
		if thread.ConnectionID == "" {
			if err = tx.BindThreadChannel(ctx, e.TenantID, thread.ID, e.ConnectionID, e.ConversationKey); err != nil {
				return err
			}
		}
		turn, err := tx.LatestTurn(ctx, e.TenantID, thread.ID)
		if err != nil {
			return err
		}
		// The thread's inbox decides the new turn's handling and the inactivity window (P7b).
		routing, err := tx.ThreadRouting(ctx, e.TenantID, thread.ID)
		if err != nil {
			return err
		}
		// Placement uses the source event time: a delayed or replayed message older than the closed turn's
		// activity is kept as history on that turn and neither reopens it nor manufactures a new one.
		placement := types.InboundPlacementWithin(turn, e.SourceAt, time.Now().UTC(), types.InactivityWindow(routing.InactivityMinutes))
		switch placement {
		case types.InboundNewTurn:
			turn = &types.MessagingTurn{ID: messagingID(), TenantID: e.TenantID, ThreadID: thread.ID, Lifecycle: types.TurnOpen, ContextRevision: 1, ControlGeneration: 1, Version: 1, LastActivityAt: e.SourceAt, OpenedAt: e.SourceAt}
			routeNewTurn(turn, routing)
			if err = tx.SaveTurn(ctx, *turn, true); err != nil {
				return err
			}
		case types.InboundHistory:
		default:
			if err = botIntake(ctx, tx, turn, time.Now().UTC()); err != nil {
				return err
			}
			turn.Version++
			turn.ContextRevision++
			if e.SourceAt.After(turn.LastActivityAt) {
				turn.LastActivityAt = e.SourceAt
			}
			if err = tx.SaveTurn(ctx, *turn, false); err != nil {
				return err
			}
		}
		message.ID, message.TenantID, message.ThreadID, message.TurnID, message.Direction, message.ActorID = messagingID(), e.TenantID, thread.ID, turn.ID, "inbound", e.Sender
		message.RequestKey, message.RequestHash, message.Status, message.DeliveryStatus, message.CreatedAt = uuid.NewSHA1(uuid.NameSpaceOID, []byte(e.Identity())).String(), events.Hash(e.Text), "received", types.DeliveryReceived, e.SourceAt
		if err = tx.InsertMessage(ctx, &message); err != nil {
			return err
		}
		stored = &message
		// A live customer message on a bot-handled turn supersedes the bot's pending answer; the bot worker answers it
		// from its agent event (P9b). History never does.
		if placement != types.InboundHistory {
			if err = supersedeBotWork(ctx, tx, *turn, time.Now().UTC()); err != nil {
				return err
			}
		}
		if e.OccurredAt.After(thread.UpdatedAt) {
			thread.UpdatedAt = e.OccurredAt
		}
		return tx.SaveThread(ctx, *thread)
	})
	if err == nil && stored != nil && s.publisher != nil {
		// Best effort after commit: clients repair any gap by refetching on reconnect.
		_ = s.publisher.Publish(ctx, stored.TenantID, types.RealtimeHint{ThreadID: stored.ThreadID, Reason: types.RealtimeMessageCreated, Message: stored})
	}
	if err == nil && replacedAvatar != "" && s.media != nil {
		// Best effort: a failed delete leaves one unreferenced avatar object in the media service, nothing else.
		_ = s.media.Delete(ctx, e.TenantID, []string{replacedAvatar})
	}
	return err
}

// inboundContent maps the event's content. Validate guarantees text-only or media-only content. A media message
// keeps every reported kind as placeholder metadata, so kinds the media service did not store still render.
func inboundContent(e messaging.MessageReceived) types.MessagingMessage {
	message := types.MessagingMessage{ContentType: types.ContentText, Body: e.Text}
	if len(e.UnsupportedMedia) == 0 {
		return message
	}
	message.ContentType, message.MediaKinds = types.ContentUnsupportedMedia, append([]string(nil), e.UnsupportedMedia...)
	if len(e.Media) > 0 {
		message.ContentType = types.ContentMedia
		for _, item := range e.Media {
			message.Attachments = append(message.Attachments, types.MessageAttachment{MediaID: item.MediaID, Kind: item.Kind})
		}
	}
	return message
}
