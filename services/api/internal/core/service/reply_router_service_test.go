//go:build w7b

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
)

// The bot's decision logic (the reply router) on the target model (EPIC-013 R4): it answers on its own open bot
// session; a handover closes that session (handed_off) and leaves the thread waiting for the agent's team with the
// reason; a member who takes the conversation first fences the bot's work.

// fbRequireHandedOff checks that the thread's bot session closed with a handover and the thread waits with reason.
func fbRequireHandedOff(t *testing.T, b botFixture, step, thread, reason string) types.MessagingTurn {
	t.Helper()
	b.requireThread(t, step, thread, types.ThreadWaiting, reason)
	turn := b.turnOf(t, thread)
	if turn.Open() || turn.HandlerKind != types.HandlerBot || turn.CloseCause != types.TurnCloseHandedOff || turn.HandoffReason != reason || turn.ReviewPending {
		t.Fatalf("%s: the bot session must close handed off with reason %s: %+v", step, reason, turn)
	}
	return turn
}

// fbRequireBotSession checks that the thread is the bot's with its open bot session and returns the session.
func fbRequireBotSession(t *testing.T, b botFixture, step, thread string) types.MessagingTurn {
	t.Helper()
	b.requireThread(t, step, thread, types.ThreadBot, "")
	turn := b.turnOf(t, thread)
	if !turn.BotSession() {
		t.Fatalf("%s: want the open bot session, got %+v", step, turn)
	}
	return turn
}

func TestRouterScriptHitWithReviewNeverSendsWithoutStaff(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	version := b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	message := b.customer(t, "c1", "Shop ơi cho hỏi GIÁ ÁO này?")
	if b.route(t) != 1 || len(b.ai.started) != 0 {
		t.Fatal("a script hit must not call the AI model")
	}
	for range 3 {
		b.route(t)
	}
	detail := b.detail(t, message.ThreadID)
	if len(outbound(detail)) != 0 {
		t.Fatal("a bot agent with review must never send without a staff action")
	}
	if len(detail.Proposals) != 1 {
		t.Fatal("expected one live proposal", detail.Proposals)
	}
	p := detail.Proposals[0]
	if p.Proposal.Status != types.ProposalPending || p.Proposal.Route != types.RouteScript || p.Proposal.Source != types.SourceScript || p.Proposal.ScriptVersionID != version.ID ||
		p.Proposal.Text != "Dạ áo giá 200k ạ" || p.Stale || p.ScriptName != "giá áo" || p.ScriptVersion != 1 || p.Proposal.DraftMessageID == "" {
		t.Fatalf("unexpected proposal %+v", p)
	}
	turn := fbRequireBotSession(t, b, "script hit", message.ThreadID)
	if p.Proposal.TurnID != turn.ID || !turn.ReviewPending {
		t.Fatalf("the proposal belongs to the bot's session, which waits for review: %+v %+v", p.Proposal, turn)
	}
	// A newer customer message supersedes the older proposal; the session keeps one live proposal.
	b.customer(t, "c1", "còn màu đen không")
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn muốn hỏi mẫu nào ạ?"}
	b.route(t)
	rows := b.proposals(t, turn.ID)
	if len(rows) != 2 || rows[0].Status != types.ProposalSuperseded || rows[1].Status != types.ProposalPending {
		t.Fatal("newer message must supersede the older proposal", rows)
	}
	if after := fbRequireBotSession(t, b, "newer message", message.ThreadID); after.ID != turn.ID {
		t.Fatal("a newer customer message continues the same bot session", after)
	}
}

