//go:build w7b

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// fbMessageEvent is the agent event of a customer message on the thread's latest session, naming the thread's bot
// agent as the session's handler, as the repository emits it for a bot session.
func fbMessageEvent(t *testing.T, b botFixture, message *types.MessagingMessage) agent.AgentEvent {
	t.Helper()
	turn := b.turnOf(t, message.ThreadID)
	assignee := b.botAgentID(t)
	return agent.AgentEvent{Meta: events.NewMeta(b.tenant, "", time.Now()), EventType: agent.EventMessageCreated, TurnID: turn.ID, ThreadID: turn.ThreadID,
		TurnVersion: turn.Version, AssigneeAgentID: &assignee, MessageID: message.ID, Direction: agent.DirectionInbound}
}

func TestBotRuntimeActs(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotAuto)
	runtime, actions := b.runtime, b.actions
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")

	// Conversation records no job for a customer message; the bot worker answers through the bot action.
	message := b.customer(t, "c1", "giá áo")
	turn := b.turnOf(t, message.ThreadID)
	if len(b.proposals(t, turn.ID)) != 0 {
		t.Fatal("no job is recorded for the customer message")
	}
	first := fbMessageEvent(t, b, message)
	if err := runtime.HandleEvent(ctx, first); err != nil {
		t.Fatal(err)
	}
	if d := botDecisions(t, b, turn.ID); len(d) != 1 || d[0].Mode != types.BotDecisionAct || d[0].Status != types.BotDecisionDone || d[0].Outcome != types.ProposalAutoSent {
		t.Fatalf("act decision: %+v", d)
	}
	if out := outbound(b.detail(t, message.ThreadID)); len(out) != 1 || out[0].Body != "Dạ áo giá 200k ạ" {
		t.Fatalf("the script answer is sent: %+v", out)
	}
	// A redelivered event is handled once.
	if err := runtime.HandleEvent(ctx, first); err != nil {
		t.Fatal(err)
	}
	if d := botDecisions(t, b, turn.ID); len(d) != 1 || len(outbound(b.detail(t, message.ThreadID))) != 1 {
		t.Fatalf("a redelivered event must not act twice: %+v", d)
	}

	// An AI answer waits for its run: the callback wakes it, the next step reads the run and sends it.
	b.ai.pending = 1
	b.ai.run = types.AIRun{Route: "generate", Text: "Dạ còn size M ạ", RequiresReview: true}
	second := b.customer(t, "c1", "còn size M không")
	turn = b.turnOf(t, second.ThreadID)
	if err := runtime.HandleEvent(ctx, fbMessageEvent(t, b, second)); err != nil {
		t.Fatal(err)
	}
	decisions := botDecisions(t, b, turn.ID)
	waiting := decisions[len(decisions)-1]
	if waiting.Status != types.BotDecisionWaiting || waiting.Attempts != 1 {
		t.Fatalf("waiting for the AI run: %+v", waiting)
	}
	if n, err := runtime.RunDue(ctx); err != nil || n != 0 {
		t.Fatalf("not due before the callback: %d %v", n, err)
	}
	if err := runtime.router.Wake(ctx, b.tenant, waiting.ID); err != nil {
		t.Fatal(err)
	}
	// Another tenant's wake-up is ignored.
	if err := runtime.router.Wake(ctx, b.other, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if n, err := runtime.RunDue(ctx); err != nil || n != 1 {
		t.Fatalf("woken run advances: %d %v", n, err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Status != types.BotDecisionDone || last.Outcome != types.ProposalAutoSent {
		t.Fatalf("AI answer sent by the bot without review: %+v", last)
	}
	if len(outbound(b.detail(t, second.ThreadID))) != 2 {
		t.Fatal("the AI answer is sent automatically")
	}

	// A stale event (the session moved on) is recorded and dropped without acting.
	third := b.customer(t, "c1", "ok")
	stale := fbMessageEvent(t, b, third)
	stale.TurnVersion--
	sends := len(actions.sends)
	if err := runtime.HandleEvent(ctx, stale); err != nil {
		t.Fatal(err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Outcome != "stale" || len(actions.sends) != sends {
		t.Fatalf("stale event: %+v", last)
	}

	// A transient failure is retried later; a refused send is final and hands the conversation to the team (A5,
	// design invariant 2).
	actions.fail = errors.New("connection refused")
	fourth := b.customer(t, "c1", "giá áo")
	if err := runtime.HandleEvent(ctx, fbMessageEvent(t, b, fourth)); err != nil {
		t.Fatal(err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Status != types.BotDecisionWaiting || last.Attempts != 1 {
		t.Fatalf("transient failure retried: %+v", last)
	}
	actions.fail = ErrBotActionRefused
	fifth := b.customer(t, "c1", "giá áo")
	if err := runtime.HandleEvent(ctx, fbMessageEvent(t, b, fifth)); err != nil {
		t.Fatal(err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Outcome != "refused" {
		t.Fatalf("refused: %+v", last)
	}
	fbRequireHandedOff(t, b, "refused send", fifth.ThreadID, "ai_error")
}

// The worker acts only on an open bot session of its agent at the version of the event (design invariant 1):
// events of another agent, of a member's session, of a session that closed or of rows that no longer exist are
// dropped without a send.
func TestBotRuntimeActsOnlyOnItsOpenBotSession(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotAuto)
	runtime, actions := b.runtime, b.actions
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")

	// Another agent named on the event: not this thread's bot, ignored without a decision.
	message := b.customer(t, "c1", "giá áo")
	turn := b.turnOf(t, message.ThreadID)
	foreign := fbMessageEvent(t, b, message)
	someone := uuid.NewString()
	foreign.AssigneeAgentID = &someone
	if err := runtime.HandleEvent(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	// A member's session event names no bot agent: ignored too.
	memberEvent := fbMessageEvent(t, b, message)
	memberEvent.AssigneeAgentID = nil
	if err := runtime.HandleEvent(ctx, memberEvent); err != nil {
		t.Fatal(err)
	}
	// An event whose thread and session no longer exist (written before the R4 reset) is dropped, not retried.
	gone := fbMessageEvent(t, b, message)
	gone.ThreadID, gone.TurnID, gone.MessageID = uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := runtime.HandleEvent(ctx, gone); err != nil {
		t.Fatal(err)
	}
	if d := botDecisions(t, b, turn.ID); len(d) != 0 || len(actions.sends) != 0 {
		t.Fatalf("no decision for events the bot may not act on: %+v", d)
	}

	// The session closed (a member took over) before the bot saw the message: recorded as stale, nothing sent.
	event := fbMessageEvent(t, b, message)
	b.claim(t, b.sale, message.ThreadID)
	if err := runtime.HandleEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	if d := botDecisions(t, b, turn.ID); len(d) != 1 || d[0].Outcome != "stale" || len(actions.sends) != 0 {
		t.Fatalf("a closed session is stale: %+v", d)
	}
	// The member's own session never gets the bot's answer, even for an event that names the bot.
	member := fbMessageEvent(t, b, message)
	if err := runtime.HandleEvent(ctx, member); err != nil {
		t.Fatal(err)
	}
	if d := botDecisions(t, b, member.TurnID); len(d) != 1 || d[0].Outcome != "stale" || len(actions.sends) != 0 || len(outbound(b.detail(t, message.ThreadID))) != 0 {
		t.Fatalf("a member's session is never the bot's: %+v", d)
	}
}

// A bot agent disabled after a customer message arrived gives the unanswered message to its team (bot_off) when its
// session is still open at the event's version; otherwise it does nothing.
func TestBotRuntimeDisabledBotHandsOver(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	message := b.customer(t, "c1", "alo")
	other := b.customer(t, "c2", "alo")
	event, otherEvent := fbMessageEvent(t, b, message), fbMessageEvent(t, b, other)
	b.claim(t, b.sale, other.ThreadID)
	b.setBot(t, false, true)
	if err := b.runtime.HandleEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	if err := b.runtime.HandleEvent(ctx, otherEvent); err != nil {
		t.Fatal(err)
	}
	turn := fbRequireHandedOff(t, b, "disabled bot", message.ThreadID, types.HandoffReasonBotOff)
	if d := botDecisions(t, b, turn.ID); len(d) != 1 || d[0].Outcome != types.ProposalHandedOff || d[0].Route != types.RouteHandoff || len(b.ai.started) != 0 {
		t.Fatalf("the bot_off handoff is recorded without asking the AI: %+v", d)
	}
	if d := botDecisions(t, b, otherEvent.TurnID); len(d) != 0 {
		t.Fatalf("a session the bot no longer has is left alone: %+v", d)
	}
	b.requireThread(t, "member's thread", other.ThreadID, types.ThreadMember, "")
}

// Ask-bot (P9b): the member's request is recorded for the bot worker, which answers with a draft for that member on
// the session they handle; the request is shown as the bot preparing a reply meanwhile.
func TestBotRuntimeAnswersAskBot(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotAuto)
	bot := b.botAgentID(t)
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần size nào ạ?"}
	message := b.customer(t, "c1", "alo")
	claimed := b.claim(t, b.sale, message.ThreadID)
	b.route(t)
	turn := *claimed.Turn
	job, err := b.messaging.AskBot(ctx, b.tenant, b.sale, turn.ID, turn.Version)
	if err != nil || job.Status != types.ProposalRouting || job.RequestedBy != b.sale {
		t.Fatalf("ask-bot: %+v %v", job, err)
	}
	if d := b.detail(t, message.ThreadID); len(d.Proposals) != 1 || d.Proposals[0].Proposal.Status != types.ProposalRouting {
		t.Fatalf("the desk shows the bot preparing a reply: %+v", d.Proposals)
	}
	if b.route(t) != 1 {
		t.Fatal("the bot answers the request")
	}
	d := b.detail(t, message.ThreadID)
	if len(d.Proposals) != 1 || d.Proposals[0].Proposal.Status != types.ProposalPending || d.Proposals[0].Proposal.RequestedBy != b.sale || len(outbound(d)) != 0 {
		t.Fatalf("a draft for the member, never sent: %+v", d.Proposals)
	}
	if after := b.turnOf(t, message.ThreadID); !after.HandledBy(b.sale) || after.ID != turn.ID {
		t.Fatalf("the bot's draft never changes who handles the session: %+v", after)
	}
	current := b.turnOf(t, message.ThreadID).Version
	// A forged request is refused: no such request, or a request of another member.
	_, sendErr := b.messaging.BotSend(ctx, b.tenant, bot, turn.ID, types.BotSendInput{ExpectedVersion: current,
		RequestID: uuid.NewString(), RequestedBy: b.peer, Route: types.RouteClarify, Source: types.SourceAI, Text: "x"})
	requirePlainStatus(t, "forged request", sendErr, 403)
	// A requested draft never hands over even when the bot proposes a handoff: the session is unchanged.
	second, err := b.messaging.AskBot(ctx, b.tenant, b.sale, turn.ID, current)
	if err != nil {
		t.Fatal(err)
	}
	// The recorded request is the requester's: answering it in another member's name is refused.
	_, sendErr = b.messaging.BotSend(ctx, b.tenant, bot, turn.ID, types.BotSendInput{ExpectedVersion: current,
		RequestID: second.ID, RequestedBy: b.peer, Route: types.RouteClarify, Source: types.SourceAI, Text: "x"})
	requirePlainStatus(t, "request of another member", sendErr, 403)
	b.ai.run = types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}
	b.route(t)
	if after := b.turnOf(t, message.ThreadID); !after.HandledBy(b.sale) || !after.Open() {
		t.Fatalf("a member's request never hands the session over: %+v", after)
	}
	rows := b.proposals(t, turn.ID)
	if last := rows[len(rows)-1]; last.Status != types.ProposalNoCandidate {
		t.Fatalf("a handoff answer to a member's request proposes nothing: %+v", last)
	}
	b.requireThread(t, "after the request", message.ThreadID, types.ThreadMember, "")
}
