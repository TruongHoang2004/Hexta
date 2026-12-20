package service

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
)

// Session expiry (EPIC-013 R4, design section 4.2, E5 and E6): an open session closes (expired) after its thread
// agent's inactivity window and the thread goes idle; a waiting thread has no session and never expires; a member
// session in which the member has not replied yet and a bot session whose draft waits for review never expire.

// A member session expires only after the member replied (E6); a waiting thread never expires; the closed session is
// read-only and stays in the history; with a team agent the customer's next message leaves the thread waiting again
// (D12) and opens no session.
func TestTurnExpiryClosesInactiveSessionAndNextMessageStartsAgain(t *testing.T) {
	f, s, message, thread := messagingFixture(t)
	ctx := context.Background()
	requireThreadState(t, "setup", thread, types.ThreadWaiting, types.WaitingNewConversation)
	if expireOnce(t, f.db) != 0 || threadOf(t, f, s, thread.ID).State != types.ThreadWaiting {
		t.Fatal("a waiting thread has no session and never expires")
	}
	turn := mustClaim(t, f, s, f.sale, thread.ID)
	backdate(t, f.db, f.tenant, turn.ID, 72*time.Hour)
	if expireOnce(t, f.db) != 0 || loadTurn(t, f.db, f.tenant, turn.ID).Lifecycle != types.TurnOpen {
		t.Fatal("a member session without a reply never expires (E6)")
	}
	turn = loadTurn(t, f.db, f.tenant, turn.ID)
	if _, err := s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, types.MessagingCommand{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision,
		Body: "Dạ shop nghe ạ", RequestKey: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	replied := loadTurn(t, f.db, f.tenant, turn.ID)
	backdate(t, f.db, f.tenant, turn.ID, types.TurnInactivityWindow-time.Minute)
	if expireOnce(t, f.db) != 0 {
		t.Fatal("session closed before its window of inactivity")
	}
	backdate(t, f.db, f.tenant, turn.ID, types.TurnInactivityWindow+time.Minute)
	before := len(conversationEvents(t, f.db, f.tenant))
	if expireOnce(t, f.db) != 1 {
		t.Fatal("inactive session did not close")
	}
	closed := loadTurn(t, f.db, f.tenant, turn.ID)
	if closed.Lifecycle != types.TurnClosed || closed.ClosedAt == nil || closed.CloseCause != types.TurnCloseExpired || closed.Version != replied.Version+1 ||
		closed.HandlerKind != types.HandlerMember || closed.HandlerMemberID != f.sale || closed.LastSeq == nil || *closed.LastSeq != 2 {
		t.Fatalf("expiry must close the session with its handler and range: %+v", closed)
	}
	idle := threadOf(t, f, s, thread.ID)
	requireThreadState(t, "after expiry", idle, types.ThreadIdle, "")
	if auditCount(t, f.db, f.tenant, turn.ID, "messaging.turn_expired") != 1 {
		t.Fatal("expiry was not audited")
	}
	all := conversationEvents(t, f.db, f.tenant)
	var change messaging.ConversationChanged
	if len(all) != before+1 || json.Unmarshal([]byte(all[len(all)-1].Payload), &change) != nil || change.State != types.ThreadIdle ||
		change.Session == nil || change.Session.Lifecycle != types.TurnClosed || change.Session.TurnID != turn.ID || change.Session.CloseCause != types.TurnCloseExpired {
		t.Fatalf("expiry must emit the idle thread with its closed session: %+v", change)
	}
	// Idempotent: a second run, or another instance, finds nothing to do.
	if expireOnce(t, f.db) != 0 || len(conversationEvents(t, f.db, f.tenant)) != before+1 {
		t.Fatal("expiry is not idempotent")
	}
	// The closed session is read-only: nobody handles it any more, and it is never transferred.
	_, err := s.SendSimulation(ctx, f.tenant, f.sale, turn.ID, types.MessagingCommand{ExpectedVersion: closed.Version, ContextRevision: closed.ContextRevision, Body: "late", RequestKey: uuid.NewString()})
	requireSalesStatus(t, err, 403)
	_, err = s.TransferTurn(ctx, f.tenant, f.sale, turn.ID, types.TurnTransferInput{ExpectedVersion: closed.Version, To: types.TransferToTeam})
	requirePlainStatus(t, "transfer a closed session", err, 409)
	_, err = s.ClaimThread(ctx, f.tenant, f.peer, thread.ID, idle.Version)
	requirePlainStatus(t, "claim an idle thread", err, 409)
	detail, err := s.Detail(ctx, f.tenant, f.sale, message.ThreadID, types.MessagingQuery{Limit: 20})
	if err != nil || detail.Conversation.Turn == nil || detail.Conversation.Turn.ID != turn.ID || len(detail.Messages) != 2 {
		t.Fatal("a closed conversation keeps its history and shows its closed session", err)
	}
	listed, err := s.Conversations(ctx, f.tenant, f.sale, types.MessagingQuery{Limit: 20})
	if err != nil || len(listed.Items) != 1 || listed.Items[0].Thread.State != types.ThreadIdle || listed.Items[0].Turn == nil || listed.Items[0].Turn.Lifecycle != types.TurnClosed {
		t.Fatal("a closed conversation stays listed under all", err)
	}
	for _, filter := range []string{types.FilterMine, types.FilterWaiting, types.FilterBot, types.FilterReview} {
		page, err := s.Conversations(ctx, f.tenant, f.sale, types.MessagingQuery{Limit: 20, Filter: filter})
		if err != nil || len(page.Items) != 0 {
			t.Fatal("a closed conversation leaked into an open-work filter", filter, err)
		}
	}

	// The customer writes again: a team agent's thread waits for the team again, with no session (D12); history stays.
	if _, err := s.Inbound(ctx, f.tenant, f.sale, types.MessagingInbound{ExternalKey: "customer-1", DisplayName: "Customer", Body: "Back again", RequestKey: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	detail, err = s.Detail(ctx, f.tenant, f.sale, message.ThreadID, types.MessagingQuery{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	requireThreadState(t, "next message", detail.Conversation.Thread, types.ThreadWaiting, types.WaitingNewConversation)
	if detail.Conversation.Turn == nil || detail.Conversation.Turn.ID != turn.ID || len(detail.Messages) != 3 || detail.Messages[0].ThreadSeq != 3 {
		t.Fatalf("the next message waits outside every session and keeps the history: %+v %+v", detail.Conversation.Turn, detail.Messages)
	}
	if loadTurn(t, f.db, f.tenant, turn.ID).Lifecycle != types.TurnClosed {
		t.Fatal("a closed session was reopened")
	}
	summary, err := s.Summary(ctx, f.tenant, f.peer)
	if err != nil || summary.WaitingStaff != 1 {
		t.Fatal("the waiting count includes the waiting thread", summary, err)
	}
	_, err = s.Summary(ctx, f.tenant, "stranger")
	requireSalesStatus(t, err, 403)
	_, err = s.Summary(ctx, f.other, f.sale)
	requireSalesStatus(t, err, 403)
}

// A bot session expires after its window; the customer's next message opens a new bot session (D12) whose version
// starts at 1 again, and the read model takes the newer session even though older events of the thread are replayed.
func TestTurnExpiryClosesIdleBotSessionAndNextMessageOpensANewOne(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	backdate(t, b.db, b.tenant, turn.ID, types.TurnInactivityWindow+time.Minute)
	if expireOnce(t, b.db) != 1 {
		t.Fatal("an idle bot session did not expire")
	}
	b.requireThread(t, "expired", message.ThreadID, types.ThreadIdle, "")
	next := b.customer(t, "c1", "alo lần nữa")
	if next.ThreadID != message.ThreadID {
		t.Fatal("the customer stays on the thread of their agent")
	}
	fresh := b.turnOf(t, message.ThreadID)
	if fresh.ID == turn.ID || !fresh.BotSession() || fresh.Version != 1 || fresh.FirstSeq != 2 {
		t.Fatalf("the next message must open a new bot session: %+v", fresh)
	}
	if loadTurn(t, b.db, b.tenant, turn.ID).Lifecycle != types.TurnClosed {
		t.Fatal("the expired session was reopened")
	}
	views := b.messaging.views
	if err := views.Rebuild(ctx, b.tenant); err != nil {
		t.Fatal(err)
	}
	projectAllEvents(t, b, false)
	if view := conversationView(t, b, message.ThreadID); deref(view.TurnID) != fresh.ID || deref(view.Lifecycle) != types.TurnOpen || view.State != types.ThreadBot {
		t.Fatalf("replayed older events overwrote the newer session: %+v", view)
	}
}

func TestTurnExpiryWaitsForHeldThreadAndConcurrentInstances(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	open := func(n int) []types.MessagingTurn {
		turns := make([]types.MessagingTurn, 0, n)
		for i := range n {
			turn := b.turnOf(t, b.customer(t, uuid.NewString(), "Hi").ThreadID)
			backdate(t, b.db, b.tenant, turn.ID, types.TurnInactivityWindow+time.Duration(i+1)*time.Minute)
			turns = append(turns, turn)
		}
		return turns
	}
	turns := open(6)
	// A transaction holding the thread (a concurrent customer message) makes expiry skip it instead of waiting.
	held := b.db.Begin()
	if err := held.Exec("SELECT id FROM messaging_threads WHERE id = ? FOR UPDATE", turns[0].ThreadID).Error; err != nil {
		t.Fatal(err)
	}
	if closed := expireOnce(t, b.db); closed != 5 {
		held.Rollback()
		t.Fatalf("expected the 5 unheld sessions to close, got %d", closed)
	}
	held.Rollback()
	if loadTurn(t, b.db, b.tenant, turns[0].ID).Lifecycle != types.TurnOpen {
		t.Fatal("a locked thread was closed")
	}
	// Six more due sessions and the one skipped above: four instances race and each session closes exactly once.
	turns = append(turns, open(6)...)
	var wg sync.WaitGroup
	totals := make(chan int, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, closed, err := NewTurnExpiryService(repository.NewMessagingRepository(b.db)).ExpireDue(ctx)
			if err != nil {
				t.Error(err)
			}
			totals <- closed
		}()
	}
	wg.Wait()
	close(totals)
	sum := 0
	for n := range totals {
		sum += n
	}
	// SKIP LOCKED may leave a session for the next run; nothing is ever closed twice.
	sum += expireOnce(t, b.db)
	if sum != 7 {
		t.Fatalf("sessions closed %d times in total, want 7", sum)
	}
	for _, turn := range turns {
		if auditCount(t, b.db, b.tenant, turn.ID, "messaging.turn_expired") != 1 || loadTurn(t, b.db, b.tenant, turn.ID).Lifecycle != types.TurnClosed {
			t.Fatal("session was not closed exactly once", turn.ID)
		}
		b.requireThread(t, "expired", turn.ThreadID, types.ThreadIdle, "")
	}
}

// The expiry close is conditional on the exact state the job observed: activity that landed afterwards (a confirmed
// send advances it without the thread lock) or a draft now waiting for review keeps the session open.
func TestTurnExpiryRejectsStaleObservedState(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	turn := b.turnOf(t, b.customer(t, "c1", "alo").ThreadID)
	backdate(t, b.db, b.tenant, turn.ID, 30*time.Hour)
	observed := loadTurn(t, b.db, b.tenant, turn.ID)
	repo := repository.NewMessagingRepository(b.db)
	tryClose := func(step string) {
		t.Helper()
		if err := repo.WithinExpiry(ctx, func(r repository.TurnExpiryStore) *apperrors.Error {
			thread, err := r.LockThreadSkipLocked(ctx, b.tenant, observed.ThreadID)
			if err != nil || thread == nil {
				t.Fatalf("%s: lock %v", step, err)
			}
			stale := observed
			ok, err := r.CloseTurn(ctx, thread, &stale, types.TurnClosure{Cause: types.TurnCloseExpired}, time.Now().UTC())
			if err == nil && ok {
				t.Errorf("%s: a stale observation closed the session", step)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if loadTurn(t, b.db, b.tenant, turn.ID).Lifecycle != types.TurnOpen {
			t.Fatalf("%s: session closed from a stale state", step)
		}
		b.requireThread(t, step, observed.ThreadID, types.ThreadBot, "")
	}
	// Activity lands after the job read the session.
	backdate(t, b.db, b.tenant, turn.ID, time.Minute)
	tryClose("newer activity")
	// A draft now waits for review (E6), at the observed activity.
	if err := b.db.Exec(`UPDATE messaging_turns SET review_pending = TRUE, last_activity_at = ? WHERE id = ?`, observed.LastActivityAt, turn.ID).Error; err != nil {
		t.Fatal(err)
	}
	tryClose("draft waiting for review")
}

// fcChannelThread creates a real (Facebook) conversation on a tenant on its agent defaults (the default team agent) and
// has the sale take it: the member session is ready for channel sends.
func fcChannelThread(t *testing.T, f salesFixture) (conn string, ingress *IngressService, base messaging.MessageReceived, turn types.MessagingTurn) {
	t.Helper()
	ctx := context.Background()
	joinDefaultTeam(t, f)
	conn = uuid.NewString()
	if err := f.db.Exec("INSERT INTO messaging_connections(id,tenant_id,version,platform,account_id,enabled) VALUES(?,?,1,'facebook','page',true)", conn, f.tenant).Error; err != nil {
		t.Fatal(err)
	}
	ingress = NewIngressService(repository.NewIngressRepository(f.db))
	base = messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: conn, ConnectionVersion: 1, AccountID: "page", ConversationKey: "psid", MessageID: "m1", SourceIdentity: "message:m1", Sender: "psid", Recipient: "page", Direction: "inbound", Text: "hello", SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
	if err := ingress.Consume(ctx, base); err != nil {
		t.Fatal(err)
	}
	thread := customerThread(t, f.db, f.tenant, "psid")
	return conn, ingress, base, mustClaim(t, f, NewMessagingService(repository.NewMessagingRepository(f.db)), f.sale, thread.ID)
}

// fcSendChannel sends a channel reply as the sale on the session at its current version and returns the intent.
func fcSendChannel(t *testing.T, f salesFixture, turn types.MessagingTurn, text string) delivery.SendRequested {
	t.Helper()
	turn = loadTurn(t, f.db, f.tenant, turn.ID)
	if _, err := NewMessagingCommandService(repository.NewMessagingRepository(f.db)).SendTurnMessage(context.Background(), f.tenant, f.sale, turn.ID,
		types.TurnSendInput{ClientMessageID: uuid.NewString(), Text: text, ExpectedVersion: turn.Version}); err != nil {
		t.Fatal(err)
	}
	var event model.DomainEvent
	if err := f.db.Table("conversation_outbox").Where("tenant_id = ? AND event_type = ? AND payload->>'text' = ?", f.tenant, model.DomainEventOutboundIntent, text).First(&event).Error; err != nil {
		t.Fatal(err)
	}
	var request delivery.SendRequested
	if err := json.Unmarshal([]byte(event.Payload), &request); err != nil {
		t.Fatal(err)
	}
	return request
}

func TestTurnExpiryActivityCountsOnlyConfirmedSends(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	conn, _, _, turn := fcChannelThread(t, f)
	deliveries := NewDeliveryService(repository.NewDeliveryRepository(f.db))
	result := func(r delivery.SendRequested, status, category string, at time.Time) {
		t.Helper()
		e := delivery.SendCompleted{Meta: events.Meta{EventID: uuid.NewString(), TenantID: f.tenant, OccurredAt: at}, IntentID: r.IntentID, AttemptID: r.AttemptID, ConnectionID: conn, Status: status, ErrorCategory: category}
		if err := deliveries.ConsumeResult(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	old := backdate(t, f.db, f.tenant, turn.ID, 30*time.Hour)

	// A pending send is not activity.
	failed := fcSendChannel(t, f, turn, "will fail")
	if !loadTurn(t, f.db, f.tenant, turn.ID).LastActivityAt.Equal(old) {
		t.Fatal("pending send counted as activity")
	}
	result(failed, delivery.StatusFailed, delivery.ErrorTransport, time.Now())
	unknown := fcSendChannel(t, f, turn, "lost outcome")
	result(unknown, delivery.StatusUnknown, delivery.ErrorTransport, time.Now())
	if !loadTurn(t, f.db, f.tenant, turn.ID).LastActivityAt.Equal(old) {
		t.Fatal("failed or unknown send counted as activity")
	}
	// A confirmed send counts from the provider outcome time, not processing time.
	confirmed := fcSendChannel(t, f, turn, "delivered")
	sentAt := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Microsecond)
	result(confirmed, delivery.StatusSent, "", sentAt)
	if !loadTurn(t, f.db, f.tenant, turn.ID).LastActivityAt.Equal(sentAt) {
		t.Fatal("confirmed send must set activity to its source time")
	}
	// A redelivered (duplicate) result never extends activity again.
	result(confirmed, delivery.StatusSent, "", time.Now())
	if !loadTurn(t, f.db, f.tenant, turn.ID).LastActivityAt.Equal(sentAt) {
		t.Fatal("duplicate result extended activity")
	}
	// A confirmation reporting an earlier provider time never moves activity backwards.
	earlier := fcSendChannel(t, f, turn, "confirmed out of order")
	result(earlier, delivery.StatusSent, "", sentAt.Add(-time.Hour))
	if !loadTurn(t, f.db, f.tenant, turn.ID).LastActivityAt.Equal(sentAt) {
		t.Fatal("out-of-order confirmation moved activity backwards")
	}
}

// E6 on a real channel: a member reply that failed to reach the customer is not a reply, so the member session still
// never expires; a reply the connector delivered is, and the session then expires after the window.
func TestTurnExpiryWaitsForTheMembersDeliveredReply(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	conn, _, _, turn := fcChannelThread(t, f)
	failed := fcSendChannel(t, f, turn, "never arrives")
	e := delivery.SendCompleted{Meta: events.Meta{EventID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, IntentID: failed.IntentID, AttemptID: failed.AttemptID,
		ConnectionID: conn, Status: delivery.StatusFailed, ErrorCategory: delivery.ErrorTransport}
	if err := NewDeliveryService(repository.NewDeliveryRepository(f.db)).ConsumeResult(ctx, e); err != nil {
		t.Fatal(err)
	}
	backdate(t, f.db, f.tenant, turn.ID, 72*time.Hour)
	if expireOnce(t, f.db) != 0 || loadTurn(t, f.db, f.tenant, turn.ID).Lifecycle != types.TurnOpen {
		t.Fatal("a member session whose only reply failed has no reply yet and never expires")
	}
	sent := fcSendChannel(t, f, turn, "arrives")
	e = delivery.SendCompleted{Meta: events.Meta{EventID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, IntentID: sent.IntentID, AttemptID: sent.AttemptID,
		ConnectionID: conn, Status: delivery.StatusSent}
	if err := NewDeliveryService(repository.NewDeliveryRepository(f.db)).ConsumeResult(ctx, e); err != nil {
		t.Fatal(err)
	}
	backdate(t, f.db, f.tenant, turn.ID, types.TurnInactivityWindow+time.Minute)
	if expireOnce(t, f.db) != 1 || loadTurn(t, f.db, f.tenant, turn.ID).CloseCause != types.TurnCloseExpired {
		t.Fatal("a member session with a delivered reply expires after the window")
	}
}

func TestTurnExpiryDefersInFlightSendsAndCancelsStaleIntents(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	conn, _, _, turn := fcChannelThread(t, f)
	pending := fcSendChannel(t, f, turn, "still sending")
	backdate(t, f.db, f.tenant, turn.ID, types.TurnInactivityWindow+time.Hour)
	if expireOnce(t, f.db) != 0 {
		t.Fatal("a session with a recent in-flight send must not close")
	}
	// Once the intent is past the connector's TTL it can no longer start: the session closes and the intent is cancelled.
	if err := f.db.Exec("UPDATE outbound_intents SET created_at = ? WHERE id = ?", time.Now().UTC().Add(-outboundSettleWindow-time.Minute), pending.IntentID).Error; err != nil {
		t.Fatal(err)
	}
	if expireOnce(t, f.db) != 1 {
		t.Fatal("a session with only stale pending sends did not close")
	}
	var intent messagingmodel.OutboundIntent
	var attempt messagingmodel.OutboundAttempt
	var message messagingmodel.Message
	f.db.Where("id = ?", pending.IntentID).First(&intent)
	f.db.Where("id = ?", pending.AttemptID).First(&attempt)
	f.db.Where("id = ?", intent.MessageID).First(&message)
	if intent.Status != types.IntentCancelled || attempt.Status != types.IntentCancelled || message.DeliveryStatus != types.DeliveryUnknown {
		t.Fatal("unstarted send was not cancelled", intent.Status, attempt.Status, message.DeliveryStatus)
	}
	// A late provider confirmation is recorded truthfully but never reopens or extends the closed session.
	closed := loadTurn(t, f.db, f.tenant, turn.ID)
	late := delivery.SendCompleted{Meta: events.Meta{EventID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, IntentID: pending.IntentID, AttemptID: pending.AttemptID, ConnectionID: conn, Status: delivery.StatusSent}
	if err := NewDeliveryService(repository.NewDeliveryRepository(f.db)).ConsumeResult(ctx, late); err != nil {
		t.Fatal(err)
	}
	after := loadTurn(t, f.db, f.tenant, turn.ID)
	if after.Lifecycle != types.TurnClosed || !after.LastActivityAt.Equal(closed.LastActivityAt) || after.Version != closed.Version {
		t.Fatal("late confirmation changed the closed session")
	}
}

// A replayed or delayed customer message after an expiry is history: it is stored on the thread and changes neither
// the thread's state nor any session; a genuinely new one opens the next bot session at its source time.
func TestTurnExpiryReplayedIngressDoesNotOpenTurn(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	conn := uuid.NewString()
	if err := b.db.Exec("INSERT INTO messaging_connections(id,tenant_id,version,platform,account_id,enabled) VALUES(?,?,1,'facebook','page',true)", conn, b.tenant).Error; err != nil {
		t.Fatal(err)
	}
	ingress := NewIngressService(repository.NewIngressRepository(b.db))
	base := messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: b.tenant, OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: conn, ConnectionVersion: 1, AccountID: "page", ConversationKey: "psid", MessageID: "m1", SourceIdentity: "message:m1", Sender: "psid", Recipient: "page", Direction: "inbound", Text: "hello", SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
	if err := ingress.Consume(ctx, base); err != nil {
		t.Fatal(err)
	}
	thread := customerThread(t, b.db, b.tenant, "psid")
	turn := b.turnOf(t, thread.ID)
	last := backdate(t, b.db, b.tenant, turn.ID, types.TurnInactivityWindow+time.Hour)
	if expireOnce(t, b.db) != 1 {
		t.Fatal("session did not close")
	}
	idle := b.requireThread(t, "expired", thread.ID, types.ThreadIdle, "")
	countTurns := func() int64 {
		var n int64
		b.db.Model(&messagingmodel.Turn{}).Where("tenant_id = ?", b.tenant).Count(&n)
		return n
	}
	// Exact redelivery of an already processed message is a duplicate.
	if err := ingress.Consume(ctx, base); err != nil || countTurns() != 1 {
		t.Fatal("duplicate ingress opened a session", err)
	}
	// A delayed message sent before the closed session's last activity is history only.
	delayed := base
	delayed.EventID, delayed.MessageID, delayed.SourceIdentity, delayed.Text = uuid.NewString(), "m-delayed", "message:m-delayed", "delayed"
	delayed.SourceAt = last.Add(-time.Minute)
	if err := ingress.Consume(ctx, delayed); err != nil || countTurns() != 1 {
		t.Fatal("delayed historical message opened a session", err)
	}
	after := b.requireThread(t, "history", thread.ID, types.ThreadIdle, "")
	if after.Version != idle.Version {
		t.Fatal("history changed the thread's state version")
	}
	closed := loadTurn(t, b.db, b.tenant, turn.ID)
	if closed.Lifecycle != types.TurnClosed || !closed.LastActivityAt.Equal(last) {
		t.Fatal("historical message reopened or extended the closed session")
	}
	var kept messagingmodel.Message
	if err := b.db.Where("tenant_id = ? AND body = ?", b.tenant, "delayed").First(&kept).Error; err != nil || kept.ThreadID != thread.ID || kept.ThreadSeq == nil || *kept.ThreadSeq <= *closed.LastSeq {
		t.Fatal("historical message must be kept on the thread outside every session", err)
	}
	// A genuinely new message opens the next bot session from its source time.
	fresh := base
	fresh.EventID, fresh.MessageID, fresh.SourceIdentity, fresh.Text = uuid.NewString(), "m-new", "message:m-new", "new question"
	fresh.SourceAt = time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	if err := ingress.Consume(ctx, fresh); err != nil || countTurns() != 2 {
		t.Fatal("new message did not open a new session", err)
	}
	next, err := repository.NewMessagingRepository(b.db).CurrentTurn(ctx, b.tenant, thread.ID)
	if err != nil || next == nil || !next.BotSession() || !next.LastActivityAt.Equal(fresh.SourceAt) || next.FirstSeq != *kept.ThreadSeq+1 {
		t.Fatal("the new bot session must start at the message source time after the history", next, err)
	}
	b.requireThread(t, "new message", thread.ID, types.ThreadBot, "")
}
