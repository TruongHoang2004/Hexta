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

// Draft actions (agent conversation migration P6; EPIC-013 R4). A bot draft is a draft message holding the candidate
// of one pending proposal; the proposal names the session it was written for, and a draft finds its session through
// it (a message carries no session). Approve and reject are session actions at the session version the reviewer saw:
//
//   - on a bot session (the bot's own answer waits for review) a member of the thread agent's team, or the tenant
//     owner, may decide it. Approving takes the conversation over (E4): the bot's session closes (taken_over), a
//     session opens for the approver and the reply is its first message;
//   - on a member's session (the member asked the bot for a draft) only that member approves; they or the owner reject.
//
// A draft of a session that has closed is stale and can never be sent.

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

// lockedDraft loads a draft, locks the thread of its proposal's session, then locks the proposal (thread lock order
// unchanged).
func lockedDraft(ctx context.Context, r repository.MessagingStore, tenant, id string) (*types.MessagingThread, *types.MessagingTurn, *types.ReplyProposal, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil, nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid draft ID")
	}
	draft, err := r.Message(ctx, tenant, id)
	if err != nil {
		return nil, nil, nil, err
	}
	if draft.Status != types.MessageStatusDraft {
		return nil, nil, nil, apperrors.ErrNotFound(ctx, "draft", "not found")
	}
	// The draft finds its session through its proposal; the session is read before the thread is locked.
	unlocked, err := r.ProposalByDraft(ctx, tenant, id, false)
	if err != nil {
		return nil, nil, nil, err
	}
	thread, turn, err := lockedSession(ctx, r, tenant, unlocked.TurnID)
	if err != nil {
		return nil, nil, nil, err
	}
	p, err := r.ProposalByDraft(ctx, tenant, id, true)
	if err != nil {
		return nil, nil, nil, err
	}
	if p.TurnID != turn.ID || draft.ThreadID != thread.ID {
		return nil, nil, nil, apperrors.ErrNotFound(ctx, "draft", "not found")
	}
	return thread, turn, p, nil
}

// teamCaller resolves who acts on a thread: the member, whether they own the tenant and whether they are in the thread
// agent's team now.
func teamCaller(ctx context.Context, r repository.MessagingStore, thread types.MessagingThread, actor string, owner bool) (conversationCaller, types.AgentRouting, *apperrors.Error) {
	routing, err := r.AgentRouting(ctx, thread.TenantID, thread.AgentID)
	if err != nil {
		return conversationCaller{}, routing, err
	}
	inTeam, err := r.TeamMember(ctx, thread.TenantID, routing.TeamID, actor)
	if err != nil {
		return conversationCaller{}, routing, err
	}
	return conversationCaller{member: actor, owner: owner, inTeam: inTeam}, routing, nil
}

