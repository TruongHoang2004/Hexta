package consumer

import (
	"context"
	"encoding/json"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/connections"
	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/conversation/internal/repository"
)

// ConnectionChangedGroup is the consumer group of the conversation context on hexta.connections.events.v1.
const ConnectionChangedGroup = "hexta-conversation-connections-v1"

// DecodeConnectionChanged opens a connection.changed envelope. It reports false for anything that is not a valid event
// of the current schema, which the consumer skips instead of retrying forever.
func DecodeConnectionChanged(value []byte) (connections.ConnectionChanged, bool) {
	var envelope events.Envelope
	if json.Unmarshal(value, &envelope) != nil || envelope.SchemaVersion != events.EnvelopeSchemaVersion || envelope.EventType != connections.ConnectionChangedEventType {
		return connections.ConnectionChanged{}, false
	}
	var event connections.ConnectionChanged
	if json.Unmarshal(envelope.Data, &event) != nil || event.Validate() != nil || event.TenantID != envelope.TenantID {
		return connections.ConnectionChanged{}, false
	}
	return event, true
}

// RunConnectionChanged keeps the connection projection in step with the connection owner until ctx ends. An offset is
// committed only after the snapshot is stored (or ignored as stale); an invalid message is quarantined by hash.
func RunConnectionChanged(ctx context.Context, brokers []string, security kafkatransport.Security, store *repository.Connections, quarantine *Quarantine) error {
	reader := kafkatransport.NewTopicReader(brokers, ConnectionChangedGroup, connections.ConnectionChangedTopic, kafkatransport.WithSecurity(security))
	defer reader.Close()
	return consumeTopic(ctx, reader, quarantine.Quarantine, func(value []byte) (bool, func() *apperrors.Error) {
		event, ok := DecodeConnectionChanged(value)
		if !ok {
			return false, nil
		}
		return true, func() *apperrors.Error {
			if _, err := store.Apply(ctx, event); err != nil {
				return apperrors.ErrSystemError(ctx, "connection projection failed")
			}
			return nil
		}
	})
}
