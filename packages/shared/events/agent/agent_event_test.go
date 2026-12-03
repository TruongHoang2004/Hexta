package agent

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/google/uuid"
)

func message() AgentEvent {
	return AgentEvent{Meta: events.NewMeta("tenant", "", time.Now()), EventType: EventMessageCreated, TurnID: uuid.NewString(),
		ThreadID: uuid.NewString(), TurnVersion: 3, MessageID: uuid.NewString(), Direction: DirectionInbound}
}

func TestAgentEventRoundTripAndKey(t *testing.T) {
	e := message()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var got AgentEvent
	if json.Unmarshal(b, &got) != nil || got.Validate() != nil || got.Key() != "tenant:"+e.TurnID || got.MessageID != e.MessageID {
		t.Fatal("round trip")
	}
	// The assignment is always present, null when the turn has none.
	for _, field := range []string{`"assignee_agent_id":null`, `"team_id":null`, `"event_id"`, `"tenant_id":"tenant"`, `"occurred_at"`} {
		if !strings.Contains(string(b), field) {
			t.Error("payload lacks", field, string(b))
		}
	}
}

func TestAgentEventAssignmentEvents(t *testing.T) {
	agent, team := uuid.NewString(), uuid.NewString()
	for _, eventType := range []string{EventConversationAssigned, EventConversationTransferred, EventConversationResolved} {
		e := message()
		e.EventType, e.MessageID, e.Direction, e.AssigneeAgentID, e.TeamID = eventType, "", "", &agent, &team
		b, _ := json.Marshal(e)
		if strings.Contains(string(b), `"message_id"`) || strings.Contains(string(b), `"direction"`) {
			t.Error("a turn event carries no message fields", eventType)
		}
		var got AgentEvent
		if json.Unmarshal(b, &got) != nil || got.Validate() != nil || *got.AssigneeAgentID != agent || *got.TeamID != team {
			t.Error("round trip", eventType)
		}
	}
}

func TestAgentEventValidation(t *testing.T) {
	bad := "agent"
	for name, mutate := range map[string]func(*AgentEvent){
		"meta":              func(e *AgentEvent) { e.EventID = "" },
		"event type":        func(e *AgentEvent) { e.EventType = "draft.rejected" },
		"turn":              func(e *AgentEvent) { e.TurnID = "turn" },
		"thread":            func(e *AgentEvent) { e.ThreadID = "" },
		"version":           func(e *AgentEvent) { e.TurnVersion = 0 },
		"agent":             func(e *AgentEvent) { e.AssigneeAgentID = &bad },
		"team":              func(e *AgentEvent) { e.TeamID = &bad },
		"message id":        func(e *AgentEvent) { e.MessageID = "" },
		"direction":         func(e *AgentEvent) { e.Direction = "sideways" },
		"turn with message": func(e *AgentEvent) { e.EventType = EventConversationResolved },
		"turn with dir":     func(e *AgentEvent) { e.EventType, e.MessageID = EventConversationAssigned, "" },
	} {
		e := message()
		mutate(&e)
		if e.Validate() == nil {
			t.Error(name)
		}
	}
	outbound := message()
	outbound.Direction = DirectionOutbound
	if outbound.Validate() != nil {
		t.Fatal("outbound message")
	}
}

// Unknown fields from a newer producer are ignored; the payload never has a text field to leak.
func TestAgentEventIgnoresUnknownFields(t *testing.T) {
	e := message()
	b, _ := json.Marshal(e)
	b = []byte(strings.Replace(string(b), "{", `{"future":1,`, 1))
	var got AgentEvent
	if json.Unmarshal(b, &got) != nil || got.Validate() != nil {
		t.Fatal("additive field")
	}
	if strings.Contains(string(b), `"text"`) || strings.Contains(string(b), `"body"`) {
		t.Fatal("agent events carry no text")
	}
}