func TestRouterBranchSelectionWithFakeAI(t *testing.T) {
	cases := []struct {
		name                        string
		run                         types.AIRun
		err                         error
		status, route, source, text string
		handoff                     string
	}{
		{"ai answer", types.AIRun{Route: "generate", Text: "Áo này giá 200k"}, nil, types.ProposalPending, types.RouteAnswer, types.SourceAI, "Áo này giá 200k", ""},
		{"clarification", types.AIRun{Route: "clarify", Text: "Bạn hỏi mẫu nào ạ?"}, nil, types.ProposalPending, types.RouteClarify, types.SourceAI, "Bạn hỏi mẫu nào ạ?", ""},
		{"handoff", types.AIRun{Route: "human", Reason: "human_review_required"}, nil, types.ProposalHandedOff, types.RouteHandoff, "", "", "insufficient_information"},
		{"handoff with a known reason", types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}, nil, types.ProposalHandedOff, types.RouteHandoff, "", "", "customer_requested_staff"},
		{"ai failure", types.AIRun{Status: types.AIRunFailed}, nil, types.ProposalHandedOff, types.RouteHandoff, "", "", "ai_error"},
		{"ai not configured", types.AIRun{}, types.ErrAIUnavailable, types.ProposalHandedOff, types.RouteHandoff, "", "", "ai_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newBotFixture(t, setupBotReview)
			b.activeScript(t, "phí ship", "Phí ship 30k")
			b.ai.run, b.ai.err = tc.run, tc.err
			message := b.customer(t, "c1", "áo này giá bao nhiêu")
			bot := b.turnOf(t, message.ThreadID)
			b.route(t)
			if len(b.ai.started) != 1 {
				t.Fatal("no script matched, so the AI must be asked once")
			}
			req := b.ai.started[0]
			if req.TenantID != b.tenant || req.TurnID != bot.ID || req.Message != "áo này giá bao nhiêu" || len(req.Scripts) != 1 || req.Scripts[0].Trigger != "phí ship" {
				t.Fatalf("unexpected AI request %+v", req)
			}
			rows := b.proposals(t, bot.ID)
			p := rows[len(rows)-1]
			if p.Status != tc.status || deref(p.Route) != tc.route || deref(p.Source) != tc.source || deref(p.Text) != tc.text {
				t.Fatalf("unexpected proposal %+v", p)
			}
			if tc.source == types.SourceAI && deref(p.AIRunID) != p.ID {
				t.Fatal("an AI proposal must record its run ID as source")
			}
			if tc.handoff != "" {
				closed := fbRequireHandedOff(t, b, tc.name, message.ThreadID, tc.handoff)
				if closed.ID != bot.ID || auditCount(t, b.db, b.tenant, bot.ID, "messaging.handoff") != 1 {
					t.Fatal("the router's handoff closes the bot's own session and is audited", closed)
				}
				// The customer's next message waits with the thread; no session opens and the bot is not asked.
				b.customer(t, "c1", "alo?")
				b.route(t)
				b.requireThread(t, "after the handoff", message.ThreadID, types.ThreadWaiting, tc.handoff)
				if b.turnOf(t, message.ThreadID).ID != bot.ID || len(b.ai.started) != 1 {
					t.Fatal("a waiting thread opens no session and asks no bot")
				}
			} else {
				fbRequireBotSession(t, b, tc.name, message.ThreadID)
			}
			if len(outbound(b.detail(t, message.ThreadID))) != 0 {
				t.Fatal("review mode sent a message")
			}
		})
	}
}

func TestRouterPollsAcceptedAIRunWithoutBlocking(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	b.ai.pending = 1
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	if b.route(t) != 0 {
		t.Fatal("a running AI run must not be decided")
	}
	turn := b.turnOf(t, message.ThreadID)
	if d := botDecisions(t, b, turn.ID); len(d) != 1 || d[0].Status != types.BotDecisionWaiting || d[0].Attempts != 1 || routingJobs(t, b, turn.ID) != 1 {
		t.Fatal("the work must wait for the next poll", d)
	}
	b.router.now = func() time.Time { return time.Now().UTC().Add(time.Minute) }
	if b.route(t) != 1 || b.ai.polled != 1 || len(b.ai.started) != 1 {
		t.Fatal("the second run must poll the same run, not start another")
	}
	if rows := b.proposals(t, turn.ID); len(rows) != 1 || rows[0].Status != types.ProposalPending {
		t.Fatal(rows)
	}
}

