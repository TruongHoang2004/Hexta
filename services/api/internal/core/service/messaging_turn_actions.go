package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Agent actions (agent conversation migration P5, human agents first). One contract (send, transfer, resolve)
// authorized in one place (authorizeTurnAction) and guarded by the turn version. The legacy turn commands (claim,
// assign, handoff, return-to-bot, resolve) and the channel send are thin wrappers over the same transitions: they act
// without an agent and keep their original checks, ordering and errors. Every assignment change is written by
// SaveTurn, so the turn assignment dual write (P3) and the agent events (P7) follow every action. control_generation
// still fences bot work.

// turnCaller is who acts on a turn: the member, whether they own the tenant and, on the agent action endpoints, their
// active human agent. Legacy routes act without an agent.
type turnCaller struct {
	member string
	owner  bool
	agent  *types.Agent
}

// holds reports whether the caller is the turn's assignee. For an agent caller the stored agent-model assignee must
// be the caller's agent as well, so a turn whose dual-written assignment drifted fails closed.
func (c turnCaller) holds(turn *types.MessagingTurn) bool {
	if turn.AssigneeID == nil || *turn.AssigneeID != c.member {
		return false
	}
	return c.agent == nil || (turn.AssigneeAgentID != nil && *turn.AssigneeAgentID == c.agent.ID)
}

// transferKind is how a transfer changes the turn's assignment.
type transferKind string

const (
	// transferClaim: the caller takes the turn (legacy claim).
	transferClaim transferKind = "claim"
	// transferMember: to another member's agent (legacy assign; on the action also by the current assignee).
	transferMember transferKind = "assign"
	// transferUnassign: owner returns the turn to the team queue keeping its reason (legacy assign without assignee).
	transferUnassign transferKind = "unassign"
	// transferTeam: to the team queue with a handoff reason (legacy handoff).
	transferTeam transferKind = "handoff"
	// transferBot: to the inbox's bot agent (legacy return-to-bot).
	transferBot transferKind = "return-to-bot"
)

// turnAction is one action on a locked, current turn: resolve, or a transfer to target.
type turnAction struct {
	resolve bool
	target  transferTarget
}

type transferTarget struct {
	kind   transferKind
	member *string
	reason string
	// toAgentID and toTeamID are the agent action's requested target, checked against the thread's agent and audited.
	toAgentID, toTeamID string
}

// auditName keeps the legacy audit action names for every path.
func (a turnAction) auditName() string {
	switch {
	case a.resolve:
		return "resolve"
	case a.target.kind == transferUnassign:
		return string(transferMember)
	default:
		return string(a.target.kind)
	}
}

const (
	turnActionSend     = "send"
	turnActionResolve  = "resolve"
	turnActionTransfer = "transfer"
)

// authorizeTurnAction is the single authorization point of the turn actions and of the legacy commands that wrap
// them. The caller is an active member of the tenant (checked in the same transaction) and turn is locked and
// current. Send and resolve need the caller to hold the turn under staff control; a transfer needs, by kind: claim
// any member (taking a turn someone else holds is a state conflict), another member the owner or (agent action) the
// assignee, the team queue the assignee or owner when someone holds the turn, the bot the assignee or owner.
func authorizeTurnAction(ctx context.Context, caller turnCaller, turn *types.MessagingTurn, action string, target transferTarget) *apperrors.Error {
	switch action {
	case turnActionSend:
		if !caller.holds(turn) || turn.HandlingState() != "STAFF_ACTIVE" {
			return apperrors.ErrForbidden(ctx).SetDetail("only the assigned sale under sales control may reply")
		}
	case turnActionResolve:
		if !caller.holds(turn) || turn.HandlingState() != "STAFF_ACTIVE" {
			return apperrors.ErrForbidden(ctx).SetDetail("only the assigned sale can resolve needs-human")
		}
	case turnActionTransfer:
		switch target.kind {
		case transferClaim:
		case transferMember, transferUnassign:
			assigneeHandover := target.kind == transferMember && caller.agent != nil && caller.holds(turn)
			if !caller.owner && !assigneeHandover {
				return apperrors.ErrForbidden(ctx).SetDetail("tenant owner or current assignee required")
			}
		case transferTeam:
			if turn.AssigneeID != nil && !caller.holds(turn) && !caller.owner {
				return apperrors.ErrForbidden(ctx).SetDetail("current assignee or tenant owner required")
			}
		case transferBot:
			if !caller.owner && !caller.holds(turn) {
				return apperrors.ErrForbidden(ctx).SetDetail("current assignee or tenant owner required")
			}
		default:
			return apperrors.ErrBadRequest(ctx).SetDetail("unsupported conversation command")
		}
	default:
		return apperrors.ErrBadRequest(ctx).SetDetail("unsupported conversation command")
	}
	return nil
}

