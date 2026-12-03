package service

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/catalog"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/stretchr/testify/require"
)

// The catalog resolves the agent outbox type to hexta.agent.events.v1; the relay publishes the flat payload keyed by
// tenant and turn, and never an invalid one.
func TestOutboxRelayPublishesAgentEventsFlatKeyedByTenantAndTurn(t *testing.T) {
	entry, ok := catalog.ByEventType(model.DomainEventAgentEvent)
	require.True(t, ok)
	require.Equal(t, agent.AgentEventTopic, entry.Topic)
	require.False(t, entry.Enveloped)

	turn, thread, message := "8b0f1c1e-0000-4000-8000-000000000020", "8b0f1c1e-0000-4000-8000-000000000021", "8b0f1c1e-0000-4000-8000-000000000022"
	id := "8b0f1c1e-0000-4000-8000-000000000023"
	valid := row(t, id, model.DomainEventAgentEvent, turn, agent.AgentEvent{Meta: events.Meta{EventID: id, TenantID: "tenant", OccurredAt: time.Now()},
		EventType: agent.EventMessageCreated, TurnID: turn, ThreadID: thread, TurnVersion: 2, MessageID: message, Direction: agent.DirectionInbound})
	invalid := row(t, "8b0f1c1e-0000-4000-8000-000000000024", model.DomainEventAgentEvent, turn, agent.AgentEvent{EventType: agent.EventMessageCreated, TurnID: turn})
	store := &fakeOutboxStore{events: []*model.DomainEvent{valid, invalid}}
	publisher := &fakePublisher{}
	relay := NewOutboxRelay(store, publisher)
	claimed, err := relay.RelayOne(context.Background())
	require.True(t, claimed)
	require.Nil(t, err)
	claimed, err = relay.RelayOne(context.Background())
	require.True(t, claimed)
	require.NotNil(t, err)
	require.Equal(t, []string{agent.AgentEventTopic}, publisher.topics)
	require.Equal(t, []string{"tenant:" + turn}, publisher.keys)
	require.JSONEq(t, valid.Payload, string(publisher.values[0]))
	require.Equal(t, map[string]bool{valid.ID: true, invalid.ID: false}, store.finished)
}
