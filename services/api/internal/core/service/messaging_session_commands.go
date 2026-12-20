package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// sessionInput validates a session outcome and bounded note; the outcome is required.
func sessionInput(ctx context.Context, input *types.SessionInput) *apperrors.Error {
	input.Outcome = strings.TrimSpace(input.Outcome)
	input.Note = strings.TrimSpace(input.Note)
	if input.ExpectedVersion < 1 {
		return apperrors.ErrBadRequest(ctx).SetDetail("positive expected_version required")
	}
	if !types.SessionOutcomes[input.Outcome] {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid session outcome required")
	}
	if !utf8.ValidString(input.Note) || utf8.RuneCountInString(input.Note) > types.MaxSessionNoteRunes {
		return apperrors.ErrBadRequest(ctx).SetDetail("note must be at most 1000 characters")
	}
	return nil
}

// CloseSession closes an open session with an outcome before its inactivity expiry: the conversation ends and the
// thread goes idle, so the customer's next message starts again with the thread's agent (D12). The member who handles
// the session may close it; the tenant owner may close any open session, the bot's included. Closing uses the single
// closing path: sends not yet dispatched are cancelled, the live proposal is superseded and history is kept.
func (s *MessagingCommandService) CloseSession(ctx context.Context, tenant, actor, id string, input types.SessionInput) (*types.MessagingTurn, *apperrors.Error) {
	if err := sessionInput(ctx, &input); err != nil {
		return nil, err
	}
	var result *types.MessagingTurn
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		thread, turn, err := lockedSession(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		if !turn.Open() || turn.Version != input.ExpectedVersion {
			return apperrors.ErrConflict(ctx, "session", "changed or already closed; refresh before retrying")
		}
		if !owner && !turn.HandledBy(actor) {
			return errNotHandler(ctx, "close the session; the tenant owner may too")
		}
		handler, member := turn.HandlerKind, turn.HandlerMemberID
		now := time.Now().UTC()
		cancelled, err := endSession(ctx, r, thread, turn, types.TurnClosure{Cause: types.TurnCloseManual, ClosedBy: actor, Outcome: input.Outcome, Note: input.Note}, false, now)
		if err != nil {
			return err
		}
		result = turn
		return r.Audit(ctx, tenant, actor, "messaging.turn_closed_manually", "messaging_turn", id, map[string]any{
			"version": turn.Version, "closed_at": now, "handler_kind": handler, "handler_member_id": member,
			"outcome": input.Outcome, "has_note": input.Note != "", "cancelled_sends": cancelled, "thread_version": thread.Version,
		})
	})
	return result, err
}

// UpdateSessionOutcome records or edits a closed session's outcome and note. Sessions that were not closed by a person
// start without an outcome. Only the tenant owner or the member who handled the session may edit; the session stays
// closed.
func (s *MessagingCommandService) UpdateSessionOutcome(ctx context.Context, tenant, actor, id string, input types.SessionInput) (*types.MessagingTurn, *apperrors.Error) {
	if err := sessionInput(ctx, &input); err != nil {
		return nil, err
	}
	var result *types.MessagingTurn
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		_, turn, err := lockedSession(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		if turn.Open() {
			return apperrors.ErrConflict(ctx, "session", "is still open; close it to record its outcome")
		}
		handler := turn.HandlerKind == types.HandlerMember && turn.HandlerMemberID == actor
		if !owner && !handler {
			return apperrors.ErrForbidden(ctx).SetDetail("only the member who handled the session or the tenant owner can edit its outcome")
		}
		if turn.Version != input.ExpectedVersion {
			return apperrors.ErrConflict(ctx, "session", "changed; refresh before retrying")
		}
		previous := turn.Outcome
		turn.Outcome, turn.Note = input.Outcome, input.Note
		turn.Version++
		if err := r.SaveSessionOutcome(ctx, *turn); err != nil {
			return err
		}
		result = turn
		return r.Audit(ctx, tenant, actor, "messaging.turn_outcome_updated", "messaging_turn", id, map[string]any{
			"version": turn.Version, "previous_outcome": previous, "outcome": turn.Outcome, "has_note": turn.Note != "", "close_cause": turn.CloseCause,
		})
	})
	return result, err
}
