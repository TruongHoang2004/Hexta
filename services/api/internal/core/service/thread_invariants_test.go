package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
)

// The seven invariants of the thread, agent and session design (section 8), one test each, named after the
// invariant. Other tests cover the same rules path by path; these walk each invariant end to end through the services
// and, where it is a data property, through the read-only thread state checker (cmd/thread-state-check).

// requireConsistentThreads runs the thread state checker over the tenant and fails on any finding.
func requireConsistentThreads(t *testing.T, b botFixture, step string) repository.ThreadStateReport {
	t.Helper()
	report, err := repository.NewThreadStateRepository(b.db).ThreadStateCheck(context.Background(), b.tenant, 5)
	if err != nil {
		t.Fatal(err)
	}
	if report.Findings != 0 {
		t.Fatalf("%s: thread state findings %+v", step, report.Checks)
	}
	return report
}

// Invariant 1: a bot acts only on its own open bot session; a session a member handles is never written by a bot.
func TestInvariant1BotActsOnlyOnItsOwnOpenBotSession(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	bot, team := b.tenantAgents(t)
	answer := types.BotSendInput{Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ mình cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	botSession := b.turnOf(t, message.ThreadID)

	// Only the thread's own bot agent acts on its open bot session.
	for name, agentID := range map[string]string{"another agent": uuid.NewString(), "the team agent": team.ID} {
		_, err := botSend(b, agentID, botSession, answer)
		requirePlainStatus(t, name, err, 403)
		_, err = b.messaging.BotHandoff(ctx, b.tenant, agentID, botSession.ID, botSession.Version, "customer_requested_staff")
		requirePlainStatus(t, name+" handover", err, 403)
	}

	// Once a member takes over, the bot writes nothing: not on the member's session, not on its own closed one.
	member := *b.claim(t, b.sale, message.ThreadID).Turn
	_, err := botSend(b, bot.ID, member, answer)
	requirePlainStatus(t, "bot send on a member session", err, 403)
	_, err = b.messaging.BotHandoff(ctx, b.tenant, bot.ID, member.ID, member.Version, "customer_requested_staff")
	requirePlainStatus(t, "bot handover of a member session", err, 403)
	closed := loadTurn(t, b.db, b.tenant, botSession.ID)
	_, err = botSend(b, bot.ID, closed, answer)
	requirePlainStatus(t, "bot send on its closed session", err, 409)
	if after := b.turnOf(t, message.ThreadID); after.ID != member.ID || after.Version != member.Version || len(b.proposals(t, member.ID)) != 0 ||
		len(outbound(b.detail(t, message.ThreadID))) != 0 {
		t.Fatal("the bot wrote on a session it does not handle", after)
	}
}

// Invariant 2: a conversation never ends in silence: a bot that cannot act leaves the thread waiting for its team.
func TestInvariant2BotThatCannotActLeavesTheThreadWaiting(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	bot := b.botAgentID(t)

	// The bot hands over: its session closes and the thread waits with the bot's reason.
	handed := b.customer(t, "handed", "cho gặp nhân viên")
	session := b.turnOf(t, handed.ThreadID)
	if _, err := b.messaging.BotHandoff(ctx, b.tenant, bot, session.ID, session.Version, "customer_requested_staff"); err != nil {
		t.Fatal(err)
	}
	b.requireThread(t, "bot handover", handed.ThreadID, types.ThreadWaiting, "customer_requested_staff")

	// The bot's AI fails: the bot worker hands over with ai_error instead of leaving the customer unanswered.
	b.ai.err = errors.New("transport down")
	failed := b.customer(t, "failed", "alo")
	b.route(t)
	// The run keeps failing until its last attempt.
	if err := b.db.Table("bot_runtime_decisions").Where("tenant_id = ? AND status = ?", b.tenant, types.BotDecisionWaiting).
		Updates(map[string]any{"attempts": replyAIMaxAttempts - 1, "available_at": time.Now().UTC().Add(-time.Second)}).Error; err != nil {
		t.Fatal(err)
	}
	b.route(t)
	b.requireThread(t, "AI failure", failed.ThreadID, types.ThreadWaiting, "ai_error")
	b.ai.err = nil

	// The bot agent is turned off: its open session hands over at the next customer message, and a new conversation
	// waits from the start. Nothing stays with a bot nobody runs.
	open := b.customer(t, "open", "alo")
	b.setBot(t, false, true)
	b.customer(t, "open", "còn đó không")
	b.requireThread(t, "bot off, open session", open.ThreadID, types.ThreadWaiting, types.HandoffReasonBotOff)
	fresh := b.customer(t, "fresh", "alo")
	b.requireThread(t, "bot off, new conversation", fresh.ThreadID, types.ThreadWaiting, types.HandoffReasonBotOff)
	for _, thread := range []string{handed.ThreadID, failed.ThreadID, open.ThreadID, fresh.ThreadID} {
		if len(outbound(b.detail(t, thread))) != 0 {
			t.Fatal("a bot that cannot act sends nothing", thread)
		}
	}
	if count, listed := b.waiting(t); count != 4 || len(listed) != 4 {
		t.Fatal("every conversation the bot could not handle waits for the team", count, listed)
	}
	requireConsistentThreads(t, b, "after the handovers")
}

// Invariant 3: at most one open session per thread, and at most one engaged thread per connection and customer.
func TestInvariant3OneOpenSessionPerThreadAndOneEngagedThreadPerCustomer(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupTeam)
	message := b.customer(t, "c1", "alo")
	thread := b.thread(t, message.ThreadID)

	// Two members claim the same waiting thread at the same version: exactly one session opens.
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, actor := range []string{b.sale, b.peer} {
		wg.Go(func() {
			_, err := b.messaging.ClaimThread(ctx, b.tenant, actor, thread.ID, thread.Version)
			if err != nil {
				results <- err
				return
			}
			results <- nil
		})
	}
	wg.Wait()
	close(results)
	won := 0
	for err := range results {
		if err == nil {
			won++
		}
	}
	var open int64
	if err := b.db.Model(&messagingmodel.Turn{}).Where("tenant_id = ? AND thread_id = ? AND lifecycle = ?", b.tenant, thread.ID, types.TurnOpen).Count(&open).Error; err != nil {
		t.Fatal(err)
	}
	if won != 1 || open != 1 {
		t.Fatalf("concurrent claims: %d won, %d open sessions", won, open)
	}

	// The default agent changes while the bot holds a customer: their next message closes the bot session (rerouted)
	// and goes to a thread of the new agent, so the customer still has exactly one engaged thread.
	b.setAgent(t, setupBotReview)
	engaged := b.customer(t, "c2", "alo")
	b.setAgent(t, setupTeam)
	next := b.customer(t, "c2", "còn đó không")
	if next.ThreadID == engaged.ThreadID {
		t.Fatal("a message after the agent change must go to the new agent's thread")
	}
	b.requireThread(t, "old bot thread", engaged.ThreadID, types.ThreadIdle, "")
	b.requireThread(t, "new agent's thread", next.ThreadID, types.ThreadWaiting, types.WaitingNewConversation)
	if closed := b.turnOf(t, engaged.ThreadID); closed.Open() || closed.CloseCause != types.TurnCloseRerouted {
		t.Fatalf("the old bot session closes rerouted: %+v", closed)
	}
	// The database refuses a second engaged thread for the customer outright.
	stray := messagingmodel.Thread{ID: messagingID(), TenantID: b.tenant, ExternalKey: "c2", DisplayName: "Customer", AgentID: b.botAgentID(t),
		State: types.ThreadWaiting, Version: 1}
	if err := b.db.Exec(`INSERT INTO messaging_threads (id, tenant_id, external_key, display_name, agent_id, state, version, waiting_since, waiting_reason, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 1, now(), 'new_conversation', now(), now())`, stray.ID, stray.TenantID, stray.ExternalKey, stray.DisplayName, stray.AgentID, stray.State).Error; err == nil {
		t.Fatal("a second engaged thread of one customer must violate the engaged-thread index")
	}
	report := requireConsistentThreads(t, b, "after the claims and the agent change")
	if report.OpenSessions != 1 {
		t.Fatalf("open sessions %d, want the claimed one", report.OpenSessions)
	}
}