// sendLockedProposal sends a pending proposal of a locked session as the caller. A replay of the same
// client_message_id is answered first; then the expected session version is checked. It returns the sent message and
// the session it was sent in: the approver's new session after a takeover, else the member's own.
func sendLockedProposal(ctx context.Context, r repository.MessagingStore, caller conversationCaller, thread *types.MessagingThread, turn *types.MessagingTurn, p *types.ReplyProposal, input types.ProposalSendInput, expectedVersion int64) (*types.MessagingMessage, *types.MessagingTurn, *apperrors.Error) {
	actor := caller.member
	text := input.Text
	if text == "" {
		text = p.Text
	}
	// The hash names the proposal's session, which stays the same when the approval opens a new one.
	hash := messagingHash(struct{ Actor, Turn, Proposal, Text string }{actor, p.TurnID, p.ID, text})
	old, err := r.MessageByKey(ctx, turn.TenantID, input.ClientMessageID)
	if err != nil {
		return nil, nil, err
	}
	if old != nil {
		if old.RequestHash != hash {
			return nil, nil, apperrors.ErrConflict(ctx, "client message ID", "already used for different input")
		}
		current, err := r.LatestTurn(ctx, thread.TenantID, thread.ID)
		if err != nil {
			return nil, nil, err
		}
		return old, current, nil
	}
	if err := checkActionTurn(ctx, turn, expectedVersion); err != nil {
		return nil, nil, err
	}
	if p.Status != types.ProposalPending {
		return nil, nil, apperrors.ErrConflict(ctx, "proposal", "is no longer pending; refresh the conversation")
	}
	if p.Stale(*turn) {
		return nil, nil, apperrors.ErrConflict(ctx, "proposal", "is stale: its session ended after the bot proposed it, so it cannot be sent")
	}
	now := time.Now().UTC()
	tookOver, cancelled, botSession := false, 0, turn.ID
	switch {
	case turn.HandlerKind == types.HandlerMember:
		if !turn.HandledBy(actor) {
			return nil, nil, errNotHandler(ctx, "send this draft")
		}
	case caller.mayTake():
		// Approving the bot's draft takes the conversation over (E4): the bot's session ends, the approver's begins
		// and the reply is its first message. The proposal is kept: it is the one being sent.
		if cancelled, err = endSession(ctx, r, thread, turn, types.TurnClosure{Cause: types.TurnCloseTakenOver, ClosedBy: actor}, true, now); err != nil {
			return nil, nil, err
		}
		if turn, err = r.OpenSession(ctx, thread, types.HandlerMember, actor, now); err != nil {
			return nil, nil, err
		}
		tookOver = true
	default:
		return nil, nil, apperrors.ErrForbidden(ctx).SetDetail("only a member of this conversation's team or the tenant owner can approve the bot's draft")
	}
	message, intentID, reason, err := recordProposalReply(ctx, r, thread, turn, actor, text, input.ClientMessageID, hash, now)
	if err != nil {
		return nil, nil, err
	}
	if message == nil {
		return nil, nil, apperrors.ErrConflict(ctx, "conversation channel", "is not active; sending is unavailable ("+reason+")")
	}
	edited := text != p.Text
	p.Status, p.DecidedBy, p.SentMessageID, p.Edited = types.ProposalSent, actor, message.ID, &edited
	p.Version++
	p.UpdatedAt = now
	if err := r.SaveProposal(ctx, *p); err != nil {
		return nil, nil, err
	}
	outcome := types.ReviewOutcomeSent
	if edited {
		outcome = types.ReviewOutcomeEdited
	}
	if err := recordReviewExample(ctx, r, *turn, *p, outcome, text, actor, now); err != nil {
		return nil, nil, err
	}
	return message, turn, r.Audit(ctx, turn.TenantID, actor, "messaging.proposal_sent", "messaging_turn", turn.ID, map[string]any{
		"proposal_id": p.ID, "message_id": message.ID, "intent_id": intentID, "edited": edited,
		"route": p.Route, "source": p.Source, "script_version_id": p.ScriptVersionID, "ai_run_id": p.AIRunID,
		"took_over": tookOver, "bot_turn_id": botSession, "cancelled_bot_sends": cancelled, "draft_message_id": p.DraftMessageID,
	})
}

// discardLockedProposal discards a pending proposal of a locked session; nothing is sent.
func discardLockedProposal(ctx context.Context, r repository.MessagingStore, caller conversationCaller, turn *types.MessagingTurn, p *types.ReplyProposal) *apperrors.Error {
	allowed := caller.owner || turn.HandledBy(caller.member) || (turn.HandlerKind == types.HandlerBot && caller.inTeam)
	if !allowed {
		return apperrors.ErrForbidden(ctx).SetDetail("only the member who handles this conversation, a member of its team while the bot handles it, or the tenant owner can reject this draft")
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
		// A stale proposal is dropped because its session ended, not judged by staff: no example.
		if err := recordReviewExample(ctx, r, *turn, *p, types.ReviewOutcomeDiscarded, "", caller.member, now); err != nil {
			return err
		}
	}
	// The session holds at most one live proposal, so a current one is the proposal waiting for review: the bot
	// session no longer waits for review and normal expiry resumes. The handler does not change.
	if !stale && turn.ReviewPending {
		turn.ReviewPending = false
		turn.Version++
		if err := r.SaveTurn(ctx, *turn); err != nil {
			return err
		}
	}
	return r.Audit(ctx, turn.TenantID, caller.member, "messaging.proposal_discarded", "messaging_turn", turn.ID, map[string]any{
		"proposal_id": p.ID, "stale": stale, "source": p.Source, "script_version_id": p.ScriptVersionID, "ai_run_id": p.AIRunID,
		"draft_message_id": p.DraftMessageID,
	})
}