// errTurnVersionConflict is the agent action conflict: the expected version is not current. Its data is the turn as
// it is now, so the client can refresh without another read.
func errTurnVersionConflict(ctx context.Context, turn types.MessagingTurn) *apperrors.Error {
	err := apperrors.ErrConflict(ctx, "turn", "version changed; refresh before retrying").SetData(turn)
	err.Code = types.TurnVersionConflictCode
	return err
}

// checkActionTurn is the agent action freshness check: a stale version is a turn version conflict, a closed turn a
// plain conflict.
func checkActionTurn(ctx context.Context, turn *types.MessagingTurn, expected int64) *apperrors.Error {
	if turn.Version != expected {
		return errTurnVersionConflict(ctx, *turn)
	}
	if turn.Lifecycle != types.TurnOpen {
		return apperrors.ErrConflict(ctx, "turn", "is closed")
	}
	return nil
}

// agentAction runs fn in one transaction as the caller's active human agent, after the membership check.
func (s *MessagingCommandService) agentAction(ctx context.Context, tenant, actor string, fn func(repository.MessagingStore, turnCaller) *apperrors.Error) *apperrors.Error {
	return s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		agent, err := r.MemberAgent(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if agent == nil || agent.Status != types.AgentStatusActive {
			return apperrors.ErrForbidden(ctx).SetDetail("an active human agent is required")
		}
		return fn(r, turnCaller{member: actor, owner: owner, agent: agent})
	})
}