// Invariant 4: a session has one handler from open to close and is never reopened.
func TestInvariant4SessionKeepsOneHandlerAndIsNeverReopened(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	message := b.customer(t, "c1", "alo")
	thread := message.ThreadID
	type handler struct{ kind, member string }
	opened := map[string]handler{}
	record := func(step string) {
		t.Helper()
		turn := b.turnOf(t, thread)
		if _, seen := opened[turn.ID]; seen {
			t.Fatalf("%s: session %s was reopened", step, turn.ID)
		}
		opened[turn.ID] = handler{turn.HandlerKind, turn.HandlerMemberID}
	}
	record("bot session")
	b.claim(t, b.sale, thread)
	record("take over")
	b.assign(t, thread, b.peer)
	record("assign")
	b.release(t, b.peer, thread, "")
	b.claim(t, b.sale, thread)
	record("claim after release")
	b.returnToBot(t, b.sale, thread)
	record("return to the bot")
	last := b.turnOf(t, thread)
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.owner, last.ID, closeInput(last.Version)); err != nil {
		t.Fatal(err)
	}
	b.customer(t, "c1", "lại là mình")
	record("next conversation")

	var rows []messagingmodel.Turn
	if err := b.db.Where("tenant_id = ? AND thread_id = ?", b.tenant, thread).Order("first_seq, id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(opened) {
		t.Fatalf("%d sessions stored, %d opened", len(rows), len(opened))
	}
	openCount := 0
	for _, row := range rows {
		want := opened[row.ID]
		if row.HandlerKind != want.kind || deref(row.HandlerMemberID) != want.member {
			t.Fatalf("session %s changed handler: %s/%s, opened as %s/%s", row.ID, row.HandlerKind, deref(row.HandlerMemberID), want.kind, want.member)
		}
		if row.Lifecycle == types.TurnOpen {
			openCount++
		}
	}
	if openCount != 1 {
		t.Fatalf("open sessions %d, want the newest only", openCount)
	}
	// A closed session takes no further action from its former handler.
	released := rows[2]
	if released.Lifecycle != types.TurnClosed || deref(released.HandlerMemberID) != b.peer {
		t.Fatalf("setup: the peer's released session %+v", released)
	}
	closed := loadTurn(t, b.db, b.tenant, released.ID)
	_, err := b.messaging.SendSimulation(ctx, b.tenant, b.peer, closed.ID, types.MessagingCommand{ExpectedVersion: closed.Version, ContextRevision: closed.ContextRevision, Body: "late", RequestKey: uuid.NewString()})
	requireSalesStatus(t, err, 403)
	_, err = b.messaging.TransferTurn(ctx, b.tenant, b.peer, closed.ID, types.TurnTransferInput{ExpectedVersion: closed.Version, To: types.TransferToTeam})
	requirePlainStatus(t, "transfer a closed session", err, 409)
	requireConsistentThreads(t, b, "after the handler changes")
}

