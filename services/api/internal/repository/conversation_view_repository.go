package repository

import (
	"context"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"gorm.io/gorm"
)

// ConversationViewStore maintains the conversation read model. Only the projector and repair tooling write it.
type ConversationViewStore interface {
	Apply(context.Context, string, messaging.ConversationChanged) *apperrors.Error
	Rebuild(context.Context, string) *apperrors.Error
	Quarantine(context.Context, string, string) error
}

type ConversationViewRepository struct{ db *gorm.DB }

func NewConversationViewRepository(db *gorm.DB) *ConversationViewRepository {
	return &ConversationViewRepository{db}
}

// Apply upserts one snapshot. Replays and out-of-order deliveries are harmless: a snapshot of an older turn never
// replaces a newer turn (turn IDs are UUIDv7), and within one turn an older (turn version, thread update time) never
// overwrites a newer row, while an identical snapshot is re-applied idempotently. Within one turn activity time never
// moves back, because a confirmed send advances it without a new turn version. A closed turn's snapshot carries a
// higher version than any of its open snapshots, so a replayed open snapshot never resurrects a closed session.
// Within one turn the session fields (closed_at, close_cause, outcome) are only ever set, never cleared, so a
// snapshot written before those fields existed (replayed at the same turn version) keeps the backfilled values.
// An avatar is only ever replaced, never cleared, so a snapshot without one keeps the current avatar.
func (r *ConversationViewRepository) Apply(ctx context.Context, tenant string, e messaging.ConversationChanged) *apperrors.Error {
	err := r.db.WithContext(ctx).Exec(`
INSERT INTO messaging_conversation_views (tenant_id, thread_id, external_key, display_name, thread_created_at, thread_updated_at,
  connection_id, recipient_id, turn_id, lifecycle, control, assignee_id, needs_human, needs_human_reason, context_revision, control_generation, turn_version, last_activity_at, review_pending,
  closed_at, close_cause, outcome, avatar_media_id)
VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, '')::uuid, NULLIF(?, ''), ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, '')::uuid)
ON CONFLICT (tenant_id, thread_id) DO UPDATE SET
  external_key = EXCLUDED.external_key, display_name = EXCLUDED.display_name, thread_created_at = EXCLUDED.thread_created_at,
  thread_updated_at = EXCLUDED.thread_updated_at, connection_id = EXCLUDED.connection_id, recipient_id = EXCLUDED.recipient_id,
  turn_id = EXCLUDED.turn_id, lifecycle = EXCLUDED.lifecycle, control = EXCLUDED.control, assignee_id = EXCLUDED.assignee_id,
  avatar_media_id = COALESCE(EXCLUDED.avatar_media_id, messaging_conversation_views.avatar_media_id), needs_human = EXCLUDED.needs_human, needs_human_reason = EXCLUDED.needs_human_reason, context_revision = EXCLUDED.context_revision,
  control_generation = EXCLUDED.control_generation, turn_version = EXCLUDED.turn_version, review_pending = EXCLUDED.review_pending,
  closed_at = CASE WHEN messaging_conversation_views.turn_id = EXCLUDED.turn_id
    THEN COALESCE(EXCLUDED.closed_at, messaging_conversation_views.closed_at) ELSE EXCLUDED.closed_at END,
  close_cause = CASE WHEN messaging_conversation_views.turn_id = EXCLUDED.turn_id
    THEN COALESCE(EXCLUDED.close_cause, messaging_conversation_views.close_cause) ELSE EXCLUDED.close_cause END,
  outcome = CASE WHEN messaging_conversation_views.turn_id = EXCLUDED.turn_id
    THEN COALESCE(EXCLUDED.outcome, messaging_conversation_views.outcome) ELSE EXCLUDED.outcome END,
  last_activity_at = CASE WHEN messaging_conversation_views.turn_id = EXCLUDED.turn_id
    THEN GREATEST(messaging_conversation_views.last_activity_at, EXCLUDED.last_activity_at) ELSE EXCLUDED.last_activity_at END
WHERE messaging_conversation_views.turn_id < EXCLUDED.turn_id
  OR (messaging_conversation_views.turn_id = EXCLUDED.turn_id
    AND (messaging_conversation_views.turn_version, messaging_conversation_views.thread_updated_at) <= (EXCLUDED.turn_version, EXCLUDED.thread_updated_at))`,
		tenant, e.ThreadID, e.ExternalKey, e.DisplayName, e.ThreadCreatedAt, e.ThreadUpdatedAt,
		e.ConnectionID, e.RecipientID, e.TurnID, e.Lifecycle, e.Control, e.AssigneeID, e.NeedsHuman, e.NeedsHumanReason, e.ContextRevision, e.ControlGeneration, e.TurnVersion, e.LastActivityAt, e.ReviewPending,
		e.ClosedAt, e.CloseCause, e.Outcome, e.AvatarMediaID).Error
	if err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// Rebuild recomputes a tenant's view rows from the authoritative tables (repair after a lost or poisoned event).
// Each thread takes its open turn, or else its most recent closed turn.
func (r *ConversationViewRepository) Rebuild(ctx context.Context, tenant string) *apperrors.Error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`DELETE FROM messaging_conversation_views WHERE tenant_id = ?`, tenant).Error; err != nil {
			return err
		}
		return tx.Exec(`
INSERT INTO messaging_conversation_views (tenant_id, thread_id, external_key, display_name, thread_created_at, thread_updated_at,
  connection_id, recipient_id, turn_id, lifecycle, control, assignee_id, needs_human, needs_human_reason, context_revision, control_generation, turn_version, last_activity_at, review_pending,
  closed_at, close_cause, outcome, avatar_media_id)
SELECT th.tenant_id, th.id, th.external_key, th.display_name, th.created_at, th.updated_at, th.connection_id, th.recipient_id,
  t.id, t.lifecycle, t.control, t.assignee_id, t.needs_human, t.needs_human_reason, t.context_revision, t.control_generation, t.version, t.last_activity_at, t.review_pending,
  t.closed_at, t.close_cause, t.outcome, th.avatar_media_id
FROM messaging_threads th
JOIN LATERAL (
  SELECT * FROM messaging_turns lt WHERE lt.tenant_id = th.tenant_id AND lt.thread_id = th.id
  ORDER BY lt.lifecycle = 'open' DESC, lt.id DESC LIMIT 1
) t ON true
WHERE th.tenant_id = ?`, tenant).Error
	})
	if err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// Quarantine stores only a hash and safe reason for an event that could not be decoded.
func (r *ConversationViewRepository) Quarantine(ctx context.Context, identity, reason string) error {
	return NewDeliveryRepository(r.db).Quarantine(ctx, identity, reason)
}

// ConversationViews returns the read-model writer sharing this repository's connection.
func (r *MessagingRepository) ConversationViews() *ConversationViewRepository {
	return NewConversationViewRepository(r.db)
}