// askBotLocked queues a member's request for a bot draft on a locked open session of a bot agent's thread: a member of
// the agent's team (or the owner) on a bot session, the handling member on their own session. The draft answers the
// thread's newest customer message, which may have arrived before the session opened (while the thread waited). A
// requested draft is never sent automatically and never changes who handles the conversation.
func askBotLocked(ctx context.Context, r repository.MessagingStore, caller conversationCaller, routing types.AgentRouting, thread *types.MessagingThread, turn *types.MessagingTurn) (*types.ReplyProposal, *apperrors.Error) {
	tenant := turn.TenantID
	if turn.HandlerKind == types.HandlerBot {
		if !caller.mayTake() {
			return nil, apperrors.ErrForbidden(ctx).SetDetail("only a member of this conversation's team or the tenant owner can ask the bot")
		}
	} else if !turn.HandledBy(caller.member) {
		return nil, errNotHandler(ctx, "ask the bot for a draft")
	}
	if !routing.BotAgent() {
		return nil, apperrors.ErrConflict(ctx, "conversation", "belongs to a team agent: it has no bot to ask")
	}
	if !routing.BotOn() {
		return nil, errBotOff(ctx, "requesting a bot proposal")
	}
	message, err := r.LatestInbound(ctx, tenant, thread.ID, 1)
	if err != nil {
		return nil, err
	}
	if message == nil {
		return nil, apperrors.ErrConflict(ctx, "turn", "has no customer message to answer")
	}
	now := time.Now().UTC()
	// The request supersedes the live proposal, so the session no longer waits for its review.
	if err := r.SupersedeLiveProposals(ctx, tenant, turn.ID, now); err != nil {
		return nil, err
	}
	if turn.ReviewPending {
		turn.ReviewPending = false
		turn.Version++
		if err := r.SaveTurn(ctx, *turn); err != nil {
			return nil, err
		}
	}
	result, err := requestBot(ctx, r, *turn, routing, *message, caller.member, now)
	if err != nil {
		return nil, err
	}
	return result, r.Audit(ctx, tenant, caller.member, "messaging.proposal_requested", "messaging_turn", turn.ID, map[string]any{
		"proposal_id": result.ID, "handler_kind": turn.HandlerKind, "trigger_message_id": message.ID,
	})
}

// ApproveDraft sends a pending draft as-is (empty text) or edited at the expected session version. Retrying with the
// same client_message_id replays the sent message. The result names the session the reply was sent in: the approver's
// new session when the approval took the conversation over from the bot.
func (s *MessagingCommandService) ApproveDraft(ctx context.Context, tenant, actor, id string, input types.DraftApproveInput) (*types.DraftApproval, *apperrors.Error) {
	if input.ExpectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	send := types.ProposalSendInput{ClientMessageID: input.ClientMessageID, Text: input.Text}
	if err := validProposalSend(ctx, &send); err != nil {
		return nil, err
	}
	var result *types.DraftApproval
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		thread, turn, p, err := lockedDraft(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		caller, _, err := teamCaller(ctx, r, *thread, actor, owner)
		if err != nil {
			return err
		}
		message, session, err := sendLockedProposal(ctx, r, caller, thread, turn, p, send, input.ExpectedVersion)
		if err != nil {
			return err
		}
		result = &types.DraftApproval{Message: *message, Thread: *thread}
		if session != nil {
			result.Turn = *session
		}
		return nil
	})
	return result, err
}

// RejectDraft discards a pending draft at the expected session version; nothing is sent.
func (s *MessagingCommandService) RejectDraft(ctx context.Context, tenant, actor, id string, expectedVersion int64) (*types.MessagingTurn, *apperrors.Error) {
	if expectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	var result *types.MessagingTurn
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		thread, turn, p, err := lockedDraft(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		if turn.Version != expectedVersion {
			return errTurnVersionConflict(ctx, *turn)
		}
		caller, _, err := teamCaller(ctx, r, *thread, actor, owner)
		if err != nil {
			return err
		}
		if err := discardLockedProposal(ctx, r, caller, turn, p); err != nil {
			return err
		}
		result = turn
		return nil
	})
	return result, err
}

// AskBot is the session action ask-bot (the Desk regenerate): it queues a fresh bot draft for the thread's newest
// customer message at the expected session version, superseding the live one.
func (s *MessagingCommandService) AskBot(ctx context.Context, tenant, actor, turnID string, expectedVersion int64) (*types.ReplyProposal, *apperrors.Error) {
	if expectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	var result *types.ReplyProposal
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		thread, turn, err := lockedSession(ctx, r, tenant, turnID)
		if err != nil {
			return err
		}
		if err := checkActionTurn(ctx, turn, expectedVersion); err != nil {
			return err
		}
		caller, routing, err := teamCaller(ctx, r, *thread, actor, owner)
		if err != nil {
			return err
		}
		result, err = askBotLocked(ctx, r, caller, routing, thread, turn)
		return err
	})
	return result, err
}
