package consumer

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/connections"
	"github.com/stretchr/testify/require"
)

func connectionEnvelope(t *testing.T, tenant string, event connections.ConnectionChanged, mutate func(*events.Envelope)) []byte {
	t.Helper()
	data, err := json.Marshal(event)
	require.NoError(t, err)
	envelope := events.Envelope{SchemaVersion: events.EnvelopeSchemaVersion, EventID: "e1", EventType: connections.ConnectionChangedEventType, TenantID: tenant,
		AggregateID: event.ConnectionID, OccurredAt: time.Now().UTC(), Data: data}
	if mutate != nil {
		mutate(&envelope)
	}
	value, err := json.Marshal(envelope)
	require.NoError(t, err)
	return value
}

func TestDecodeConnectionChangedAcceptsOnlyValidCurrentEnvelopes(t *testing.T) {
	event := connections.ConnectionChanged{TenantID: "t", ConnectionID: "c", Platform: "facebook", AccountID: "p", Enabled: true, Status: connections.StatusActive, Version: 2}
	got, ok := DecodeConnectionChanged(connectionEnvelope(t, "t", event, nil))
	require.True(t, ok)
	require.Equal(t, event, got)
	for name, value := range map[string][]byte{
		"not json":          []byte("nope"),
		"other schema":      connectionEnvelope(t, "t", event, func(e *events.Envelope) { e.SchemaVersion = 99 }),
		"other event type":  connectionEnvelope(t, "t", event, func(e *events.Envelope) { e.EventType = "bot.changed" }),
		"tenant mismatch":   connectionEnvelope(t, "other", event, nil),
		"invalid payload":   connectionEnvelope(t, "t", connections.ConnectionChanged{TenantID: "t"}, nil),
		"payload not event": connectionEnvelope(t, "t", event, func(e *events.Envelope) { e.Data = json.RawMessage(`"x"`) }),
	} {
		_, ok := DecodeConnectionChanged(value)
		require.False(t, ok, name)
	}
}
