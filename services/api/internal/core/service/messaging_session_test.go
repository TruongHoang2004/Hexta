package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
)

// Sessions (EPIC-013 R4, design 4.2): a manual close ends the conversation (the thread goes idle), the session list
// shows each session with its single handler and range, and a closed session's outcome stays editable by the member
// who handled it or the owner. Orders created from Desk belong to the session they were made in.

func closeInput(version int64) types.SessionInput {
	return types.SessionInput{ExpectedVersion: version, Outcome: "consulted", Note: "Asked about sizes"}
}

// handledBy reports whether member handled the session, open or closed (HandledBy is true only while it is open).
func handledBy(turn types.MessagingTurn, member string) bool {
	return turn.HandlerKind == types.HandlerMember && turn.HandlerMemberID == member
}

func auditState(t *testing.T, f salesFixture, entity, action string) map[string]any {
	t.Helper()
	var row model.AuditLog
	if err := f.db.Where("tenant_id = ? AND entity_id = ? AND action = ?", f.tenant, entity, action).First(&row).Error; err != nil {
		t.Fatal(action, err)
	}
	state := map[string]any{}
	if err := json.Unmarshal([]byte(row.AfterState), &state); err != nil {
		t.Fatal(err)
	}
	return state
}

// The member who handles a session closes it; the owner may close any open session, the bot's included; nobody else.
func TestSessionManualCloseAuthorizationMatrix(t *testing.T) {
	f, s, message, _ := messagingFixture(t)
	ctx := context.Background()
	turn := mustClaim(t, f, s, f.sale, message.ThreadID)
	// Validation comes first: outcome is required and must be known; the note is bounded.
	for _, input := range []types.SessionInput{
		{ExpectedVersion: turn.Version},
		{ExpectedVersion: turn.Version, Outcome: "sold"},
		{ExpectedVersion: turn.Version, Outcome: "consulted", Note: strings.Repeat("x", types.MaxSessionNoteRunes+1)},
		{ExpectedVersion: 0, Outcome: "consulted"},
	} {
		_, err := s.CloseSession(ctx, f.tenant, f.owner, turn.ID, input)
		requireSalesStatus(t, err, 400)
	}
	// Another member and outsiders are refused, another tenant does not find the session, a stale version conflicts.
	for _, actor := range []string{f.peer, "stranger"} {
		_, err := s.CloseSession(ctx, f.tenant, actor, turn.ID, closeInput(turn.Version))
		requireSalesStatus(t, err, 403)
	}
	_, err := s.CloseSession(ctx, f.other, f.owner, turn.ID, closeInput(turn.Version))
	requireSalesStatus(t, err, 404)
	_, err = s.CloseSession(ctx, f.tenant, f.sale, turn.ID, closeInput(turn.Version+1))
	requireSalesStatus(t, err, 409)

	closed, err := s.CloseSession(ctx, f.tenant, f.sale, turn.ID, types.SessionInput{ExpectedVersion: turn.Version, Outcome: "order_placed", Note: "  Two shirts  "})
	if err != nil {
		t.Fatal(err)
	}
	if closed.Lifecycle != types.TurnClosed || closed.CloseCause != types.TurnCloseManual || closed.ClosedBy != f.sale || closed.Outcome != "order_placed" ||
		closed.Note != "Two shirts" || closed.ClosedAt == nil || !handledBy(*closed, f.sale) {
		t.Fatal("manual close must record cause, closer, outcome and trimmed note, and keep the handler", closed)
	}
	requireThreadState(t, "after close", threadOf(t, f, s, message.ThreadID), types.ThreadIdle, "")
	// A closed session cannot be closed again, by anyone.
	for _, actor := range []string{f.sale, f.owner} {
		_, err = s.CloseSession(ctx, f.tenant, actor, turn.ID, closeInput(closed.Version))
		requireSalesStatus(t, err, 409)
	}
	if auditCount(t, f.db, f.tenant, turn.ID, "messaging.turn_closed_manually") != 1 {
		t.Fatal("manual close must be audited once")
	}
	state := auditState(t, f, turn.ID, "messaging.turn_closed_manually")
	if state["handler_kind"] != types.HandlerMember || state["handler_member_id"] != f.sale || state["outcome"] != "order_placed" || state["has_note"] != true {
		t.Fatal("audit of the close", state)
	}
	if _, leaked := state["note"]; leaked {
		t.Fatal("the audit must not copy the note text")
	}

	// A bot session: members may take it over but not close it; the owner may.
	b := newBotFixture(t, setupBotReview)
	botMessage := b.customer(t, "bot-customer", "hello")
	bot := b.turnOf(t, botMessage.ThreadID)
	if !bot.BotSession() {
		t.Fatal("a bot agent's conversation starts with a bot session", bot)
	}
	for _, actor := range []string{b.sale, b.peer} {
		_, err = b.messaging.CloseSession(ctx, b.tenant, actor, bot.ID, closeInput(bot.Version))
		requireSalesStatus(t, err, 403)
	}
	if _, err = b.messaging.CloseSession(ctx, b.tenant, b.owner, bot.ID, closeInput(bot.Version)); err != nil {
		t.Fatal("the owner may close a bot session", err)
	}
	b.requireThread(t, "bot session closed by the owner", botMessage.ThreadID, types.ThreadIdle, "")
}

