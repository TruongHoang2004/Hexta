// Package agent holds the conversation events of the agent model (agent conversation migration P7): what happened
// to a turn, for bot runtimes and realtime gateways that then read the current state from the API.
package agent

import (
	"errors"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
)

// AgentEventTopic carries AgentEvent as a flat payload. Producer: API conversation repository (outbox). Consumers:
// none yet (planned: Bot Runtime, realtime gateway).
const AgentEventTopic = "hexta.agent.events.v1"

// AgentEventType names AgentEvent rows in the API outbox. The payload's own EventType says what happened.
const AgentEventType = "agent.event"

// What happened to the turn.
const (
	// EventMessageCreated: a message was stored on the turn (inbound, or outbound from staff, the bot or a script).
	EventMessageCreated = "message.created"
	// EventConversationAssigned: the turn got its first agent or team.
	EventConversationAssigned = "conversation.assigned"
	// EventConversationTransferred: the turn's agent or team changed from an earlier one.
	EventConversationTransferred = "conversation.transferred"
	// EventConversationResolved: the turn was closed.
	EventConversationResolved = "conversation.resolved"
)

// EventTypes lists every AgentEvent.EventType.
var EventTypes = map[string]bool{EventMessageCreated: true, EventConversationAssigned: true, EventConversationTransferred: true, EventConversationResolved: true}

// Message directions carried by message.created.
const (
	DirectionInbound  = "inbound"
	DirectionOutbound = "outbound"
)

// AgentEvent reports one change to a turn with IDs and versions only: it never carries message text, names,
// contact data or credentials, so consumers read the current state through the API. TurnVersion is the turn's version
// after the change; AssigneeAgentID and TeamID are the turn's agent-model assignment after it (null when none).
// MessageID and Direction are set only for message.created. Consumers deduplicate by EventID.
type AgentEvent struct {
	events.Meta
	EventType       string  `json:"event_type"`
	TurnID          string  `json:"turn_id"`
	ThreadID        string  `json:"thread_id"`
	TurnVersion     int64   `json:"turn_version"`
	AssigneeAgentID *string `json:"assignee_agent_id"`
	TeamID          *string `json:"team_id"`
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
	for _, id := range []*string{e.AssigneeAgentID, e.TeamID} {
		if id != nil && !events.ValidUUID(*id) {
			return errors.New("invalid agent event assignment")
		}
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
