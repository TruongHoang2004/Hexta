package service

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Bot agent actions (agent conversation migration P8a; EPIC-013 R4, design sections 4.6 and 8). A bot acts through the
// action contract with a credential scoped to one tenant and one bot agent; it has no special authority. Go authorizes
// every action here and applies the reply router's decision rules to the bot's candidate (decideJob): the agent's
// review policy, the auto-send gates, script activity and fencing. Nothing a bot sends skips review unless those rules
// allow it.

// authorizeBotAction lets a bot agent act only on its own open bot session (design invariant 1): the thread's agent is
// the caller's agent, that agent is still an enabled bot agent, and the session is an open session of the bot. A
// session a member handles is never written by a bot.
func authorizeBotAction(ctx context.Context, agent string, thread *types.MessagingThread, turn *types.MessagingTurn, routing types.AgentRouting) *apperrors.Error {
	if thread.AgentID != agent || routing.BotAgentID != agent || !turn.BotSession() {
		return apperrors.ErrForbidden(ctx).SetDetail("the bot does not handle this conversation")
	}
	return nil
}

// authorizeBotRequest lets the bot answer a member's ask-bot request (P9b): the request was recorded for this session
// by that member, the caller is still the thread's enabled bot agent, and the session is still the bot's or handled by
// that member. The answer is only ever a draft for review (decideJob's person rules): it is never sent automatically
// and never changes the session, so a member's session is still written by nobody but the member.
func authorizeBotRequest(ctx context.Context, r repository.MessagingStore, agent string, thread *types.MessagingThread, turn *types.MessagingTurn, routing types.AgentRouting, input types.BotSendInput) *apperrors.Error {
	request, err := r.BotDecision(ctx, turn.TenantID, input.RequestID)
	if err != nil {
		return err
	}
	if request == nil || request.RequestedBy != input.RequestedBy || request.TurnID != turn.ID || request.BotAgentID != agent ||
		thread.AgentID != agent || routing.BotAgentID != agent {
		return apperrors.ErrForbidden(ctx).SetDetail("no such bot request")
	}
	if !turn.BotSession() && !turn.HandledBy(input.RequestedBy) {
		return apperrors.ErrForbidden(ctx).SetDetail("the requester no longer handles the conversation")
	}
	return nil
}

// botCandidate turns a bot's untrusted candidate into a router candidate with the router's own sanitization: known
// routes only, bounded visible text, validated citations and reasons, a script answer read from the active script
// version (never the bot's text), and model-written answers always marked for review.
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
		// A bot may ask for review of a script answer (a playbook require_review rule): that only tightens the
		// decision, so it is honored.
		return &types.ReplyCandidate{Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: input.ScriptVersionID, AIRunID: input.AIRunID,
			Text: answer, Reason: safeReason(input.Reason), RequiresReview: input.RequiresReview}, nil
	case types.RouteAnswer, types.RouteClarify:
		if input.Source != types.SourceAI {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("answer and clarify candidates need source ai")
		}
		if !textOK {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("text must be 1–2000 visible characters")
		}
		candidate := &types.ReplyCandidate{Route: input.Route, Source: types.SourceAI, AIRunID: input.AIRunID, Text: text, Reason: safeReason(input.Reason),
			CitedSourceIDs: safeCitations(input.CitedSourceIDs), RequiresReview: input.RequiresReview || input.Route == types.RouteAnswer,
			Router: input.Router, RouterFallbackReason: input.RouterFallbackReason, RouteProbability: input.RouteProbability,
			Confidence: input.Confidence, Simulated: input.Simulated}
		if containsInternalID(text, candidate.CitedSourceIDs) {
			// Owner decision B2: internal identifiers never reach a customer. The AI service removes them; text that
			// still has one waits for staff (the reason fails every auto-send gate) so a person can fix it.
			candidate.RequiresReview, candidate.Reason = true, ReasonInternalIDInText
		}
		return candidate, nil
	default:
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("route must be script, answer, clarify or handoff")
	}
}

var (
	traceHashPattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	traceRuleIDPattern = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
)

// traceHash keeps a well-formed content hash; the trace is a label for the audit log, never an input to a decision.
func traceHash(value string) string {
	if traceHashPattern.MatchString(value) {
		return value
	}
	return ""
}

// traceRuleIDs keeps well-formed, distinct rule IDs (at most 20).
func traceRuleIDs(values []string) []string {
	result := []string{}
	for _, value := range values {
		if traceRuleIDPattern.MatchString(value) && !slices.Contains(result, value) && len(result) < 20 {
			result = append(result, value)
		}
	}
	return result
}

// ReasonInternalIDInText marks a bot candidate whose text shows an internal identifier (owner decision B2).
const ReasonInternalIDInText = "internal_id_in_text"

// ReasonPlaybookReview marks an AI candidate a playbook rule holds for staff review; the candidate never auto-sends.
const ReasonPlaybookReview = "playbook_review"

