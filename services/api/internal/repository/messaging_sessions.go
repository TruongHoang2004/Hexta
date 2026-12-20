package repository

import (
	"context"
	stderrors "errors"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Sessions and the thread state (EPIC-013 R4, design sections 4.1, 4.2 and 4.4). A session (stored as a turn) has one
// handler from open to close, so it is written in exactly three ways: OpenSession inserts it, SaveTurn records what
// happens inside it (messages, the review mark) and CloseTurn ends it. The thread's state follows in the same write:
// OpenSession moves the thread to bot or member, CloseTurn to waiting or idle, and SetThreadWaiting covers the one
// transition without a session (an idle thread whose customer needs a person). Each bumps the thread version, so a
// thread action that read an older state fails. Callers hold the thread row lock and pass the thread as they read it
// under that lock; both structs are updated in place.

func (r *MessagingRepository) CurrentTurn(ctx context.Context, tenant, thread string) (*types.MessagingTurn, *apperrors.Error) {
	var row messagingmodel.Turn
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND thread_id = ? AND lifecycle = 'open'", tenant, thread).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Turn(row)
	return &value, nil
}

// LatestTurn returns the thread's open session, or else its most recently opened closed session; nil when the thread
// never had one. Session IDs are UUIDv7, so ID order is the order they opened in.
func (r *MessagingRepository) LatestTurn(ctx context.Context, tenant, thread string) (*types.MessagingTurn, *apperrors.Error) {
	var row messagingmodel.Turn
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND thread_id = ?", tenant, thread).Order("lifecycle = 'open' DESC, id DESC").First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Turn(row)
	return &value, nil
}

func (r *MessagingRepository) Turn(ctx context.Context, tenant, id string) (*types.MessagingTurn, *apperrors.Error) {
	var row messagingmodel.Turn
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Turn(row)
	return &value, nil
}

// writeThreadState is the only write of a thread's state: it sets the state with its waiting fields (set exactly while
// the thread waits) and advances the thread version, against the version the caller read under the thread lock.
func (r *MessagingRepository) writeThreadState(ctx context.Context, thread *types.MessagingThread, state, reason string, now time.Time) *apperrors.Error {
	var since *time.Time
	var why *string
	if state == types.ThreadWaiting {
		since, why = &now, &reason
	}
	// The table, not the model: the model maps these columns read-only (gorm:"->") so no other write can set them, and
	// GORM drops read-only fields from a map update without an error.
	result := r.db.WithContext(ctx).Table("messaging_threads").
		Where("tenant_id = ? AND id = ? AND version = ?", thread.TenantID, thread.ID, thread.Version).
		Updates(map[string]any{"state": state, "waiting_since": since, "waiting_reason": why, "version": gorm.Expr("version + 1")})
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "conversation", "changed; refresh before retrying")
	}
	thread.State, thread.WaitingSince, thread.WaitingReason = state, since, ""
	if why != nil {
		thread.WaitingReason = *why
	}
	thread.Version++
	r.markConversation(thread.TenantID, thread.ID)
	return nil
}

// OpenSession is the single opening helper: it opens a session of the thread for one handler (the thread agent's bot,
// or the member named) and moves the thread to bot or member. The session's range starts after the thread's last
// message number, so a message stored next is its first. The thread must have no open session.
func (r *MessagingRepository) OpenSession(ctx context.Context, thread *types.MessagingThread, handlerKind, member string, at time.Time) (*types.MessagingTurn, *apperrors.Error) {
	last, err := r.threadLastSeq(ctx, thread.TenantID, thread.ID)
	if err != nil {
		return nil, err
	}
	state := types.ThreadBot
	if handlerKind == types.HandlerMember {
		state = types.ThreadMember
	} else {
		member = ""
	}
	turn := types.MessagingTurn{ID: uuid.Must(uuid.NewV7()).String(), TenantID: thread.TenantID, ThreadID: thread.ID, Lifecycle: types.TurnOpen,
		HandlerKind: handlerKind, HandlerMemberID: member, ContextRevision: 1, Version: 1, LastActivityAt: at, FirstSeq: last + 1, OpenedAt: at}
	row := persistencemap.TurnRow(turn)
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	if err := r.writeThreadState(ctx, thread, state, "", at); err != nil {
		return nil, err
	}
	return &turn, r.sessionWritten(ctx, turn, thread.AgentID)
}

