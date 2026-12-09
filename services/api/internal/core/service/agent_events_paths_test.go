package service

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// agentEventLog reads the tenant's agent events from the outbox in commit order and names their IDs, so each
// service step can assert exactly the events it committed.
type agentEventLog struct {
	b     botFixture
	names map[string]string
	seen  map[string]bool
}

func newAgentEventLog(b botFixture, refs assignmentRefs) *agentEventLog {
	names := map[string]string{refs.bot: "bot", refs.team: "sales"}
	for member, id := range refs.agents {
		names[id] = member
	}
	return &agentEventLog{b: b, names: names, seen: map[string]bool{}}
}

func (l *agentEventLog) name(id *string) string {
	if id == nil {
		return "-"
	}
	if name, ok := l.names[*id]; ok {
		return name
	}
	return "?" + *id
}

// expect checks that the events committed since the previous call are exactly want, in order. Each is
// "<event type> <agent> <team> [<direction>] @<turn name>".
func (l *agentEventLog) expect(t *testing.T, step string, want ...string) {
	t.Helper()
	var rows []model.DomainEvent
	if err := l.b.db.Table("conversation_outbox").Where("tenant_id = ? AND event_type = ?", l.b.tenant, model.DomainEventAgentEvent).Order("created_at, id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, row := range rows {
		if l.seen[row.ID] {
			continue
		}
		l.seen[row.ID] = true
		var e agent.AgentEvent
		if err := json.Unmarshal([]byte(row.Payload), &e); err != nil || e.Validate() != nil || e.EventID != row.ID || row.AggregateID != e.TurnID {
			t.Fatalf("%s: invalid agent event row %+v", step, row)
		}
		// The event carries the turn's committed state: its version and assignment after the change.
		var turn struct {
			Version int64
		}
		if err := l.b.db.Raw(`SELECT version FROM messaging_turns WHERE tenant_id = ? AND id = ?`, l.b.tenant, e.TurnID).Scan(&turn).Error; err != nil || e.TurnVersion < 1 || e.TurnVersion > turn.Version {
			t.Fatalf("%s: event version %d outside the turn's history (now %d)", step, e.TurnVersion, turn.Version)
		}
		label := fmt.Sprintf("%s %s %s", e.EventType, l.name(e.AssigneeAgentID), l.name(e.TeamID))
		if e.Direction != "" {
			label += " " + e.Direction
		}
		got = append(got, label+" @"+l.name(&e.TurnID))
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%s: agent events\n got %q\nwant %q", step, got, want)
	}
}