// internalIDPattern matches citation labels (product:<id>, tool:order:<id>, ...) and UUIDs.
var internalIDPattern = regexp.MustCompile(`\b(?:tool:)?(?:product|document|script|fact|order):[A-Za-z0-9_-]+|\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`)

// containsInternalID reports whether customer text shows a citation label, a UUID or a cited record's own id (8+
// characters, so prices and sizes never match).
func containsInternalID(text string, citations []string) bool {
	if internalIDPattern.MatchString(text) {
		return true
	}
	for _, citation := range citations {
		id := citation[strings.LastIndex(citation, ":")+1:]
		if len(id) >= 8 && strings.Contains(text, id) {
			return true
		}
	}
	return false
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

// BotSend is the bot agent's send action: its candidate for its session's newest customer message at the session
// version it saw. A different version is a turn version conflict (the bot drops its result). The request ID makes it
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
		thread, turn, err := lockedSession(ctx, r, tenant, turnID)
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
		routing, err := r.AgentRouting(ctx, tenant, thread.AgentID)
		if err != nil {
			return err
		}
		// A bot answers the newest customer message of its own session; a member's request is for the thread's newest
		// one, which may have arrived while the thread waited.
		fromSeq := turn.FirstSeq
		if input.RequestedBy != "" {
			if err := authorizeBotRequest(ctx, r, agent, thread, turn, routing, input); err != nil {
				return err
			}
			fromSeq = 1
		} else if err := authorizeBotAction(ctx, agent, thread, turn, routing); err != nil {
			return err
		}
		candidate, err := botCandidate(ctx, r, tenant, input.RequestID, input)
		if err != nil {
			return err
		}
		// The bot's usage report is untrusted: bound it, keep it for statistics only.
		candidate.Usage = input.Usage.Bounded()
		message, err := r.LatestInbound(ctx, tenant, thread.ID, fromSeq)
		if err != nil {
			return err
		}
		if message == nil {
			return apperrors.ErrConflict(ctx, "turn", "has no customer message to answer")
		}
		now := time.Now().UTC()
		job := types.ReplyProposal{
			ID: input.RequestID, TenantID: tenant, ThreadID: turn.ThreadID, TurnID: turn.ID, TriggerMessageID: message.ID,
			ContextRevision: turn.ContextRevision, Status: types.ProposalRouting,
			RequestedBy: input.RequestedBy, BotAgentID: agent, AvailableAt: now, Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		if err := r.InsertRouting(ctx, job); err != nil {
			return err
		}
		if _, err := decideJob(ctx, r, thread, turn, routing, &job, candidate, now); err != nil {
			return err
		}
		// The bot's reading of the customer's intent labels the conversation (owner decision B1); it never changes
		// the decision above or the session version. A session the decision closed keeps the label it had.
		if intent := types.ValidCustomerIntent(input.CustomerIntent); intent != "" && intent != turn.CustomerIntent {
			if err := r.SetTurnCustomerIntent(ctx, tenant, turn.ThreadID, turn.ID, intent); err != nil {
				return err
			}
			turn.CustomerIntent = intent
		}
		result = botSendResult(job, *turn)
		return r.Audit(ctx, tenant, types.BotActorID, "messaging.bot_action_send", "messaging_turn", turnID, map[string]any{
			"bot_agent_id": agent, "proposal_id": job.ID, "status": job.Status, "route": job.Route, "source": job.Source,
			"draft_message_id": job.DraftMessageID, "sent_message_id": job.SentMessageID,
			// Which playbook content and rules shaped the candidate (tenant bot customization P4).
			"playbook_hash": traceHash(input.PlaybookHash), "playbook_rules": traceRuleIDs(input.RuleIDs),
		})
	})
	return result, err
}

// BotHandoff is the bot agent's transfer: it hands its conversation to its agent's team with one of the AI handover
// reasons, at the session version it saw. The bot's session closes (handed_off) and the thread waits for a member.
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
		thread, turn, err := lockedSession(ctx, r, tenant, turnID)
		if err != nil {
			return err
		}
		if err := checkActionTurn(ctx, turn, expectedVersion); err != nil {
			return err
		}
		routing, err := r.AgentRouting(ctx, tenant, thread.AgentID)
		if err != nil {
			return err
		}
		if reason == types.HandoffReasonBotOff {
			// A bot whose agent was disabled gives up the session it still has (P9b): the customer's message would
			// otherwise sit unanswered. Only that bot, only bot_off, only while its agent is no longer enabled.
			if thread.AgentID != agent || !turn.BotSession() || routing.BotAgentID == agent {
				return apperrors.ErrForbidden(ctx).SetDetail("bot_off is only for a bot whose agent is disabled")
			}
		} else if err := authorizeBotAction(ctx, agent, thread, turn, routing); err != nil {
			return err
		}
		if err := botHandoff(ctx, r, thread, turn, reason, map[string]any{"router_reason": "bot_action", "bot_agent_id": agent}, false, time.Now().UTC()); err != nil {
			return err
		}
		result = turn
		return nil
	})
	return result, err
}
