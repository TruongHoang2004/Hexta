package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Bot agent actions (agent conversation migration P8a; owner decisions Q2/Q3). A bot acts through the action contract
// with a credential scoped to one tenant and one bot agent; it has no special authority. Go authorizes every action
// here (authorizeBotAction) and applies the reply router's decision rules to the bot's candidate (decideJob): the
// inbox's review policy, the auto-send gates, script activity and fencing. Nothing a bot sends skips review unless
// those rules allow it, and model-written answers always wait for staff unless the AI answer policy passes.

// authorizeBotAction lets a bot agent act only on an open turn it holds: the turn is under bot handling, its stored
// assignee is the caller's agent, and the caller is still the active bot of the conversation's inbox.
func authorizeBotAction(ctx context.Context, agent string, turn *types.MessagingTurn, routing types.InboxRouting) *apperrors.Error {
	if turn.HandlingState() != "BOT_ACTIVE" || turn.AssigneeAgentID == nil || *turn.AssigneeAgentID != agent || routing.BotAgentID != agent {
		return apperrors.ErrForbidden(ctx).SetDetail("the bot does not hold this conversation")
	}
	return nil
}

// botCandidate turns a bot's untrusted candidate into a router candidate with the router's own sanitization: known
// routes only, bounded visible text, validated citations and reasons, a script answer read from the active script
// version (never the bot's text), and model-written answers always marked for review.
// authorizeBotRequest lets the bot answer a member's ask-bot request (P9b): the request was recorded for this turn by
// that member, the caller is still the inbox's active bot, and the turn is still bot-handled or held by that member.
// The answer is drafted for review (decideJob's person rules) and never sent automatically.
func authorizeBotRequest(ctx context.Context, r repository.MessagingStore, agent string, turn *types.MessagingTurn, routing types.InboxRouting, input types.BotSendInput) *apperrors.Error {
	request, err := r.BotDecision(ctx, turn.TenantID, input.RequestID)
	if err != nil {
		return err
	}
	if request == nil || request.RequestedBy != input.RequestedBy || request.TurnID != turn.ID || request.BotAgentID != agent || routing.BotAgentID != agent {
		return apperrors.ErrForbidden(ctx).SetDetail("no such bot request")
	}
	switch turn.HandlingState() {
	case "BOT_ACTIVE":
	case "STAFF_ACTIVE":
		if turn.AssigneeID == nil || *turn.AssigneeID != input.RequestedBy {
			return apperrors.ErrForbidden(ctx).SetDetail("the requester no longer holds the conversation")
		}
	default:
		return apperrors.ErrForbidden(ctx).SetDetail("the conversation waits for staff")
	}
	return nil
}

func botCandidate(ctx context.Context, r repository.MessagingStore, tenant, requestID string, input types.BotSendInput) (*types.ReplyCandidate, *apperrors.Error) {
	text := strings.TrimSpace(input.Text)
	textOK := text != "" && utf8.ValidString(text) && utf8.RuneCountInString(text) <= replyTextLimit
	switch input.Route {
	case types.RouteHandoff:
		reason := "insufficient_information"
		if aiHandoffReasons[input.HandoffReason] {
			reason = input.HandoffReason
		}
		candidate := handoffCandidate(reason, safeReason(input.Reason))
		candidate.AIRunID = input.AIRunID
		return candidate, nil
	case types.RouteScript:
		if input.Source != types.SourceScript || input.ScriptVersionID == "" {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("a script candidate needs source script and script_version_id")
		}
		answer, active, err := r.ScriptVersionAnswer(ctx, tenant, input.ScriptVersionID)
		if err != nil {
			return nil, err
		}
		if !active {
			// The bot read a script that is no longer authorized: hand the message to staff, as the router does.
			return handoffCandidate("insufficient_information", "script_inactive"), nil
		}
		return &types.ReplyCandidate{Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: input.ScriptVersionID, AIRunID: input.AIRunID,
			Text: answer, Reason: safeReason(input.Reason)}, nil
	case types.RouteAnswer, types.RouteClarify:
		if input.Source != types.SourceAI {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("answer and clarify candidates need source ai")
		}
		if !textOK {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("text must be 1–2000 visible characters")
		}
		return &types.ReplyCandidate{Route: input.Route, Source: types.SourceAI, AIRunID: input.AIRunID, Text: text, Reason: safeReason(input.Reason),
			CitedSourceIDs: safeCitations(input.CitedSourceIDs), RequiresReview: input.RequiresReview || input.Route == types.RouteAnswer,
			Router: input.Router, RouterFallbackReason: input.RouterFallbackReason, RouteProbability: input.RouteProbability,
			Confidence: input.Confidence, Simulated: input.Simulated}, nil
	default:
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("route must be script, answer, clarify or handoff")
	}
}

// botWithin runs fn in one transaction for a bot caller of an active tenant (a bot is not a member).
func (s *MessagingCommandService) botWithin(ctx context.Context, tenant, agent string, fn func(repository.MessagingStore) *apperrors.Error) *apperrors.Error {
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	if _, err := uuid.Parse(agent); err != nil {
		return apperrors.ErrUnauthorized(ctx)
	}
	return s.repo.Within(ctx, func(r repository.MessagingStore) *apperrors.Error {
		scope, err := r.Scope(ctx, tenant, types.BotActorID)
		if err != nil {
			return err
		}
		if !scope.Active {
			return apperrors.ErrForbidden(ctx).SetDetail("the workspace is not active")
		}
		return fn(r)
	})
}

