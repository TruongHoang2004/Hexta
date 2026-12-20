package service

import (
	"context"
	"errors"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// BotActions is the bot worker's access to the bot action endpoints (infrastructure/botaction): the only way it
// changes a conversation.
type BotActions interface {
	Send(ctx context.Context, tenant, agent, turn string, input types.BotSendInput) (status string, err error)
	Handoff(ctx context.Context, tenant, agent, turn string, expectedVersion int64, reason string) error
}

// Bot action outcomes the worker cannot fix by retrying (the botaction client maps HTTP answers to these).
var (
	ErrBotActionStale   = errors.New("turn version changed")
	ErrBotActionRefused = errors.New("bot action refused")
)

const (
	// BotRuntimeBatch bounds one scan of due AI runs.
	BotRuntimeBatch = 20
	// botActionAttempts bounds retries of a send the API could not take (network, 5xx).
	botActionRetryDelay = 5 * time.Second
	botActionAttempts   = 5
)

// BotRuntimeService is the bot worker (agent conversation migration P8/P9), the only bot runtime since P9b. It consumes
// hexta.agent.events.v1 and, for each customer message on a conversation its inbox's bot holds, decides with the bot's
// decision logic (media → staff, a matching script, otherwise the AI with StartRun and the completion callback /
// sparse poll) and sends the candidate through the bot action endpoint as the bot agent, at the turn version of the
// event; Go applies the review policy and the auto-send gates, and a stale version drops it. It also answers members'
// ask-bot requests (decisions recorded by the conversation service) with a draft for that member. It reads
// conversation state read-only and never writes conversations itself. Redelivered events are deduplicated.
type BotRuntimeService struct {
	store   repository.BotRuntimeStore
	router  *ReplyRouterService
	actions BotActions
	// now overrides the clock (tests); nil uses the decision logic's clock.
	now func() time.Time
}

func (s *BotRuntimeService) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return s.router.now()
}

func NewBotRuntimeService(store repository.BotRuntimeStore, router *ReplyRouterService, actions BotActions) *BotRuntimeService {
	return &BotRuntimeService{store: store, router: router, actions: actions}
}

// decisionJob is the router's view of a decision: its ID is the AI run ID, its basis the turn's at the event.
func decisionJob(d types.BotDecision) types.ReplyProposal {
	return types.ReplyProposal{ID: d.ID, TenantID: d.TenantID, ThreadID: d.ThreadID, TurnID: d.TurnID, TriggerMessageID: d.TriggerMessageID,
		ControlGeneration: d.ControlGeneration, ContextRevision: d.ContextRevision, Status: types.ProposalRouting, Attempts: d.Attempts,
		RequestedBy: d.RequestedBy, BotAgentID: d.BotAgentID}
}