// Closing a bot session supersedes its live proposal: the draft can never be approved, review stops blocking, and a
// bot job still queued for the session produces nothing.
func TestSessionManualCloseSupersedesBotWork(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")

	message := b.customer(t, "c1", "giá áo")
	b.route(t)
	detail := b.detail(t, message.ThreadID)
	turn := detail.Conversation.Turn
	if len(detail.Proposals) != 1 || detail.Proposals[0].Proposal.DraftMessageID == "" || !turn.ReviewPending {
		t.Fatalf("setup: a draft waits for review: %+v %+v", turn, detail.Proposals)
	}
	draft := detail.Proposals[0].Proposal.DraftMessageID
	closed, err := b.messaging.CloseSession(ctx, b.tenant, b.owner, turn.ID, closeInput(turn.Version))
	if err != nil {
		t.Fatal(err)
	}
	if closed.Version != turn.Version+1 || closed.ReviewPending {
		t.Fatal("close bumps the version and ends the review", closed)
	}
	if detail = b.detail(t, message.ThreadID); len(detail.Proposals) != 0 {
		t.Fatal("a closed session has no live proposal", detail.Proposals)
	}
	if rows := b.proposals(t, turn.ID); len(rows) != 1 || rows[0].Status != types.ProposalSuperseded {
		t.Fatalf("the close supersedes the pending proposal: %+v", rows)
	}
	if d := draftsOf(t, b, turn.ID); len(d) != 1 || d[0].DraftState != types.DraftRejected {
		t.Fatalf("the close rejects the session's draft: %+v", d)
	}
	_, err = b.messaging.ApproveDraft(ctx, b.tenant, b.owner, draft, types.DraftApproveInput{ExpectedVersion: closed.Version, ClientMessageID: uuid.NewString()})
	requireSalesStatus(t, err, 409)

	// A queued bot job is dropped: closing before the worker runs leaves no live proposal and sends nothing.
	queued := b.customer(t, "c2", "giá áo")
	queuedTurn := b.turnOf(t, queued.ThreadID)
	if _, err = b.messaging.CloseSession(ctx, b.tenant, b.owner, queuedTurn.ID, closeInput(queuedTurn.Version)); err != nil {
		t.Fatal(err)
	}
	b.route(t)
	for _, p := range b.proposals(t, queuedTurn.ID) {
		if p.Status == types.ProposalPending || p.Status == types.ProposalRouting {
			t.Fatal("a bot job of a closed session must not leave a live proposal", p.Status)
		}
	}
	if len(outbound(b.detail(t, queued.ThreadID))) != 0 {
		t.Fatal("nothing may be sent for a closed session")
	}
}

