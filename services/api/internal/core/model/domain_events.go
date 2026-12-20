package model

import (
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/bots"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/channels"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/connections"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/order"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/outbox"
)

// Outbox event types name shared events (packages/shared/events); the relay resolves each one's single topic.
const (
	DomainEventOrderConfirmed      = order.OrderConfirmedEventType
	DomainEventOutboundIntent      = delivery.SendRequestedEventType
	DomainEventConversationChanged = messaging.ConversationChangedEventType
	DomainEventAgentEvent          = agent.AgentEventType

	DomainEventStatePending   = "pending"
	DomainEventStateLeased    = "leased"
	DomainEventStatePublished = "published"
	DomainEventStateFailed    = "failed"
	// DomainEventStateCancelled marks an event withdrawn before the relay leased it (a bot send cancelled because
	// control changed); it is never published. failed stays reserved for relay give-up.
	DomainEventStateCancelled = "cancelled"
)

// DomainEvent is a transactional outbox row, committed with the business change it describes.
type DomainEvent struct {
	ID          string     `gorm:"primaryKey;type:uuid;column:id" json:"id"`
	TenantID    string     `gorm:"column:tenant_id;type:varchar(36);not null" json:"tenant_id"`
	EventType   string     `gorm:"column:event_type;type:varchar(64);not null" json:"event_type"`
	AggregateID string     `gorm:"column:aggregate_id;type:varchar(36);not null" json:"aggregate_id"`
	Payload     string     `gorm:"column:payload;type:jsonb;not null" json:"payload"`
	State       string     `gorm:"column:state;type:varchar(20);not null;default:'pending'" json:"state"`
	Attempts    int        `gorm:"column:attempts;not null;default:0" json:"attempts"`
	Fence       int64      `gorm:"column:fence;not null;default:0" json:"fence"`
	AvailableAt time.Time  `gorm:"column:available_at;not null;default:clock_timestamp()" json:"available_at"`
	CreatedAt   time.Time  `gorm:"column:created_at;not null;default:clock_timestamp()" json:"created_at"`
	PublishedAt *time.Time `gorm:"column:published_at" json:"published_at,omitempty"`
}

// TableName is the legacy shared outbox, kept only so existing history stays readable until the contract migration
// drops it. Producers write to OutboxTable(event type) instead, one outbox per bounded context.
func (DomainEvent) TableName() string {
	return "domain_events"
}

// OutboxTable names the outbox of the bounded context that owns the event type (DDD plan phase 2.2): order events
// belong to core-platform, delivery intents, conversation snapshots and agent events to the conversation context, and
// publish requests to publishing. An unmapped type falls back to the core outbox, which the ingress relay drains, so
// an event is never stranded in a table no relay reads.
func OutboxTable(eventType string) string {
	switch eventType {
	case DomainEventOutboundIntent, DomainEventConversationChanged, DomainEventAgentEvent:
		return outbox.Conversation
	case connections.ConnectionChangedEventType:
		return outbox.Core
	case bots.BotChangedEventType:
		return outbox.Bot
	case channels.ChannelChangedEventType:
		return outbox.Core
	case publishing.PublishRequestedEventType:
		return outbox.Publishing
	default:
		return outbox.Core
	}
}

// OutboxTable is the outbox this event is written to.
func (e DomainEvent) OutboxTable() string { return OutboxTable(e.EventType) }
