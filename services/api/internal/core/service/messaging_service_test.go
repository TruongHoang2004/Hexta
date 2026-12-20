//go:build w7apending

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// A simulated reply is the handling member's, at the session version and context they saw: another member, the owner
// and a stale context are refused, a retry replays, and a reassignment fences the previous handler.
func TestMessagingClaimReplyAuthorityAndStaleContext(t *testing.T) {
	f, s, message, thread := messagingFixture(t)
	ctx := context.Background()
	requireThreadState(t, "setup", thread, types.ThreadWaiting, types.WaitingNewConversation)
	if latestTurn(t, f, s, message.ThreadID) != nil {
		t.Fatal("a waiting thread has no session")
	}
	turn := mustClaim(t, f, s, f.sale, message.ThreadID)
	cmd := types.MessagingCommand{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision, Body: "Hello back", RequestKey: uuid.NewString()}
	_, err := s.SendSimulation(ctx, f.tenant, f.owner, turn.ID, cmd)
	requireSalesStatus(t, err, 403)
	_, err = s.SendSimulation(ctx, f.tenant, f.peer, turn.ID, cmd)
	requireSalesStatus(t, err, 403)
	_, err = s.SendSimulation(ctx, f.other, f.owner, turn.ID, cmd)
	requireSalesStatus(t, err, 404)
	for _, bad := range []types.MessagingCommand{
		{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision, Body: " ", RequestKey: uuid.NewString()},
		{ExpectedVersion: 0, ContextRevision: turn.ContextRevision, Body: "x", RequestKey: uuid.NewString()},
		{ExpectedVersion: turn.Version, ContextRevision: 0, Body: "x", RequestKey: uuid.NewString()},
		{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision, Body: "x", RequestKey: "bad"},
	} {
		_, err = s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, bad)
		requireSalesStatus(t, err, 400)
	}
	// A new customer message advances the session's context: a reply written before it is stale.
	if _, err = s.Inbound(ctx, f.tenant, f.peer, types.MessagingInbound{ExternalKey: "customer-1", DisplayName: "Customer", Body: "Another question", RequestKey: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	_, err = s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, cmd)
	requireSalesStatus(t, err, 409)
	current := *latestTurn(t, f, s, message.ThreadID)
	if current.ID != turn.ID || current.ContextRevision != turn.ContextRevision+1 || current.Version != turn.Version+1 {
		t.Fatalf("a customer message appends to the member's session: %+v -> %+v", turn, current)
	}
	cmd.ExpectedVersion, cmd.ContextRevision = current.Version, current.ContextRevision
	reply, err := s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, cmd)
	if err != nil {
		t.Fatal(err)
	}
	// The reply fingerprint is the member, the session and the command they sent.
	if reply.RequestHash != messagingHash(struct {
		Actor, Turn string
		Input       types.MessagingCommand
	}{f.sale, turn.ID, cmd}) {
		t.Fatal("reply fingerprint changed")
	}
	replay, err := s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, cmd)
	if err != nil || replay.ID != reply.ID {
		t.Fatal("exact retry did not return persisted reply", err)
	}
	changed := cmd
	changed.Body = "Different reply"
	_, err = s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, changed)
	requireSalesStatus(t, err, 409)
	detail, err := s.Detail(ctx, f.tenant, f.sale, message.ThreadID, types.MessagingQuery{Limit: 20})
	if err != nil || len(detail.Messages) != 3 {
		t.Fatal("reply was lost or duplicated", err)
	}
	if detail.Messages[0].Status != "simulated" || detail.Messages[0].Direction != "outbound" || detail.Messages[0].ThreadSeq != 3 || detail.Messages[0].AuthorAgentID != "" {
		t.Fatal("simulation incorrectly labelled", detail.Messages[0])
	}
	// The owner reassigns: the previous handler's session is closed and fenced.
	reassigned, err := s.AssignThread(ctx, f.tenant, f.owner, message.ThreadID, types.ThreadAssignInput{ExpectedVersion: detail.Conversation.Thread.Version, MemberID: f.peer})
	if err != nil || !reassigned.Turn.HandledBy(f.peer) {
		t.Fatal(err)
	}
	fresh := cmd
	fresh.RequestKey, fresh.Body = uuid.NewString(), "Too late"
	_, err = s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, fresh)
	requireSalesStatus(t, err, 403)
	if loadTurn(t, f.db, f.tenant, turn.ID).CloseCause != types.TurnCloseReassigned {
		t.Fatal("reassignment must close the previous session")
	}
}

