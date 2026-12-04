package service

import (
	"context"
	"strings"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// lockedProposal loads a proposal of the locked turn; a proposal of another turn is not found.
func lockedProposal(ctx context.Context, r repository.MessagingStore, tenant, turn, id string) (*types.ReplyProposal, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid proposal ID")
	}
	p, err := r.Proposal(ctx, tenant, id, true)
	if err != nil {
		return nil, err
	}
	if p.TurnID != turn {
		return nil, apperrors.ErrNotFound(ctx, "proposal", "not found")
	}
	return p, nil
}

// SendProposal sends a pending bot proposal as-is (empty text) or edited (MVP 5 FR-5.3). Go authorizes it:
//   - the proposal must still be pending and not stale (same control generation, open turn);
//   - on a STAFF_ACTIVE turn only the assigned sale may send;
//   - on a BOT_ACTIVE turn the sender self-claims the unassigned turn atomically with the send, so the only sender
//     is again the assigned sale; the claim bumps the control generation and cancels undispatched bot sends.
//
// Retrying with the same client_message_id replays the original message. It is the legacy wrapper of ApproveDraft.
func (s *MessagingCommandService) SendProposal(ctx context.Context, tenant, actor, turnID, proposalID string, input types.ProposalSendInput) (*types.MessagingMessage, *apperrors.Error) {
	if err := validProposalSend(ctx, &input); err != nil {
		return nil, err
	}
	var result *types.MessagingMessage
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, _ bool) *apperrors.Error {
		turn, err := messagingLockedTurn(ctx, r, tenant, turnID)
		if err != nil {
			return err
		}
		p, err := lockedProposal(ctx, r, tenant, turnID, proposalID)
		if err != nil {
			return err
		}
		result, err = sendLockedProposal(ctx, r, turnCaller{member: actor}, turn, p, input, nil)
		return err
	})
	return result, err
}

func validProposalSend(ctx context.Context, input *types.ProposalSendInput) *apperrors.Error {
	input.Text = strings.TrimSpace(input.Text)
	if input.Text != "" && !messagingText(input.Text, replyTextLimit) {
		return apperrors.ErrBadRequest(ctx).SetDetail("text must be 1–2000 characters")
	}
	if _, err := uuid.Parse(input.ClientMessageID); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("client_message_id must be a UUID")
	}
	return nil
}

