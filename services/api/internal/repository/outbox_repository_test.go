package repository

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/outbox"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func insertOutbox(t *testing.T, db *gorm.DB, event model.DomainEvent) model.DomainEvent {
	t.Helper()
	require.NoError(t, db.Table(event.OutboxTable()).Create(&event).Error)
	return event
}

func outboxState(t *testing.T, db *gorm.DB, table, id string) (state string, published bool) {
	t.Helper()
	var row struct {
		State       string
		PublishedAt *string
	}
	require.NoError(t, db.Raw(`SELECT state, published_at::text AS published_at FROM `+table+` WHERE id = ?`, id).Scan(&row).Error)
	return row.State, row.PublishedAt != nil
}

func TestOutboxLeaseFencingBackoffAndExhaustion(t *testing.T) {
	db := testutil.Database(t)
	repo := NewOutboxRepository(db)
	ctx := context.Background()

	idle, failure := repo.ClaimEvent(ctx)
	require.Nil(t, failure)
	require.Nil(t, idle)

	event := insertOutbox(t, db, model.DomainEvent{ID: uuid.NewString(), TenantID: "tenant", EventType: model.DomainEventOrderConfirmed, AggregateID: "order", Payload: `{"order_id":"order"}`})

	first, failure := repo.ClaimEvent(ctx)
	require.Nil(t, failure)
	require.Equal(t, event.ID, first.ID)
	require.Equal(t, outbox.Core, first.Table)
	require.EqualValues(t, 1, first.Fence)
	require.Equal(t, 1, first.Attempts)
	// An active lease is not handed to another relay.
	other, failure := repo.ClaimEvent(ctx)
	require.Nil(t, failure)
	require.Nil(t, other)

	// A failed publication returns the event to pending with backoff, so it is not immediately due.
	require.Nil(t, repo.FinishEvent(ctx, first, false))
	again, failure := repo.ClaimEvent(ctx)
	require.Nil(t, failure)
	require.Nil(t, again)

	// An expired lease is recovered with a new fence; the stale lease can no longer finish the event.
	require.NoError(t, db.Exec(`UPDATE core_outbox SET available_at=clock_timestamp()-interval '1 second' WHERE id=?`, event.ID).Error)
	second, failure := repo.ClaimEvent(ctx)
	require.Nil(t, failure)
	require.EqualValues(t, 2, second.Fence)
	require.NotNil(t, repo.FinishEvent(ctx, first, true))
	require.Nil(t, repo.FinishEvent(ctx, second, true))
	state, hasPublishedAt := outboxState(t, db, outbox.Core, event.ID)
	require.Equal(t, model.DomainEventStatePublished, state)
	require.True(t, hasPublishedAt)

	// Events that exhaust their attempts are parked as failed instead of retried forever.
	exhausted := insertOutbox(t, db, model.DomainEvent{ID: uuid.NewString(), TenantID: "tenant", EventType: model.DomainEventOrderConfirmed, AggregateID: "order-2", Payload: `{}`, Attempts: outbox.MaxAttempts})
	none, failure := repo.ClaimEvent(ctx)
	require.Nil(t, failure)
	require.Nil(t, none)
	state, _ = outboxState(t, db, outbox.Core, exhausted.ID)
	require.Equal(t, model.DomainEventStateFailed, state)
}

func TestOutboxNeverClaimsCancelledEvents(t *testing.T) {
	db := testutil.Database(t)
	repo := NewOutboxRepository(db)
	ctx := context.Background()
	// A cancelled event is a stored state of its own, distinct from relay give-up, and is never relayed.
	cancelled := insertOutbox(t, db, model.DomainEvent{ID: uuid.NewString(), TenantID: "tenant", EventType: model.DomainEventOutboundIntent, AggregateID: "intent", Payload: `{}`, State: model.DomainEventStateCancelled, Attempts: outbox.MaxAttempts})
	claimed, failure := repo.ClaimEvent(ctx)
	require.Nil(t, failure)
	require.Nil(t, claimed)
	state, _ := outboxState(t, db, outbox.Conversation, cancelled.ID)
	require.Equal(t, model.DomainEventStateCancelled, state)
	// Unknown states are still rejected by the schema.
	require.Error(t, db.Table(outbox.Conversation).Create(&model.DomainEvent{ID: uuid.NewString(), TenantID: "tenant", EventType: model.DomainEventOutboundIntent, AggregateID: "intent", Payload: `{}`, State: "withdrawn"}).Error)
}

// Each bounded context owns its outbox: a producer writes the table of the event's owner, and a relay scoped to some
// outboxes never leases another context's events, while an unscoped relay drains them all.
func TestOutboxIsPerBoundedContext(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	order := insertOutbox(t, db, model.DomainEvent{ID: uuid.NewString(), TenantID: "tenant", EventType: model.DomainEventOrderConfirmed, AggregateID: "o", Payload: `{}`})
	intent := insertOutbox(t, db, model.DomainEvent{ID: uuid.NewString(), TenantID: "tenant", EventType: model.DomainEventOutboundIntent, AggregateID: "i", Payload: `{}`})
	require.Equal(t, outbox.Core, order.OutboxTable())
	require.Equal(t, outbox.Conversation, intent.OutboxTable())

	publishingOnly := NewOutboxRepository(db, outbox.Publishing)
	none, failure := publishingOnly.ClaimEvent(ctx)
	require.Nil(t, failure)
	require.Nil(t, none, "a publishing relay never leases core or conversation events")

	ingress := NewOutboxRepository(db, outbox.Core, outbox.Conversation, outbox.Bot)
	seen := map[string]string{}
	for range 2 {
		claimed, failure := ingress.ClaimEvent(ctx)
		require.Nil(t, failure)
		require.NotNil(t, claimed)
		seen[claimed.ID] = claimed.Table
		require.Nil(t, ingress.FinishEvent(ctx, claimed, true))
	}
	require.Equal(t, map[string]string{order.ID: outbox.Core, intent.ID: outbox.Conversation}, seen)
	for table, id := range map[string]string{outbox.Core: order.ID, outbox.Conversation: intent.ID} {
		state, _ := outboxState(t, db, table, id)
		require.Equal(t, model.DomainEventStatePublished, state, table)
	}
	require.Panics(t, func() { NewOutboxRepository(db, "domain_events") }, "only the outbox tables can be relayed")
}
