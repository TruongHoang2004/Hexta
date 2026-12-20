package repository

import (
	"context"
	stderrors "errors"
	"maps"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	channelmap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/channel/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TurnExpiryStore is the persistence used by the turn expiry job. Lock order matches every other messaging writer:
// thread, then pending outbound intents (the delivery consumer locks those first), then the turn.
type TurnExpiryStore interface {
	// ExpiryCandidates lists open turns that are neither flagged for a person nor holding a bot proposal waiting for
	// review, whose recorded activity is at or before cutoff, oldest first.
	// It takes no locks; every candidate is rechecked under the thread lock.
	// ExpiryCandidates lists open turns inactive for their agent's whole window at now (E5), oldest activity first.
	ExpiryCandidates(context.Context, time.Time, int) ([]types.TurnRef, *apperrors.Error)
	WithinExpiry(context.Context, func(TurnExpiryStore) *apperrors.Error) *apperrors.Error
	// LockThreadSkipLocked locks the thread unless another transaction holds it; false means skip this round.
	LockThreadSkipLocked(context.Context, string, string) (bool, *apperrors.Error)
	Turn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	// LockPendingIntents locks the turn's outbound intents that still have no outcome.
	LockPendingIntents(context.Context, string, string) ([]types.OutboundIntent, *apperrors.Error)
	// CloseTurn closes the turn only if it is still exactly the observed open, unflagged state (no needs_human, no
	// proposal waiting for review); false otherwise.
	CloseTurn(context.Context, types.MessagingTurn, types.TurnClosure, time.Time) (bool, *apperrors.Error)
	// CancelIntents cancels pending intents and attempts; their still-sending messages become unknown.
	CancelIntents(context.Context, string, []string, time.Time) *apperrors.Error
	Audit(context.Context, string, string, string, string, string, any) *apperrors.Error
}

func (r *MessagingRepository) ExpiryCandidates(ctx context.Context, now time.Time, limit int) ([]types.TurnRef, *apperrors.Error) {
	var rows []struct {
		TenantID, ThreadID, ID string
		Minutes                int
	}
	// The shortest possible window bounds the scan; each turn is then compared with its thread agent's own window
	// (E5: the window belongs to the agent; a thread without an agent uses the 24 h default).
	if err := r.db.WithContext(ctx).Raw(`SELECT t.tenant_id, t.thread_id, t.id, COALESCE(a.session_inactivity_minutes, ?) AS minutes
		FROM messaging_turns t
		JOIN messaging_threads th ON th.tenant_id = t.tenant_id AND th.id = t.thread_id
		LEFT JOIN connection_agents ca ON ca.tenant_id = th.tenant_id AND ca.connection_id = th.connection_id
		LEFT JOIN agents d ON d.tenant_id = t.tenant_id AND d.is_default
		LEFT JOIN agents a ON a.tenant_id = t.tenant_id AND a.id = COALESCE(ca.agent_id, d.id)
		WHERE t.lifecycle = ? AND t.needs_human = FALSE AND t.review_pending = FALSE AND t.last_activity_at <= ?
			AND t.last_activity_at <= ?::timestamptz - make_interval(mins => COALESCE(a.session_inactivity_minutes, ?))
		ORDER BY t.last_activity_at LIMIT ?`,
		types.InactivityDefault, types.TurnOpen, now.Add(-time.Duration(types.InactivityMin)*time.Minute), now,
		types.InactivityDefault, limit).Scan(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	refs := make([]types.TurnRef, len(rows))
	for i, row := range rows {
		refs[i] = types.TurnRef{TenantID: row.TenantID, ThreadID: row.ThreadID, TurnID: row.ID, Window: types.InactivityWindow(row.Minutes)}
	}
	return refs, nil
}

func (r *MessagingRepository) WithinExpiry(ctx context.Context, fn func(TurnExpiryStore) *apperrors.Error) *apperrors.Error {
	return r.Within(ctx, func(tx MessagingStore) *apperrors.Error { return fn(tx.(*MessagingRepository)) })
}

func (r *MessagingRepository) LockThreadSkipLocked(ctx context.Context, tenant, thread string) (bool, *apperrors.Error) {
	var row messagingmodel.Thread
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("tenant_id = ? AND id = ?", tenant, thread).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, salesDBError(ctx, err)
	}
	return true, nil
}

func (r *MessagingRepository) LockPendingIntents(ctx context.Context, tenant, turn string) ([]types.OutboundIntent, *apperrors.Error) {
	rows := []messagingmodel.OutboundIntent{}
	if err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "outbound_intents"}}).
		Joins("JOIN messaging_messages m ON m.tenant_id = outbound_intents.tenant_id AND m.id = outbound_intents.message_id").
		Where("outbound_intents.tenant_id = ? AND m.turn_id = ? AND outbound_intents.status = ?", tenant, turn, types.IntentPending).
		Order("outbound_intents.id").Find(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	result := make([]types.OutboundIntent, len(rows))
	for i, row := range rows {
		result[i] = channelmap.Intent(row)
	}
	return result, nil
}

