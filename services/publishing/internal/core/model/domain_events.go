// Package model holds the few persistent rows the publishing service shares between layers.
package model

import "time"

const (
	DomainEventStatePending   = "pending"
	DomainEventStateLeased    = "leased"
	DomainEventStatePublished = "published"
	DomainEventStateFailed    = "failed"
	DomainEventStateCancelled = "cancelled"
)

// DomainEvent is a row of publishing_outbox, committed with the business change it describes.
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

// TableName is the service's own outbox.
func (DomainEvent) TableName() string { return "publishing_outbox" }

// OutboxTable is the outbox every publishing event is written to.
func (DomainEvent) OutboxTable() string { return "publishing_outbox" }
