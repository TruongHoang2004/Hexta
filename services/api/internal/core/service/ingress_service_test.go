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
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
)

func TestIngressNamesThreadFromSenderName(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	id := uuid.NewString()
	if err := f.db.Exec("INSERT INTO messaging_connections(id,tenant_id,version,platform,account_id,enabled) VALUES(?,?,1,'facebook','page',true)", id, f.tenant).Error; err != nil {
		t.Fatal(err)
	}
	s := NewIngressService(repository.NewIngressRepository(f.db))
	send := func(conversation, message, name string) {
		t.Helper()
		e := messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: id, ConnectionVersion: 1, AccountID: "page", ConversationKey: conversation, MessageID: message, SourceIdentity: "message:" + message, Sender: conversation, Recipient: "page", Direction: "inbound", Text: "hi", SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live", SenderName: name}
		if err := s.Consume(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	thread := func(conversation string) messagingmodel.Thread {
		t.Helper()
		var row messagingmodel.Thread
		if err := f.db.Where("tenant_id = ? AND recipient_id = ?", f.tenant, conversation).First(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	// Without a name (older connector or failed lookup) the platform name stays.
	send("anon", "a1", "")
	if got := thread("anon").DisplayName; got != types.ChannelThreadNames["facebook"] {
		t.Fatal("unnamed thread", got)
	}
	// A later named message renames it.
	send("anon", "a2", "Trần Thị B")
	if got := thread("anon").DisplayName; got != "Trần Thị B" {
		t.Fatal("named later", got)
	}
	send("psid", "m1", "Nguyễn Văn A")
	if got := thread("psid").DisplayName; got != "Nguyễn Văn A" {
		t.Fatal("new thread name", got)
	}
	send("psid", "m2", "")
	if got := thread("psid").DisplayName; got != "Nguyễn Văn A" {
		t.Fatal("an event without a name must not rename", got)
	}
	send("psid", "m3", "Nguyễn Văn C")
	row := thread("psid")
	if row.DisplayName != "Nguyễn Văn C" {
		t.Fatal("rename", row.DisplayName)
	}
	// The rename reaches the Desk read model through the conversation projection.
	var outbox []model.DomainEvent
	if err := f.db.Table("conversation_outbox").Where("aggregate_id = ? AND event_type = ?", row.ID, model.DomainEventConversationChanged).Order("created_at").Find(&outbox).Error; err != nil || len(outbox) == 0 {
		t.Fatal("no conversation events", err)
	}
	views := repository.NewConversationViewRepository(f.db)
	for _, event := range outbox {
		var change messaging.ConversationChanged
		if err := json.Unmarshal([]byte(event.Payload), &change); err != nil {
			t.Fatal(err)
		}
		if err := views.Apply(ctx, f.tenant, change); err != nil {
			t.Fatal(err)
		}
	}
	var view string
	if err := f.db.Raw("SELECT display_name FROM messaging_conversation_views WHERE tenant_id = ? AND thread_id = ?", f.tenant, row.ID).Scan(&view).Error; err != nil || view != "Nguyễn Văn C" {
		t.Fatal("read model name", view, err)
	}
}

func TestIngressAuthorityReplayAndNoAISideEffects(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	id := uuid.NewString()
	if err := f.db.Exec("INSERT INTO messaging_connections(id,tenant_id,version,platform,account_id,enabled) VALUES(?,?,1,'facebook','page',true)", id, f.tenant).Error; err != nil {
		t.Fatal(err)
	}
	pushed := &recordingPublisher{}
	s := NewIngressService(repository.NewIngressRepository(f.db)).WithPublisher(pushed)
	e := messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: id, ConnectionVersion: 1, AccountID: "page", ConversationKey: "psid", MessageID: "m1", SourceIdentity: "message:m1", Sender: "psid", Recipient: "page", Direction: "inbound", Text: "real text", SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
	if err := s.Consume(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.EventID = uuid.NewString()
	e.Acquisition = "poll"
	if err := s.Consume(ctx, e); err != nil {
		t.Fatal(err)
	}
	for i, mode := range []string{"history", "echo", "disabled", "stale", "wrong-account"} {
		v := e
		v.MessageID = mode
		v.SourceIdentity = "message:" + mode
		v.EventID = uuid.NewString()
		switch i {
		case 0:
			v.Purpose = "history"
		case 1:
			v.Direction = messaging.DirectionOutbound
		case 2:
			f.db.Exec("UPDATE messaging_connections SET enabled=false WHERE id=?", id)
		case 3:
			f.db.Exec("UPDATE messaging_connections SET enabled=true,version=2 WHERE id=?", id)
		case 4:
			v.ConnectionVersion = 2
			v.AccountID = "different"
		}
		if err := s.Consume(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	f.db.Model(&messagingmodel.Message{}).Where("tenant_id=?", f.tenant).Count(&count)
	if count != 1 {
		t.Fatal("duplicate/unsafe event", count)
	}
	if len(pushed.hints) != 1 || pushed.hints[0].Reason != types.RealtimeMessageCreated || pushed.hints[0].Message == nil || pushed.hints[0].Message.Body != "real text" || pushed.hints[0].Message.Direction != "inbound" {
		t.Fatal("exactly the stored customer message is pushed, not duplicates or ignored events", pushed.hints)
	}
	// The live message left the thread waiting for the default team agent's team (E10); the replay, history, echo and
	// ignored events changed neither the thread's state nor any session.
	f.db.Model(&messagingmodel.Turn{}).Where("tenant_id=?", f.tenant).Count(&count)
	var threads []messagingmodel.Thread
	f.db.Where("tenant_id=?", f.tenant).Find(&threads)
	if count != 0 || len(threads) != 1 || threads[0].State != types.ThreadWaiting || threads[0].Version != 2 || deref(threads[0].WaitingReason) != types.WaitingNewConversation {
		t.Fatalf("history or a replay changed the conversation: %d sessions, threads %+v", count, threads)
	}
	v := e
	v.TenantID = uuid.NewString()
	if s.Consume(ctx, v) != nil {
		t.Fatal("cross tenant quarantine failed")
	}
	f.db.Table("messaging_ingress_quarantine").Count(&count)
	if count != 1 {
		t.Fatal("cross tenant was not quarantined")
	}
	var msg messagingmodel.Message
	f.db.Where("tenant_id=?", f.tenant).First(&msg)
	m := NewMessagingService(repository.NewMessagingRepository(f.db))
	if _, err := m.Inbound(ctx, f.tenant, f.sale, types.MessagingInbound{ExternalKey: "facebook:" + e.Key(), DisplayName: "Spoof", Body: "fake", RequestKey: uuid.NewString()}); err == nil {
		t.Fatal("simulator mutated real thread")
	}
}