func botSendResult(p types.ReplyProposal, turn types.MessagingTurn) *types.BotSendResult {
	return &types.BotSendResult{ProposalID: p.ID, Status: p.Status, DraftMessageID: p.DraftMessageID, SentMessageID: p.SentMessageID, Reason: p.Reason, Turn: turn}
}

// BotSend is the bot agent's send action: its candidate for the turn's newest customer message at the turn version it
// saw. A different version is a turn version conflict (the bot drops its result). The request ID makes it
// idempotent: a retry returns the first outcome.
func (s *MessagingCommandService) BotSend(ctx context.Context, tenant, agent, turnID string, input types.BotSendInput) (*types.BotSendResult, *apperrors.Error) {
	if input.ExpectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	if _, err := uuid.Parse(input.RequestID); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("request_id must be a UUID")
	}
	if _, err := uuid.Parse(turnID); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("valid turn ID required")
	}
	var result *types.BotSendResult
	err := s.botWithin(ctx, tenant, agent, func(r repository.MessagingStore) *apperrors.Error {
		turn, err := messagingLockedTurn(ctx, r, tenant, turnID)
		if err != nil {
			return err
		}
		if previous, err := r.Proposal(ctx, tenant, input.RequestID, false); err == nil {
			if previous.TurnID != turnID {
				return apperrors.ErrConflict(ctx, "request ID", "already used for another conversation")
			}
			result = botSendResult(*previous, *turn)
			return nil
		} else if err.GetHttpStatus() != 404 {
			return err
		}
		if err := checkActionTurn(ctx, turn, input.ExpectedVersion); err != nil {
			return err
		}
		routing, err := r.ThreadRouting(ctx, tenant, turn.ThreadID)
		if err != nil {
			return err
		}
		if input.RequestedBy != "" {
			if err := authorizeBotRequest(ctx, r, agent, turn, routing, input); err != nil {
				return err
			}
		} else if err := authorizeBotAction(ctx, agent, turn, routing); err != nil {
			return err
		}
		candidate, err := botCandidate(ctx, r, tenant, input.RequestID, input)
		if err != nil {
			return err
		}
		message, err := r.LatestInbound(ctx, tenant, turnID)
		if err != nil {
			return err
		}
		if message == nil {
			return apperrors.ErrConflict(ctx, "turn", "has no customer message to answer")
		}
		thread, err := r.Thread(ctx, tenant, turn.ThreadID, false)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		job := types.ReplyProposal{
			ID: input.RequestID, TenantID: tenant, ThreadID: turn.ThreadID, TurnID: turn.ID, TriggerMessageID: message.ID,
			ControlGeneration: turn.ControlGeneration, ContextRevision: turn.ContextRevision, Status: types.ProposalRouting,
			RequestedBy: input.RequestedBy, BotAgentID: agent, AvailableAt: now, Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		if err := r.InsertRouting(ctx, job); err != nil {
			return err
		}
		if _, err := decideJob(ctx, r, *thread, turn, routing, &job, candidate, now); err != nil {
			return err
		}
		result = botSendResult(job, *turn)
		return r.Audit(ctx, tenant, types.BotActorID, "messaging.bot_action_send", "messaging_turn", turnID, map[string]any{
			"bot_agent_id": agent, "proposal_id": job.ID, "status": job.Status, "route": job.Route, "source": job.Source,
			"draft_message_id": job.DraftMessageID, "sent_message_id": job.SentMessageID,
		})
	})
	return result, err
}

// BotHandoff is the bot agent's transfer to the inbox's team queue with one of the AI handoff reasons, at the turn
// version it saw.
func (s *MessagingCommandService) BotHandoff(ctx context.Context, tenant, agent, turnID string, expectedVersion int64, reason string) (*types.MessagingTurn, *apperrors.Error) {
	if expectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	if !aiHandoffReasons[reason] && reason != types.HandoffReasonBotOff {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("reason must be a bot handoff reason")
	}
	if _, err := uuid.Parse(turnID); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("valid turn ID required")
	}
	var result *types.MessagingTurn
	err := s.botWithin(ctx, tenant, agent, func(r repository.MessagingStore) *apperrors.Error {
		turn, err := messagingLockedTurn(ctx, r, tenant, turnID)
		if err != nil {
			return err
		}
		if err := checkActionTurn(ctx, turn, expectedVersion); err != nil {
			return err
		}
		routing, err := r.ThreadRouting(ctx, tenant, turn.ThreadID)
		if err != nil {
			return err
		}
		if reason == types.HandoffReasonBotOff {
			// A bot that is no longer the inbox's active bot gives up a turn it still holds (P9b): the customer's
			// message would otherwise sit unanswered. Only that bot, only bot_off, only while it is no longer active.
			if turn.HandlingState() != "BOT_ACTIVE" || turn.AssigneeAgentID == nil || *turn.AssigneeAgentID != agent || routing.BotAgentID == agent {
				return apperrors.ErrForbidden(ctx).SetDetail("bot_off is only for a bot that no longer serves the inbox")
			}
		} else if err := authorizeBotAction(ctx, agent, turn, routing); err != nil {
			return err
		}
		if err := botHandoff(ctx, r, turn, reason, map[string]any{"router_reason": "bot_action", "bot_agent_id": agent}, time.Now().UTC()); err != nil {
			return err
		}
		result = turn
		return nil
	})
	return result, err
}
