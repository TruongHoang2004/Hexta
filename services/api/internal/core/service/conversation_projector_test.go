package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Conversation snapshots (EPIC-013 R4, design 6.2): one messaging.conversation.changed per thread and transaction,
// carrying the thread's state and its latest session (none for a thread that only waited).

func TestConversationEventsAreEmittedOncePerThreadAndTransaction(t *testing.T) {
	f, s, message, thread := messagingFixture(t)
	events := conversationEvents(t, f.db, f.tenant)
	if len(events) != 1 {
		t.Fatalf("an inbound message touches the thread and its state but must emit one event, got %d", len(events))
	}
	var waiting messaging.ConversationChanged
	if err := json.Unmarshal([]byte(events[0].Payload), &waiting); err != nil {
		t.Fatal(err)
	}
	if waiting.State != types.ThreadWaiting || waiting.Session != nil || waiting.WaitingReason != types.WaitingNewConversation ||
		waiting.WaitingSince == nil || waiting.AgentID != thread.AgentID || waiting.LastSeq != 1 || waiting.Validate() != nil {
		t.Fatalf("a waiting thread without a session still projects: %+v", waiting)
	}
	turn := mustClaim(t, f, s, f.sale, message.ThreadID)
	events = conversationEvents(t, f.db, f.tenant)
	if len(events) != 2 || events[1].AggregateID != message.ThreadID || events[1].State != model.DomainEventStatePending {
		t.Fatalf("claim must add one pending event for the thread: %+v", events)
	}
	var change messaging.ConversationChanged
	if err := json.Unmarshal([]byte(events[1].Payload), &change); err != nil {
		t.Fatal(err)
	}
	if change.State != types.ThreadMember || change.ThreadVersion != thread.Version+1 || change.WaitingSince != nil || change.Session == nil ||
		change.Session.TurnID != turn.ID || change.Session.HandlerKind != types.HandlerMember || change.Session.HandlerMemberID != f.sale ||
		change.Session.Lifecycle != types.TurnOpen || change.Validate() != nil {
		t.Fatalf("snapshot must carry the claimed thread and the member's session: %+v", change)
	}
	// The session's range travels with it: the claim opened it after the waiting message, and it is still open.
	if change.Session.FirstSeq != 2 || change.Session.FirstSeq != turn.FirstSeq || change.Session.LastSeq != nil || change.Session.OpenedAt == nil ||
		!change.Session.OpenedAt.Equal(turn.OpenedAt) {
		t.Fatalf("snapshot must carry the session's range and open time: %+v", change.Session)
	}
}

func TestConversationEventsRollBackWithTheCommand(t *testing.T) {
	f, _, message, thread := messagingFixture(t)
	before := len(conversationEvents(t, f.db, f.tenant))
	broken := NewMessagingCommandService(messagingAuditFailure{repository.NewMessagingRepository(f.db)})
	if _, err := broken.ClaimThread(context.Background(), f.tenant, f.sale, message.ThreadID, thread.Version); err == nil {
		t.Fatal("audit failure should fail the command")
	}
	if after := len(conversationEvents(t, f.db, f.tenant)); after != before {
		t.Fatalf("a rolled-back command leaked %d conversation events", after-before)
	}
}

func TestConversationProjectionMatchesAuthoritativeState(t *testing.T) {
	f, s, message, _ := messagingFixture(t)
	ctx := context.Background()
	turn := mustClaim(t, f, s, f.sale, message.ThreadID)
	repo := repository.NewMessagingRepository(f.db)
	projector := NewConversationProjector(repo.ConversationViews())
	events := conversationEvents(t, f.db, f.tenant)
	apply := func(e model.DomainEvent) {
		tenant, change, ok := projector.Decode(envelope(t, e))
		if !ok || change == nil {
			t.Fatal("valid event must decode")
		}
		if err := projector.Project(ctx, tenant, *change); err != nil {
			t.Fatal(err)
		}
	}
	// Newest first, then the older snapshot and a replay: the stale ones must not roll the row back.
	apply(events[1])
	apply(events[0])
	apply(events[1])
	queries := NewMessagingQueryService(repo)
	page, err := queries.Conversations(ctx, f.tenant, f.sale, types.MessagingQuery{Limit: 20, Filter: types.FilterMine})
	if err != nil || len(page.Items) != 1 || page.Items[0].Turn == nil || page.Items[0].Turn.ID != turn.ID || page.Items[0].Thread.State != types.ThreadMember {
		t.Fatalf("projected view must reflect the claimed thread: %+v %v", page, err)
	}
	projected := page.Items[0]
	if projected.Turn.FirstSeq != turn.FirstSeq || projected.Turn.LastSeq != nil || !projected.Turn.OpenedAt.Equal(turn.OpenedAt) {
		t.Fatalf("the listed conversation carries its session's range: %+v", projected.Turn)
	}
	if err := repo.ConversationViews().Rebuild(ctx, f.tenant); err != nil {
		t.Fatal(err)
	}
	rebuilt, _ := queries.Conversations(ctx, f.tenant, f.sale, types.MessagingQuery{Limit: 20})
	if len(rebuilt.Items) != 1 || rebuilt.Items[0].Turn == nil || rebuilt.Items[0].Turn.Version != projected.Turn.Version ||
		rebuilt.Items[0].Thread.Version != projected.Thread.Version || rebuilt.Items[0].Thread.UpdatedAt.UnixMicro() != projected.Thread.UpdatedAt.UnixMicro() ||
		rebuilt.Items[0].Turn.FirstSeq != projected.Turn.FirstSeq || !rebuilt.Items[0].Turn.OpenedAt.Equal(projected.Turn.OpenedAt) {
		t.Fatal("projector and rebuild must agree")
	}
}