// A manual close cancels the member's sends the relay has not dispatched yet; a dispatched send is reconciled from
// the connector instead. Replayed ingress never reopens the session, and the customer's next message on a team
// agent's thread waits for the team without opening one (D12).
func TestSessionManualCloseCancelsUnstartedSendsAndNextMessageWaits(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupTeam)
	channels := NewChannelService(repository.NewChannelRepository(b.db), &fakeConnector{pages: []types.ChannelPage{{PageID: "page-a", PageName: "Shop A"}}},
		ChannelSettings{AppID: "app", AllowedOrigins: []string{"http://localhost:3000"}})
	connected, _ := connectPages(t, channels, b.tenant, b.owner, "page-a")
	thread := receiveChannelEvent(t, b.salesFixture, connected[0], "psid-1", "alo").ID
	turn := *b.claim(t, b.sale, thread).Turn
	send := func(text string) string {
		t.Helper()
		current := b.turnOf(t, thread)
		message, err := b.messaging.SendTurnMessage(ctx, b.tenant, b.sale, current.ID, types.TurnSendInput{ExpectedVersion: current.Version, ClientMessageID: uuid.NewString(), Text: text})
		if err != nil {
			t.Fatal(err)
		}
		var intent messagingmodel.OutboundIntent
		if err := b.db.Where("tenant_id = ? AND message_id = ?", b.tenant, message.ID).First(&intent).Error; err != nil {
			t.Fatal(err)
		}
		return intent.ID
	}
	unstarted := send("not dispatched")
	dispatched := send("already dispatched")
	if err := b.db.Table("conversation_outbox").Where("aggregate_id = ?", dispatched).Update("state", model.DomainEventStatePublished).Error; err != nil {
		t.Fatal(err)
	}
	current := b.turnOf(t, thread)
	closed, err := b.messaging.CloseSession(ctx, b.tenant, b.sale, current.ID, closeInput(current.Version))
	if err != nil {
		t.Fatal(err)
	}
	intentState := func(id string) (string, string) {
		var intent messagingmodel.OutboundIntent
		var message messagingmodel.Message
		b.db.Where("id = ?", id).First(&intent)
		b.db.Where("id = ?", intent.MessageID).First(&message)
		return intent.Status, message.DeliveryStatus
	}
	if status, delivery := intentState(unstarted); status != types.IntentCancelled || delivery != types.DeliveryFailed {
		t.Fatal("an undispatched member send must be cancelled", status, delivery)
	}
	if status, delivery := intentState(dispatched); status != types.IntentPending || delivery != types.DeliverySending {
		t.Fatal("a dispatched send is reconciled from the connector, not cancelled", status, delivery)
	}
	if state := auditState(t, b.salesFixture, turn.ID, "messaging.turn_closed_manually"); state["cancelled_sends"] != float64(1) {
		t.Fatal("audit must count cancelled sends", state)
	}
	countTurns := func() int64 {
		var n int64
		b.db.Model(&messagingmodel.Turn{}).Where("tenant_id = ?", b.tenant).Count(&n)
		return n
	}
	// A genuinely new customer message waits for the team: no session opens and the closed one stays closed.
	next := receiveChannelEvent(t, b.salesFixture, connected[0], "psid-1", "again")
	if next.ID != thread || countTurns() != 1 {
		t.Fatal("the next message stays on the thread without a session", next.ID, countTurns())
	}
	b.requireThread(t, "next message", thread, types.ThreadWaiting, types.WaitingNewConversation)
	if old := loadTurn(t, b.db, b.tenant, turn.ID); old.Lifecycle != types.TurnClosed || old.Version != closed.Version {
		t.Fatal("the closed session changed", old)
	}
}

