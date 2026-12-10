package bootstrap

import (
	"encoding/json"
	"testing"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/channels"
	"github.com/stretchr/testify/require"
)

func channelEnvelope(t *testing.T, tenant string, event channels.ChannelChanged, mutate func(*events.Envelope)) []byte {
	t.Helper()
	data, err := json.Marshal(event)
	require.NoError(t, err)
	envelope := events.Envelope{SchemaVersion: events.EnvelopeSchemaVersion, EventID: "e1", EventType: channels.ChannelChangedEventType, TenantID: tenant,
		AggregateID: event.ChannelID, OccurredAt: time.Now().UTC(), Data: data}
	if mutate != nil {
		mutate(&envelope)
	}
	value, err := json.Marshal(envelope)
	require.NoError(t, err)
	return value
}

func TestDecodeChannelChangedAcceptsOnlyValidCurrentEnvelopes(t *testing.T) {
	event := channels.ChannelChanged{TenantID: "t", ChannelID: "c", Platform: "facebook", AccountID: "p", Active: true, ConnectionStatus: "active", Version: 4}
	got, ok := decodeChannelChanged(channelEnvelope(t, "t", event, nil))
	require.True(t, ok)
	require.Equal(t, event, got)

	for name, value := range map[string][]byte{
		"not json":          []byte("nope"),
		"other schema":      channelEnvelope(t, "t", event, func(e *events.Envelope) { e.SchemaVersion = 99 }),
		"other event type":  channelEnvelope(t, "t", event, func(e *events.Envelope) { e.EventType = "order.confirmed" }),
		"tenant mismatch":   channelEnvelope(t, "other", event, nil),
		"invalid payload":   channelEnvelope(t, "t", channels.ChannelChanged{TenantID: "t"}, nil),
		"payload not event": channelEnvelope(t, "t", event, func(e *events.Envelope) { e.Data = json.RawMessage(`"x"`) }),
	} {
		_, ok := decodeChannelChanged(value)
		require.False(t, ok, name)
	}
}

// The standalone publishing HTTP process must be fully wired: every constructor's dependencies are provided and the
// monolith's session-backed auth and tenant middleware are not needed.
func TestPublishingHTTPGraphIsWired(t *testing.T) {
	err := fx.ValidateApp(BuildPublishingHTTP(), fx.Supply(&gorm.DB{}, zap.NewNop().Sugar()), fx.NopLogger)
	require.NoError(t, err)
}
