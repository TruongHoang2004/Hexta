package repository

import (
	"context"
	"encoding/json"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

type conversationKey struct{ tenant, thread string }

// markConversation remembers a thread changed inside this transaction; only transaction-scoped repositories track.
func (r *MessagingRepository) markConversation(tenant, thread string) {
	if r.dirty != nil {
		r.dirty[conversationKey{tenant, thread}] = struct{}{}
	}
}

// flushConversationEvents writes one messaging.conversation.changed outbox row per changed thread, with the final
// thread state and its latest session (a closed one included; none for a thread that never had a session), in the
// same transaction as the change.
func (r *MessagingRepository) flushConversationEvents(ctx context.Context) *apperrors.Error {
	for key := range r.dirty {
		thread, err := r.Thread(ctx, key.tenant, key.thread, false)
		if err != nil {
			return err
		}
		turn, err := r.LatestTurn(ctx, key.tenant, key.thread)
		if err != nil {
			return err
		}
		change := ConversationChangedOf(*thread, turn)
		// The relay never publishes an invalid payload, so refuse to commit one.
		if change.Validate() != nil {
			return apperrors.ErrSystemError(ctx, "conversation event is invalid")
		}
		payload, marshalErr := json.Marshal(change)
		if marshalErr != nil {
			return apperrors.ErrSystemError(ctx, "conversation event encoding failed")
		}
		event := model.DomainEvent{ID: uuid.NewString(), TenantID: key.tenant, EventType: model.DomainEventConversationChanged, AggregateID: key.thread, Payload: string(payload), State: model.DomainEventStatePending}
		if err := r.db.WithContext(ctx).Table(event.OutboxTable()).Create(&event).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	r.dirty = map[conversationKey]struct{}{}
	return nil
}

// ConversationChangedOf snapshots a thread and its latest session (nil when it never had one) as the event payload.
func ConversationChangedOf(thread types.MessagingThread, turn *types.MessagingTurn) messaging.ConversationChanged {
	change := messaging.ConversationChanged{
		ThreadID: thread.ID, ExternalKey: thread.ExternalKey, DisplayName: thread.DisplayName,
		ConnectionID: thread.ConnectionID, RecipientID: thread.RecipientID,
		ThreadCreatedAt: thread.CreatedAt, ThreadUpdatedAt: thread.UpdatedAt, AvatarMediaID: thread.AvatarMediaID,
		AgentID: thread.AgentID, State: thread.State, ThreadVersion: thread.Version,
		WaitingSince: thread.WaitingSince, WaitingReason: thread.WaitingReason, LastSeq: thread.LastSeq,
	}
	if turn != nil {
		change.Session = &messaging.ConversationSession{TurnID: turn.ID, Lifecycle: turn.Lifecycle, HandlerKind: turn.HandlerKind,
			HandlerMemberID: turn.HandlerMemberID, ContextRevision: turn.ContextRevision, TurnVersion: turn.Version,
			LastActivityAt: turn.LastActivityAt, ReviewPending: turn.ReviewPending, ClosedAt: turn.ClosedAt,
			CloseCause: turn.CloseCause, Outcome: turn.Outcome, HandoffReason: turn.HandoffReason, FirstSeq: turn.FirstSeq, LastSeq: turn.LastSeq}
		if !turn.OpenedAt.IsZero() {
			opened := turn.OpenedAt
			change.Session.OpenedAt = &opened
		}
	}
	return change
}