// applyTurnAction applies a transfer or resolve to a locked turn that passed the freshness check, then bumps the
// version, saves the turn (the single assignment writer) and audits, all in the caller's transaction.
func applyTurnAction(ctx context.Context, r repository.MessagingStore, caller turnCaller, turn *types.MessagingTurn, action turnAction) *apperrors.Error {
	name := turnActionTransfer
	if action.resolve {
		name = turnActionResolve
	}
	if err := authorizeTurnAction(ctx, caller, turn, name, action.target); err != nil {
		return err
	}
	tenant, id := turn.TenantID, turn.ID
	before := *turn
	// Control-changing actions fence stale AI/output by bumping the control generation; resolve does not change
	// control.
	fence := true
	if action.resolve {
		if !turn.NeedsHuman {
			return apperrors.ErrConflict(ctx, "turn", "does not need a person")
		}
		// Resolving restarts the inactivity window but keeps staff control; nothing returns to the bot.
		turn.NeedsHuman = false
		turn.NeedsHumanReason = ""
		if now := time.Now().UTC(); now.After(turn.LastActivityAt) {
			turn.LastActivityAt = now
		}
		fence = false
	} else {
		target := action.target
		switch target.kind {
		case transferTeam:
			if turn.HandlingState() == "WAITING_STAFF" {
				return apperrors.ErrConflict(ctx, "turn", "already waiting for staff")
			}
			// A team transfer goes to the team of the conversation's agent (EPIC-013 R3; before, always the default
			// team). The legacy handoff names no team.
			if target.toTeamID != "" {
				routing, err := r.ThreadRouting(ctx, tenant, turn.ThreadID)
				if err != nil {
					return err
				}
				if routing.TeamID == "" || routing.TeamID != target.toTeamID {
					return apperrors.ErrBadRequest(ctx).SetDetail("to_team_id must be the team of this conversation's agent")
				}
			}
			applyHandoff(turn, target.reason)
		case transferBot:
			if turn.HandlingState() != "STAFF_ACTIVE" && turn.HandlingState() != "WAITING_STAFF" {
				return apperrors.ErrConflict(ctx, "turn", "not under staff control")
			}
			// Without an active bot agent on the conversation returning it to the bot would leave nobody answering.
			routing, err := r.ThreadRouting(ctx, tenant, turn.ThreadID)
			if err != nil {
				return err
			}
			if !routing.BotOn() {
				return errBotOff(ctx, "returning the conversation to the bot")
			}
			if target.toAgentID != "" && target.toAgentID != routing.BotAgentID {
				return apperrors.ErrBadRequest(ctx).SetDetail("to_agent_id is not the bot agent of this conversation")
			}
			// Explicit, authorized return is the only path back to automation; it clears the escalation.
			turn.AssigneeID = nil
			turn.Control = "system"
			turn.NeedsHuman = false
			turn.NeedsHumanReason = ""
		case transferClaim:
			if turn.AssigneeID != nil && *turn.AssigneeID != caller.member {
				return apperrors.ErrConflict(ctx, "turn", "already assigned")
			}
			// needs_human survives the claim: the assigned sale resolves it explicitly.
			member := caller.member
			turn.AssigneeID = &member
			turn.Control = "sales"
		case transferMember:
			turn.AssigneeID = target.member
			turn.Control = "sales"
		case transferUnassign:
			turn.AssigneeID = nil
			turn.Control = "sales"
			// Unassignment returns the work to the staff queue, which must not expire unattended.
			turn.NeedsHuman = true
		}
	}
	// Mirrors SaveTurn: any assignment records the session's last handler.
	if turn.AssigneeID != nil {
		handler := *turn.AssigneeID
		turn.LastHandlerID = &handler
	}
	cancelled := 0
	if fence {
		turn.ControlGeneration++
		// Every control change leaves bot handling or restarts it, so no proposal waits for review any more.
		turn.ReviewPending = false
		// A control change stops automatic sending, including bot replies already queued: undispatched sends are
		// cancelled here (before the turn row is written, matching the delivery consumer's lock order); pending
		// proposals become stale through the generation bump.
		var err *apperrors.Error
		if cancelled, err = r.CancelPendingBotSends(ctx, tenant, id, time.Now().UTC()); err != nil {
			return err
		}
	}
	turn.Version++
	if err := r.SaveTurn(ctx, *turn, false); err != nil {
		return err
	}
	// The agent-model assignment is derived by the write; report what it stored.
	stored, err := r.Turn(ctx, tenant, id)
	if err != nil {
		return err
	}
	turn.AssigneeAgentID, turn.TeamID = stored.AssigneeAgentID, stored.TeamID
	payload := map[string]any{
		"version": turn.Version, "control_generation": turn.ControlGeneration,
		"before": before.HandlingState(), "after": turn.HandlingState(),
		"previous_assignee_id": before.AssigneeID, "assignee_id": turn.AssigneeID,
		"reason": action.target.reason, "needs_human": turn.NeedsHuman, "previous_needs_human_reason": before.NeedsHumanReason,
		"cancelled_bot_sends": cancelled,
	}
	if caller.agent != nil {
		payload["via"] = "agent_action"
		payload["agent_id"] = caller.agent.ID
		if action.target.toAgentID != "" {
			payload["to_agent_id"] = action.target.toAgentID
		}
		if action.target.toTeamID != "" {
			payload["to_team_id"] = action.target.toTeamID
		}
	}
	return r.Audit(ctx, tenant, caller.member, "messaging."+action.auditName(), "messaging_turn", id, payload)
}

// handoffReasons are the reasons staff may give when moving a turn to the team queue.
var handoffReasons = map[string]bool{
	"customer_requested_staff": true, "insufficient_information": true, "ai_error": true, "business_review": true, "staff_handoff": true,
}

// transferRequest is an agent action transfer resolved against the tenant's agents before the thread is locked.
type transferRequest struct {
	target transferTarget
	// human is the member of a human target agent; the kind (claim or reassign) is decided on the locked turn.
	human *string
}