// A run that is still being polled when a member takes the conversation over is dropped without reading its result.
func TestRouterDropsPolledRunAfterTakeover(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	b.ai.pending = 1
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	if b.route(t) != 0 {
		t.Fatal("a running AI run must not be decided")
	}
	bot := b.turnOf(t, message.ThreadID)
	b.claim(t, b.sale, message.ThreadID)
	b.router.now = func() time.Time { return time.Now().UTC().Add(time.Minute) }
	b.route(t)
	d := botDecisions(t, b, bot.ID)
	if len(d) != 1 || d[0].Status != types.BotDecisionDone || d[0].Outcome != "stale" || b.ai.polled != 0 {
		t.Fatalf("the closed bot session fences the run before its result is read: %+v polled=%d", d, b.ai.polled)
	}
	if len(outbound(b.detail(t, message.ThreadID))) != 0 || len(b.proposals(t, bot.ID)) != 0 {
		t.Fatal("nothing is proposed or sent for a session that closed")
	}
}

func TestRouterRestartsAIRunThatNeverReachedTheService(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	// The first StartRun fails in transport before the AI service stores the run.
	b.ai.startErrs = []error{errors.New("AI run request failed")}
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	if b.route(t) != 0 {
		t.Fatal("a transient StartRun failure must wait for a retry, not decide")
	}
	turn := b.turnOf(t, message.ThreadID)
	if d := botDecisions(t, b, turn.ID); len(d) != 1 || d[0].Status != types.BotDecisionWaiting || d[0].Attempts != 1 {
		t.Fatal("the work must wait for the next attempt", d)
	}
	// The next attempt finds no run (NOT_FOUND) and starts it again with the same run ID.
	b.router.now = func() time.Time { return time.Now().UTC().Add(time.Minute) }
	if b.route(t) != 1 || b.ai.polled != 1 || len(b.ai.started) != 2 {
		t.Fatalf("a missing run must be started again: polled=%d started=%d", b.ai.polled, len(b.ai.started))
	}
	rows := b.proposals(t, turn.ID)
	if b.ai.started[0].RunID != rows[0].ID || b.ai.started[1].RunID != rows[0].ID {
		t.Fatal("a restarted run must keep the job's run ID")
	}
	if rows[0].Status != types.ProposalPending || deref(rows[0].Route) != types.RouteClarify {
		t.Fatal("the restarted run's candidate must be proposed", rows[0])
	}
	if after := fbRequireBotSession(t, b, "recovered run", message.ThreadID); after.ID != turn.ID {
		t.Fatal("a recovered run must not hand the conversation off", after)
	}
}

func TestRouterHandsOffWhenRunIDHoldsDifferentInput(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	b.ai.err = types.ErrAIRunConflict
	message := b.customer(t, "c1", "alo")
	if b.route(t) != 1 || b.ai.polled != 0 {
		t.Fatal("a run conflict must be decided without reading the conflicting run")
	}
	turn := fbRequireHandedOff(t, b, "run conflict", message.ThreadID, "ai_error")
	rows := b.proposals(t, turn.ID)
	if rows[0].Status != types.ProposalHandedOff || deref(rows[0].Reason) != "ai_run_conflict" || deref(rows[0].Text) != "" {
		t.Fatal("a run conflict must hand off with a sanitized reason", rows[0])
	}
	if len(outbound(b.detail(t, message.ThreadID))) != 0 {
		t.Fatal("a run conflict must not send anything")
	}
}

