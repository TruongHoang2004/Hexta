// Package agent holds the conversation events of the agent model: what happened to a session (stored as a turn), for
// bot runtimes and realtime gateways that then read the current state from the API.
package agent

import (
	"errors"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
)

// AgentEventTopic carries AgentEvent as a flat payload. Producer: API conversation repository (outbox). Consumer: the
// bot worker.
const AgentEventTopic = "hexta.agent.events.v1"

// AgentEventType names AgentEvent rows in the API outbox. The payload's own EventType says what happened.
const AgentEventType = "agent.event"

// What happened to the session. The names are kept from the turn model (EPIC-013 R4, design section 6.2).
const (
	// EventMessageCreated: a message was stored inside an open session (inbound, or outbound from its handler). A
	// message that belongs to no session (the thread waits or is idle) has no event.
	EventMessageCreated = "message.created"
	// EventConversationAssigned: a session opened for its handler.
	EventConversationAssigned = "conversation.assigned"
	// EventConversationResolved: a session closed.
	EventConversationResolved = "conversation.resolved"
)

// EventTypes lists every AgentEvent.EventType. conversation.transferred was retired with in-place handovers: a
// session never changes handler, so an event of that type fails validation and consumers skip it.
var EventTypes = map[string]bool{EventMessageCreated: true, EventConversationAssigned: true, EventConversationResolved: true}

// Message directions carried by message.created.
const (
	DirectionInbound  = "inbound"
	DirectionOutbound = "outbound"
)

// AgentEvent reports one change to a session with IDs and versions only: it never carries message text, names,
// contact data or credentials, so consumers read the current state through the API. TurnVersion is the session's
// version after the change. AssigneeAgentID is the thread's bot agent when the session's handler is the bot, and null
// for a member's session. MessageID and Direction are set only for message.created. Consumers deduplicate by EventID
// and drop an event whose thread or session no longer exists.
type AgentEvent struct {
	events.Meta
	EventType       string  `json:"event_type"`
	TurnID          string  `json:"turn_id"`
	ThreadID        string  `json:"thread_id"`
	TurnVersion     int64   `json:"turn_version"`
	AssigneeAgentID *string `json:"assignee_agent_id"`
	MessageID       string  `json:"message_id,omitempty"`
	Direction       string  `json:"direction,omitempty"`
}

// Key orders events per turn inside its tenant.
func (e AgentEvent) Key() string { return e.TenantID + ":" + e.TurnID }

func (e AgentEvent) Validate() error {
	if err := e.Meta.Validate(); err != nil {
		return err
	}
	if !EventTypes[e.EventType] {
		return errors.New("invalid agent event type")
	}
	if !events.ValidUUID(e.TurnID, e.ThreadID) || e.TurnVersion < 1 {
		return errors.New("invalid agent event turn")
	}
	if e.AssigneeAgentID != nil && !events.ValidUUID(*e.AssigneeAgentID) {
		return errors.New("invalid agent event assignment")
	}
	if e.EventType == EventMessageCreated {
		if !events.ValidUUID(e.MessageID) || (e.Direction != DirectionInbound && e.Direction != DirectionOutbound) {
			return errors.New("invalid agent event message")
		}
	} else if e.MessageID != "" || e.Direction != "" {
		return errors.New("only message events carry a message")
	}
	return nil
}