// Invariant 5: thread_seq is dense and increasing per thread; session ranges are disjoint and increasing.
func TestInvariant5DenseThreadSeqAndDisjointSessionRanges(t *testing.T) {
	b := newBotFixture(t, setupTeam)
	message := b.customer(t, "c1", "alo")
	thread := message.ThreadID
	b.customer(t, "c1", "có ai không") // both wait outside every session
	b.claim(t, b.sale, thread)
	b.reply(t, b.sale, thread, "Dạ")
	b.customer(t, "c1", "cảm ơn")
	b.release(t, b.sale, thread, "")
	b.customer(t, "c1", "alo?") // waits again
	b.claim(t, b.peer, thread)
	b.reply(t, b.peer, thread, "Dạ shop đây")

	var numbers []int64
	if err := b.db.Raw(`SELECT thread_seq FROM messaging_messages WHERE tenant_id = ? AND thread_id = ? AND thread_seq IS NOT NULL ORDER BY thread_seq`,
		b.tenant, thread).Scan(&numbers).Error; err != nil {
		t.Fatal(err)
	}
	for i, n := range numbers {
		if n != int64(i+1) {
			t.Fatalf("numbers are not dense from 1: %v", numbers)
		}
	}
	if current := b.thread(t, thread); current.LastSeq != int64(len(numbers)) || len(numbers) != 6 {
		t.Fatalf("last_seq %d for %d messages", current.LastSeq, len(numbers))
	}
	sessions, err := b.messaging.Sessions(context.Background(), b.tenant, b.sale, thread, types.MessagingQuery{Limit: 10})
	if err != nil || len(sessions.Items) != 2 {
		t.Fatal("two sessions", sessions, err)
	}
	newer, older := sessions.Items[0].Turn, sessions.Items[1].Turn
	// Messages 1-2 waited, the first session held 3-4, message 5 waited, the second session holds 6 on.
	if older.FirstSeq != 3 || older.LastSeq == nil || *older.LastSeq != 4 || newer.FirstSeq != 6 || newer.LastSeq != nil {
		t.Fatalf("ranges: older %d-%v, newer %d-%v", older.FirstSeq, older.LastSeq, newer.FirstSeq, newer.LastSeq)
	}
	if findings := testutil.ThreadSeqFindings(t, b.db); len(findings) != 0 {
		t.Fatal("numbering check", findings)
	}
	requireConsistentThreads(t, b, "after waits and sessions")
}