// CloseTurn is the single closing write for expiry and manual close: it bumps the version and control generation
// (staling proposals and router jobs), clears needs_human, records the cause and keeps the history. It applies only
// to the exact observed open version; an expiry additionally requires the turn to be unflagged with unchanged
// activity, because the delivery consumer advances activity without the thread lock or a version bump. The session's
// range ends at the thread's last message number (EPIC-013 R1).
func (r *MessagingRepository) CloseTurn(ctx context.Context, turn types.MessagingTurn, closure types.TurnClosure, now time.Time) (bool, *apperrors.Error) {
	last, err := r.threadLastSeq(ctx, turn.TenantID, turn.ThreadID)
	if err != nil {
		return false, err
	}
	closed := turn
	closed.LastSeq = &last
	closed.Lifecycle, closed.ClosedAt = types.TurnClosed, &now
	closed.Version++
	closed.ControlGeneration++
	closed.CloseCause, closed.ClosedBy, closed.Outcome, closed.Note = closure.Cause, closure.ClosedBy, closure.Outcome, closure.Note
	// Like every control change, closing clears needs_human and review_pending; the session keeps its last handler.
	closed.NeedsHuman, closed.NeedsHumanReason, closed.ReviewPending = false, "", false
	if closed.AssigneeID != nil {
		closed.LastHandlerID = closed.AssigneeID
	}
	row := persistencemap.TurnRow(closed)
	q := r.db.WithContext(ctx).Model(&messagingmodel.Turn{}).
		Where("tenant_id = ? AND id = ? AND version = ? AND lifecycle = ?", turn.TenantID, turn.ID, turn.Version, types.TurnOpen)
	if closure.Cause == types.TurnCloseExpired {
		q = q.Where("needs_human = FALSE AND review_pending = FALSE AND last_activity_at = ?", turn.LastActivityAt)
	}
	// The assignment (legacy and agent-model fields) is written only through turnAssignmentColumns.
	columns := turnAssignmentColumns(closed)
	maps.Copy(columns, map[string]any{"lifecycle": row.Lifecycle, "closed_at": row.ClosedAt, "version": row.Version, "control_generation": row.ControlGeneration,
		"review_pending": false, "close_cause": row.CloseCause, "closed_by": row.ClosedBy, "outcome": row.Outcome, "note": row.Note,
		"last_handler_id": gorm.Expr("COALESCE(assignee_id, last_handler_id)"), "last_seq": last})
	result := q.Updates(columns)
	if result.Error != nil {
		return false, salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return false, nil
	}
	r.markConversation(turn.TenantID, turn.ThreadID)
	return true, r.turnWritten(ctx, &turnAgentState{Lifecycle: types.TurnOpen}, closed)
}

func (r *MessagingRepository) CancelIntents(ctx context.Context, tenant string, ids []string, now time.Time) *apperrors.Error {
	if len(ids) == 0 {
		return nil
	}
	db := r.db.WithContext(ctx)
	if err := db.Model(&messagingmodel.OutboundAttempt{}).Where("tenant_id = ? AND intent_id IN ? AND status = ?", tenant, ids, types.IntentPending).
		Updates(map[string]any{"status": types.IntentCancelled, "completed_at": now}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if err := db.Model(&messagingmodel.OutboundIntent{}).Where("tenant_id = ? AND id IN ? AND status = ?", tenant, ids, types.IntentPending).
		Updates(map[string]any{"status": types.IntentCancelled, "updated_at": now}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if err := db.Model(&messagingmodel.Message{}).
		Where("tenant_id = ? AND delivery_status = ? AND id IN (?)", tenant, types.DeliverySending,
			db.Model(&messagingmodel.OutboundIntent{}).Select("message_id").Where("tenant_id = ? AND id IN ?", tenant, ids)).
		Update("delivery_status", types.DeliveryUnknown).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

var _ TurnExpiryStore = (*MessagingRepository)(nil)