// Tenant isolation and current membership (design invariant 7 and 4.6): another tenant never finds the conversation,
// a non-member is refused, and a member removed from the tenant loses their session's authority and their team.
func TestMessagingTenantRevocationAndAssignment(t *testing.T) {
	f, s, message, thread := messagingFixture(t)
	ctx := context.Background()
	_, err := s.Detail(ctx, f.other, f.owner, message.ThreadID, types.MessagingQuery{Limit: 20})
	requireSalesStatus(t, err, 404)
	_, err = s.Conversations(ctx, f.tenant, "stranger", types.MessagingQuery{Limit: 20})
	requireSalesStatus(t, err, 403)
	_, err = s.ClaimThread(ctx, f.other, f.owner, message.ThreadID, thread.Version)
	requireSalesStatus(t, err, 404)
	_, err = s.AssignThread(ctx, f.tenant, f.owner, message.ThreadID, types.ThreadAssignInput{ExpectedVersion: thread.Version, MemberID: "stranger"})
	requireSalesStatus(t, err, 400)
	assigned, err := s.AssignThread(ctx, f.tenant, f.owner, message.ThreadID, types.ThreadAssignInput{ExpectedVersion: thread.Version, MemberID: f.sale})
	if err != nil || !assigned.Turn.HandledBy(f.sale) {
		t.Fatal(err)
	}
	turn := *assigned.Turn
	if err := f.db.Where("tenant_id = ? AND user_id = ?", f.tenant, f.sale).Delete(&model.TenantMember{}).Error; err != nil {
		t.Fatal(err)
	}
	_, err = s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, types.MessagingCommand{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision, Body: "No", RequestKey: uuid.NewString()})
	requireSalesStatus(t, err, 403)
	// The removed member's team row is inert (design 4.6): they can no longer be assigned.
	_, err = s.AssignThread(ctx, f.tenant, f.owner, message.ThreadID, types.ThreadAssignInput{ExpectedVersion: assigned.Thread.Version, MemberID: f.sale})
	requireSalesStatus(t, err, 400)
	// The owner gives the conversation to a current member instead.
	reassigned, err := s.AssignThread(ctx, f.tenant, f.owner, message.ThreadID, types.ThreadAssignInput{ExpectedVersion: assigned.Thread.Version, MemberID: f.peer})
	if err != nil || !reassigned.Turn.HandledBy(f.peer) || reassigned.Thread.State != types.ThreadMember {
		t.Fatal("reassignment away from a removed member", err)
	}
}