// SaveTurn writes the next version of an open session: its context revision, review mark and activity. The handler,
// the range and the lifecycle never change here.
func (r *MessagingRepository) SaveTurn(ctx context.Context, value types.MessagingTurn) *apperrors.Error {
	r.markConversation(value.TenantID, value.ThreadID)
	// last_activity_at only moves forward: the delivery consumer advances it without the thread lock or a version
	// bump (RecordSendActivity), so a writer holding an earlier read must not write the older value back.
	result := r.db.WithContext(ctx).Model(&messagingmodel.Turn{}).
		Where("tenant_id = ? AND id = ? AND version = ? AND lifecycle = ?", value.TenantID, value.ID, value.Version-1, types.TurnOpen).
		Updates(map[string]any{"review_pending": value.ReviewPending, "context_revision": value.ContextRevision, "version": value.Version,
			"last_activity_at": gorm.Expr("GREATEST(last_activity_at, ?)", value.LastActivityAt)})
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "turn", "changed; refresh before retrying")
	}
	return nil
}

// CloseTurn is the single closing write: it ends the session at the exact open version the caller observed, records
// the cause (and who, the outcome and the handover reason), ends its range at the thread's last message number and
// moves the thread: waiting after a handover or release, idle otherwise (a takeover, reassignment or return to the
// bot opens the next session right after). An expiry additionally requires an unchanged, unreviewed session, because
// the delivery consumer advances activity without the thread lock or a version bump. It reports false, changing
// nothing, when the session is no longer that version.
func (r *MessagingRepository) CloseTurn(ctx context.Context, thread *types.MessagingThread, turn *types.MessagingTurn, closure types.TurnClosure, now time.Time) (bool, *apperrors.Error) {
	last, err := r.threadLastSeq(ctx, turn.TenantID, turn.ThreadID)
	if err != nil {
		return false, err
	}
	closed := *turn
	closed.Lifecycle, closed.ClosedAt, closed.LastSeq = types.TurnClosed, &now, &last
	closed.Version++
	closed.CloseCause, closed.ClosedBy, closed.Outcome, closed.Note = closure.Cause, closure.ClosedBy, closure.Outcome, closure.Note
	closed.HandoffReason, closed.ReviewPending = "", false
	if closure.LeavesWaiting() {
		closed.HandoffReason = closure.HandoffReason
	}
	row := persistencemap.TurnRow(closed)
	q := r.db.WithContext(ctx).Model(&messagingmodel.Turn{}).
		Where("tenant_id = ? AND id = ? AND version = ? AND lifecycle = ?", turn.TenantID, turn.ID, turn.Version, types.TurnOpen)
	if closure.Cause == types.TurnCloseExpired {
		q = q.Where("review_pending = FALSE AND last_activity_at = ?", turn.LastActivityAt)
	}
	result := q.Updates(map[string]any{"lifecycle": row.Lifecycle, "closed_at": row.ClosedAt, "version": row.Version, "review_pending": false,
		"close_cause": row.CloseCause, "closed_by": row.ClosedBy, "outcome": row.Outcome, "note": row.Note, "handoff_reason": row.HandoffReason, "last_seq": last})
	if result.Error != nil {
		return false, salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return false, nil
	}
	state, reason := types.ThreadIdle, ""
	if closure.LeavesWaiting() {
		state, reason = types.ThreadWaiting, closure.HandoffReason
	}
	if err := r.writeThreadState(ctx, thread, state, reason, now); err != nil {
		return false, err
	}
	*turn = closed
	return true, r.sessionWritten(ctx, closed, thread.AgentID)
}

// SetThreadWaiting moves an idle thread to waiting with a reason: a customer wrote and no bot takes the conversation
// (a team agent, or a disabled bot agent). No session is opened: waiting is a thread state (E3).
func (r *MessagingRepository) SetThreadWaiting(ctx context.Context, thread *types.MessagingThread, reason string, now time.Time) *apperrors.Error {
	if thread.State != types.ThreadIdle {
		return apperrors.ErrConflict(ctx, "conversation", "is already in progress")
	}
	return r.writeThreadState(ctx, thread, types.ThreadWaiting, reason, now)
}

// SaveSessionOutcome writes a closed session's outcome and note at the next version. The caller holds the thread
// lock and has checked the expected version; value.Version is the new version.
func (r *MessagingRepository) SaveSessionOutcome(ctx context.Context, value types.MessagingTurn) *apperrors.Error {
	row := persistencemap.TurnRow(value)
	result := r.db.WithContext(ctx).Model(&messagingmodel.Turn{}).
		Where("tenant_id = ? AND id = ? AND version = ? AND lifecycle = ?", value.TenantID, value.ID, value.Version-1, types.TurnClosed).
		Updates(map[string]any{"outcome": row.Outcome, "note": row.Note, "version": row.Version})
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "session", "changed; refresh before retrying")
	}
	r.markConversation(value.TenantID, value.ThreadID)
	return nil
}
