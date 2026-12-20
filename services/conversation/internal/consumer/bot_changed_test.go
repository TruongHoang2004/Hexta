package consumer

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/bots"
	"github.com/stretchr/testify/require"
)

func botEnvelope(t *testing.T, tenant string, event bots.BotChanged, mutate func(*events.Envelope)) []byte {
	t.Helper()
	data, err := json.Marshal(event)
	require.NoError(t, err)
	envelope := events.Envelope{SchemaVersion: events.EnvelopeSchemaVersion, EventID: "e1", EventType: bots.BotChangedEventType, TenantID: tenant,
		AggregateID: event.BotID, OccurredAt: time.Now().UTC(), Data: data}
	if mutate != nil {
		mutate(&envelope)
	}
	value, err := json.Marshal(envelope)
	require.NoError(t, err)
	return value
}

func TestDecodeBotChangedAcceptsOnlyValidCurrentEnvelopes(t *testing.T) {
	event := bots.BotChanged{TenantID: "t", BotID: "b", AgentID: "a", Name: "Bot", Brain: bots.BrainAI, Enabled: true, Version: 3}
	got, ok := DecodeBotChanged(botEnvelope(t, "t", event, nil))
	require.True(t, ok)
	require.Equal(t, event, got)
	for name, value := range map[string][]byte{
		"not json":          []byte("nope"),
		"other schema":      botEnvelope(t, "t", event, func(e *events.Envelope) { e.SchemaVersion = 99 }),
		"other event type":  botEnvelope(t, "t", event, func(e *events.Envelope) { e.EventType = "channel.changed" }),
		"tenant mismatch":   botEnvelope(t, "other", event, nil),
		"invalid payload":   botEnvelope(t, "t", bots.BotChanged{TenantID: "t"}, nil),
		"payload not event": botEnvelope(t, "t", event, func(e *events.Envelope) { e.Data = json.RawMessage(`"x"`) }),
	} {
		_, ok := DecodeBotChanged(value)
		require.False(t, ok, name)
	}
}
