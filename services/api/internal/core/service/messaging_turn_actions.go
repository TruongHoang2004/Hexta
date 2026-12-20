package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// Session actions (EPIC-013 R4, design sections 4.2, 4.5 and 4.6): send and transfer here, close in
// messaging_session_commands.go, the draft actions and ask-bot in messaging_proposal_commands.go, the bot's own
// actions in messaging_bot_actions.go. A session action is addressed by session (the stored turn) and names the
// session version its caller saw. A session has one handler from open to close, so authorization is by handler: the
// member who handles the open session acts on it, the tenant owner may end it, and a bot acts only on its own open bot
// session.

// errTurnVersionConflict is the session action conflict: the expected version is not current. Its data is the
// session as it is now, so the client can refresh without another read.
func errTurnVersionConflict(ctx context.Context, turn types.MessagingTurn) *apperrors.Error {
	err := apperrors.ErrConflict(ctx, "turn", "version changed; refresh before retrying").SetData(turn)
	err.Code = types.TurnVersionConflictCode
	return err
}

// checkActionTurn is the session action freshness check: a stale version is a turn version conflict, a closed session
// a plain conflict.
func checkActionTurn(ctx context.Context, turn *types.MessagingTurn, expected int64) *apperrors.Error {
	if turn.Version != expected {
		return errTurnVersionConflict(ctx, *turn)
	}
	if !turn.Open() {
		return apperrors.ErrConflict(ctx, "turn", "is closed")
	}
	return nil
}

// handoffReasons are the reasons a member may give when releasing a conversation to the team.
var handoffReasons = map[string]bool{
	"customer_requested_staff": true, "insufficient_information": true, "ai_error": true, "business_review": true, types.WaitingStaffHandoff: true,
}

// TransferTurn is the session action transfer: it ends a member's session by handing the conversation on, at the
// expected session version. To the team (release): the session closes (released) and the thread waits for a member of
// its agent's team, with the reason. To the bot: the session closes (returned_to_bot) and a bot session opens (bot
// agent threads only, bot enabled). The handling member or the tenant owner may; a bot's session is not transferred
// by people (a member takes it over with the thread action claim).
func (s *MessagingCommandService) TransferTurn(ctx context.Context, tenant, actor, id string, input types.TurnTransferInput) (*types.MessagingConversation, *apperrors.Error) {
	if input.ExpectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	if input.To != types.TransferToTeam && input.To != types.TransferToBot {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("to must be team or bot")
	}
	if input.Reason != "" && (input.To != types.TransferToTeam || !handoffReasons[input.Reason]) {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("a valid reason is allowed only with to team")
	}
	var result *types.MessagingConversation
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		thread, turn, err := lockedSession(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		if err := checkActionTurn(ctx, turn, input.ExpectedVersion); err != nil {
			return err
		}
		if turn.HandlerKind != types.HandlerMember {
			return apperrors.ErrConflict(ctx, "turn", "is handled by the bot; take the conversation over first")
		}
		if !owner && !turn.HandledBy(actor) {
			return errNotHandler(ctx, "hand it on; the tenant owner may too")
		}
		now := time.Now().UTC()
		if input.To == types.TransferToBot {
			routing, err := r.AgentRouting(ctx, tenant, thread.AgentID)
			if err != nil {
				return err
			}
			if err := returnToBot(ctx, r, conversationCaller{member: actor, owner: owner}, thread, turn, routing, now); err != nil {
				return err
			}
		} else {
			reason := input.Reason
			if reason == "" {
				reason = types.WaitingStaffHandoff
			}
			if _, err := endSession(ctx, r, thread, turn, types.TurnClosure{Cause: types.TurnCloseReleased, ClosedBy: actor, HandoffReason: reason}, false, now); err != nil {
				return err
			}
			if err := r.Audit(ctx, tenant, actor, "messaging.handoff", "messaging_turn", id, map[string]any{
				"version": turn.Version, "thread_id": thread.ID, "thread_version": thread.Version, "before": types.ThreadMember, "after": thread.State,
				"reason": reason, "handler_member_id": turn.HandlerMemberID,
			}); err != nil {
				return err
			}
		}
		current, err := conversationOf(ctx, r, *thread)
		if err != nil {
			return err
		}
		result = &current
		return nil
	})
	return result, err
}

// SendTurnMessage is the session action send: the handling member's real channel reply at the expected session
// version, idempotent by client_message_id.
func (s *MessagingCommandService) SendTurnMessage(ctx context.Context, tenant, actor, id string, input types.TurnSendInput) (*types.MessagingMessage, *apperrors.Error) {
	if input.ExpectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	return s.sendChannel(ctx, tenant, actor, id, types.ChannelSendInput{ClientMessageID: input.ClientMessageID, Text: input.Text,
		Attachments: input.Attachments, ExpectedVersion: input.ExpectedVersion})
}
