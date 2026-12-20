package repository

import (
	"context"
	"time"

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

// conversationViewColumns are the read model's columns in the order both writers below fill them.
const conversationViewColumns = `tenant_id, thread_id, external_key, display_name, thread_created_at, thread_updated_at,
  connection_id, recipient_id, avatar_media_id, agent_id, state, thread_version, waiting_since, waiting_reason, last_seq,
  turn_id, lifecycle, handler_kind, handler_member_id, context_revision, turn_version, last_activity_at, review_pending,
  closed_at, close_cause, outcome, handoff_reason, opened_at, first_seq, turn_last_seq`

// Apply upserts one snapshot. Replays and out-of-order deliveries are harmless: snapshots of one thread are ordered by
// (thread version, session version, thread update time), and an older one never overwrites a newer row, while an
// identical one is re-applied idempotently. The thread version advances on every state change, which is every session
// open and close, so the latest session only changes with it; within one thread version the session version orders
// what happens inside the session (and the outcome of a closed one), and the thread update time orders messages
// stored while the thread waits. Activity time never moves back within a session, because a confirmed send advances
// it without a new session version. An avatar is only ever replaced, never cleared, so a snapshot without one keeps
// the current avatar.
//
// A snapshot of a thread that does not exist is dropped (nothing is inserted): events written before the EPIC-013 R4
// reset can still be in Kafka, and they name deleted threads.
func (r *ConversationViewRepository) Apply(ctx context.Context, tenant string, e messaging.ConversationChanged) *apperrors.Error {
	session := e.Session
	if session == nil {
		session = &messaging.ConversationSession{}
	}
	var activity *time.Time
	if e.Session != nil {
		activity = &session.LastActivityAt
	}
	err := r.db.WithContext(ctx).Exec(`
INSERT INTO messaging_conversation_views AS v (`+conversationViewColumns+`)
SELECT ?, ?::uuid, ?, ?, ?::timestamptz, ?::timestamptz, NULLIF(?, '')::uuid, NULLIF(?, ''), NULLIF(?, '')::uuid,
  ?::uuid, ?, ?::bigint, ?::timestamptz, NULLIF(?, ''), ?::bigint,
  NULLIF(?, '')::uuid, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), NULLIF(?::bigint, 0), NULLIF(?::bigint, 0), ?::timestamptz, ?::boolean,
  ?::timestamptz, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?::timestamptz, NULLIF(?::bigint, 0), ?::bigint
WHERE EXISTS (SELECT 1 FROM messaging_threads th WHERE th.tenant_id = ? AND th.id = ?::uuid)
ON CONFLICT (tenant_id, thread_id) DO UPDATE SET
  external_key = EXCLUDED.external_key, display_name = EXCLUDED.display_name, thread_created_at = EXCLUDED.thread_created_at,
  thread_updated_at = EXCLUDED.thread_updated_at, connection_id = EXCLUDED.connection_id, recipient_id = EXCLUDED.recipient_id,
  avatar_media_id = COALESCE(EXCLUDED.avatar_media_id, v.avatar_media_id),
  agent_id = EXCLUDED.agent_id, state = EXCLUDED.state, thread_version = EXCLUDED.thread_version,
  waiting_since = EXCLUDED.waiting_since, waiting_reason = EXCLUDED.waiting_reason, last_seq = GREATEST(v.last_seq, EXCLUDED.last_seq),
  turn_id = EXCLUDED.turn_id, lifecycle = EXCLUDED.lifecycle, handler_kind = EXCLUDED.handler_kind,
  handler_member_id = EXCLUDED.handler_member_id, context_revision = EXCLUDED.context_revision, turn_version = EXCLUDED.turn_version,
  review_pending = EXCLUDED.review_pending, closed_at = EXCLUDED.closed_at, close_cause = EXCLUDED.close_cause, outcome = EXCLUDED.outcome,
  handoff_reason = EXCLUDED.handoff_reason, opened_at = EXCLUDED.opened_at, first_seq = EXCLUDED.first_seq, turn_last_seq = EXCLUDED.turn_last_seq,
  last_activity_at = CASE WHEN v.turn_id = EXCLUDED.turn_id
    THEN GREATEST(v.last_activity_at, EXCLUDED.last_activity_at) ELSE EXCLUDED.last_activity_at END
WHERE (v.thread_version, COALESCE(v.turn_version, 0), v.thread_updated_at)
  <= (EXCLUDED.thread_version, COALESCE(EXCLUDED.turn_version, 0), EXCLUDED.thread_updated_at)`,
		tenant, e.ThreadID, e.ExternalKey, e.DisplayName, e.ThreadCreatedAt, e.ThreadUpdatedAt, e.ConnectionID, e.RecipientID, e.AvatarMediaID,
		e.AgentID, e.State, e.ThreadVersion, e.WaitingSince, e.WaitingReason, e.LastSeq,
		session.TurnID, session.Lifecycle, session.HandlerKind, session.HandlerMemberID, session.ContextRevision, session.TurnVersion, activity, session.ReviewPending,
		session.ClosedAt, session.CloseCause, session.Outcome, session.HandoffReason, session.OpenedAt, session.FirstSeq, session.LastSeq,
		tenant, e.ThreadID).Error
	if err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// Rebuild recomputes a tenant's view rows from the authoritative tables (repair after a lost or poisoned event).
// Each thread takes its open session, or else its most recent closed one, or none.
func (r *ConversationViewRepository) Rebuild(ctx context.Context, tenant string) *apperrors.Error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`DELETE FROM messaging_conversation_views WHERE tenant_id = ?`, tenant).Error; err != nil {
			return err
		}
		return tx.Exec(`
INSERT INTO messaging_conversation_views (`+conversationViewColumns+`)
SELECT th.tenant_id, th.id, th.external_key, th.display_name, th.created_at, th.updated_at, th.connection_id, th.recipient_id, th.avatar_media_id,
  th.agent_id, th.state, th.version, th.waiting_since, th.waiting_reason, th.last_seq,
  t.id, t.lifecycle, t.handler_kind, t.handler_member_id, t.context_revision, t.version, t.last_activity_at, COALESCE(t.review_pending, false),
  t.closed_at, t.close_cause, t.outcome, t.handoff_reason, t.opened_at, t.first_seq, t.last_seq
FROM messaging_threads th
LEFT JOIN LATERAL (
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