func TestAutoSendSendsOnlyWhileEligible(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	ctx := context.Background()

	// Eligible: the bot's own open session at the revision it saw -> the bot sends the script answer.
	message := b.customer(t, "c1", "giá áo")
	b.route(t)
	detail := b.detail(t, message.ThreadID)
	sent := outbound(detail)
	if len(sent) != 1 || sent[0].ActorID != types.BotActorID || sent[0].Body != "Dạ áo giá 200k ạ" || sent[0].Status != "simulated" || sent[0].AuthorAgentID != b.botAgentID(t) {
		t.Fatalf("an enabled bot without review must send an eligible reply as its agent: %+v", sent)
	}
	rows := b.proposals(t, detail.Conversation.Turn.ID)
	if rows[0].Status != types.ProposalAutoSent || deref(rows[0].SentMessageID) != sent[0].ID {
		t.Fatal(rows[0])
	}
	fbRequireBotSession(t, b, "auto send", message.ThreadID)

	// Not eligible: a member takes the conversation over before the bot runs -> the work is fenced, nothing is sent.
	other := b.customer(t, "c2", "giá áo")
	bot := b.turnOf(t, other.ThreadID)
	b.claim(t, b.sale, other.ThreadID)
	b.route(t)
	if len(outbound(b.detail(t, other.ThreadID))) != 0 || len(b.proposals(t, bot.ID)) != 0 {
		t.Fatal("a takeover must stop the pending automatic send")
	}
	if d := botDecisions(t, b, bot.ID); len(d) != 1 || d[0].Outcome != "stale" {
		t.Fatalf("the bot records the message as stale: %+v", d)
	}

	// Not eligible: a member's ask-bot draft is never sent automatically, even without review.
	third := b.customer(t, "c3", "xin chào")
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	b.route(t) // auto-sends the clarification
	turn := b.turnOf(t, third.ThreadID)
	_, err := b.messaging.AskBot(ctx, b.tenant, "stranger", turn.ID, turn.Version)
	requirePlainStatus(t, "non-member ask-bot", err, 403)
	_, err = b.messaging.AskBot(ctx, b.tenant, b.peer, turn.ID, turn.Version+1)
	requireVersionConflict(t, "stale ask-bot", err, turn)
	if _, err := b.messaging.AskBot(ctx, b.tenant, b.peer, turn.ID, turn.Version); err != nil {
		t.Fatal(err)
	}
	b.route(t)
	rows = b.proposals(t, turn.ID)
	if last := rows[len(rows)-1]; last.Status != types.ProposalPending || deref(last.RequestedBy) != b.peer || len(outbound(b.detail(t, third.ThreadID))) != 1 {
		t.Fatal("a requested draft must wait for staff", rows)
	}
	if after := fbRequireBotSession(t, b, "ask-bot on the bot session", third.ThreadID); after.ID != turn.ID {
		t.Fatal("asking the bot never changes who handles the conversation", after)
	}
}

// changingScripts reads the active scripts, then runs change: the script lifecycle moves after the router read it.
type changingScripts struct {
	ReplyScriptSource
	change func()
}

func (c changingScripts) ActiveScriptVersions(ctx context.Context, tenant string) ([]types.ActiveScriptVersion, *apperrors.Error) {
	versions, err := c.ReplyScriptSource.ActiveScriptVersions(ctx, tenant)
	if err == nil && c.change != nil {
		c.change()
	}
	return versions, err
}

func TestAutoSendSkipsScriptDeactivatedOrArchivedAfterRouting(t *testing.T) {
	for _, transition := range []string{"deactivate", "archive"} {
		t.Run(transition, func(t *testing.T) {
			b := newBotFixture(t, setupBotAuto)
			ctx := context.Background()
			version := b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
			b.router.scripts = changingScripts{ReplyScriptSource: b.scripts, change: func() {
				script, err := b.scripts.Get(ctx, b.tenant, b.owner, version.ScriptID)
				if err != nil {
					t.Error(err)
					return
				}
				if transition == "deactivate" {
					_, err = b.scripts.Deactivate(ctx, b.tenant, b.owner, script.ID, script.Version)
				} else {
					_, err = b.scripts.Archive(ctx, b.tenant, b.owner, script.ID, script.Version)
				}
				if err != nil {
					t.Error(err)
				}
			}}
			message := b.customer(t, "c1", "giá áo")
			if b.route(t) != 1 || len(b.ai.started) != 0 {
				t.Fatal("the script hit must be decided without the AI")
			}
			detail := b.detail(t, message.ThreadID)
			if len(outbound(detail)) != 0 {
				t.Fatal("a script that is no longer active must not be sent automatically")
			}
			rows := b.proposals(t, detail.Conversation.Turn.ID)
			if p := rows[0]; p.Status != types.ProposalHandedOff || deref(p.Reason) != "script_inactive" || deref(p.Text) != "" || deref(p.ScriptVersionID) != "" {
				t.Fatalf("the proposal must end handed off, not sendable: %+v", p)
			}
			// Regression: the customer's message must not sit unanswered with a bot nobody watches (invariant 2).
			fbRequireHandedOff(t, b, transition, message.ThreadID, "insufficient_information")
			if len(detail.Proposals) != 0 {
				t.Fatalf("no live proposal after the handoff: %+v", detail.Proposals)
			}
			if b.route(t) != 0 || len(outbound(b.detail(t, message.ThreadID))) != 0 {
				t.Fatal("nothing may be sent after the handoff")
			}
		})
	}
}

