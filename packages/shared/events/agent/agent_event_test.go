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
	// The bot agent is always present, null for a member's session.
	for _, field := range []string{`"assignee_agent_id":null`, `"event_id"`, `"tenant_id":"tenant"`, `"occurred_at"`} {
		if !strings.Contains(string(b), field) {
			t.Error("payload lacks", field, string(b))
		}
	}
	// EPIC-013 R4: the session's team is not part of the event (design 6.2).
	if strings.Contains(string(b), `"team_id"`) {
		t.Error("payload carries team_id", string(b))
	}
}

func TestAgentEventAssignmentEvents(t *testing.T) {
	agent := uuid.NewString()
	for _, eventType := range []string{EventConversationAssigned, EventConversationResolved} {
		e := message()
		e.EventType, e.MessageID, e.Direction, e.AssigneeAgentID = eventType, "", "", &agent
		b, _ := json.Marshal(e)
		if strings.Contains(string(b), `"message_id"`) || strings.Contains(string(b), `"direction"`) {
			t.Error("a session event carries no message fields", eventType)
		}
		var got AgentEvent
		if json.Unmarshal(b, &got) != nil || got.Validate() != nil || *got.AssigneeAgentID != agent {
			t.Error("round trip", eventType)
		}
	}
}

// conversation.transferred is retired (a session never changes handler): an old payload of that type fails
// validation, so consumers skip it; an old payload's team_id is ignored.
func TestAgentEventRetiredTransferAndTeam(t *testing.T) {
	e := message()
	e.EventType, e.MessageID, e.Direction = "conversation.transferred", "", ""
	if e.Validate() == nil {
		t.Fatal("conversation.transferred must fail validation")
	}
	if EventTypes["conversation.transferred"] {
		t.Fatal("conversation.transferred is listed")
	}
	old := message()
	b, _ := json.Marshal(old)
	b = []byte(strings.Replace(string(b), "{", `{"team_id":"`+uuid.NewString()+`",`, 1))
	var got AgentEvent
	if json.Unmarshal(b, &got) != nil || got.Validate() != nil {
		t.Fatal("old payload with team_id")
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