// sendLockedProposal sends a pending proposal of the locked turn (SendProposal and ApproveDraft). A replay of the same
// client_message_id is answered first; then, on the draft action, the expected turn version is checked.
func sendLockedProposal(ctx context.Context, r repository.MessagingStore, caller turnCaller, turn *types.MessagingTurn, p *types.ReplyProposal, input types.ProposalSendInput, expectedVersion *int64) (*types.MessagingMessage, *apperrors.Error) {
	actor, turnID := caller.member, turn.ID
	text := input.Text
	if text == "" {
		text = p.Text
	}
	hash := messagingHash(struct{ Actor, Turn, Proposal, Text string }{actor, turnID, p.ID, text})
	old, err := r.MessageByKey(ctx, turn.TenantID, input.ClientMessageID)
	if err != nil {
		return nil, err
	}
	if old != nil {
		if old.RequestHash != hash {
			return nil, apperrors.ErrConflict(ctx, "client message ID", "already used for different input")
		}
		return old, nil
	}
	if expectedVersion != nil {
		if err := checkActionTurn(ctx, turn, *expectedVersion); err != nil {
			return nil, err
		}
	}
	if p.Status != types.ProposalPending {
		return nil, apperrors.ErrConflict(ctx, "proposal", "is no longer pending; refresh the conversation")
	}
	if p.Stale(*turn) {
		return nil, apperrors.ErrConflict(ctx, "proposal", "is stale: conversation control changed after the bot proposed it, so it cannot be sent")
	}
	now := time.Now().UTC()
	claimed, cancelled := false, 0
	switch turn.HandlingState() {
	case "STAFF_ACTIVE":
		if !caller.holds(turn) {
			return nil, apperrors.ErrForbidden(ctx).SetDetail("only the assigned sale can send this proposal")
		}
	case "BOT_ACTIVE":
		if cancelled, err = r.CancelPendingBotSends(ctx, turn.TenantID, turnID, now); err != nil {
			return nil, err
		}
		turn.AssigneeID, turn.Control = &actor, "sales"
		turn.ControlGeneration++
		turn.ReviewPending = false
		claimed = true
	default:
		return nil, apperrors.ErrForbidden(ctx).SetDetail("only the assigned sale can send this proposal")
	}
	thread, err := r.Thread(ctx, turn.TenantID, turn.ThreadID, false)
	if err != nil {
		return nil, err
	}
	message, intentID, reason, err := recordProposalReply(ctx, r, *thread, turn, actor, text, input.ClientMessageID, hash, now)
	if err != nil {
		return nil, err
	}
	if message == nil {
		return nil, apperrors.ErrConflict(ctx, "conversation channel", "is not active; sending is unavailable ("+reason+")")
	}
	edited := text != p.Text
	p.Status, p.DecidedBy, p.SentMessageID, p.Edited = types.ProposalSent, actor, message.ID, &edited
	p.Version++
	p.UpdatedAt = now
	if err := r.SaveProposal(ctx, *p); err != nil {
		return nil, err
	}
	outcome := types.ReviewOutcomeSent
	if edited {
		outcome = types.ReviewOutcomeEdited
	}
	if err := recordReviewExample(ctx, r, *turn, *p, outcome, text, actor, now); err != nil {
		return nil, err
	}
	return message, r.Audit(ctx, turn.TenantID, actor, "messaging.proposal_sent", "messaging_turn", turnID, map[string]any{
		"proposal_id": p.ID, "message_id": message.ID, "intent_id": intentID, "edited": edited,
		"route": p.Route, "source": p.Source, "script_version_id": p.ScriptVersionID, "ai_run_id": p.AIRunID,
		"claimed": claimed, "control_generation": turn.ControlGeneration, "cancelled_bot_sends": cancelled,
		"draft_message_id": p.DraftMessageID,
	})
}

// DiscardProposal drops a pending proposal; nothing is sent. The assigned sale, the owner, or any member while the
// turn is unassigned may discard. Stale proposals can be discarded too. It is the legacy wrapper of RejectDraft.
func (s *MessagingCommandService) DiscardProposal(ctx context.Context, tenant, actor, turnID, proposalID string) (*types.ReplyProposal, *apperrors.Error) {
	var result *types.ReplyProposal
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		turn, err := messagingLockedTurn(ctx, r, tenant, turnID)
		if err != nil {
			return err
		}
		p, err := lockedProposal(ctx, r, tenant, turnID, proposalID)
		if err != nil {
			return err
		}
		if err := discardLockedProposal(ctx, r, turnCaller{member: actor, owner: owner}, turn, p); err != nil {
			return err
		}
		result = p
		return nil
	})
	return result, err
}

