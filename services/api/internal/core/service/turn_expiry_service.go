package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

const (
	// TurnExpiryBatch bounds one scan; the job repeats while a full batch was due.
	TurnExpiryBatch = 100
	// TurnExpiryActor is the audit actor for system-closed sessions.
	TurnExpiryActor = "system:turn-expiry"
	// outboundSettleWindow keeps a session open while a recent channel send may still be dispatched or confirmed. The
	// connector refuses an intent after outboundIntentTTL, so an older pending intent can no longer start.
	outboundSettleWindow = outboundIntentTTL + time.Minute
)

// TurnExpiryService closes open sessions after the inactivity window of their thread's agent (24 hours by default; E5):
// the conversation ends and the thread goes idle. A bot session whose draft waits for review and a member session in
// which the member has not replied yet never expire (E6), and a waiting thread has no session to expire. It is safe to
// run on several instances at once: each candidate is processed under its thread lock (SKIP LOCKED) and closed with a
// conditional update of the exact observed state, so a racing customer message, confirmed send or second instance
// wins and the session stays open. Re-running is idempotent.
type TurnExpiryService struct {
	store repository.TurnExpiryStore
	now   func() time.Time
}

func NewTurnExpiryService(store repository.TurnExpiryStore) *TurnExpiryService {
	return &TurnExpiryService{store: store, now: time.Now}
}

// ExpireDue closes one batch of due sessions and reports how many candidates were seen and how many closed.
func (s *TurnExpiryService) ExpireDue(ctx context.Context) (seen, closed int, failure *apperrors.Error) {
	now := s.now().UTC()
	refs, err := s.store.ExpiryCandidates(ctx, now, TurnExpiryBatch)
	if err != nil {
		return 0, 0, err
	}
	for _, ref := range refs {
		if ctx.Err() != nil {
			break
		}
		ok, err := s.expire(ctx, ref, now)
		if err != nil {
			// One failed turn must not block the rest; it is retried on the next run.
			if failure == nil {
				failure = err
			}
			continue
		}
		if ok {
			closed++
		}
	}
	return len(refs), closed, failure
}

func (s *TurnExpiryService) expire(ctx context.Context, ref types.TurnRef, now time.Time) (bool, *apperrors.Error) {
	closed := false
	err := s.store.WithinExpiry(ctx, func(r repository.TurnExpiryStore) *apperrors.Error {
		thread, err := r.LockThreadSkipLocked(ctx, ref.TenantID, ref.ThreadID)
		if err != nil || thread == nil {
			return err
		}
		turn, err := r.Turn(ctx, ref.TenantID, ref.TurnID)
		if err != nil {
			return err
		}
		if turn.ThreadID != ref.ThreadID || !turn.Open() {
			return nil
		}
		intents, err := r.LockPendingIntents(ctx, *turn)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(intents))
		for _, intent := range intents {
			if intent.CreatedAt.After(now.Add(-outboundSettleWindow)) {
				return nil
			}
			ids = append(ids, intent.ID)
		}
		// Reread after the locks: activity, the review mark and lifecycle may have changed since the candidate scan.
		if turn, err = r.Turn(ctx, ref.TenantID, ref.TurnID); err != nil {
			return err
		}
		replied, err := r.SessionReplied(ctx, *turn)
		if err != nil {
			return err
		}
		window := ref.Window
		if window <= 0 {
			window = types.TurnInactivityWindow
		}
		if !turn.ExpiryDue(now, window, replied) {
			return nil
		}
		activity, handler, member := turn.LastActivityAt, turn.HandlerKind, turn.HandlerMemberID
		ok, err := r.CloseTurn(ctx, thread, turn, types.TurnClosure{Cause: types.TurnCloseExpired}, now)
		if err != nil || !ok {
			return err
		}
		// A draft a member asked for in their own session ends with the session.
		if err := r.SupersedeLiveProposals(ctx, ref.TenantID, turn.ID, now); err != nil {
			return err
		}
		if err := r.CancelIntents(ctx, ref.TenantID, ids, now); err != nil {
			return err
		}
		closed = true
		return r.Audit(ctx, ref.TenantID, TurnExpiryActor, "messaging.turn_expired", "messaging_turn", turn.ID, map[string]any{
			"version": turn.Version, "last_activity_at": activity, "closed_at": now,
			"handler_kind": handler, "handler_member_id": member, "cancelled_intents": len(ids), "thread_version": thread.Version,
		})
	})
	if err != nil {
		return false, err
	}
	return closed, nil
}