// The close snapshot carries the closed session; replaying older snapshots never brings the open session back, and a
// rebuild from the authoritative tables gives the same row.
func TestSessionReplayNeverResurrectsClosedSession(t *testing.T) {
	f, s, message, _ := messagingFixture(t)
	ctx := context.Background()
	turn := mustClaim(t, f, s, f.sale, message.ThreadID)
	if _, err := s.CloseSession(ctx, f.tenant, f.owner, turn.ID, closeInput(turn.Version)); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewMessagingRepository(f.db)
	projector := NewConversationProjector(repo.ConversationViews())
	project := func(rows []model.DomainEvent) {
		t.Helper()
		for _, e := range rows {
			tenant, change, ok := projector.Decode(envelope(t, e))
			if !ok || change == nil {
				t.Fatal("undecodable event")
			}
			if err := projector.Project(ctx, tenant, *change); err != nil {
				t.Fatal(err)
			}
		}
	}
	events := conversationEvents(t, f.db, f.tenant)
	var last messaging.ConversationChanged
	if err := json.Unmarshal([]byte(events[len(events)-1].Payload), &last); err != nil {
		t.Fatal(err)
	}
	if last.State != types.ThreadIdle || last.Session == nil || last.Session.Lifecycle != types.TurnClosed || last.Session.CloseCause != types.TurnCloseManual ||
		last.Session.Outcome != "consulted" || last.Session.ClosedAt == nil || last.Session.HandlerMemberID != f.sale {
		t.Fatalf("the close event must carry the closed session: %+v", last)
	}
	load := func() messagingmodel.ConversationView {
		t.Helper()
		var view messagingmodel.ConversationView
		if err := f.db.Where("tenant_id = ? AND thread_id = ?", f.tenant, message.ThreadID).First(&view).Error; err != nil {
			t.Fatal(err)
		}
		return view
	}
	// In order, then the older snapshots again (replay, out of order): the view stays closed.
	project(events)
	project(events[:len(events)-1])
	if view := load(); view.State != types.ThreadIdle || deref(view.Lifecycle) != types.TurnClosed || deref(view.CloseCause) != types.TurnCloseManual ||
		deref(view.Outcome) != "consulted" || view.ClosedAt == nil {
		t.Fatal("a replayed open snapshot resurrected the closed session", view)
	}
	if err := repo.ConversationViews().Rebuild(ctx, f.tenant); err != nil {
		t.Fatal(err)
	}
	if view := load(); view.State != types.ThreadIdle || deref(view.Lifecycle) != types.TurnClosed || deref(view.CloseCause) != types.TurnCloseManual ||
		deref(view.HandlerMemberID) != f.sale {
		t.Fatal("rebuild lost the session fields", view)
	}
	// Projected and rebuilt, the closed session keeps its range (an empty session ends just before it starts).
	closed := loadTurn(t, f.db, f.tenant, turn.ID)
	project(events)
	view := load()
	if view.FirstSeq == nil || *view.FirstSeq != closed.FirstSeq || view.TurnLastSeq == nil || closed.LastSeq == nil || *view.TurnLastSeq != *closed.LastSeq ||
		view.OpenedAt == nil || !view.OpenedAt.Equal(closed.OpenedAt) {
		t.Fatal("the view must carry the closed session's range", view, closed)
	}
	listed, err := s.Conversations(ctx, f.tenant, f.sale, types.MessagingQuery{Limit: 5})
	if err != nil || len(listed.Items) != 1 || listed.Items[0].Turn == nil || listed.Items[0].Turn.LastSeq == nil || *listed.Items[0].Turn.LastSeq != *closed.LastSeq {
		t.Fatal("the listed conversation carries the closed session's range", listed, err)
	}
}