// discardLockedProposal discards a pending proposal of the locked turn (DiscardProposal and RejectDraft).
func discardLockedProposal(ctx context.Context, r repository.MessagingStore, caller turnCaller, turn *types.MessagingTurn, p *types.ReplyProposal) *apperrors.Error {
	if !caller.owner && turn.AssigneeID != nil && !caller.holds(turn) {
		return apperrors.ErrForbidden(ctx).SetDetail("only the assigned sale or the tenant owner can discard this proposal")
	}
	if p.Status != types.ProposalPending {
		return apperrors.ErrConflict(ctx, "proposal", "is no longer pending; refresh the conversation")
	}
	now := time.Now().UTC()
	stale := p.Stale(*turn)
	p.Status, p.DecidedBy = types.ProposalDiscarded, caller.member
	p.Version++
	p.UpdatedAt = now
	if err := r.SaveProposal(ctx, *p); err != nil {
		return err
	}
	if !stale {
		// A stale proposal is dropped because control changed, not judged by staff: no example.
		if err := recordReviewExample(ctx, r, *turn, *p, types.ReviewOutcomeDiscarded, "", caller.member, now); err != nil {
			return err
		}
	}
	// The turn holds at most one live proposal, so a current one is the proposal waiting for review: the turn
	// leaves the waiting queue and normal expiry resumes. Control does not change.
	if !stale && turn.ReviewPending {
		turn.ReviewPending = false
		turn.Version++
		if err := r.SaveTurn(ctx, *turn, false); err != nil {
			return err
		}
	}
	return r.Audit(ctx, turn.TenantID, caller.member, "messaging.proposal_discarded", "messaging_turn", turn.ID, map[string]any{
		"proposal_id": p.ID, "stale": stale, "source": p.Source, "script_version_id": p.ScriptVersionID, "ai_run_id": p.AIRunID,
		"draft_message_id": p.DraftMessageID,
	})
}

// RegenerateProposal asks the router for a fresh proposal at the turn's current control generation, answering its
// newest customer message (the Desk "regenerate" action for a stale proposal). It supersedes the turn's live
// proposal. A person-requested proposal is never sent automatically and never moves control. Allowed for any
// member on a BOT_ACTIVE turn and for the assigned sale on a STAFF_ACTIVE turn, and refused while the bot is off.
// It is the legacy wrapper of AskBot.
func (s *MessagingCommandService) RegenerateProposal(ctx context.Context, tenant, actor, turnID string) (*types.ReplyProposal, *apperrors.Error) {
	var result *types.ReplyProposal
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, _ bool) *apperrors.Error {
		turn, err := messagingLockedTurn(ctx, r, tenant, turnID)
		if err != nil {
			return err
		}
		result, err = askBotLocked(ctx, r, turnCaller{member: actor}, turn)
		return err
	})
	return result, err
}

// askBotLocked queues a person's routing request on the locked turn (RegenerateProposal and AskBot).
func askBotLocked(ctx context.Context, r repository.MessagingStore, caller turnCaller, turn *types.MessagingTurn) (*types.ReplyProposal, *apperrors.Error) {
	tenant, turnID := turn.TenantID, turn.ID
	if turn.Lifecycle != types.TurnOpen {
		return nil, apperrors.ErrConflict(ctx, "turn", "is closed")
	}
	switch turn.HandlingState() {
	case "BOT_ACTIVE":
	case "STAFF_ACTIVE":
		if !caller.holds(turn) {
			return nil, apperrors.ErrForbidden(ctx).SetDetail("only the assigned sale can request a new proposal")
		}
	default:
		return nil, apperrors.ErrConflict(ctx, "turn", "is waiting for staff; claim it before requesting a proposal")
	}
	routing, err := r.ThreadRouting(ctx, tenant, turn.ThreadID)
	if err != nil {
		return nil, err
	}
	if !routing.BotOn() {
		return nil, errBotOff(ctx, "requesting a bot proposal")
	}
	message, err := r.LatestInbound(ctx, tenant, turnID)
	if err != nil {
		return nil, err
	}
	if message == nil {
		return nil, apperrors.ErrConflict(ctx, "turn", "has no customer message to answer")
	}
	now := time.Now().UTC()
	// The request supersedes the live proposal, so the turn no longer waits for its review.
	if err := r.SupersedeLiveProposals(ctx, tenant, turnID, now); err != nil {
		return nil, err
	}
	if turn.ReviewPending {
		turn.ReviewPending = false
		turn.Version++
		if err := r.SaveTurn(ctx, *turn, false); err != nil {
			return nil, err
		}
	}
	result, err := requestBot(ctx, r, *turn, routing, *message, caller.member, now)
	if err != nil {
		return nil, err
	}
	return result, r.Audit(ctx, tenant, caller.member, "messaging.proposal_requested", "messaging_turn", turnID, map[string]any{
		"proposal_id": result.ID, "control_generation": turn.ControlGeneration, "trigger_message_id": message.ID,
	})
}

