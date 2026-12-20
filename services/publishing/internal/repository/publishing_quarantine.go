package repository

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// PublishingQuarantine records undecodable consumed messages by content hash.
type PublishingQuarantine struct{ db *gorm.DB }

func NewPublishingQuarantine(db *gorm.DB) *PublishingQuarantine { return &PublishingQuarantine{db} }

// Quarantine stores one message identity once; storing it again is a no-op.
func (r *PublishingQuarantine) Quarantine(ctx context.Context, identity, reason string) error {
	return r.db.WithContext(ctx).Exec("INSERT INTO publishing_event_quarantine(identity,reason,received_at) VALUES(?,?,?) ON CONFLICT(identity) DO NOTHING", identity, reason, time.Now().UTC()).Error
}