func TestMessagingConcurrentClaims(t *testing.T) {
	f, s, message, thread := messagingFixture(t)
	ctx := context.Background()
	start := make(chan struct{})
	results := make(chan *apperrors.Error, 2)
	for _, actor := range []string{f.sale, f.peer} {
		go func(actor string) {
			<-start
			_, err := s.ClaimThread(ctx, f.tenant, actor, message.ThreadID, thread.Version)
			results <- err
		}(actor)
	}
	close(start)
	winners, conflicts := 0, 0
	for range 2 {
		err := <-results
		if err == nil {
			winners++
		} else if err.GetHttpStatus() == 409 {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if winners != 1 || conflicts != 1 {
		t.Fatalf("claim winners/conflicts: %d/%d", winners, conflicts)
	}
	// Design invariant 3: exactly one open session.
	var open int64
	if err := f.db.Table("messaging_turns").Where("tenant_id = ? AND thread_id = ? AND lifecycle = 'open'", f.tenant, message.ThreadID).Count(&open).Error; err != nil || open != 1 {
		t.Fatalf("open sessions after concurrent claims: %d %v", open, err)
	}
}

func TestMessagingConcurrentInboundReplay(t *testing.T) {
	f := salesTestFixture(t)
	joinDefaultTeam(t, f)
	s := NewMessagingService(repository.NewMessagingRepository(f.db))
	ctx := context.Background()
	input := types.MessagingInbound{ExternalKey: "same-customer", DisplayName: "Customer", Body: "Once", RequestKey: uuid.NewString()}
	start := make(chan struct{})
	results := make(chan string, 2)
	for range 2 {
		go func() {
			<-start
			row, err := s.Inbound(ctx, f.tenant, f.sale, input)
			if err != nil {
				results <- "error"
				return
			}
			results <- row.ID
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first == "error" || first != second {
		t.Fatal("concurrent input replay did not converge", first, second)
	}
	page, err := s.Conversations(ctx, f.tenant, f.sale, types.MessagingQuery{Limit: 20})
	if err != nil || len(page.Items) != 1 || page.Items[0].Turn != nil || page.Items[0].Thread.LastSeq != 1 || page.Items[0].Thread.Version != 2 {
		t.Fatal("duplicate input created extra state or messages", page.Items, err)
	}
	input.Body = "Changed"
	_, err = s.Inbound(ctx, f.tenant, f.sale, input)
	requireSalesStatus(t, err, 409)
	input.ExternalKey = "another-thread"
	_, err = s.Inbound(ctx, f.tenant, f.sale, input)
	requireSalesStatus(t, err, 409)
	var count int64
	if err := f.db.Table("messaging_threads").Where("tenant_id = ?", f.tenant).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("failed key mismatch left a thread behind", err)
	}
}

// List filters follow the thread state (design 6.1: all, mine, waiting, bot, review, plus agent_id); the summary
// counts waiting threads and bot drafts waiting for review apart (decision 8).
func TestMessagingPaginationAndFilters(t *testing.T) {
	b := newBotFixture(t, setupTeam)
	ctx := context.Background()
	s := b.messaging
	threads := []string{}
	for i := range 5 {
		threads = append(threads, b.customer(t, fmt.Sprintf("customer-%d", i+1), "Hello").ThreadID)
	}
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err := s.Conversations(ctx, b.tenant, b.sale, types.MessagingQuery{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range page.Items {
			if seen[row.Thread.ID] {
				t.Fatal("duplicate cursor result")
			}
			seen[row.Thread.ID] = true
		}
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
	}
	if len(seen) != 5 {
		t.Fatal("pagination omitted conversations")
	}
	list := func(actor string, query types.MessagingQuery) []types.MessagingConversation {
		t.Helper()
		query.Limit = 20
		page, err := s.Conversations(ctx, b.tenant, actor, query)
		if err != nil {
			t.Fatal(err)
		}
		return page.Items
	}
	count := func(actor, filter string) int { return len(list(actor, types.MessagingQuery{Filter: filter})) }
	if count(b.sale, types.FilterWaiting) != 5 || count(b.sale, types.FilterBot) != 0 || count(b.sale, types.FilterMine) != 0 || count(b.sale, types.FilterReview) != 0 {
		t.Fatal("five new conversations wait for the team")
	}
	b.claim(t, b.sale, threads[0])
	if mine := list(b.sale, types.MessagingQuery{Filter: types.FilterMine}); len(mine) != 1 || mine[0].Thread.ID != threads[0] || !mine[0].Turn.HandledBy(b.sale) {
		t.Fatal("mine lists the caller's own session", mine)
	}
	if count(b.peer, types.FilterMine) != 0 || count(b.sale, types.FilterWaiting) != 4 {
		t.Fatal("mine is per member; a claimed thread no longer waits")
	}

	// Bot threads: new conversations go to the bot agent from now on, older threads keep their agent (D11).
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	b.setAgent(t, setupBotReview)
	botThread := b.customer(t, "bot-1", "giá áo").ThreadID
	quiet := b.customer(t, "bot-2", "xin chào").ThreadID
	b.ai.run = types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}
	b.route(t)
	if review := list(b.sale, types.MessagingQuery{Filter: types.FilterReview}); len(review) != 1 || review[0].Thread.ID != botThread || !review[0].Turn.ReviewPending {
		t.Fatal("review lists the bot draft waiting for staff", review)
	}
	if bots := list(b.sale, types.MessagingQuery{Filter: types.FilterBot}); len(bots) != 1 || bots[0].Thread.ID != botThread {
		t.Fatal("bot lists the threads the bot handles", bots)
	}
	// The bot handed the other one over: it waits for the team with the bot's reason.
	b.requireThread(t, "bot handover", quiet, types.ThreadWaiting, "customer_requested_staff")
	summary, err := s.Summary(ctx, b.tenant, b.peer)
	if err != nil || summary.WaitingStaff != 5 || summary.ReviewPending != 1 {
		t.Fatalf("summary counts: %+v %v", summary, err)
	}
	// agent_id narrows the list to one agent's threads.
	botAgent, teamAgent := b.tenantAgents(t)
	if n := len(list(b.sale, types.MessagingQuery{AgentID: teamAgent.ID})); n != 5 {
		t.Fatal("team agent threads", n)
	}
	if items := list(b.sale, types.MessagingQuery{AgentID: botAgent.ID, Filter: types.FilterWaiting}); len(items) != 1 || items[0].Thread.ID != quiet || items[0].Thread.AgentID != botAgent.ID {
		t.Fatal("agent and filter combine", items)
	}
	if n := len(list(b.sale, types.MessagingQuery{AgentID: uuid.NewString()})); n != 0 {
		t.Fatal("an unknown agent lists nothing", n)
	}

	// Priority order: review, waiting, the caller's own, the bot's, another member's, idle.
	byPriority := list(b.sale, types.MessagingQuery{Sort: "priority"})
	if len(byPriority) != 7 || byPriority[0].Thread.ID != botThread || byPriority[len(byPriority)-1].Thread.ID != threads[0] && byPriority[len(byPriority)-1].Thread.State != types.ThreadMember {
		t.Fatal("priority order", byPriority)
	}
	ranks := map[string]int{}
	for i, item := range byPriority {
		ranks[item.Thread.ID] = i
	}
	if ranks[botThread] != 0 || ranks[quiet] > 5 || ranks[threads[0]] < ranks[quiet] {
		t.Fatal("priority ranks", ranks)
	}

	// History pages newest first with a stable cursor.
	for range 3 {
		b.customer(t, "customer-2", "More")
	}
	detail, err := s.Detail(ctx, b.tenant, b.sale, threads[1], types.MessagingQuery{Limit: 2})
	if err != nil || len(detail.Messages) != 2 || detail.NextCursor == "" {
		t.Fatal("history page failed", err)
	}
	older, err := s.Detail(ctx, b.tenant, b.sale, threads[1], types.MessagingQuery{Limit: 2, Cursor: detail.NextCursor})
	if err != nil || len(older.Messages) != 2 || older.NextCursor != "" {
		t.Fatal("older history page failed", err)
	}
	if detail.Messages[1].ID <= older.Messages[0].ID || detail.Messages[0].ThreadSeq != 4 || older.Messages[1].ThreadSeq != 1 {
		t.Fatal("history order unstable")
	}
}

type messagingAuditFailure struct{ repository.MessagingStore }

func (r messagingAuditFailure) Within(ctx context.Context, fn func(repository.MessagingStore) *apperrors.Error) *apperrors.Error {
	return r.MessagingStore.Within(ctx, func(tx repository.MessagingStore) *apperrors.Error { return fn(messagingAuditFailure{tx}) })
}
func (r messagingAuditFailure) Audit(ctx context.Context, tenant, actor, action, resource, id string, payload any) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "test audit failure")
}
func TestMessagingAuditFailureRollsBack(t *testing.T) {
	f := salesTestFixture(t)
	s := NewMessagingService(messagingAuditFailure{repository.NewMessagingRepository(f.db)})
	_, err := s.Inbound(context.Background(), f.tenant, f.sale, types.MessagingInbound{ExternalKey: "rollback", DisplayName: "Customer", Body: "Hello", RequestKey: uuid.NewString()})
	requireSalesStatus(t, err, 500)
	for _, table := range []string{"messaging_threads", "messaging_turns", "messaging_messages", "conversation_outbox"} {
		var count int64
		if err := f.db.Table(table).Where("tenant_id = ?", f.tenant).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("partial transaction persisted", table, err)
		}
	}
}
func TestMessagingInputBounds(t *testing.T) {
	s := NewMessagingService(nil)
	ctx := context.Background()
	tenant := uuid.NewString()
	for _, q := range []types.MessagingQuery{{Limit: 0}, {Limit: 101}, {Limit: 20, Cursor: "bad"}, {Limit: 20, Filter: "arbitrary"}, {Limit: 20, Filter: "needs_human"},
		{Limit: 20, Filter: "unassigned"}, {Limit: 20, Sort: "oldest"}, {Limit: 20, AgentID: "not-an-agent"}} {
		_, err := s.Conversations(ctx, tenant, "sale", q)
		requireSalesStatus(t, err, 400)
	}
	for _, body := range []string{" ", strings.Repeat("a", 4001)} {
		_, err := s.Inbound(ctx, tenant, "sale", types.MessagingInbound{ExternalKey: "c", DisplayName: "C", Body: body, RequestKey: uuid.NewString()})
		requireSalesStatus(t, err, 400)
	}
	_, err := s.Inbound(ctx, tenant, "sale", types.MessagingInbound{ExternalKey: "c", DisplayName: "C", Body: "Hi", RequestKey: "bad"})
	requireSalesStatus(t, err, 400)
	_, err = s.Inbound(ctx, tenant, "sale", types.MessagingInbound{ExternalKey: "facebook:page:psid", DisplayName: "C", Body: "Hi", RequestKey: uuid.NewString()})
	requireSalesStatus(t, err, 400)
}

