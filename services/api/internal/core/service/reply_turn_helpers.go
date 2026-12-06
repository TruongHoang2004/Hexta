package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// applyHandoff is the single transition to WAITING_STAFF, used by staff handoff and by the reply router. The caller
// bumps the control generation and version and saves the turn.
func applyHandoff(turn *types.MessagingTurn, reason string) {
	turn.AssigneeID = nil
	turn.Control = "sales"
	turn.NeedsHuman = true
	turn.NeedsHumanReason = reason
	turn.ReviewPending = false
}

// routeNewTurn sets a new turn's starting control from its inbox's routing rule (agent conversation migration P4,
// replacing the tenant reply mode). When the inbox's first agent is an active bot the bot handles the turn (with
// review required nothing is sent without a sale). Otherwise the turn waits in the inbox's fallback team queue:
// staff control with needs_human raised and no reason, and no routing job is created. The result is expressed in the
// legacy fields; the turn assignment dual write derives the agent, team and inbox columns from them.
func routeNewTurn(turn *types.MessagingTurn, routing types.InboxRouting) {
	if routing.BotOn() {
		turn.Control, turn.NeedsHuman = "system", false
		return
	}
	// A person bot holds the new turn as its assignee (STAFF_ACTIVE), as if the member had claimed it.
	if routing.PersonMemberID != "" {
		member := routing.PersonMemberID
		turn.Control, turn.NeedsHuman, turn.AssigneeID, turn.LastHandlerID = "sales", false, &member, &member
		return
	}
	turn.Control, turn.NeedsHuman = "sales", true
}

// botHandoff moves a BOT_ACTIVE turn to WAITING_STAFF as the bot: undispatched bot sends are cancelled (before the
// turn row is written, matching the delivery consumer's lock order), the control generation fences every pending
// proposal and in-flight routing job, and the handoff is audited. The caller holds the thread lock.
func botHandoff(ctx context.Context, r repository.MessagingStore, turn *types.MessagingTurn, reason string, detail map[string]any, now time.Time) *apperrors.Error {
	cancelled, err := r.CancelPendingBotSends(ctx, turn.TenantID, turn.ID, now)
	if err != nil {
		return err
	}
	before := turn.HandlingState()
	applyHandoff(turn, reason)
	turn.ControlGeneration++
	turn.Version++
	if err := r.SaveTurn(ctx, *turn, false); err != nil {
		return err
	}
	payload := map[string]any{
		"version": turn.Version, "control_generation": turn.ControlGeneration, "before": before, "after": turn.HandlingState(),
		"reason": reason, "cancelled_bot_sends": cancelled,
	}
	for key, value := range detail {
		payload[key] = value
	}
	return r.Audit(ctx, turn.TenantID, types.BotActorID, "messaging.handoff", "messaging_turn", turn.ID, payload)
}

// botIntake applies the inbox routing rule to a live customer message appended to an existing turn, before the
// caller records the message, bumps the turn and saves it. On a BOT_ACTIVE turn whose inbox no longer routes to an
// active bot (the routing rule changed: the bot was turned off) the turn is transferred to the fallback team queue
// (reason bot_off) instead of being routed; otherwise the message will supersede the turn's live proposal
// (supersedeBotWork), so a proposal waiting for review no longer holds the turn in the waiting queue.
func botIntake(ctx context.Context, r repository.MessagingStore, turn *types.MessagingTurn, now time.Time) *apperrors.Error {
	if turn.HandlingState() != "BOT_ACTIVE" {
		return nil
	}
	routing, err := r.ThreadRouting(ctx, turn.TenantID, turn.ThreadID)
	if err != nil {
		return err
	}
	if !routing.BotOn() {
		return botHandoff(ctx, r, turn, types.HandoffReasonBotOff, map[string]any{"router_reason": types.HandoffReasonBotOff}, now)
	}
	turn.ReviewPending = false
	return nil
}

// errBotOff refuses an action that needs the bot while the conversation's inbox has no active bot (reply mode off).
func errBotOff(ctx context.Context, action string) *apperrors.Error {
	return apperrors.ErrConflict(ctx, "bot", "is off: choose a reply mode in Settings before "+action)
}

// supersedeBotWork closes the bot's live work on a turn when a newer customer message arrives on it while the bot
// handles it (P9b): a pending proposal is superseded and its draft rejected, so nothing answers the older message;
// the bot worker answers the new message from its agent event.
func supersedeBotWork(ctx context.Context, r repository.MessagingStore, turn types.MessagingTurn, now time.Time) *apperrors.Error {
	if turn.HandlingState() != "BOT_ACTIVE" {
		return nil
	}
	return r.SupersedeLiveProposals(ctx, turn.TenantID, turn.ID, now)
}

// requestBot records a member's ask-bot request for the bot worker (P9b): a waiting decision of the inbox's bot for
// the turn's newest customer message. The worker answers with a draft for that member (never an automatic send). It
// is returned as a routing proposal so the desk shows the bot preparing a reply.
func requestBot(ctx context.Context, r repository.MessagingStore, turn types.MessagingTurn, routing types.InboxRouting, message types.MessagingMessage, member string, now time.Time) (*types.ReplyProposal, *apperrors.Error) {
	id := messagingID()
	decision := types.BotDecision{ID: id, TenantID: turn.TenantID, EventID: id, TurnID: turn.ID, ThreadID: turn.ThreadID, TriggerMessageID: message.ID,
		BotAgentID: routing.BotAgentID, RequestedBy: member, Mode: types.BotDecisionAct, Status: types.BotDecisionWaiting,
		TurnVersion: turn.Version, ControlGeneration: turn.ControlGeneration, ContextRevision: turn.ContextRevision,
		AvailableAt: now, CreatedAt: now, UpdatedAt: now}
	if _, err := r.InsertBotDecision(ctx, decision); err != nil {
		return nil, err
	}
	return &types.ReplyProposal{ID: id, TenantID: turn.TenantID, ThreadID: turn.ThreadID, TurnID: turn.ID, TriggerMessageID: message.ID,
		ControlGeneration: turn.ControlGeneration, ContextRevision: turn.ContextRevision, Status: types.ProposalRouting,
		RequestedBy: member, AvailableAt: now, Version: 1, CreatedAt: now, UpdatedAt: now}, nil
}