func TestAutoSendChannelIntentIsCancelledByTakeoverUntilDispatched(t *testing.T) {
	f, channels, _ := channelServiceFixture(t)
	ctx := context.Background()
	b := botFixtureFrom(t, f)
	b.setAgent(t, setupBotAuto)
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
	conn := connected[0]
	in := NewIngressService(repository.NewIngressRepository(f.db))
	receive := func(key, id string) types.MessagingThread {
		e := messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: conn.ID, ConnectionVersion: conn.Version, AccountID: "page-a", ConversationKey: key, MessageID: id, SourceIdentity: "message:" + id, Sender: key, Recipient: "page-a", Direction: "inbound", Text: "giá áo", SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
		if err := in.Consume(ctx, e); err != nil {
			t.Fatal(err)
		}
		b.route(t)
		return customerThread(t, f.db, f.tenant, key)
	}
	intentOf := func(thread string) (messagingmodel.OutboundIntent, messagingmodel.Message) {
		var msg messagingmodel.Message
		if err := f.db.Where("tenant_id = ? AND thread_id = ? AND actor_id = ? AND status = 'channel'", f.tenant, thread, types.BotActorID).First(&msg).Error; err != nil {
			t.Fatal("the bot must create its channel message", err)
		}
		var intent messagingmodel.OutboundIntent
		if err := f.db.Where("tenant_id = ? AND message_id = ?", f.tenant, msg.ID).First(&intent).Error; err != nil {
			t.Fatal(err)
		}
		return intent, msg
	}

	// Undispatched: the outbox event is still pending, so the takeover cancels the send.
	thread := receive("psid-1", "m1")
	intent, _ := intentOf(thread.ID)
	if intent.Status != types.IntentPending {
		t.Fatal("the bot must enqueue an outbound intent", intent)
	}
	bot := b.turnOf(t, thread.ID)
	taken := b.claim(t, f.sale, thread.ID)
	if taken.Turn.ID == bot.ID {
		t.Fatal("a takeover opens the member's own session")
	}
	if closed := loadTurn(t, f.db, f.tenant, bot.ID); closed.Open() || closed.CloseCause != types.TurnCloseTakenOver || closed.ClosedBy != f.sale {
		t.Fatalf("the bot session closes taken over: %+v", closed)
	}
	intent, msg := intentOf(thread.ID)
	var event model.DomainEvent
	f.db.Table("conversation_outbox").Where("aggregate_id = ?", intent.ID).First(&event)
	if intent.Status != types.IntentCancelled || msg.DeliveryStatus != types.DeliveryFailed || deref(msg.DeliveryErrorReason) != types.DeliveryCancelledReason || event.State != model.DomainEventStateCancelled {
		t.Fatalf("takeover must cancel the undispatched bot send: %+v %+v %s", intent, msg, event.State)
	}

	// Dispatched: once the relay published the event, the send is reconciled from the connector, not cancelled.
	thread = receive("psid-2", "m2")
	intent, _ = intentOf(thread.ID)
	if err := f.db.Table("conversation_outbox").Where("aggregate_id = ?", intent.ID).Update("state", "published").Error; err != nil {
		t.Fatal(err)
	}
	b.claim(t, f.sale, thread.ID)
	if intent, msg = intentOf(thread.ID); intent.Status != types.IntentPending || msg.DeliveryStatus != types.DeliverySending {
		t.Fatal("a dispatched send must stay pending for reconciliation", intent, msg)
	}
}