// Draft actions (agent conversation migration P6). A bot draft is reviewed through its proposal, so approve, reject
// and ask-bot keep the proposal rules above (self-claim of a bot-handled turn on approve, owner or assignee reject,
// stale drafts never sendable) and add what the agent actions add: the caller acts as their active human agent (an
// assignee check also needs the stored agent assignee) and names the turn version they saw.

// lockedDraft loads a draft and locks its turn, then its proposal (thread lock order unchanged).
func lockedDraft(ctx context.Context, r repository.MessagingStore, tenant, id string) (*types.MessagingTurn, *types.ReplyProposal, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid draft ID")
	}
	draft, err := r.Message(ctx, tenant, id)
	if err != nil {
		return nil, nil, err
	}
	if draft.Status != types.MessageStatusDraft {
		return nil, nil, apperrors.ErrNotFound(ctx, "draft", "not found")
	}
	turn, err := messagingLockedTurn(ctx, r, tenant, draft.TurnID)
	if err != nil {
		return nil, nil, err
	}
	p, err := r.ProposalByDraft(ctx, tenant, id, true)
	if err != nil {
		return nil, nil, err
	}
	if p.TurnID != turn.ID {
		return nil, nil, apperrors.ErrNotFound(ctx, "draft", "not found")
	}
	return turn, p, nil
}

// ApproveDraft sends a pending draft as-is (empty text) or edited at the expected turn version. Retrying with the same
// client_message_id replays the sent message (also across the legacy proposal send).
func (s *MessagingCommandService) ApproveDraft(ctx context.Context, tenant, actor, id string, input types.DraftApproveInput) (*types.MessagingMessage, *apperrors.Error) {
	if input.ExpectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	send := types.ProposalSendInput{ClientMessageID: input.ClientMessageID, Text: input.Text}
	if err := validProposalSend(ctx, &send); err != nil {
		return nil, err
	}
	var result *types.MessagingMessage
	err := s.agentAction(ctx, tenant, actor, func(r repository.MessagingStore, caller turnCaller) *apperrors.Error {
		turn, p, err := lockedDraft(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		result, err = sendLockedProposal(ctx, r, caller, turn, p, send, &input.ExpectedVersion)
		return err
	})
	return result, err
}

// RejectDraft discards a pending draft at the expected turn version; nothing is sent.
func (s *MessagingCommandService) RejectDraft(ctx context.Context, tenant, actor, id string, expectedVersion int64) (*types.MessagingTurn, *apperrors.Error) {
	if expectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	var result *types.MessagingTurn
	err := s.agentAction(ctx, tenant, actor, func(r repository.MessagingStore, caller turnCaller) *apperrors.Error {
		turn, p, err := lockedDraft(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		if turn.Version != expectedVersion {
			return errTurnVersionConflict(ctx, *turn)
		}
		if err := discardLockedProposal(ctx, r, caller, turn, p); err != nil {
			return err
		}
		result = turn
		return nil
	})
	return result, err
}

// AskBot is the agent action ask_bot (the Desk regenerate): it queues a fresh bot draft for the turn's newest customer
// message at the expected turn version, superseding the live one.
func (s *MessagingCommandService) AskBot(ctx context.Context, tenant, actor, turnID string, expectedVersion int64) (*types.ReplyProposal, *apperrors.Error) {
	if expectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	var result *types.ReplyProposal
	err := s.agentAction(ctx, tenant, actor, func(r repository.MessagingStore, caller turnCaller) *apperrors.Error {
		turn, err := messagingLockedTurn(ctx, r, tenant, turnID)
		if err != nil {
			return err
		}
		if err := checkActionTurn(ctx, turn, expectedVersion); err != nil {
			return err
		}
		result, err = askBotLocked(ctx, r, caller, turn)
		return err
	})
	return result, err
}