// The desk lifecycle of one bot agent's thread (design 4.2): the bot's session, a member takes over, returns it to
// the bot, the bot hands over, the thread waits whatever the customer writes, a member claims it and releases it. Every
// change closes one session and may open the next; no session is ever reopened (invariant 4).
func TestMessagingDeskHandoffLifecycle(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	thread := b.customer(t, "customer-1", "Hello").ThreadID
	bot := b.turnOf(t, thread)
	if !bot.BotSession() {
		t.Fatal("an enabled bot agent opens a bot session", bot)
	}
	// Reloading through a new service instance sees the persisted state.
	fresh := NewMessagingService(repository.NewMessagingRepository(b.db))
	page, err := fresh.Conversations(ctx, b.tenant, b.peer, types.MessagingQuery{Limit: 20, Filter: types.FilterBot})
	if err != nil || len(page.Items) != 1 {
		t.Fatal("durable bot list lost", err)
	}
	member := b.claim(t, b.sale, thread).Turn
	// Another member may neither release it nor return it to the bot.
	_, err = b.messaging.TransferTurn(ctx, b.tenant, b.peer, member.ID, types.TurnTransferInput{ExpectedVersion: member.Version, To: types.TransferToTeam})
	requireSalesStatus(t, err, 403)
	_, err = b.messaging.ReturnThreadToBot(ctx, b.tenant, b.peer, thread, b.thread(t, thread).Version)
	requireSalesStatus(t, err, 403)
	back, err := b.messaging.TransferTurn(ctx, b.tenant, b.sale, member.ID, types.TurnTransferInput{ExpectedVersion: member.Version, To: types.TransferToBot})
	if err != nil || !back.Turn.BotSession() || back.Turn.ID == bot.ID || back.Turn.ContextRevision != 1 {
		t.Fatal("return to the bot opens a new bot session", back, err)
	}
	// The member's old session is closed: a stale reply is refused, and the thread version moved on.
	_, err = b.messaging.SendSimulation(ctx, b.tenant, b.sale, member.ID, types.MessagingCommand{ExpectedVersion: member.Version, ContextRevision: member.ContextRevision, Body: "Stale reply", RequestKey: uuid.NewString()})
	requireSalesStatus(t, err, 403)
	_, err = b.messaging.ClaimThread(ctx, b.tenant, b.sale, thread, back.Thread.Version-1)
	requireSalesStatus(t, err, 409)
	// New input appends to the bot's session: no implicit change of handler.
	b.customer(t, "customer-1", "Next question")
	if current := b.turnOf(t, thread); current.ID != back.Turn.ID || !current.BotSession() || current.ContextRevision != 2 {
		t.Fatal("new input changed the handler", current)
	}
	b.requireThread(t, "bot again", thread, types.ThreadBot, "")
	// The bot hands over with a reason: its session closes and the thread waits with that reason.
	current := b.turnOf(t, thread)
	handed, err := b.messaging.BotHandoff(ctx, b.tenant, b.botAgentID(t), current.ID, current.Version, "customer_requested_staff")
	if err != nil || handed.CloseCause != types.TurnCloseHandedOff || handed.HandoffReason != "customer_requested_staff" {
		t.Fatal("bot handoff", handed, err)
	}
	var audit model.AuditLog
	if err := b.db.Where("tenant_id = ? AND entity_id = ? AND action = ?", b.tenant, current.ID, "messaging.handoff").First(&audit).Error; err != nil {
		t.Fatal(err)
	}
	var state struct {
		Before, After, Reason string
		ThreadVersion         int64 `json:"thread_version"`
	}
	if err := json.Unmarshal([]byte(audit.AfterState), &state); err != nil {
		t.Fatal(err)
	}
	waiting := b.requireThread(t, "handed over", thread, types.ThreadWaiting, "customer_requested_staff")
	if state.Before != types.ThreadBot || state.After != types.ThreadWaiting || state.Reason != "customer_requested_staff" || state.ThreadVersion != waiting.Version ||
		audit.UserID != types.BotActorID || audit.CreatedAt.IsZero() {
		t.Fatal("incomplete handoff audit", state, audit.UserID)
	}
	// The customer writes again: the thread keeps waiting, the message belongs to no session.
	still := b.customer(t, "customer-1", "Still waiting")
	if after := b.requireThread(t, "still waiting", thread, types.ThreadWaiting, "customer_requested_staff"); after.Version != waiting.Version {
		t.Fatal("a message must not change a waiting thread", after)
	}
	if latest := b.turnOf(t, thread); latest.ID != current.ID || latest.Open() || *latest.LastSeq >= still.ThreadSeq {
		t.Fatal("the waiting message belongs to no session", latest, still.ThreadSeq)
	}
	// A member claims it; the waiting list no longer has it; the member releases it with the default reason.
	claimed := b.claim(t, b.peer, thread)
	if claimed.Turn.FirstSeq != still.ThreadSeq+1 {
		t.Fatal("the claimed session starts after the waiting stretch", claimed.Turn)
	}
	if n, listed := b.waiting(t); n != 0 || len(listed) != 0 {
		t.Fatal("claimed work still in the waiting list", n, listed)
	}
	released := b.release(t, b.peer, thread, "")
	requireThreadState(t, "released", released.Thread, types.ThreadWaiting, types.WaitingStaffHandoff)
	if n, listed := b.waiting(t); n != 1 || listed[thread].Thread.WaitingReason != types.WaitingStaffHandoff {
		t.Fatal("a released thread waits again", n, listed)
	}
	// Five sessions so far, each with one handler; none reopened.
	var sessions []struct {
		HandlerKind string
		Lifecycle   string
	}
	if err := b.db.Raw(`SELECT handler_kind, lifecycle FROM messaging_turns WHERE tenant_id = ? AND thread_id = ? ORDER BY id`, b.tenant, thread).Scan(&sessions).Error; err != nil {
		t.Fatal(err)
	}
	want := []string{"bot closed", "member closed", "bot closed", "member closed"}
	got := []string{}
	for _, row := range sessions {
		got = append(got, row.HandlerKind+" "+row.Lifecycle)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sessions %v, want %v", got, want)
	}
}