// Every service write path commits exactly the agent events of its change (P7): the emission lives in the messaging
// repository, so this walks the same paths as TestTurnAssignmentDualWriteOnEveryWritePath and pins the events of
// each one, including the paths that must emit nothing.
func TestAgentEventsOnEveryWritePath(t *testing.T) {
	ctx := context.Background()
	f := agentFoundationFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeSuggest)
	refs := loadAssignmentRefs(t, b)
	log := newAgentEventLog(b, refs)
	cmd := func(actor, action string, turn types.MessagingTurn, assignee *string) types.MessagingTurn {
		t.Helper()
		next, err := b.messaging.Command(ctx, b.tenant, actor, turn.ID, action, types.MessagingCommand{ExpectedVersion: turn.Version, AssigneeID: assignee, Reason: "staff_handoff"})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return *next
	}
	newTurn := func(name, key, body string) types.MessagingTurn {
		t.Helper()
		turn := b.turnOf(t, b.customer(t, key, body).ThreadID)
		log.names[turn.ID] = name
		return turn
	}

	// Simulator inbound opens a bot turn: assigned to the bot agent, then the customer's message.
	turn := newTurn("t1", "c1", "alo")
	thread := turn.ThreadID
	log.expect(t, "new simulator turn", "conversation.assigned bot - @t1", "message.created bot - inbound @t1")

	// A router pass that leaves a proposal for review and its discard change no assignment: nothing.
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	b.route(t)
	proposal := b.detail(t, thread).Proposals[0].Proposal
	if _, err := b.messaging.DiscardProposal(ctx, b.tenant, b.sale, turn.ID, proposal.ID); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "router proposal and discard")

	// Staff commands.
	turn = cmd(b.sale, "claim", b.turnOf(t, thread), nil)
	log.expect(t, "claim", "conversation.transferred sale sales @t1")
	if _, err := b.messaging.SendSimulation(ctx, b.tenant, b.sale, turn.ID, types.MessagingCommand{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision, Body: "Dạ", RequestKey: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "staff simulated reply", "message.created sale sales outbound @t1")
	turn = cmd(b.owner, "assign", b.turnOf(t, thread), &b.peer)
	log.expect(t, "assign", "conversation.transferred peer sales @t1")
	turn = cmd(b.owner, "assign", turn, nil)
	log.expect(t, "owner unassignment", "conversation.transferred - sales @t1")
	turn = cmd(b.sale, "claim", turn, nil)
	turn = cmd(b.sale, "resolve", turn, nil)
	log.expect(t, "claim then resolve (needs_human only)", "conversation.transferred sale sales @t1")
	turn = cmd(b.sale, "handoff", turn, nil)
	log.expect(t, "handoff", "conversation.transferred - sales @t1")
	cmd(b.owner, "return-to-bot", turn, nil)
	log.expect(t, "return-to-bot", "conversation.transferred bot - @t1")

	// An inbound append keeps the bot; a manual close resolves the session with its last handler's agent.
	b.customer(t, "c1", "còn đó không")
	log.expect(t, "inbound append", "message.created bot - inbound @t1")
	turn = b.turnOf(t, thread)
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.owner, turn.ID, types.SessionInput{ExpectedVersion: turn.Version, Outcome: "other"}); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "manual close", "conversation.resolved sale - @t1")
	// Recording the outcome again (SaveSessionOutcome) touches no assignment: nothing.
	turn = b.turnOf(t, thread)
	if _, err := b.messaging.UpdateSessionOutcome(ctx, b.tenant, b.owner, turn.ID, types.SessionInput{ExpectedVersion: turn.Version, Outcome: "order_placed"}); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "session outcome")
	newTurn("t2", "c1", "alo lần nữa")
	log.expect(t, "new turn after close", "conversation.assigned bot - @t2", "message.created bot - inbound @t2")

	// Router handoff: both waiting bot turns go to the Sales queue (the AI answer asks for staff).
	b.ai.run = types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}
	newTurn("t3", "c2", "cho gặp nhân viên")
	log.expect(t, "new turn c2", "conversation.assigned bot - @t3", "message.created bot - inbound @t3")
	b.route(t)
	log.expect(t, "router handoff", "conversation.transferred - sales @t2", "conversation.transferred - sales @t3")

	// Sending a pending bot proposal as staff: the message, then the turn handed to the sender.
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	sent := newTurn("t4", "c3", "alo")
	b.route(t)
	log.expect(t, "proposal pending", "conversation.assigned bot - @t4", "message.created bot - inbound @t4")
	if _, err := b.messaging.SendProposal(ctx, b.tenant, b.sale, sent.ID, b.detail(t, sent.ThreadID).Proposals[0].Proposal.ID, types.ProposalSendInput{ClientMessageID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "send proposal", "message.created sale sales outbound @t4", "conversation.transferred sale sales @t4")

	// Expiry resolves an idle bot turn that never had a handler.
	idle := newTurn("t5", "c4", "alo")
	newTurn("t6", "c5", "alo")
	log.expect(t, "two bot turns", "conversation.assigned bot - @t5", "message.created bot - inbound @t5", "conversation.assigned bot - @t6", "message.created bot - inbound @t6")
	backdate(t, b.db, b.tenant, idle.ID, 25*time.Hour)
	if closed := expireOnce(t, b.db); closed != 1 {
		t.Fatalf("setup: expiry closed %d turns", closed)
	}
	log.expect(t, "expiry", "conversation.resolved - - @t5")

	// Bot off: a message on a bot turn hands it to the queue first (botIntake); a new turn starts in the queue.
	b.setMode(t, types.ReplyModeOff)
	log.expect(t, "reply mode change")
	b.customer(t, "c5", "còn đó không")
	log.expect(t, "bot_off intake", "conversation.transferred - sales @t6", "message.created - sales inbound @t6")
	newTurn("t7", "c6", "alo")
	log.expect(t, "new turn (bot off)", "conversation.assigned - sales @t7", "message.created - sales inbound @t7")

	// Channel ingress (Kafka consumer path) and a channel send.
	channels := NewChannelService(repository.NewChannelRepository(b.db), &fakeConnector{pages: []types.ChannelPage{{PageID: "page-a", PageName: "Shop A"}}},
		ChannelSettings{AppID: "app", AllowedOrigins: []string{"http://localhost:3000"}})
	connected, _ := connectPages(t, channels, b.tenant, b.owner, "page-a")
	channelThread := receiveChannelEvent(t, f, connected[0], "psid-1", "alo").ID
	channelTurn := b.turnOf(t, channelThread)
	log.names[channelTurn.ID] = "t8"
	log.expect(t, "new channel turn", "conversation.assigned - sales @t8", "message.created - sales inbound @t8")
	channelTurn = cmd(b.sale, "claim", channelTurn, nil)
	if _, err := b.messaging.SendChannel(ctx, b.tenant, b.sale, channelTurn.ID, types.ChannelSendInput{ClientMessageID: uuid.NewString(), Text: "Dạ", ExpectedVersion: channelTurn.Version, ContextRevision: channelTurn.ContextRevision}); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "claim and channel send", "conversation.transferred sale sales @t8", "message.created sale sales outbound @t8")

	// Another tenant's writes never appear in this tenant's events (tenant-scoped rows).
	var foreign int64
	if err := b.db.Raw(`SELECT count(*) FROM conversation_outbox WHERE event_type = ? AND tenant_id <> ? AND aggregate_id IN (SELECT id::text FROM messaging_turns WHERE tenant_id = ?)`,
		model.DomainEventAgentEvent, b.tenant, b.tenant).Scan(&foreign).Error; err != nil || foreign != 0 {
		t.Fatalf("agent events crossed tenants: %d %v", foreign, err)
	}
}
