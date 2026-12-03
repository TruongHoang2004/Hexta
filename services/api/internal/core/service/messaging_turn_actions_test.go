package service

import (
	"context"
	"testing"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Agent actions (agent conversation migration P5): send, transfer and resolve with expected_turn_version, one
// authorization point and the legacy turn commands as wrappers over the same transitions.

// requireVersionConflict checks a turn version conflict whose data is the turn as it is now.
func requireVersionConflict(t *testing.T, step string, err *apperrors.Error, current types.MessagingTurn) {
	t.Helper()
	if err == nil || err.GetHttpStatus() != 409 || string(err.Code) != types.TurnVersionConflictCode {
		t.Fatalf("%s: want 409 %s, got %v", step, types.TurnVersionConflictCode, err)
	}
	data, ok := err.Data.(types.MessagingTurn)
	if !ok || data.ID != current.ID || data.Version != current.Version || data.HandlingState() != current.HandlingState() {
		t.Fatalf("%s: conflict data %+v, want the current turn %+v", step, err.Data, current)
	}
}

// requirePlainStatus checks an error that is not a turn version conflict.
func requirePlainStatus(t *testing.T, step string, err *apperrors.Error, status int) {
	t.Helper()
	if err == nil || err.GetHttpStatus() != status || string(err.Code) == types.TurnVersionConflictCode || err.Data != nil {
		t.Fatalf("%s: want plain %d, got %v", step, status, err)
	}
}

func actionsFixture(t *testing.T, mode string) (botFixture, assignmentRefs) {
	t.Helper()
	b := botFixtureFrom(t, agentFoundationFixture(t))
	b.setMode(t, mode)
	return b, loadAssignmentRefs(t, b)
}

func TestTurnActionTransferAuthorityAndConflicts(t *testing.T) {
	ctx := context.Background()
	b, refs := actionsFixture(t, types.ReplyModeSuggest)
	log := newAgentEventLog(b, refs)
	transfer := func(actor string, turn types.MessagingTurn, input types.TurnTransferInput) (*types.MessagingTurn, *apperrors.Error) {
		input.ExpectedVersion = turn.Version
		return b.messaging.TransferTurn(ctx, b.tenant, actor, turn.ID, input)
	}
	toAgent := func(member string) types.TurnTransferInput {
		return types.TurnTransferInput{ToAgentID: refs.agents[member]}
	}
	toTeam := func(reason string) types.TurnTransferInput {
		return types.TurnTransferInput{ToTeamID: refs.team, Reason: reason}
	}

	thread := b.customer(t, "c1", "alo").ThreadID
	turn := b.turnOf(t, thread)
	log.names[turn.ID] = "t"
	log.expect(t, "setup", "conversation.assigned bot - @t", "message.created bot - inbound @t")

	// Input bounds are checked before anything is read.
	for step, input := range map[string]types.TurnTransferInput{
		"no target":          {},
		"both targets":       {ToAgentID: refs.agents[b.sale], ToTeamID: refs.team},
		"reason with agent":  {ToAgentID: refs.agents[b.sale], Reason: "staff_handoff"},
		"unknown reason":     {ToTeamID: refs.team, Reason: "bored"},
		"non-default team":   {ToTeamID: uuid.NewString()},
		"agent of no tenant": {ToAgentID: uuid.NewString()},
	} {
		_, err := transfer(b.sale, turn, input)
		requirePlainStatus(t, step, err, 400)
	}
	if _, err := b.messaging.TransferTurn(ctx, b.tenant, b.sale, turn.ID, types.TurnTransferInput{ToTeamID: refs.team}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("missing version: %v", err)
	}
	// Another tenant's agent is not a target here.
	var otherAgent string
	if err := b.db.Raw(`SELECT id FROM agents WHERE tenant_id = ? AND type = 'human' LIMIT 1`, b.other).Scan(&otherAgent).Error; err != nil || otherAgent == "" {
		t.Fatalf("setup: other tenant agent %q %v", otherAgent, err)
	}
	_, err := transfer(b.owner, turn, types.TurnTransferInput{ToAgentID: otherAgent})
	requirePlainStatus(t, "cross-tenant agent", err, 400)

	// The caller acts as their active human agent: a member whose agent is disabled may not act.
	if err := b.db.Exec(`UPDATE agents SET status = 'disabled' WHERE tenant_id = ? AND member_id = ?`, b.tenant, b.peer).Error; err != nil {
		t.Fatal(err)
	}
	_, err = transfer(b.peer, turn, toAgent(b.peer))
	requirePlainStatus(t, "disabled caller agent", err, 403)
	_, err = transfer(b.sale, turn, toAgent(b.peer))
	requirePlainStatus(t, "disabled target agent", err, 400)
	if err := b.db.Exec(`UPDATE agents SET status = 'active' WHERE tenant_id = ? AND member_id = ?`, b.tenant, b.peer).Error; err != nil {
		t.Fatal(err)
	}
	_, err = b.messaging.TransferTurn(ctx, b.tenant, "stranger", turn.ID, types.TurnTransferInput{ExpectedVersion: turn.Version, ToTeamID: refs.team})
	requirePlainStatus(t, "non-member", err, 403)

	// A version that is not current is a turn version conflict carrying the current turn; nothing changes.
	stale := turn
	stale.Version++
	_, err = transfer(b.sale, stale, toAgent(b.sale))
	requireVersionConflict(t, "stale claim", err, turn)
	log.expect(t, "stale transfer emits nothing")

	// The caller's own agent claims the bot turn: staff control, fenced bot work, both assignment sets written.
	claimed, err := transfer(b.sale, turn, toAgent(b.sale))
	if err != nil || claimed.HandlingState() != "STAFF_ACTIVE" || *claimed.AssigneeID != b.sale || claimed.ControlGeneration != turn.ControlGeneration+1 || claimed.Version != turn.Version+1 {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	requireAssignment(t, b, "claim", turn.ID, refs.agents[b.sale], refs.team, refs.inbox)
	log.expect(t, "claim", "conversation.transferred sale sales @t")
	current := b.turnOf(t, thread)
	if current.AssigneeAgentID == nil || *current.AssigneeAgentID != refs.agents[b.sale] || current.TeamID == nil || *current.TeamID != refs.team {
		t.Fatalf("the turn read must carry the stored agent assignment: %+v", current)
	}

	// Someone else holds it: another member may neither claim it nor queue it, nor give it to a third agent.
	_, err = transfer(b.peer, current, toAgent(b.peer))
	requirePlainStatus(t, "peer claim", err, 409)
	_, err = transfer(b.peer, current, toTeam(""))
	requirePlainStatus(t, "peer queues a held turn", err, 403)
	_, err = transfer(b.peer, current, toAgent(b.owner))
	requirePlainStatus(t, "peer reassigns", err, 403)
	_, err = transfer(b.peer, current, types.TurnTransferInput{ToAgentID: refs.bot})
	requirePlainStatus(t, "peer returns to bot", err, 403)

	// The assignee may hand the turn to a colleague (the legacy assign stays owner-only).
	if _, err := b.messaging.Command(ctx, b.tenant, b.sale, current.ID, "assign", types.MessagingCommand{ExpectedVersion: current.Version, AssigneeID: &b.peer}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("legacy assign by a sale must stay owner-only: %v", err)
	}
	handed, err := transfer(b.sale, current, toAgent(b.peer))
	if err != nil || *handed.AssigneeID != b.peer || handed.HandlingState() != "STAFF_ACTIVE" {
		t.Fatalf("assignee handover: %+v %v", handed, err)
	}
	log.expect(t, "handover", "conversation.transferred peer sales @t")

	// The owner's own agent takes over a turn someone else holds.
	takeover, err := transfer(b.owner, *handed, toAgent(b.owner))
	if err != nil || *takeover.AssigneeID != b.owner {
		t.Fatalf("owner takeover: %+v %v", takeover, err)
	}
	reassigned, err := transfer(b.owner, *takeover, toAgent(b.peer))
	if err != nil || *reassigned.AssigneeID != b.peer {
		t.Fatalf("owner reassignment: %+v %v", reassigned, err)
	}
	log.expect(t, "takeover and reassignment", "conversation.transferred owner sales @t", "conversation.transferred peer sales @t")

	// The assignee queues it with a reason; queueing again is a conflict.
	queued, err := transfer(b.peer, *reassigned, toTeam("business_review"))
	if err != nil || queued.HandlingState() != "WAITING_STAFF" || queued.NeedsHumanReason != "business_review" || queued.AssigneeID != nil {
		t.Fatalf("team transfer: %+v %v", queued, err)
	}
	requireAssignment(t, b, "team transfer", turn.ID, "", refs.team, refs.inbox)
	log.expect(t, "team transfer", "conversation.transferred - sales @t")
	_, err = transfer(b.sale, *queued, toTeam(""))
	requirePlainStatus(t, "queue twice", err, 409)

	// From the queue only the owner may return the turn to the bot, and only to the inbox's bot agent.
	_, err = transfer(b.sale, *queued, types.TurnTransferInput{ToAgentID: refs.bot})
	requirePlainStatus(t, "member returns a queued turn", err, 403)
	returned, err := transfer(b.owner, *queued, types.TurnTransferInput{ToAgentID: refs.bot})
	if err != nil || returned.HandlingState() != "BOT_ACTIVE" || returned.NeedsHuman || returned.NeedsHumanReason != "" {
		t.Fatalf("return to bot: %+v %v", returned, err)
	}
	requireAssignment(t, b, "bot transfer", turn.ID, refs.bot, "", refs.inbox)
	log.expect(t, "bot transfer", "conversation.transferred bot - @t")
	_, err = transfer(b.owner, *returned, types.TurnTransferInput{ToAgentID: refs.bot})
	requirePlainStatus(t, "bot to bot", err, 409)

	// Unassigned turn: any member may queue it.
	queuedByMember, err := transfer(b.peer, *returned, toTeam(""))
	if err != nil || queuedByMember.NeedsHumanReason != "staff_handoff" {
		t.Fatalf("member queues an unassigned turn with the default reason: %+v %v", queuedByMember, err)
	}

	// With the bot off nobody can return the turn to it.
	claimedAgain, err := transfer(b.sale, *queuedByMember, toAgent(b.sale))
	if err != nil {
		t.Fatal(err)
	}
	b.setMode(t, types.ReplyModeOff)
	current = b.turnOf(t, thread)
	_, err = transfer(b.sale, current, types.TurnTransferInput{ToAgentID: refs.bot})
	requirePlainStatus(t, "bot off", err, 409)

	// A closed turn at its current version is a plain conflict; a stale one a version conflict.
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.sale, claimedAgain.ID, types.SessionInput{ExpectedVersion: current.Version, Outcome: "other"}); err != nil {
		t.Fatal(err)
	}
	closed := b.turnOf(t, thread)
	_, err = transfer(b.sale, closed, toTeam(""))
	requirePlainStatus(t, "closed", err, 409)
	_, err = transfer(b.sale, current, toTeam(""))
	requireVersionConflict(t, "closed and stale", err, closed)

	// Every action is audited under the legacy action names, marked as an agent action.
	var audits int64
	if err := b.db.Model(&model.AuditLog{}).Where("tenant_id = ? AND entity_id = ? AND after_state ->> 'via' = 'agent_action'", b.tenant, turn.ID).Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if audits != 8 {
		t.Fatalf("agent action audits = %d, want 8", audits)
	}
}

func TestTurnActionSendAndResolve(t *testing.T) {
	ctx := context.Background()
	b, refs := actionsFixture(t, types.ReplyModeOff)
	channels := NewChannelService(repository.NewChannelRepository(b.db), &fakeConnector{pages: []types.ChannelPage{{PageID: "page-a", PageName: "Shop A"}}},
		ChannelSettings{AppID: "app", AllowedOrigins: []string{"http://localhost:3000"}})
	connected, _ := connectPages(t, channels, b.tenant, b.owner, "page-a")
	thread := receiveChannelEvent(t, b.salesFixture, connected[0], "psid-1", "alo").ID
	waiting := b.turnOf(t, thread)
	if waiting.HandlingState() != "WAITING_STAFF" || !waiting.NeedsHuman {
		t.Fatalf("setup: the bot is off, so the turn waits for staff: %+v", waiting)
	}
	send := func(actor string, turn types.MessagingTurn, key, text string) (*types.MessagingMessage, *apperrors.Error) {
		return b.messaging.SendTurnMessage(ctx, b.tenant, actor, turn.ID, types.TurnSendInput{ExpectedVersion: turn.Version, ClientMessageID: key, Text: text})
	}

	// Nobody holds the turn: nobody may send or resolve.
	_, err := send(b.sale, waiting, uuid.NewString(), "Dạ")
	requirePlainStatus(t, "send unassigned", err, 403)
	_, err = b.messaging.ResolveTurn(ctx, b.tenant, b.sale, waiting.ID, waiting.Version)
	requirePlainStatus(t, "resolve unassigned", err, 403)

	held, err := b.messaging.TransferTurn(ctx, b.tenant, b.sale, waiting.ID, types.TurnTransferInput{ExpectedVersion: waiting.Version, ToAgentID: refs.agents[b.sale]})
	if err != nil || !held.NeedsHuman {
		t.Fatalf("claim keeps needs_human: %+v %v", held, err)
	}
	current := b.turnOf(t, thread)

	// Only the holder sends; bounds and a stale version are refused before anything is written.
	_, err = send(b.peer, current, uuid.NewString(), "Dạ")
	requirePlainStatus(t, "peer send", err, 403)
	_, err = send(b.sale, current, uuid.NewString(), " ")
	requirePlainStatus(t, "empty text", err, 400)
	_, err = send(b.sale, current, "not-a-uuid", "Dạ")
	requirePlainStatus(t, "bad client id", err, 400)
	stale := current
	stale.Version--
	_, err = send(b.sale, stale, uuid.NewString(), "Dạ")
	requireVersionConflict(t, "stale send", err, current)

	// A send records the message and its intent and bumps the version; a retry replays it whatever the version.
	key := uuid.NewString()
	sent, err := send(b.sale, current, key, "Dạ shop đây ạ")
	if err != nil || sent.DeliveryStatus != types.DeliverySending {
		t.Fatalf("send: %+v %v", sent, err)
	}
	after := b.turnOf(t, thread)
	if after.Version != current.Version+1 {
		t.Fatalf("send must bump the version: %d -> %d", current.Version, after.Version)
	}
	replay, err := send(b.sale, current, key, "Dạ shop đây ạ")
	if err != nil || replay.ID != sent.ID {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	// The legacy route replays the same client_message_id too (same request hash).
	legacy, err := b.messaging.SendChannel(ctx, b.tenant, b.sale, after.ID, types.ChannelSendInput{ClientMessageID: key, Text: "Dạ shop đây ạ", ExpectedVersion: 1, ContextRevision: 1})
	if err != nil || legacy.ID != sent.ID {
		t.Fatalf("legacy replay: %+v %v", legacy, err)
	}
	_, err = send(b.sale, after, key, "khác")
	requirePlainStatus(t, "reused client id", err, 409)
	if b.turnOf(t, thread).Version != after.Version {
		t.Fatal("replays must not change the turn")
	}

	// Resolve: holder only, at the current version, once.
	_, err = b.messaging.ResolveTurn(ctx, b.tenant, b.peer, after.ID, after.Version)
	requirePlainStatus(t, "peer resolve", err, 403)
	_, err = b.messaging.ResolveTurn(ctx, b.tenant, b.sale, after.ID, after.Version-1)
	requireVersionConflict(t, "stale resolve", err, after)
	resolved, err := b.messaging.ResolveTurn(ctx, b.tenant, b.sale, after.ID, after.Version)
	if err != nil || resolved.NeedsHuman || resolved.HandlingState() != "STAFF_ACTIVE" || resolved.ControlGeneration != after.ControlGeneration {
		t.Fatalf("resolve: %+v %v", resolved, err)
	}
	_, err = b.messaging.ResolveTurn(ctx, b.tenant, b.sale, resolved.ID, resolved.Version)
	requirePlainStatus(t, "resolve twice", err, 409)

	// The agent action trusts the stored agent assignment too: if it drifted from the legacy assignee, the action
	// fails closed while the legacy route (member check only) is unchanged.
	if err := b.db.Exec(`UPDATE messaging_turns SET assignee_agent_id = ? WHERE tenant_id = ? AND id = ?`, refs.agents[b.peer], b.tenant, resolved.ID).Error; err != nil {
		t.Fatal(err)
	}
	drifted := b.turnOf(t, thread)
	_, err = send(b.sale, drifted, uuid.NewString(), "Dạ")
	requirePlainStatus(t, "drifted assignment", err, 403)
	if _, err := b.messaging.SendChannel(ctx, b.tenant, b.sale, drifted.ID, types.ChannelSendInput{ClientMessageID: uuid.NewString(), Text: "Dạ", ExpectedVersion: drifted.Version, ContextRevision: drifted.ContextRevision}); err != nil {
		t.Fatalf("legacy send on a drifted row: %v", err)
	}
}

// The legacy turn commands are wrappers over the agent actions: each leaves the same turn state as the action it
// maps to (claim = transfer to self, assign = transfer to the member's agent, handoff = transfer to the team,
// return-to-bot = transfer to the bot, resolve unchanged) and is audited under the same name.
func TestTurnActionLegacyWrapperEquivalence(t *testing.T) {
	ctx := context.Background()
	b, refs := actionsFixture(t, types.ReplyModeSuggest)
	type step struct {
		name   string
		actor  string
		legacy func(types.MessagingTurn) (*types.MessagingTurn, *apperrors.Error)
		action func(types.MessagingTurn) (*types.MessagingTurn, *apperrors.Error)
	}
	cmd := func(actor, action string, assignee *string, reason string) func(types.MessagingTurn) (*types.MessagingTurn, *apperrors.Error) {
		return func(turn types.MessagingTurn) (*types.MessagingTurn, *apperrors.Error) {
			return b.messaging.Command(ctx, b.tenant, actor, turn.ID, action, types.MessagingCommand{ExpectedVersion: turn.Version, AssigneeID: assignee, Reason: reason})
		}
	}
	transfer := func(actor string, input types.TurnTransferInput) func(types.MessagingTurn) (*types.MessagingTurn, *apperrors.Error) {
		return func(turn types.MessagingTurn) (*types.MessagingTurn, *apperrors.Error) {
			input.ExpectedVersion = turn.Version
			return b.messaging.TransferTurn(ctx, b.tenant, actor, turn.ID, input)
		}
	}
	steps := []step{
		{"claim", b.sale, cmd(b.sale, "claim", nil, ""), transfer(b.sale, types.TurnTransferInput{ToAgentID: refs.agents[b.sale]})},
		{"assign", b.owner, cmd(b.owner, "assign", &b.peer, ""), transfer(b.owner, types.TurnTransferInput{ToAgentID: refs.agents[b.peer]})},
		{"handoff", b.peer, cmd(b.peer, "handoff", nil, "ai_error"), transfer(b.peer, types.TurnTransferInput{ToTeamID: refs.team, Reason: "ai_error"})},
		{"claim from queue", b.sale, cmd(b.sale, "claim", nil, ""), transfer(b.sale, types.TurnTransferInput{ToAgentID: refs.agents[b.sale]})},
		{"resolve", b.sale, cmd(b.sale, "resolve", nil, ""), func(turn types.MessagingTurn) (*types.MessagingTurn, *apperrors.Error) {
			return b.messaging.ResolveTurn(ctx, b.tenant, b.sale, turn.ID, turn.Version)
		}},
		{"return-to-bot", b.sale, cmd(b.sale, "return-to-bot", nil, ""), transfer(b.sale, types.TurnTransferInput{ToAgentID: refs.bot})},
	}
	legacyTurn := b.turnOf(t, b.customer(t, "legacy", "alo").ThreadID)
	actionTurn := b.turnOf(t, b.customer(t, "action", "alo").ThreadID)
	shape := func(turn types.MessagingTurn) types.MessagingTurn {
		return types.MessagingTurn{Lifecycle: turn.Lifecycle, Control: turn.Control, AssigneeID: turn.AssigneeID, NeedsHuman: turn.NeedsHuman,
			NeedsHumanReason: turn.NeedsHumanReason, ControlGeneration: turn.ControlGeneration, Version: turn.Version, ReviewPending: turn.ReviewPending,
			LastHandlerID: turn.LastHandlerID}
	}
	for _, s := range steps {
		if _, err := s.legacy(legacyTurn); err != nil {
			t.Fatalf("%s (legacy): %v", s.name, err)
		}
		if _, err := s.action(actionTurn); err != nil {
			t.Fatalf("%s (action): %v", s.name, err)
		}
		legacyTurn, actionTurn = b.turnOf(t, legacyTurn.ThreadID), b.turnOf(t, actionTurn.ThreadID)
		l, a := shape(legacyTurn), shape(actionTurn)
		if l.Lifecycle != a.Lifecycle || l.Control != a.Control || (l.AssigneeID == nil) != (a.AssigneeID == nil) || (l.AssigneeID != nil && *l.AssigneeID != *a.AssigneeID) ||
			l.NeedsHuman != a.NeedsHuman || l.NeedsHumanReason != a.NeedsHumanReason || l.ControlGeneration != a.ControlGeneration || l.Version != a.Version ||
			l.ReviewPending != a.ReviewPending || *l.LastHandlerID != *a.LastHandlerID {
			t.Fatalf("%s: legacy %+v and action %+v differ", s.name, l, a)
		}
		if (legacyTurn.AssigneeAgentID == nil) != (actionTurn.AssigneeAgentID == nil) || (legacyTurn.TeamID == nil) != (actionTurn.TeamID == nil) {
			t.Fatalf("%s: stored agent assignment differs: %+v / %+v", s.name, legacyTurn, actionTurn)
		}
		var names []string
		for _, turn := range []types.MessagingTurn{legacyTurn, actionTurn} {
			var name string
			if err := b.db.Raw(`SELECT action FROM audit_logs WHERE tenant_id = ? AND entity_id = ? ORDER BY created_at DESC LIMIT 1`, b.tenant, turn.ID).Scan(&name).Error; err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
		want := "messaging." + s.name
		if s.name == "claim from queue" {
			want = "messaging.claim"
		}
		if names[0] != want || names[1] != want {
			t.Fatalf("%s: audit names %v", s.name, names)
		}
	}
}
