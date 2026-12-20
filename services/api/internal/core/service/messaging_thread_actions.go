package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Thread actions (EPIC-013 R4, design sections 4.2, 4.5 and 4.6): claim, assign and return to the bot. They act on a
// thread that may have no session at all (a waiting thread), so they are addressed by thread and fenced by the thread
// version, which advances on every state change. Each ends with a session open for its new handler, and each closes
// the session that was open before through the single closing path (endSession).

// conversationCaller is who acts on a conversation: the member, whether they own the tenant, and whether they are a
// member of the thread agent's team right now (E8: team membership is evaluated at action time).
type conversationCaller struct {
	member string
	owner  bool
	inTeam bool
}

// mayTake reports whether the caller may claim a waiting thread or take a conversation over from the bot (E8).
func (c conversationCaller) mayTake() bool { return c.owner || c.inTeam }

// errThreadVersionConflict is the thread action conflict: the expected version is not current. Its data is the
// conversation as it is now, so the client can refresh without another read.
func errThreadVersionConflict(ctx context.Context, conversation types.MessagingConversation) *apperrors.Error {
	err := apperrors.ErrConflict(ctx, "conversation", "version changed; refresh before retrying").SetData(conversation)
	err.Code = types.ThreadVersionConflictCode
	return err
}

// conversationOf reads a thread's latest session beside it.
func conversationOf(ctx context.Context, r repository.MessagingStore, thread types.MessagingThread) (types.MessagingConversation, *apperrors.Error) {
	turn, err := r.LatestTurn(ctx, thread.TenantID, thread.ID)
	if err != nil {
		return types.MessagingConversation{}, err
	}
	return types.MessagingConversation{Thread: thread, Turn: turn}, nil
}

// threadAction runs fn on a locked thread at the version the caller saw. prepare runs before the thread is locked
// (membership locks come before the thread lock, like the actor's own membership check).
func (s *MessagingCommandService) threadAction(ctx context.Context, tenant, actor, threadID string, expectedVersion int64,
	prepare func(repository.MessagingStore, bool) *apperrors.Error,
	fn func(repository.MessagingStore, conversationCaller, *types.MessagingThread, types.AgentRouting, time.Time) *apperrors.Error) (*types.MessagingConversation, *apperrors.Error) {
	if expectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_thread_version required")
	}
	if _, err := uuid.Parse(threadID); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("valid conversation ID required")
	}
	var result *types.MessagingConversation
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		if prepare != nil {
			if err := prepare(r, owner); err != nil {
				return err
			}
		}
		thread, err := r.Thread(ctx, tenant, threadID, true)
		if err != nil {
			return err
		}
		if thread.Version != expectedVersion {
			current, err := conversationOf(ctx, r, *thread)
			if err != nil {
				return err
			}
			return errThreadVersionConflict(ctx, current)
		}
		routing, err := r.AgentRouting(ctx, tenant, thread.AgentID)
		if err != nil {
			return err
		}
		inTeam, err := r.TeamMember(ctx, tenant, routing.TeamID, actor)
		if err != nil {
			return err
		}
		if err := fn(r, conversationCaller{member: actor, owner: owner, inTeam: inTeam}, thread, routing, time.Now().UTC()); err != nil {
			return err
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

// openMemberSession gives the thread to a member: whatever session is open closes first (the bot's with taken_over,
// another member's with reassigned, only when reassign is allowed) and a session opens for the member. A waiting
// thread just gets its session. An idle thread has nothing to take: the next customer message starts it again (D12).
func openMemberSession(ctx context.Context, r repository.MessagingStore, thread *types.MessagingThread, member, by string, reassign bool, audit string, now time.Time) *apperrors.Error {
	before, previous, cancelled := thread.State, "", 0
	switch thread.State {
	case types.ThreadWaiting:
	case types.ThreadBot, types.ThreadMember:
		turn, err := r.CurrentTurn(ctx, thread.TenantID, thread.ID)
		if err != nil {
			return err
		}
		if turn == nil {
			return apperrors.ErrSystemError(ctx, "conversation state has no open session")
		}
		cause := types.TurnCloseTakenOver
		if thread.State == types.ThreadMember {
			if turn.HandlerMemberID == member {
				return apperrors.ErrConflict(ctx, "conversation", "is already handled by this member")
			}
			if !reassign {
				return apperrors.ErrConflict(ctx, "conversation", "is already handled by another member")
			}
			cause = types.TurnCloseReassigned
		}
		previous = turn.ID
		if cancelled, err = endSession(ctx, r, thread, turn, types.TurnClosure{Cause: cause, ClosedBy: by}, false, now); err != nil {
			return err
		}
	default:
		return apperrors.ErrConflict(ctx, "conversation", "is not active: it starts again with the customer's next message")
	}
	session, err := r.OpenSession(ctx, thread, types.HandlerMember, member, now)
	if err != nil {
		return err
	}
	return r.Audit(ctx, thread.TenantID, by, audit, "messaging_thread", thread.ID, map[string]any{
		"thread_version": thread.Version, "before": before, "after": thread.State, "member_id": member,
		"closed_turn_id": previous, "turn_id": session.ID, "cancelled_bot_sends": cancelled,
	})
}

// ClaimThread is the thread action claim: the caller takes a waiting thread, or takes a conversation over from the
// bot, and gets a session of their own. Only a member of the thread agent's team, or the tenant owner, may (E8).
func (s *MessagingCommandService) ClaimThread(ctx context.Context, tenant, actor, threadID string, expectedVersion int64) (*types.MessagingConversation, *apperrors.Error) {
	return s.threadAction(ctx, tenant, actor, threadID, expectedVersion, nil,
		func(r repository.MessagingStore, caller conversationCaller, thread *types.MessagingThread, _ types.AgentRouting, now time.Time) *apperrors.Error {
			if !caller.mayTake() {
				return apperrors.ErrForbidden(ctx).SetDetail("only a member of this conversation's team or the tenant owner can take it")
			}
			return openMemberSession(ctx, r, thread, caller.member, caller.member, false, "messaging.claim", now)
		})
}

// AssignThread is the thread action assign: the tenant owner gives the conversation to a member of the thread agent's
// team, from waiting, from the bot or from another member.
func (s *MessagingCommandService) AssignThread(ctx context.Context, tenant, actor, threadID string, input types.ThreadAssignInput) (*types.MessagingConversation, *apperrors.Error) {
	if input.MemberID == "" || len(input.MemberID) > 255 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("member_id required")
	}
	return s.threadAction(ctx, tenant, actor, threadID, input.ExpectedVersion,
		func(r repository.MessagingStore, owner bool) *apperrors.Error {
			if !owner {
				return apperrors.ErrForbidden(ctx).SetDetail("tenant owner required")
			}
			// Lock target membership before the thread, consistent with actor membership checks.
			exists, err := r.MemberExists(ctx, tenant, input.MemberID)
			if err != nil {
				return err
			}
			if !exists {
				return apperrors.ErrBadRequest(ctx).SetDetail("member_id must be a current tenant member")
			}
			return nil
		},
		func(r repository.MessagingStore, caller conversationCaller, thread *types.MessagingThread, routing types.AgentRouting, now time.Time) *apperrors.Error {
			inTeam, err := r.TeamMember(ctx, tenant, routing.TeamID, input.MemberID)
			if err != nil {
				return err
			}
			if !inTeam {
				return apperrors.ErrBadRequest(ctx).SetDetail("member_id must be a member of this conversation's team")
			}
			return openMemberSession(ctx, r, thread, input.MemberID, caller.member, true, "messaging.assign", now)
		})
}

