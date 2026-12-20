package repository

import (
	"context"
	stderrors "errors"
	"math"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/outbox"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	channelmap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/channel/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"gorm.io/gorm"
)

// Messages by session range (EPIC-013 R4, design section 4.4). A message belongs to its thread and carries no session
// (D10): a session covers the messages numbered first_seq to last_seq of its thread (to the thread's end while it is
// open). Everything that used to select messages by turn_id selects by that range here. Drafts have no number, so a
// range never holds one.

// sessionRange is the inclusive range of message numbers a session covers.
func sessionRange(turn types.MessagingTurn) (first, last int64) {
	last = math.MaxInt64
	if turn.LastSeq != nil {
		last = *turn.LastSeq
	}
	return turn.FirstSeq, last
}

// LatestInbound returns the thread's newest customer message numbered fromSeq or later; nil when there is none. With
// an open session's first_seq it is the newest customer message of that session; with 1 it is the thread's newest,
// which may have arrived while the thread waited.
func (r *MessagingRepository) LatestInbound(ctx context.Context, tenant, thread string, fromSeq int64) (*types.MessagingMessage, *apperrors.Error) {
	var row messagingmodel.Message
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND thread_id = ? AND thread_seq >= ? AND direction = ?",
		tenant, thread, fromSeq, "inbound").Order("thread_seq DESC").First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Message(row)
	return &value, nil
}

// RecentMessages returns up to limit conversation messages of a thread numbered below beforeSeq, oldest first, across
// its sessions (E9): a bot that gets a conversation back still sees what the person wrote.
func (r *MessagingRepository) RecentMessages(ctx context.Context, tenant, thread string, beforeSeq int64, limit int) ([]types.MessagingMessage, *apperrors.Error) {
	rows := []messagingmodel.Message{}
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND thread_id = ? AND thread_seq < ?", tenant, thread, beforeSeq).
		Order("thread_seq DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	result := make([]types.MessagingMessage, len(rows))
	for i, row := range rows {
		result[len(rows)-1-i] = persistencemap.Message(row)
	}
	return result, nil
}

// SessionReplied reports whether the session's range holds a reply that did not fail (E6: a member session does not
// expire until the member has replied in it).
func (r *MessagingRepository) SessionReplied(ctx context.Context, turn types.MessagingTurn) (bool, *apperrors.Error) {
	first, last := sessionRange(turn)
	var count int64
	if err := r.db.WithContext(ctx).Model(&messagingmodel.Message{}).
		Where("tenant_id = ? AND thread_id = ? AND thread_seq BETWEEN ? AND ? AND direction = ? AND delivery_status <> ?",
			turn.TenantID, turn.ThreadID, first, last, "outbound", types.DeliveryFailed).Limit(1).Count(&count).Error; err != nil {
		return false, salesDBError(ctx, err)
	}
	return count > 0, nil
}

// CancelUndispatchedSends cancels the session's sends that have not been dispatched: the intent is still pending and
// its outbox event was never handed to the relay. Such a send provably never reached the connector: its outbox event
// becomes cancelled (distinct from a relay give-up, which is failed) and its message failed/cancelled. A send whose
// event is already leased or published is dispatched and is left to be reconciled from the connector's outcome. Lock
// order: thread (held by the caller), outbound intents, outbox events; the caller closes the session afterwards.
func (r *MessagingRepository) CancelUndispatchedSends(ctx context.Context, turn types.MessagingTurn, now time.Time) (int, *apperrors.Error) {
	db := r.db.WithContext(ctx)
	first, last := sessionRange(turn)
	var ids []string
	if err := db.Raw(`SELECT i.id FROM outbound_intents i JOIN messaging_messages m ON m.tenant_id = i.tenant_id AND m.id = i.message_id
WHERE i.tenant_id = ? AND m.thread_id = ? AND m.thread_seq BETWEEN ? AND ? AND i.status = ? ORDER BY i.id FOR UPDATE OF i`,
		turn.TenantID, turn.ThreadID, first, last, types.IntentPending).Scan(&ids).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var undispatched []string
	if err := db.Raw(`UPDATE `+outbox.Conversation+` SET state = ? WHERE event_type = ? AND aggregate_id IN ? AND state = ? RETURNING aggregate_id`,
		model.DomainEventStateCancelled, model.DomainEventOutboundIntent, ids, model.DomainEventStatePending).Scan(&undispatched).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	if len(undispatched) == 0 {
		return 0, nil
	}
	tenant := turn.TenantID
	if err := db.Model(&messagingmodel.OutboundAttempt{}).Where("tenant_id = ? AND intent_id IN ? AND status = ?", tenant, undispatched, types.IntentPending).
		Updates(map[string]any{"status": types.IntentCancelled, "completed_at": now}).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	if err := db.Model(&messagingmodel.OutboundIntent{}).Where("tenant_id = ? AND id IN ? AND status = ?", tenant, undispatched, types.IntentPending).
		Updates(map[string]any{"status": types.IntentCancelled, "error_category": types.DeliveryCancelledReason, "updated_at": now}).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	if err := db.Model(&messagingmodel.Message{}).
		Where("tenant_id = ? AND delivery_status = ? AND id IN (?)", tenant, types.DeliverySending,
			db.Model(&messagingmodel.OutboundIntent{}).Select("message_id").Where("tenant_id = ? AND id IN ?", tenant, undispatched)).
		Updates(map[string]any{"delivery_status": types.DeliveryFailed, "delivery_error_reason": types.DeliveryCancelledReason}).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	return len(undispatched), nil
}

// LockPendingIntents locks the session's outbound intents that still have no outcome.
func (r *MessagingRepository) LockPendingIntents(ctx context.Context, turn types.MessagingTurn) ([]types.OutboundIntent, *apperrors.Error) {
	first, last := sessionRange(turn)
	rows := []messagingmodel.OutboundIntent{}
	if err := r.db.WithContext(ctx).Raw(`SELECT i.* FROM outbound_intents i JOIN messaging_messages m ON m.tenant_id = i.tenant_id AND m.id = i.message_id
WHERE i.tenant_id = ? AND m.thread_id = ? AND m.thread_seq BETWEEN ? AND ? AND i.status = ? ORDER BY i.id FOR UPDATE OF i`,
		turn.TenantID, turn.ThreadID, first, last, types.IntentPending).Scan(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	result := make([]types.OutboundIntent, len(rows))
	for i, row := range rows {
		result[i] = channelmap.Intent(row)
	}
	return result, nil
}

// sendActivitySQL advances the open session whose range holds a message to a confirmed send time, never backwards.
// Parameters: at, tenant, message, at.
const sendActivitySQL = `
UPDATE messaging_turns t SET last_activity_at = ?
FROM messaging_messages m
WHERE m.tenant_id = ? AND m.id = ? AND t.tenant_id = m.tenant_id AND t.thread_id = m.thread_id
  AND t.lifecycle = 'open' AND m.thread_seq >= t.first_seq AND t.last_activity_at < ?
RETURNING t.thread_id`
