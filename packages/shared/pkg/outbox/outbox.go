// Package outbox is the transactional-outbox relay shared by every bounded context. Each context owns its own
// outbox table (DDD separation plan, phase 2.2) so a service never relays or locks another context's events; the
// table names are a closed set, which makes them safe to place in SQL.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/catalog"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
)

// Outbox tables, one per bounded context. bot_outbox has no producer yet; it exists so the bot runtime service
// (plan phase 4) starts with its own table.
const (
	Core         = "core_outbox"
	Conversation = "conversation_outbox"
	Bot          = "bot_outbox"
	Publishing   = "publishing_outbox"
)

const (
	// MaxAttempts is the publication attempt after which an event is marked failed.
	MaxAttempts = 12
	// LeaseSeconds is how long a claimed event is exclusively owned before another relay may re-claim it.
	LeaseSeconds = 30
	// PublishTimeout bounds one broker publication.
	PublishTimeout = 10 * time.Second
)

// Tables lists every outbox table.
func Tables() []string { return []string{Core, Conversation, Bot, Publishing} }

// ValidTable reports whether name is one of the outbox tables.
func ValidTable(name string) bool {
	switch name {
	case Core, Conversation, Bot, Publishing:
		return true
	}
	return false
}

func mustTable(name string) string {
	if !ValidTable(name) {
		panic(fmt.Sprintf("outbox: %q is not an outbox table", name))
	}
	return name
}

// ExhaustSQL marks due events that ran out of attempts as failed.
func ExhaustSQL(table string) string {
	return `UPDATE ` + mustTable(table) + ` SET state='failed' WHERE state IN ('pending','leased') AND attempts>=? AND available_at<=clock_timestamp()`
}

// ClaimSQL leases the oldest due event (bind: lease seconds, max attempts) and returns the row.
func ClaimSQL(table string) string {
	t := mustTable(table)
	return `UPDATE ` + t + ` SET state='leased', fence=fence+1, attempts=attempts+1,
		available_at=clock_timestamp()+make_interval(secs=>?)
		WHERE id=(SELECT id FROM ` + t + ` WHERE state IN ('pending','leased') AND available_at<=clock_timestamp() AND attempts<?
			ORDER BY available_at, id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING *`
}

// PublishedSQL records a publication while the caller still holds the lease (bind: id, fence).
func PublishedSQL(table string) string {
	return `UPDATE ` + mustTable(table) + ` SET state='published', published_at=clock_timestamp()
			WHERE id=? AND fence=? AND state='leased' AND available_at>clock_timestamp()`
}

// RetrySQL schedules a retry with exponential backoff capped at 300 seconds, or marks the event failed after the final
// attempt (bind: max attempts, id, fence).
func RetrySQL(table string) string {
	return `UPDATE ` + mustTable(table) + ` SET state=CASE WHEN attempts>=? THEN 'failed' ELSE 'pending' END,
			available_at=clock_timestamp()+make_interval(secs=>LEAST(300, power(2, attempts)::int))
			WHERE id=? AND fence=? AND state='leased' AND available_at>clock_timestamp()`
}

// Event is one claimed outbox row. Table names the outbox it came from so the outcome is recorded there.
type Event struct {
	ID          string
	TenantID    string
	EventType   string
	AggregateID string
	Payload     string
	Fence       int64
	Attempts    int
	CreatedAt   time.Time
	Table       string
}

// Store leases events for publication. A lease is a committed fence, so no transaction or row lock is held while the
// relay performs network I/O.
type Store interface {
	ClaimEvent(context.Context) (*Event, *apperrors.Error)
	FinishEvent(context.Context, *Event, bool) *apperrors.Error
}

// Publisher delivers one message to a topic; it is satisfied by the shared multi-topic Kafka transport.
type Publisher interface {
	PublishTo(ctx context.Context, topic, key string, value []byte) error
}

// Relay publishes committed events at least once to the single topic of their shared event. Enveloped events (order,
// conversation) are wrapped in events.Envelope keyed by aggregate; others are published as their raw payload keyed by
// the event. Consumers deduplicate by event_id.
type Relay struct {
	store     Store
	publisher Publisher
}

func NewRelay(store Store, publisher Publisher) *Relay {
	return &Relay{store: store, publisher: publisher}
}

// RelayOne publishes the next due event. It reports whether an event was claimed, so callers can drain without waiting.
// A crash after the broker ACK but before FinishEvent republishes the same event_id. A row of an unknown event type or
// with an invalid payload is never published and stays scheduled for retry.
func (r *Relay) RelayOne(ctx context.Context) (bool, *apperrors.Error) {
	event, err := r.store.ClaimEvent(ctx)
	if err != nil || event == nil {
		return false, err
	}
	published := false
	if entry, ok := catalog.ByEventType(event.EventType); ok && r.publisher != nil {
		if key, value, encodeErr := message(entry, event); encodeErr == nil {
			call, cancel := context.WithTimeout(ctx, PublishTimeout)
			published = r.publisher.PublishTo(call, entry.Topic, key, value) == nil
			cancel()
		}
	}
	if err := r.store.FinishEvent(ctx, event, published); err != nil {
		return true, err
	}
	if !published {
		return true, apperrors.ErrSystemError(ctx, "outbox publication failed; retry scheduled")
	}
	return true, nil
}

// message encodes one outbox row as its topic's Kafka key and value.
func message(entry catalog.Entry, event *Event) (string, []byte, error) {
	decoded, err := entry.Decode([]byte(event.Payload))
	if err == nil {
		err = decoded.Validate()
	}
	if err != nil {
		return "", nil, err
	}
	if !entry.Enveloped {
		return decoded.Key(), []byte(event.Payload), nil
	}
	value, err := json.Marshal(events.Envelope{SchemaVersion: events.EnvelopeSchemaVersion, EventID: event.ID, EventType: event.EventType, TenantID: event.TenantID, AggregateID: event.AggregateID, OccurredAt: event.CreatedAt.UTC(), Data: json.RawMessage(event.Payload)})
	return event.AggregateID, value, err
}
