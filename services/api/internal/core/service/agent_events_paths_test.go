package service

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Every service write path commits exactly the agent events of its change (P7; EPIC-013 R4, design 6.2): the
// emission lives in the messaging repository. conversation.assigned means a session opened and conversation.resolved
// a session closed; the bot agent is named exactly on a bot session's events; a message that arrives while the thread
// waits belongs to no session and has no event.
func TestAgentEventsOnEveryWritePath(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	log := newAgentEventLog(t, b)
	name := func(label, thread string) types.MessagingTurn {
		t.Helper()
		turn := b.turnOf(t, thread)
		log.names[turn.ID] = label
		return turn
	}
	newSession := func(label, key, body string) types.MessagingTurn {
		t.Helper()
		return name(label, b.customer(t, key, body).ThreadID)
	}

	// Simulator inbound opens a bot session, then the customer's message.
	turn := newSession("t1", "c1", "alo")
	thread := turn.ThreadID
	log.expect(t, "new simulator session", "conversation.assigned bot @t1", "message.created bot inbound @t1")

	// A bot draft left for review and its rejection open and close no session: nothing.
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	b.route(t)
	draft := b.detail(t, thread).Proposals[0].Proposal.DraftMessageID
	if _, err := b.messaging.RejectDraft(ctx, b.tenant, b.sale, draft, b.turnOf(t, thread).Version); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "bot draft and rejection")

	// Staff actions: a takeover closes the bot's session and opens the member's.
	b.claim(t, b.sale, thread)
	turn = name("m1", thread)
	log.expect(t, "take over", "conversation.resolved bot @t1", "conversation.assigned - @m1")
	if _, err := b.messaging.SendSimulation(ctx, b.tenant, b.sale, turn.ID, types.MessagingCommand{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision, Body: "Dạ", RequestKey: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "member simulated reply", "message.created - outbound @m1")
	b.assign(t, thread, b.peer)
	name("m2", thread)
	log.expect(t, "assign", "conversation.resolved - @m1", "conversation.assigned - @m2")
	b.release(t, b.peer, thread, "")
	log.expect(t, "release to the team", "conversation.resolved - @m2")
	b.customer(t, "c1", "có ai không")
	log.expect(t, "inbound while waiting")
	b.returnToBot(t, b.owner, thread)
	name("b1", thread)
	log.expect(t, "return to the bot", "conversation.assigned bot @b1")

	// An inbound append stays on the bot session; a manual close resolves it.
	b.customer(t, "c1", "còn đó không")
	log.expect(t, "inbound append", "message.created bot inbound @b1")
	turn = b.turnOf(t, thread)
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.owner, turn.ID, types.SessionInput{ExpectedVersion: turn.Version, Outcome: "other"}); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "manual close", "conversation.resolved bot @b1")
	// Recording the outcome again touches no session state: nothing.
	turn = loadTurn(t, b.db, b.tenant, turn.ID)
	if _, err := b.messaging.UpdateSessionOutcome(ctx, b.tenant, b.owner, turn.ID, types.SessionInput{ExpectedVersion: turn.Version, Outcome: "order_placed"}); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "session outcome")
	newSession("t2", "c1", "alo lần nữa")
	log.expect(t, "new session after close", "conversation.assigned bot @t2", "message.created bot inbound @t2")

	// Bot handover: both waiting bot sessions close (the AI answer asks for staff).
	b.ai.run = types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}
	newSession("t3", "c2", "cho gặp nhân viên")
	log.expect(t, "new session c2", "conversation.assigned bot @t3", "message.created bot inbound @t3")
	b.route(t)
	log.expect(t, "bot handover", "conversation.resolved bot @t2", "conversation.resolved bot @t3")

	// Approving a bot draft: the bot's session closes, the approver's opens and holds the reply.
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	pending := newSession("t4", "c3", "alo")
	b.route(t)
	log.expect(t, "draft pending", "conversation.assigned bot @t4", "message.created bot inbound @t4")
	pending = b.turnOf(t, pending.ThreadID)
	approval, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, b.detail(t, pending.ThreadID).Proposals[0].Proposal.DraftMessageID,
		types.DraftApproveInput{ExpectedVersion: pending.Version, ClientMessageID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	log.names[approval.Turn.ID] = "m4"
	log.expect(t, "approve draft", "conversation.resolved bot @t4", "conversation.assigned - @m4", "message.created - outbound @m4")

	// Expiry resolves an inactive bot session.
	idle := newSession("t5", "c4", "alo")
	newSession("t6", "c5", "alo")
	log.expect(t, "two bot sessions", "conversation.assigned bot @t5", "message.created bot inbound @t5", "conversation.assigned bot @t6", "message.created bot inbound @t6")
	backdate(t, b.db, b.tenant, idle.ID, types.TurnInactivityWindow+time.Hour)
	if closed := expireOnce(t, b.db); closed != 1 {
		t.Fatalf("setup: expiry closed %d sessions", closed)
	}
	log.expect(t, "expiry", "conversation.resolved bot @t5")

	// Bot off: a message on a bot session hands it over first; the message itself waits outside every session, and a
	// new conversation of the disabled bot agent waits without a session.
	b.setBot(t, false, true)
	log.expect(t, "bot agent turned off")
	b.customer(t, "c5", "còn đó không")
	log.expect(t, "bot_off handover", "conversation.resolved bot @t6")
	b.customer(t, "c6", "alo")
	log.expect(t, "new conversation (bot off)")

	// Channel ingress (Kafka consumer path), a claim and a channel send.
	channels := NewChannelService(repository.NewChannelRepository(b.db), &fakeConnector{pages: []types.ChannelPage{{PageID: "page-a", PageName: "Shop A"}}},
		ChannelSettings{AppID: "app", AllowedOrigins: []string{"http://localhost:3000"}})
	connected, _ := connectPages(t, channels, b.tenant, b.owner, "page-a")
	channelThread := receiveChannelEvent(t, b.salesFixture, connected[0], "psid-1", "alo").ID
	log.expect(t, "new channel conversation (waiting)")
	b.claim(t, b.sale, channelThread)
	channelTurn := name("m8", channelThread)
	if _, err := b.messaging.SendTurnMessage(ctx, b.tenant, b.sale, channelTurn.ID, types.TurnSendInput{ClientMessageID: uuid.NewString(), Text: "Dạ", ExpectedVersion: channelTurn.Version}); err != nil {
		t.Fatal(err)
	}
	log.expect(t, "claim and channel send", "conversation.assigned - @m8", "message.created - outbound @m8")

	// Another tenant's writes never appear in this tenant's events (tenant-scoped rows).
	var foreign int64
	if err := b.db.Raw(`SELECT count(*) FROM conversation_outbox WHERE event_type = ? AND tenant_id <> ? AND aggregate_id IN (SELECT id::text FROM messaging_turns WHERE tenant_id = ?)`,
		model.DomainEventAgentEvent, b.tenant, b.tenant).Scan(&foreign).Error; err != nil || foreign != 0 {
		t.Fatalf("agent events crossed tenants: %d %v", foreign, err)
	}
}
