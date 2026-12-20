package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// Session lifecycle shared by every conversation command (EPIC-013 R4, design sections 4.1 and 4.2). A session has one
// handler from open to close, so a conversation changes hands by closing one session and opening the next; nothing
// changes hands in place. The repository has the single opening helper (OpenSession), the single closing write
// (CloseTurn) and the single waiting write (SetThreadWaiting), each of which moves the thread's state with the
// session. The helpers here add what every close needs around that write.

// lockedSession locks the thread of a session (the shared gate of every conversation writer) and returns the thread
// and the session as they are under that lock.
func lockedSession(ctx context.Context, r repository.MessagingStore, tenant, id string) (*types.MessagingThread, *types.MessagingTurn, *apperrors.Error) {
	turn, err := r.Turn(ctx, tenant, id)
	if err != nil {
		return nil, nil, err
	}
	thread, err := r.Thread(ctx, tenant, turn.ThreadID, true)
	if err != nil {
		return nil, nil, err
	}
	if turn, err = r.Turn(ctx, tenant, id); err != nil {
		return nil, nil, err
	}
	return thread, turn, nil
}

// endSession closes an open session. A bot session's sends that were not dispatched yet are cancelled first (the
// bot stops talking the moment its session ends), and so are a member's when the member closes the conversation; a
// member's replies in flight survive a release, reassignment or return to the bot. Lock order matches every messaging
// writer: thread (held by the caller), outbound intents, then the session. The session's live proposal is superseded
// and its draft rejected, unless keepProposal: the caller decides that proposal itself (the bot's own decision being
// recorded, or the draft whose approval takes the conversation over). It reports how many sends were cancelled.
func endSession(ctx context.Context, r repository.MessagingStore, thread *types.MessagingThread, turn *types.MessagingTurn, closure types.TurnClosure, keepProposal bool, now time.Time) (int, *apperrors.Error) {
	cancelled := 0
	if turn.HandlerKind == types.HandlerBot || closure.Cause == types.TurnCloseManual {
		var err *apperrors.Error
		if cancelled, err = r.CancelUndispatchedSends(ctx, *turn, now); err != nil {
			return 0, err
		}
	}
	if !keepProposal {
		if err := r.SupersedeLiveProposals(ctx, turn.TenantID, turn.ID, now); err != nil {
			return 0, err
		}
	}
	ok, err := r.CloseTurn(ctx, thread, turn, closure, now)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, apperrors.ErrConflict(ctx, "session", "changed; refresh before retrying")
	}
	return cancelled, nil
}

// botHandoff ends a bot session by handing the conversation to the agent's team: the session closes (handed_off)
// with the reason, the thread waits with the same reason, and the handover is audited. This is how a bot that cannot
// act never leaves a conversation in silence (design invariant 2). The caller holds the thread lock.
func botHandoff(ctx context.Context, r repository.MessagingStore, thread *types.MessagingThread, turn *types.MessagingTurn, reason string, detail map[string]any, keepProposal bool, now time.Time) *apperrors.Error {
	cancelled, err := endSession(ctx, r, thread, turn, types.TurnClosure{Cause: types.TurnCloseHandedOff, HandoffReason: reason}, keepProposal, now)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"version": turn.Version, "thread_id": thread.ID, "thread_version": thread.Version, "before": types.ThreadBot, "after": thread.State,
		"reason": reason, "cancelled_bot_sends": cancelled,
	}
	for key, value := range detail {
		payload[key] = value
	}
	return r.Audit(ctx, turn.TenantID, types.BotActorID, "messaging.handoff", "messaging_turn", turn.ID, payload)
}

