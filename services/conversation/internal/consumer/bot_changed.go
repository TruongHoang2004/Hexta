// Package consumer runs the conversation context's Kafka consumers.
package consumer

import (
	"context"
	"encoding/json"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/bots"
	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/conversation/internal/repository"
	"gorm.io/gorm"
)

// BotChangedGroup is the consumer group of the conversation context on hexta.bot.events.v1.
const BotChangedGroup = "hexta-conversation-bots-v1"

// DecodeBotChanged opens a bot.changed envelope. It reports false for anything that is not a valid event of the
// current schema, which the consumer skips instead of retrying forever.
func DecodeBotChanged(value []byte) (bots.BotChanged, bool) {
	var envelope events.Envelope
	if json.Unmarshal(value, &envelope) != nil || envelope.SchemaVersion != events.EnvelopeSchemaVersion || envelope.EventType != bots.BotChangedEventType {
		return bots.BotChanged{}, false
	}
	var event bots.BotChanged
	if json.Unmarshal(envelope.Data, &event) != nil || event.Validate() != nil || event.TenantID != envelope.TenantID {
		return bots.BotChanged{}, false
	}
	return event, true
}

// Quarantine records an undecodable consumed message by content hash so a poison message never blocks a partition.
type Quarantine struct{ db *gorm.DB }

func NewQuarantine(db *gorm.DB) *Quarantine { return &Quarantine{db} }

func (q *Quarantine) Quarantine(ctx context.Context, identity, reason string) error {
	return q.db.WithContext(ctx).Exec("INSERT INTO messaging_ingress_quarantine(identity,reason,received_at) VALUES(?,?,?) ON CONFLICT(identity) DO NOTHING", identity, reason, time.Now().UTC()).Error
}

// RunBotChanged keeps the bot agents in step with the bot registry until ctx ends. An offset is committed only after
// the snapshot is stored (or ignored as stale); an invalid message is quarantined by hash and skipped.
func RunBotChanged(ctx context.Context, brokers []string, security kafkatransport.Security, agents *repository.BotAgents, quarantine *Quarantine) error {
	reader := kafkatransport.NewTopicReader(brokers, BotChangedGroup, bots.BotChangedTopic, kafkatransport.WithSecurity(security))
	defer reader.Close()
	return consumeTopic(ctx, reader, quarantine.Quarantine, func(value []byte) (bool, func() *apperrors.Error) {
		event, ok := DecodeBotChanged(value)
		if !ok {
			return false, nil
		}
		return true, func() *apperrors.Error {
			if _, err := agents.Apply(ctx, event); err != nil {
				return apperrors.ErrSystemError(ctx, "bot agent persistence failed")
			}
			return nil
		}
	})
}
