package repository

import (
	"context"
	stderrors "errors"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TurnExpiryStore is the persistence used by the session expiry job. Lock order matches every other messaging writer:
// thread, then pending outbound intents (the delivery consumer locks those first), then the session.
type TurnExpiryStore interface {
	// ExpiryCandidates lists open sessions inactive for their thread agent's whole window at now (E5), oldest activity
	// first, leaving out the ones that never expire: a bot session whose draft waits for review and a member session
	// without a reply (E6). A waiting thread has no session and is never a candidate. It takes no locks; every
	// candidate is rechecked under the thread lock.
	ExpiryCandidates(context.Context, time.Time, int) ([]types.TurnRef, *apperrors.Error)
	WithinExpiry(context.Context, func(TurnExpiryStore) *apperrors.Error) *apperrors.Error
	// LockThreadSkipLocked locks the thread unless another transaction holds it; nil means skip this round.
	LockThreadSkipLocked(context.Context, string, string) (*types.MessagingThread, *apperrors.Error)
	Turn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	// LockPendingIntents locks the session's outbound intents that still have no outcome.
	LockPendingIntents(context.Context, types.MessagingTurn) ([]types.OutboundIntent, *apperrors.Error)
	SessionReplied(context.Context, types.MessagingTurn) (bool, *apperrors.Error)
	// CloseTurn closes the session only if it is still exactly the observed open state (for an expiry: unchanged
	// activity and no draft waiting for review); false otherwise.
	CloseTurn(context.Context, *types.MessagingThread, *types.MessagingTurn, types.TurnClosure, time.Time) (bool, *apperrors.Error)
	SupersedeLiveProposals(ctx context.Context, tenant, turn string, now time.Time) *apperrors.Error
	// CancelIntents cancels pending intents and attempts; their still-sending messages become unknown.
	CancelIntents(context.Context, string, []string, time.Time) *apperrors.Error
	Audit(context.Context, string, string, string, string, string, any) *apperrors.Error
}

// expiryCandidatesSQL: the shortest possible window bounds the scan by the expiry index; each session is then compared
// with the window of its thread's agent. Parameters: the shortest-window cutoff, now, limit.
const expiryCandidatesSQL = `SELECT t.tenant_id, t.thread_id, t.id, a.session_inactivity_minutes AS minutes
	FROM messaging_turns t
	JOIN messaging_threads th ON th.tenant_id = t.tenant_id AND th.id = t.thread_id
	JOIN agents a ON a.tenant_id = th.tenant_id AND a.id = th.agent_id
	WHERE t.lifecycle = 'open' AND t.review_pending = FALSE AND t.last_activity_at <= ?
		AND t.last_activity_at <= ?::timestamptz - make_interval(mins => a.session_inactivity_minutes)
		AND (t.handler_kind = 'bot' OR EXISTS (SELECT 1 FROM messaging_messages r
			WHERE r.tenant_id = t.tenant_id AND r.thread_id = t.thread_id AND r.thread_seq >= t.first_seq
				AND r.direction = 'outbound' AND r.delivery_status <> 'failed'))
	ORDER BY t.last_activity_at LIMIT ?`

func (r *MessagingRepository) ExpiryCandidates(ctx context.Context, now time.Time, limit int) ([]types.TurnRef, *apperrors.Error) {
	var rows []struct {
		TenantID, ThreadID, ID string
		Minutes                int
	}
	if err := r.db.WithContext(ctx).Raw(expiryCandidatesSQL, now.Add(-time.Duration(types.InactivityMin)*time.Minute), now, limit).Scan(&rows).Error; err != nil {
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

func (r *MessagingRepository) LockThreadSkipLocked(ctx context.Context, tenant, thread string) (*types.MessagingThread, *apperrors.Error) {
	var row messagingmodel.Thread
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("tenant_id = ? AND id = ?", tenant, thread).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Thread(row)
	return &value, nil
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