// Invariant 6: AI-written text reaches a customer only through the bot agent's review policy.
func TestInvariant6AITextReachesTheCustomerOnlyThroughTheReviewPolicy(t *testing.T) {
	for _, tc := range []struct {
		setup string
		sent  bool
	}{{setupBotReview, false}, {setupBotAuto, true}} {
		t.Run(tc.setup, func(t *testing.T) {
			b := newBotFixture(t, tc.setup)
			b.ai.run = types.AIRun{Route: "generate", Text: "Dạ áo len còn ạ"}
			message := b.customer(t, "c1", "áo len còn không")
			b.route(t)
			detail := b.detail(t, message.ThreadID)
			sent := outbound(detail)
			if tc.sent != (len(sent) == 1) || detail.Conversation.Turn.ReviewPending == tc.sent {
				t.Fatalf("review policy %s: sent %+v, review pending %v", tc.setup, sent, detail.Conversation.Turn.ReviewPending)
			}
			if !tc.sent && (len(detail.Proposals) != 1 || detail.Proposals[0].Proposal.DraftMessageID == "") {
				t.Fatal("under review the answer waits as a draft", detail.Proposals)
			}
			// A playbook review hold keeps the text back even without review.
			b.ai.run = types.AIRun{Route: "generate", Text: "Dạ áo len còn ạ", Reason: ReasonPlaybookReview}
			held := b.customer(t, "c2", "áo len còn không")
			b.route(t)
			if len(outbound(b.detail(t, held.ThreadID))) != 0 || !b.turnOf(t, held.ThreadID).ReviewPending {
				t.Fatal("a playbook review hold must keep the AI text for review")
			}
		})
	}
}

// Invariant 7: every row and event carries tenant_id; every lookup is tenant-scoped.
func TestInvariant7EveryRowAndEventIsTenantScoped(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	message := b.customer(t, "c1", "alo")
	thread := message.ThreadID
	b.route(t)
	member := *b.claim(t, b.sale, thread).Turn
	b.reply(t, b.sale, thread, "Dạ")

	// The other tenant's owner (a member of both tenants) finds nothing through the other tenant.
	_, err := b.messaging.Detail(ctx, b.other, b.owner, thread, types.MessagingQuery{Limit: 10})
	requireSalesStatus(t, err, 404)
	_, err = b.messaging.Sessions(ctx, b.other, b.owner, thread, types.MessagingQuery{Limit: 10})
	requireSalesStatus(t, err, 404)
	_, err = b.messaging.ClaimThread(ctx, b.other, b.owner, thread, 1)
	requireSalesStatus(t, err, 404)
	_, err = b.messaging.CloseSession(ctx, b.other, b.owner, member.ID, closeInput(member.Version))
	requireSalesStatus(t, err, 404)
	page, err := b.messaging.Conversations(ctx, b.other, b.owner, types.MessagingQuery{Limit: 50})
	if err != nil || len(page.Items) != 0 {
		t.Fatal("the other tenant lists no conversation of this one", page, err)
	}

	// Every conversation row and outbox event of the thread carries this tenant.
	for table, column := range map[string]string{"messaging_threads": "id", "messaging_turns": "thread_id", "messaging_messages": "thread_id", "messaging_conversation_views": "thread_id"} {
		var foreign int64
		if err := b.db.Raw(`SELECT count(*) FROM `+table+` WHERE `+column+` = ? AND tenant_id <> ?`, thread, b.tenant).Scan(&foreign).Error; err != nil || foreign != 0 {
			t.Fatalf("%s rows of the thread under another tenant: %d %v", table, foreign, err)
		}
	}
	var events []model.DomainEvent
	if err := b.db.Table("conversation_outbox").Where("tenant_id = ?", b.tenant).Find(&events).Error; err != nil || len(events) == 0 {
		t.Fatal("outbox events", err)
	}
	for _, e := range events {
		if e.EventType != model.DomainEventAgentEvent {
			continue
		}
		var payload agent.AgentEvent
		if err := json.Unmarshal([]byte(e.Payload), &payload); err != nil || payload.TenantID != b.tenant || payload.ThreadID != thread {
			t.Fatalf("agent event without this tenant: %+v %v", payload, err)
		}
	}
	var stray int64
	if err := b.db.Raw(`SELECT count(*) FROM conversation_outbox WHERE tenant_id = ?`, b.other).Scan(&stray).Error; err != nil || stray != 0 {
		t.Fatalf("this tenant's writes produced events under the other tenant: %d %v", stray, err)
	}
}