// A failed audit rolls the whole action back: release, return to the bot and claim leave no trace.
func TestMessagingDeskHandoffAuditRollback(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	thread := b.customer(t, "customer-1", "Hello").ThreadID
	member := *b.claim(t, b.sale, thread).Turn
	before := b.thread(t, thread)
	broken := NewMessagingService(messagingAuditFailure{repository.NewMessagingRepository(b.db)})
	_, err := broken.TransferTurn(ctx, b.tenant, b.sale, member.ID, types.TurnTransferInput{ExpectedVersion: member.Version, To: types.TransferToTeam, Reason: "staff_handoff"})
	requireSalesStatus(t, err, 500)
	_, err = broken.TransferTurn(ctx, b.tenant, b.sale, member.ID, types.TurnTransferInput{ExpectedVersion: member.Version, To: types.TransferToBot})
	requireSalesStatus(t, err, 500)
	_, err = broken.ReturnThreadToBot(ctx, b.tenant, b.sale, thread, before.Version)
	requireSalesStatus(t, err, 500)
	after := b.thread(t, thread)
	current := b.turnOf(t, thread)
	if after.Version != before.Version || after.State != types.ThreadMember || current.ID != member.ID || current.Version != member.Version || !current.Open() {
		t.Fatal("failed audit left a partial change", after, current)
	}
	var sessions int64
	if err := b.db.Table("messaging_turns").Where("tenant_id = ? AND thread_id = ?", b.tenant, thread).Count(&sessions).Error; err != nil || sessions != 2 {
		t.Fatal("a failed action left a session behind", sessions, err)
	}
}