// HandleEvent processes one agent event; everything but a customer message on a bot-held conversation is ignored.
func (s *BotRuntimeService) HandleEvent(ctx context.Context, e agent.AgentEvent) *apperrors.Error {
	if e.EventType != agent.EventMessageCreated || e.Direction != agent.DirectionInbound || e.AssigneeAgentID == nil {
		return nil
	}
	routing, err := s.store.ThreadRouting(ctx, e.TenantID, e.ThreadID)
	if err != nil {
		return err
	}
	turn, err := s.store.Turn(ctx, e.TenantID, e.TurnID)
	if err != nil {
		return err
	}
	if !routing.BotOn() || routing.BotAgentID != *e.AssigneeAgentID {
		// The bot was turned off (or replaced) after this message arrived. If it still holds the turn at this
		// version, it hands the unanswered message to staff (bot_off), as the ingress does for the next message.
		held := turn.HandlingState() == "BOT_ACTIVE" && turn.AssigneeAgentID != nil && *turn.AssigneeAgentID == *e.AssigneeAgentID && turn.Version == e.TurnVersion
		if !held {
			return nil
		}
		now := s.clock()
		decision := types.BotDecision{ID: messagingID(), TenantID: e.TenantID, EventID: e.EventID, TurnID: e.TurnID, ThreadID: e.ThreadID,
			TriggerMessageID: e.MessageID, BotAgentID: *e.AssigneeAgentID, Mode: types.BotDecisionAct, Status: types.BotDecisionDone,
			Route: types.RouteHandoff, Reason: types.HandoffReasonBotOff, Outcome: types.ProposalHandedOff, TurnVersion: e.TurnVersion,
			ControlGeneration: turn.ControlGeneration, ContextRevision: turn.ContextRevision, AvailableAt: now, CreatedAt: now, UpdatedAt: now}
		inserted, err := s.store.InsertBotDecision(ctx, decision)
		if err != nil || !inserted {
			return err
		}
		if handoffErr := s.actions.Handoff(ctx, e.TenantID, *e.AssigneeAgentID, e.TurnID, e.TurnVersion, types.HandoffReasonBotOff); handoffErr != nil {
			decision.Outcome = "refused"
			return s.store.SaveBotDecision(ctx, decision)
		}
		return nil
	}
	message, err := s.store.Message(ctx, e.TenantID, e.MessageID)
	if err != nil {
		return err
	}
	now := s.clock()
	decision := types.BotDecision{ID: messagingID(), TenantID: e.TenantID, EventID: e.EventID, TurnID: e.TurnID, ThreadID: e.ThreadID,
		TriggerMessageID: e.MessageID, BotAgentID: routing.BotAgentID, Mode: types.BotDecisionAct, Status: types.BotDecisionWaiting,
		TurnVersion: e.TurnVersion, ControlGeneration: turn.ControlGeneration, ContextRevision: turn.ContextRevision,
		AvailableAt: now, CreatedAt: now, UpdatedAt: now}
	if turn.ID != e.TurnID || turn.Version != e.TurnVersion || turn.HandlingState() != "BOT_ACTIVE" {
		// The conversation moved on before the bot saw this message (a newer message has its own event).
		decision.Status, decision.Outcome = types.BotDecisionDone, "stale"
		_, err := s.store.InsertBotDecision(ctx, decision)
		return err
	}
	inserted, err := s.store.InsertBotDecision(ctx, decision)
	if err != nil || !inserted {
		return err
	}
	return s.advance(ctx, decision, *message)
}