// Sessions are listed newest first with their handler and range; a message that arrived while the thread waited
// belongs to no session.
func TestSessionListPaginationAndTenantIsolation(t *testing.T) {
	f, s, message, _ := messagingFixture(t)
	ctx := context.Background()
	inbound := func(body string) *types.MessagingMessage {
		t.Helper()
		next, err := s.Inbound(ctx, f.tenant, f.sale, types.MessagingInbound{ExternalKey: "customer-1", DisplayName: "Customer", Body: body, RequestKey: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	reply := func(turn types.MessagingTurn, body string) *types.MessagingMessage {
		t.Helper()
		current := loadTurn(t, f.db, f.tenant, turn.ID)
		sent, err := s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, types.MessagingCommand{ExpectedVersion: current.Version, ContextRevision: current.ContextRevision, Body: body, RequestKey: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		return sent
	}
	inbound("second message")
	// Session 1 (the sale) replies and expires without an outcome; session 2 closes manually; session 3 stays open.
	first := mustClaim(t, f, s, f.sale, message.ThreadID)
	answer := reply(first, "Dạ shop nghe ạ")
	backdate(t, f.db, f.tenant, first.ID, types.TurnInactivityWindow+time.Hour)
	if expireOnce(t, f.db) != 1 {
		t.Fatal("first session did not expire")
	}
	inbound("new conversation")
	second := mustClaim(t, f, s, f.peer, message.ThreadID)
	if _, err := s.CloseSession(ctx, f.tenant, f.owner, second.ID, types.SessionInput{ExpectedVersion: second.Version, Outcome: "price_inquiry"}); err != nil {
		t.Fatal(err)
	}
	inbound("third conversation")
	third := mustClaim(t, f, s, f.sale, message.ThreadID)

	page, err := s.Sessions(ctx, f.tenant, f.peer, message.ThreadID, types.MessagingQuery{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.NextCursor == "" || page.Items[0].Turn.ID != third.ID || page.Items[1].Turn.ID != second.ID {
		t.Fatal("sessions must be listed newest first with a cursor", page)
	}
	if page.Items[0].Turn.Lifecycle != types.TurnOpen || page.Items[0].Turn.LastSeq != nil || page.Items[1].Turn.CloseCause != types.TurnCloseManual ||
		page.Items[1].Turn.Outcome != "price_inquiry" || !handledBy(page.Items[1].Turn, f.peer) || page.Items[1].MessageCount != 0 {
		t.Fatal("session state", page.Items)
	}
	rest, err := s.Sessions(ctx, f.tenant, f.peer, message.ThreadID, types.MessagingQuery{Limit: 2, Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(rest.Items) != 1 || rest.NextCursor != "" {
		t.Fatal("second page", rest)
	}
	// The two customer messages before the claim waited outside every session: session 1 holds only the reply.
	expired := rest.Items[0]
	if expired.Turn.ID != first.ID || expired.Turn.CloseCause != types.TurnCloseExpired || expired.Turn.Outcome != "" || expired.MessageCount != 1 ||
		expired.FirstMessageID != answer.ID || expired.Turn.FirstSeq != 3 || expired.Turn.LastSeq == nil || *expired.Turn.LastSeq != 3 {
		t.Fatal("expired session: cause expired, no outcome, its range", expired)
	}
	if !handledBy(expired.Turn, f.sale) || expired.Turn.OpenedAt.IsZero() || len(expired.Orders) != 0 {
		t.Fatal("expired session handler and opening time", expired)
	}
	// Tenant isolation: another tenant's member cannot see the conversation; outsiders are refused.
	_, err = s.Sessions(ctx, f.other, f.owner, message.ThreadID, types.MessagingQuery{Limit: 20})
	requireSalesStatus(t, err, 404)
	_, err = s.Sessions(ctx, f.tenant, "stranger", message.ThreadID, types.MessagingQuery{Limit: 20})
	requireSalesStatus(t, err, 403)
	for _, input := range []types.MessagingQuery{{Limit: 0}, {Limit: 101}, {Limit: 20, Cursor: "nope"}} {
		_, err = s.Sessions(ctx, f.tenant, f.sale, message.ThreadID, input)
		requireSalesStatus(t, err, 400)
	}
	_, err = s.Sessions(ctx, f.tenant, f.sale, "not-a-uuid", types.MessagingQuery{Limit: 20})
	requireSalesStatus(t, err, 400)
}

// A closed session's outcome is recorded or edited by the member who handled it or the owner; it stays closed.
func TestSessionOutcomeEditAuthorization(t *testing.T) {
	f, s, message, _ := messagingFixture(t)
	ctx := context.Background()
	turn := mustClaim(t, f, s, f.sale, message.ThreadID)
	// An open session has no outcome to edit yet.
	_, err := s.UpdateSessionOutcome(ctx, f.tenant, f.owner, turn.ID, closeInput(turn.Version))
	requireSalesStatus(t, err, 409)
	if _, err := s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, types.MessagingCommand{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision, Body: "Dạ", RequestKey: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	backdate(t, f.db, f.tenant, turn.ID, types.TurnInactivityWindow+time.Hour)
	if expireOnce(t, f.db) != 1 {
		t.Fatal("session did not expire")
	}
	expired := loadTurn(t, f.db, f.tenant, turn.ID)
	if expired.Outcome != "" || expired.CloseCause != types.TurnCloseExpired || !handledBy(expired, f.sale) {
		t.Fatal("an expired session starts without an outcome and keeps its handler", expired)
	}
	for _, actor := range []string{f.peer, "stranger"} {
		_, err = s.UpdateSessionOutcome(ctx, f.tenant, actor, turn.ID, closeInput(expired.Version))
		requireSalesStatus(t, err, 403)
	}
	_, err = s.UpdateSessionOutcome(ctx, f.other, f.owner, turn.ID, closeInput(expired.Version))
	requireSalesStatus(t, err, 404)
	_, err = s.UpdateSessionOutcome(ctx, f.tenant, f.sale, turn.ID, types.SessionInput{ExpectedVersion: expired.Version, Outcome: "unknown"})
	requireSalesStatus(t, err, 400)
	edited, err := s.UpdateSessionOutcome(ctx, f.tenant, f.sale, turn.ID, types.SessionInput{ExpectedVersion: expired.Version, Outcome: "no_response", Note: "Customer went quiet"})
	if err != nil || edited.Outcome != "no_response" || edited.Note != "Customer went quiet" || edited.Version != expired.Version+1 || edited.Lifecycle != types.TurnClosed {
		t.Fatal("the handling member may record the outcome", edited, err)
	}
	_, err = s.UpdateSessionOutcome(ctx, f.tenant, f.owner, turn.ID, closeInput(expired.Version))
	requireSalesStatus(t, err, 409)
	if _, err = s.UpdateSessionOutcome(ctx, f.tenant, f.owner, turn.ID, closeInput(edited.Version)); err != nil {
		t.Fatal("the owner may edit any session outcome", err)
	}
	if auditCount(t, f.db, f.tenant, turn.ID, "messaging.turn_outcome_updated") != 2 {
		t.Fatal("outcome edits must be audited")
	}
	if stored := loadTurn(t, f.db, f.tenant, turn.ID); stored.Lifecycle != types.TurnClosed || stored.Outcome != "consulted" {
		t.Fatal("outcome edit must not reopen the session", stored)
	}

	// A bot session has no member: only the owner records its outcome.
	b := newBotFixture(t, setupBotReview)
	bot := b.turnOf(t, b.customer(t, "c1", "alo").ThreadID)
	closed, err := b.messaging.CloseSession(ctx, b.tenant, b.owner, bot.ID, closeInput(bot.Version))
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.messaging.UpdateSessionOutcome(ctx, b.tenant, b.sale, bot.ID, closeInput(closed.Version))
	requireSalesStatus(t, err, 403)
	if _, err = b.messaging.UpdateSessionOutcome(ctx, b.tenant, b.owner, bot.ID, closeInput(closed.Version)); err != nil {
		t.Fatal("the owner records a bot session's outcome", err)
	}
}

// An order created from Desk is linked to the open session and its thread; the link never moves.
func TestSessionOrderLinking(t *testing.T) {
	f, s, message, _ := messagingFixture(t)
	ctx := context.Background()
	turn := mustClaim(t, f, s, f.sale, message.ThreadID)
	link := func(tenant, actor, id string) (*model.Order, int) {
		t.Helper()
		row, err := f.service.SaveDraft(ctx, tenant, actor, "", types.DraftInput{MessagingTurnID: &id})
		if err != nil {
			return nil, err.GetHttpStatus()
		}
		return row, 0
	}
	order, status := link(f.tenant, f.sale, turn.ID)
	if status != 0 || order.MessagingTurnID == nil || *order.MessagingTurnID != turn.ID || order.Status != model.OrderStatusDraft {
		t.Fatal("a draft created from Desk must link its session", order, status)
	}
	if order.MessagingThreadID == nil || *order.MessagingThreadID != turn.ThreadID {
		t.Fatal("the order must carry its session's thread so the bot's order tool needs no conversation tables", order.MessagingThreadID, turn.ThreadID)
	}
	// Editing the draft never moves or clears the link.
	other := uuid.NewString()
	updated, err := f.service.SaveDraft(ctx, f.tenant, f.sale, order.ID, types.DraftInput{Version: order.Version, EmployeeID: &f.sale, MessagingTurnID: &other})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := f.service.Order(ctx, f.tenant, f.sale, updated.ID)
	if err != nil || stored.MessagingTurnID == nil || *stored.MessagingTurnID != turn.ID {
		t.Fatal("the session link is fixed at creation", stored, err)
	}
	// Another tenant's or a missing session is not found; malformed IDs are rejected. The owner is a member of both
	// tenants, so the cross-tenant attempt passes membership and must be stopped by the session's tenant scope.
	if _, status = link(f.other, f.owner, turn.ID); status != 404 {
		t.Fatal("cross-tenant session link must not find the other tenant's session", status)
	}
	if _, status = link(f.other, f.sale, turn.ID); status != 403 {
		t.Fatal("a non-member must be refused before the session is looked up", status)
	}
	if _, status = link(f.tenant, f.sale, uuid.NewString()); status != 404 {
		t.Fatal("unknown session", status)
	}
	if _, status = link(f.tenant, f.sale, "nope"); status != 400 {
		t.Fatal("malformed session ID", status)
	}
	if plain, err := f.service.SaveDraft(ctx, f.tenant, f.sale, "", types.DraftInput{}); err != nil || plain.MessagingTurnID != nil {
		t.Fatal("plain drafts have no session", err)
	}
	page, err := s.Sessions(ctx, f.tenant, f.sale, message.ThreadID, types.MessagingQuery{Limit: 20})
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Orders) != 1 || page.Items[0].Orders[0].ID != order.ID || page.Items[0].Orders[0].OrderNumber != order.OrderNumber {
		t.Fatal("the session list must show its linked order", page, err)
	}
	// A closed session no longer accepts new orders.
	current := loadTurn(t, f.db, f.tenant, turn.ID)
	if _, err := s.CloseSession(ctx, f.tenant, f.owner, turn.ID, closeInput(current.Version)); err != nil {
		t.Fatal(err)
	}
	if _, status = link(f.tenant, f.sale, turn.ID); status != 409 {
		t.Fatal("closed session must refuse new linked orders", status)
	}
}