// A snapshot of a thread that does not exist (written before the R4 reset, or of a deleted thread) inserts nothing.
func TestConversationProjectionDropsSnapshotsOfMissingThreads(t *testing.T) {
	f, _, _, thread := messagingFixture(t)
	ctx := context.Background()
	views := repository.NewMessagingRepository(f.db).ConversationViews()
	now := time.Now().UTC()
	gone := messaging.ConversationChanged{ThreadID: uuid.NewString(), ExternalKey: "gone", DisplayName: "Gone", ThreadCreatedAt: now, ThreadUpdatedAt: now,
		AgentID: thread.AgentID, State: types.ThreadIdle, ThreadVersion: 1}
	if err := views.Apply(ctx, f.tenant, gone); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := f.db.Raw(`SELECT count(*) FROM messaging_conversation_views WHERE tenant_id = ? AND thread_id = ?`, f.tenant, gone.ThreadID).Scan(&count).Error; err != nil || count != 0 {
		t.Fatal("a snapshot of a missing thread must not create a view row", count, err)
	}
}

func TestConversationProjectorDecode(t *testing.T) {
	p := NewConversationProjector(nil)
	tenant, thread, turn, agentID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	encode := func(change messaging.ConversationChanged) []byte {
		data, _ := json.Marshal(change)
		return data
	}
	valid := encode(messaging.ConversationChanged{ThreadID: thread, AgentID: agentID, State: types.ThreadBot, ThreadVersion: 2,
		Session: &messaging.ConversationSession{TurnID: turn, TurnVersion: 1, Lifecycle: types.TurnOpen, HandlerKind: types.HandlerBot}})
	legacy := []byte(`{"thread_id":"` + thread + `","turn_id":"` + turn + `","turn_version":1,"lifecycle":"open","control":"sales"}`)
	mismatched := encode(messaging.ConversationChanged{ThreadID: thread, AgentID: agentID, State: types.ThreadIdle, ThreadVersion: 2,
		Session: &messaging.ConversationSession{TurnID: turn, TurnVersion: 1, Lifecycle: types.TurnOpen, HandlerKind: types.HandlerBot}})
	wrap := func(kind string, version int, aggregate string, data []byte) []byte {
		v, _ := json.Marshal(events.Envelope{SchemaVersion: version, EventID: uuid.NewString(), EventType: kind, TenantID: tenant, AggregateID: aggregate, Data: data})
		return v
	}
	for name, c := range map[string]struct {
		value    []byte
		ok, skip bool
	}{
		"valid":                     {wrap(model.DomainEventConversationChanged, 1, thread, valid), true, false},
		"pre-R4 snapshot":           {wrap(model.DomainEventConversationChanged, 1, thread, legacy), true, true},
		"unknown type":              {wrap("order.confirmed", 1, thread, valid), true, true},
		"newer schema":              {wrap(model.DomainEventConversationChanged, 2, thread, valid), true, true},
		"aggregate skew":            {wrap(model.DomainEventConversationChanged, 1, uuid.NewString(), valid), false, false},
		"state without its session": {wrap(model.DomainEventConversationChanged, 1, thread, mismatched), false, false},
		"not json":                  {[]byte("nope"), false, false},
	} {
		_, change, ok := p.Decode(c.value)
		if ok != c.ok || (ok && (change == nil) != c.skip) {
			t.Errorf("%s: ok=%v change=%v", name, ok, change)
		}
	}
}