// ReturnThreadToBot is the thread action return-to-bot: the conversation goes back to the thread agent's bot. A
// waiting thread has no session to act on, so this is where the tenant owner returns one; the handling member (or the
// owner) may also return a conversation they hold, as with the session action transfer to the bot.
func (s *MessagingCommandService) ReturnThreadToBot(ctx context.Context, tenant, actor, threadID string, expectedVersion int64) (*types.MessagingConversation, *apperrors.Error) {
	return s.threadAction(ctx, tenant, actor, threadID, expectedVersion, nil,
		func(r repository.MessagingStore, caller conversationCaller, thread *types.MessagingThread, routing types.AgentRouting, now time.Time) *apperrors.Error {
			var turn *types.MessagingTurn
			switch thread.State {
			case types.ThreadWaiting:
				if !caller.owner {
					return apperrors.ErrForbidden(ctx).SetDetail("tenant owner required: nobody handles a waiting conversation")
				}
			case types.ThreadMember:
				var err *apperrors.Error
				if turn, err = r.CurrentTurn(ctx, tenant, thread.ID); err != nil {
					return err
				}
				if turn == nil {
					return apperrors.ErrSystemError(ctx, "conversation state has no open session")
				}
				if !caller.owner && !turn.HandledBy(caller.member) {
					return errNotHandler(ctx, "return it to the bot; the tenant owner may too")
				}
			default:
				return apperrors.ErrConflict(ctx, "conversation", "is not waiting for or handled by a member")
			}
			return returnToBot(ctx, r, caller, thread, turn, routing, now)
		})
}

// returnToBot hands a conversation back to the thread agent's bot: the member's session, if one is open, closes
// (returned_to_bot) and a bot session opens. Only a bot agent's thread has a bot, and only while the bot agent is
// enabled: without it nobody would answer. The bot answers the customer's next message.
func returnToBot(ctx context.Context, r repository.MessagingStore, caller conversationCaller, thread *types.MessagingThread, turn *types.MessagingTurn, routing types.AgentRouting, now time.Time) *apperrors.Error {
	if !routing.BotAgent() {
		return apperrors.ErrConflict(ctx, "conversation", "belongs to a team agent: it has no bot to return to")
	}
	if !routing.BotOn() {
		return errBotOff(ctx, "returning the conversation to the bot")
	}
	before, previous := thread.State, ""
	if turn != nil {
		previous = turn.ID
		if _, err := endSession(ctx, r, thread, turn, types.TurnClosure{Cause: types.TurnCloseReturnedToBot, ClosedBy: caller.member}, false, now); err != nil {
			return err
		}
	}
	session, err := r.OpenSession(ctx, thread, types.HandlerBot, "", now)
	if err != nil {
		return err
	}
	return r.Audit(ctx, thread.TenantID, caller.member, "messaging.return-to-bot", "messaging_thread", thread.ID, map[string]any{
		"thread_version": thread.Version, "before": before, "after": thread.State, "bot_agent_id": routing.BotAgentID,
		"closed_turn_id": previous, "turn_id": session.ID,
	})
}