// placeInbound applies a customer message to its thread (design section 4.2), before the caller stores the message:
//
//   - an idle thread starts again (D12): a bot session when the thread's agent is an enabled bot agent, else the
//     thread waits for the agent's team (new_conversation for a team agent, bot_off for a disabled bot agent) and no
//     session opens;
//   - a thread with an open session appends: the session's context revision and version advance. On a bot session
//     whose agent is no longer an enabled bot agent the bot hands over instead (bot_off), and the message then belongs
//     to no session; a newer customer message supersedes the bot's pending answer;
//   - a waiting thread and a delayed or replayed message (history) change nothing.
//
// It returns the placement. sourceAt is the message's source event time.
func placeInbound(ctx context.Context, r repository.MessagingStore, thread *types.MessagingThread, sourceAt, now time.Time) (string, *apperrors.Error) {
	routing, err := r.AgentRouting(ctx, thread.TenantID, thread.AgentID)
	if err != nil {
		return "", err
	}
	var latest *types.MessagingTurn
	if thread.State == types.ThreadIdle {
		if latest, err = r.LatestTurn(ctx, thread.TenantID, thread.ID); err != nil {
			return "", err
		}
	}
	placement := types.InboundPlacement(*thread, latest, sourceAt, now, types.InactivityWindow(routing.InactivityMinutes))
	switch placement {
	case types.InboundStart:
		if routing.BotOn() {
			_, err := r.OpenSession(ctx, thread, types.HandlerBot, "", sourceAt)
			return placement, err
		}
		reason := types.WaitingNewConversation
		if routing.BotAgent() {
			reason = types.HandoffReasonBotOff
		}
		return placement, r.SetThreadWaiting(ctx, thread, reason, now)
	case types.InboundAppend:
		turn, err := r.CurrentTurn(ctx, thread.TenantID, thread.ID)
		if err != nil {
			return "", err
		}
		if turn == nil {
			return "", apperrors.ErrSystemError(ctx, "conversation state has no open session")
		}
		bot := turn.HandlerKind == types.HandlerBot
		if bot && !routing.BotOn() {
			// The owner disabled the bot after it took the conversation: the customer's message would otherwise sit
			// with a bot that no longer answers.
			return types.InboundWaiting, botHandoff(ctx, r, thread, turn, types.HandoffReasonBotOff, map[string]any{"router_reason": types.HandoffReasonBotOff}, false, now)
		}
		if bot {
			// The message supersedes the bot's live proposal, so no draft waits for review any more; the bot worker
			// answers the new message from its agent event.
			turn.ReviewPending = false
			if err := r.SupersedeLiveProposals(ctx, turn.TenantID, turn.ID, now); err != nil {
				return "", err
			}
		}
		turn.Version++
		turn.ContextRevision++
		if sourceAt.After(turn.LastActivityAt) {
			turn.LastActivityAt = sourceAt
		}
		return placement, r.SaveTurn(ctx, *turn)
	}
	return placement, nil
}

// errBotOff refuses an action that needs the bot while the conversation's agent is not an enabled bot agent.
func errBotOff(ctx context.Context, action string) *apperrors.Error {
	return apperrors.ErrConflict(ctx, "bot", "is off: enable the conversation's bot agent in Settings before "+action)
}

// requestBot records a member's ask-bot request for the bot worker (P9b): a waiting decision of the agent's bot for
// the session's newest customer message. The worker answers with a draft for that member (never an automatic send).
// It is returned as a routing proposal so the desk shows the bot preparing a reply.
func requestBot(ctx context.Context, r repository.MessagingStore, turn types.MessagingTurn, routing types.AgentRouting, message types.MessagingMessage, member string, now time.Time) (*types.ReplyProposal, *apperrors.Error) {
	id := messagingID()
	decision := types.BotDecision{ID: id, TenantID: turn.TenantID, EventID: id, TurnID: turn.ID, ThreadID: turn.ThreadID, TriggerMessageID: message.ID,
		BotAgentID: routing.BotAgentID, RequestedBy: member, Mode: types.BotDecisionAct, Status: types.BotDecisionWaiting,
		TurnVersion: turn.Version, ContextRevision: turn.ContextRevision, AvailableAt: now, CreatedAt: now, UpdatedAt: now}
	if _, err := r.InsertBotDecision(ctx, decision); err != nil {
		return nil, err
	}
	return &types.ReplyProposal{ID: id, TenantID: turn.TenantID, ThreadID: turn.ThreadID, TurnID: turn.ID, TriggerMessageID: message.ID,
		ContextRevision: turn.ContextRevision, Status: types.ProposalRouting,
		RequestedBy: member, AvailableAt: now, Version: 1, CreatedAt: now, UpdatedAt: now}, nil
}