// advance runs one step of an act-mode decision: decide (StartRun or GetRun for the AI), then wait or act.
func (s *BotRuntimeService) advance(ctx context.Context, d types.BotDecision, message types.MessagingMessage) *apperrors.Error {
	if d.Attempts > 0 {
		// Fence before reading the run: a turn that moved on since the decision began (a newer message, a transfer)
		// drops the work without reading its AI result, as the reply router's control-generation fence did.
		turn, err := s.store.Turn(ctx, d.TenantID, d.TurnID)
		if err != nil {
			return err
		}
		if turn.Version != d.TurnVersion || turn.Lifecycle != types.TurnOpen {
			d.Status, d.Outcome, d.UpdatedAt = types.BotDecisionDone, "stale", s.clock()
			return s.store.SaveBotDecision(ctx, d)
		}
	}
	// The kind of the bot decides how it answers. A decision whose bot no longer takes the inbox's conversations (turned
	// off, replaced, or of a kind the worker does not run) is dropped; the ingress and HandleEvent hand such turns over.
	routing, err := s.store.ThreadRouting(ctx, d.TenantID, d.ThreadID)
	if err != nil {
		return err
	}
	if routing.BotAgentID != d.BotAgentID {
		d.Status, d.Outcome, d.UpdatedAt = types.BotDecisionDone, "stale", s.clock()
		return s.store.SaveBotDecision(ctx, d)
	}
	candidate, wait, err := s.router.decide(ctx, decisionJob(d), message, routing.BotKind)
	if err != nil {
		return err
	}
	now := s.clock()
	d.UpdatedAt = now
	if wait {
		d.Attempts++
		d.AvailableAt = now.Add(s.router.pollDelay(d.Attempts))
		return s.store.SaveBotDecision(ctx, d)
	}
	d.Route, d.ScriptVersionID, d.Reason = candidate.Route, candidate.ScriptVersionID, candidate.Reason
	input := types.BotSendInput{ExpectedVersion: d.TurnVersion, RequestID: d.ID, Route: candidate.Route, Source: candidate.Source,
		ScriptVersionID: candidate.ScriptVersionID, AIRunID: candidate.AIRunID, Text: candidate.Text, Reason: candidate.Reason,
		HandoffReason: candidate.HandoffReason, CitedSourceIDs: candidate.CitedSourceIDs, RequiresReview: candidate.RequiresReview,
		Simulated: candidate.Simulated, Router: candidate.Router, RouterFallbackReason: candidate.RouterFallbackReason,
		RouteProbability: candidate.RouteProbability, Confidence: candidate.Confidence, RequestedBy: d.RequestedBy,
		CustomerIntent: candidate.CustomerIntent, PlaybookHash: candidate.PlaybookHash, RuleIDs: candidate.RuleIDs, Usage: candidate.Usage}
	status, sendErr := s.actions.Send(ctx, d.TenantID, d.BotAgentID, d.TurnID, input)
	switch {
	case sendErr == nil:
		d.Status, d.Outcome = types.BotDecisionDone, status
	case errors.Is(sendErr, ErrBotActionStale):
		d.Status, d.Outcome = types.BotDecisionDone, "stale"
	case errors.Is(sendErr, ErrBotActionRefused):
		// A failing bot ends with staff, never with silence (channel routing plan A5): when the bot still holds the
		// turn at this version, it hands the message over; otherwise the handoff is refused too and changes nothing.
		d.Status, d.Outcome = types.BotDecisionDone, "refused"
		_ = s.actions.Handoff(ctx, d.TenantID, d.BotAgentID, d.TurnID, d.TurnVersion, "ai_error")
	default:
		// The API did not take it (network, 5xx): retry the same idempotent send a few times, then give up to staff.
		d.Attempts++
		if d.Attempts >= s.router.maxAttempts()+botActionAttempts {
			d.Status, d.Outcome = types.BotDecisionDone, "send_failed"
			_ = s.actions.Handoff(ctx, d.TenantID, d.BotAgentID, d.TurnID, d.TurnVersion, "ai_error")
		} else {
			d.AvailableAt = now.Add(botActionRetryDelay)
			// Keep the candidate: the next step decides again from the (stored, idempotent) AI run.
		}
	}
	return s.store.SaveBotDecision(ctx, d)
}

// botClaimLease keeps a claimed decision away from other workers while its step runs outside any transaction.
const botClaimLease = 2 * time.Minute

// RunDue advances due act-mode decisions (AI runs that finished, were woken by the callback or reached a fallback
// poll). A decision is claimed in a short transaction (row lock, then a lease on available_at); its step (AI and HTTP
// calls) runs outside any transaction, so no lock spans network work. A crash leaves it due again after the lease.
func (s *BotRuntimeService) RunDue(ctx context.Context) (int, *apperrors.Error) {
	processed := 0
	for processed < BotRuntimeBatch && ctx.Err() == nil {
		var claimed *types.BotDecision
		err := s.store.Within(ctx, func(r repository.MessagingStore) *apperrors.Error {
			tx := r.(repository.BotRuntimeStore)
			d, err := tx.LockDueBotDecision(ctx, s.clock())
			if err != nil || d == nil {
				return err
			}
			d.AvailableAt = s.clock().Add(botClaimLease)
			claimed = d
			return tx.SaveBotDecision(ctx, *d)
		})
		if err != nil {
			return processed, err
		}
		if claimed == nil {
			break
		}
		message, err := s.store.Message(ctx, claimed.TenantID, claimed.TriggerMessageID)
		if err != nil {
			return processed, err
		}
		if err := s.advance(ctx, *claimed, *message); err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}