// resolveTransfer checks the requested target inside the tenant and, for a human agent, takes the target member's
// membership lock before the thread lock, as the legacy assign does.
func resolveTransfer(ctx context.Context, r repository.MessagingStore, tenant string, input types.TurnTransferInput) (transferRequest, *apperrors.Error) {
	if input.ToTeamID != "" {
		// Whether it is the team of the conversation's agent is decided on the locked turn.
		if _, err := uuid.Parse(input.ToTeamID); err != nil {
			return transferRequest{}, apperrors.ErrBadRequest(ctx).SetDetail("to_team_id must be a team ID")
		}
		reason := input.Reason
		if reason == "" {
			reason = "staff_handoff"
		}
		return transferRequest{target: transferTarget{kind: transferTeam, reason: reason, toTeamID: input.ToTeamID}}, nil
	}
	agent, err := r.Agent(ctx, tenant, input.ToAgentID)
	if err != nil {
		return transferRequest{}, err
	}
	if agent == nil {
		return transferRequest{}, apperrors.ErrBadRequest(ctx).SetDetail("to_agent_id must be an agent of this tenant")
	}
	if agent.Type == types.AgentTypeTeam {
		return transferRequest{}, apperrors.ErrBadRequest(ctx).SetDetail("to transfer to a team, use to_team_id")
	}
	if agent.Type == types.AgentTypeBot {
		// Whether the bot is on and is this conversation's bot is decided on the locked turn (errBotOff, as return-to-bot).
		return transferRequest{target: transferTarget{kind: transferBot, toAgentID: agent.ID}}, nil
	}
	if agent.Status != types.AgentStatusActive || agent.MemberID == "" {
		return transferRequest{}, apperrors.ErrBadRequest(ctx).SetDetail("to_agent_id must be an active agent")
	}
	exists, err := r.MemberExists(ctx, tenant, agent.MemberID)
	if err != nil {
		return transferRequest{}, err
	}
	if !exists {
		return transferRequest{}, apperrors.ErrBadRequest(ctx).SetDetail("to_agent_id must be a current tenant member's agent")
	}
	member := agent.MemberID
	return transferRequest{target: transferTarget{toAgentID: agent.ID}, human: &member}, nil
}

// targetOn decides a human transfer on the locked turn: the caller's own agent claims the turn, except that the owner
// takes over a turn someone else holds; any other agent is a reassignment.
func (t transferRequest) targetOn(caller turnCaller, turn *types.MessagingTurn) transferTarget {
	target := t.target
	if t.human == nil {
		return target
	}
	takeover := turn.AssigneeID != nil && *turn.AssigneeID != caller.member && caller.owner
	if *t.human == caller.member && !takeover {
		target.kind = transferClaim
		return target
	}
	target.kind, target.member = transferMember, t.human
	return target
}

// TransferTurn is the agent action transfer: to one agent (claim when it is the caller's own, reassignment, or the
// inbox's bot) or to the default team's queue with a reason, at the expected turn version.
func (s *MessagingCommandService) TransferTurn(ctx context.Context, tenant, actor, id string, input types.TurnTransferInput) (*types.MessagingTurn, *apperrors.Error) {
	if input.ExpectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	if (input.ToAgentID == "") == (input.ToTeamID == "") {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("exactly one of to_agent_id and to_team_id required")
	}
	if input.Reason != "" && (input.ToTeamID == "" || !handoffReasons[input.Reason]) {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("a valid reason is allowed only with to_team_id")
	}
	var result *types.MessagingTurn
	err := s.agentAction(ctx, tenant, actor, func(r repository.MessagingStore, caller turnCaller) *apperrors.Error {
		request, err := resolveTransfer(ctx, r, tenant, input)
		if err != nil {
			return err
		}
		turn, err := messagingLockedTurn(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		if err := checkActionTurn(ctx, turn, input.ExpectedVersion); err != nil {
			return err
		}
		if err := applyTurnAction(ctx, r, caller, turn, turnAction{target: request.targetOn(caller, turn)}); err != nil {
			return err
		}
		result = turn
		return nil
	})
	return result, err
}

// ResolveTurn is the agent action resolve: the assignee clears the turn's needs-human flag at the expected version.
func (s *MessagingCommandService) ResolveTurn(ctx context.Context, tenant, actor, id string, expectedVersion int64) (*types.MessagingTurn, *apperrors.Error) {
	if expectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	var result *types.MessagingTurn
	err := s.agentAction(ctx, tenant, actor, func(r repository.MessagingStore, caller turnCaller) *apperrors.Error {
		turn, err := messagingLockedTurn(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		if err := checkActionTurn(ctx, turn, expectedVersion); err != nil {
			return err
		}
		if err := applyTurnAction(ctx, r, caller, turn, turnAction{resolve: true}); err != nil {
			return err
		}
		result = turn
		return nil
	})
	return result, err
}

// SendTurnMessage is the agent action send: the assignee's real channel reply at the expected turn version,
// idempotent by client_message_id exactly like the legacy channel send (same request hash, so a retry across the two
// endpoints replays the original message).
func (s *MessagingCommandService) SendTurnMessage(ctx context.Context, tenant, actor, id string, input types.TurnSendInput) (*types.MessagingMessage, *apperrors.Error) {
	if input.ExpectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_turn_version required")
	}
	return s.sendChannel(ctx, tenant, actor, id, types.ChannelSendInput{ClientMessageID: input.ClientMessageID, Text: input.Text,
		Attachments: input.Attachments, ExpectedVersion: input.ExpectedVersion}, true)
}