// Two thread actions racing at the same thread version: exactly one wins, and the thread moved exactly once.
func TestMessagingDeskConcurrentReturnAndReassignment(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	thread := b.customer(t, "customer-1", "Hello").ThreadID
	claimed := b.claim(t, b.sale, thread)
	start := make(chan struct{})
	results := make(chan *apperrors.Error, 2)
	go func() {
		<-start
		_, err := b.messaging.AssignThread(ctx, b.tenant, b.owner, thread, types.ThreadAssignInput{ExpectedVersion: claimed.Thread.Version, MemberID: b.peer})
		results <- err
	}()
	go func() {
		<-start
		_, err := b.messaging.ReturnThreadToBot(ctx, b.tenant, b.owner, thread, claimed.Thread.Version)
		results <- err
	}()
	close(start)
	wins, conflicts := 0, 0
	for range 2 {
		err := <-results
		if err == nil {
			wins++
		} else if err.GetHttpStatus() == 409 && string(err.Code) == types.ThreadVersionConflictCode {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("expected one winner, got %d wins/%d conflicts", wins, conflicts)
	}
	after := b.thread(t, thread)
	var open, total int64
	b.db.Table("messaging_turns").Where("tenant_id = ? AND thread_id = ? AND lifecycle = 'open'", b.tenant, thread).Count(&open)
	b.db.Table("messaging_turns").Where("tenant_id = ? AND thread_id = ?", b.tenant, thread).Count(&total)
	if after.Version != claimed.Thread.Version+2 || open != 1 || total != 3 {
		t.Fatal("lost or doubled transition", after.Version, open, total)
	}
}

func TestMessagingDeskAuthorizationAndBounds(t *testing.T) {
	f, s, message, thread := messagingFixture(t)
	ctx := context.Background()
	turn := mustClaim(t, f, s, f.sale, message.ThreadID)
	current := threadOf(t, f, s, message.ThreadID)
	_, err := s.TransferTurn(ctx, f.other, f.owner, turn.ID, types.TurnTransferInput{ExpectedVersion: turn.Version, To: types.TransferToTeam, Reason: "business_review"})
	requireSalesStatus(t, err, 404)
	_, err = s.ReturnThreadToBot(ctx, f.other, f.owner, message.ThreadID, current.Version)
	requireSalesStatus(t, err, 404)
	_, err = s.TransferTurn(ctx, f.tenant, "stranger", turn.ID, types.TurnTransferInput{ExpectedVersion: turn.Version, To: types.TransferToTeam, Reason: "business_review"})
	requireSalesStatus(t, err, 403)
	_, err = s.ReturnThreadToBot(ctx, f.tenant, "stranger", message.ThreadID, current.Version)
	requireSalesStatus(t, err, 403)
	for _, reason := range []string{"free text", strings.Repeat("x", 500), types.HandoffReasonBotOff, types.WaitingNewConversation} {
		_, err := s.TransferTurn(ctx, f.tenant, f.sale, turn.ID, types.TurnTransferInput{ExpectedVersion: turn.Version, To: types.TransferToTeam, Reason: reason})
		requireSalesStatus(t, err, 400)
	}
	if err := f.db.Where("tenant_id = ? AND user_id = ?", f.tenant, f.sale).Delete(&model.TenantMember{}).Error; err != nil {
		t.Fatal(err)
	}
	_, err = s.TransferTurn(ctx, f.tenant, f.sale, turn.ID, types.TurnTransferInput{ExpectedVersion: turn.Version, To: types.TransferToTeam, Reason: "ai_error"})
	requireSalesStatus(t, err, 403)
	if latest := latestTurn(t, f, s, message.ThreadID); latest.ID != turn.ID || !latest.Open() || thread.ID != message.ThreadID {
		t.Fatal("refused actions changed the session", latest)
	}
}

// A send confirmation advances last_activity_at without the thread lock or a version bump. A writer that read the
// session before the confirmation must not write the older activity back when it saves the session.
func TestSendActivityIsNotLostToAnEarlierTurnRead(t *testing.T) {
	f, s, message, _ := messagingFixture(t)
	ctx := context.Background()
	turn := mustClaim(t, f, s, f.sale, message.ThreadID)
	// A message inside the session's range: the delivery consumer finds the session by it.
	inside, err := s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, types.MessagingCommand{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision, Body: "Dạ", RequestKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	repo := repository.NewMessagingRepository(f.db)
	delivery := repository.NewDeliveryRepository(f.db)
	base := loadTurn(t, f.db, f.tenant, turn.ID).LastActivityAt.UTC().Truncate(time.Microsecond)
	confirmed, earlier, later := base.Add(10*time.Minute), base.Add(5*time.Minute), base.Add(20*time.Minute)
	stored := func() time.Time {
		t.Helper()
		var at time.Time
		if err := f.db.Raw("SELECT last_activity_at FROM messaging_turns WHERE tenant_id = ? AND id = ?", f.tenant, turn.ID).Scan(&at).Error; err != nil {
			t.Fatal(err)
		}
		return at.UTC()
	}
	save := func(at time.Time, interleave func() *apperrors.Error) {
		t.Helper()
		if err := repo.Within(ctx, func(r repository.MessagingStore) *apperrors.Error {
			if _, err := r.Thread(ctx, f.tenant, message.ThreadID, true); err != nil {
				return err
			}
			current, err := r.Turn(ctx, f.tenant, turn.ID)
			if err != nil {
				return err
			}
			if interleave != nil {
				if err := interleave(); err != nil {
					return err
				}
			}
			current.LastActivityAt = at
			current.Version++
			return r.SaveTurn(ctx, *current)
		}); err != nil {
			t.Fatal(err)
		}
	}

	// The delivery consumer commits a confirmation (its own transaction, not blocked by the thread lock) after the
	// writer read the session and before it saves an older activity.
	save(earlier, func() *apperrors.Error { return delivery.RecordSendActivity(ctx, f.tenant, inside.ID, confirmed) })
	if got := stored(); !got.Equal(confirmed) {
		t.Fatalf("a stale session write moved activity backwards: got %s, want %s", got, confirmed)
	}
	// A newer activity from the writer still applies.
	save(later, nil)
	if got := stored(); !got.Equal(later) {
		t.Fatalf("a newer activity must be saved: got %s, want %s", got, later)
	}
	// A message outside every session (stored while the thread waited) moves no session's activity.
	if err := delivery.RecordSendActivity(ctx, f.tenant, message.ID, later.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := stored(); !got.Equal(later) {
		t.Fatalf("a message outside the session moved its activity: %s", got)
	}
}
