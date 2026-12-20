package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// Agent events (agent conversation migration P7). The messaging repository is the only writer of turns
// (SaveTurn, CloseTurn) and messages (InsertMessage), so it derives hexta.agent.events.v1 here, centrally, for every
// service path:
//   - InsertMessage → message.created;
//   - a turn write that changes assignee_agent_id or team_id → conversation.assigned when the turn had neither
//     before (a new turn included), conversation.transferred otherwise;
//   - a turn write that closes the turn (CloseTurn) → conversation.resolved (only that one event, whatever the
//     close did to the assignment).
//
// Events are queued during the transaction and written to the conversation outbox (conversation_outbox) by flushEvents just before
// commit, so they commit or roll back with the change. A message event takes the turn's version and assignment as
// committed by its transaction (an outbound send inserts the message before bumping the turn); a turn event takes
// them right after its own write. A write that changes neither assignment nor lifecycle emits nothing.

// turnAgentState is the part of a stored turn that agent events report.
type turnAgentState struct {
	Lifecycle       string
	Version         int64
	AssigneeAgentID *string
	TeamID          *string
}

func sameID(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// turnAgentEventType classifies a turn write from the stored state before (nil for a new turn) and after it; ""
// means no event.
func turnAgentEventType(before *turnAgentState, after turnAgentState) string {
	if before == nil {
		before = &turnAgentState{}
	}
	if before.Lifecycle == types.TurnOpen && after.Lifecycle == types.TurnClosed {
		return agent.EventConversationResolved
	}
	if sameID(before.AssigneeAgentID, after.AssigneeAgentID) && sameID(before.TeamID, after.TeamID) {
		return ""
	}
	if before.AssigneeAgentID == nil && before.TeamID == nil {
		return agent.EventConversationAssigned
	}
	return agent.EventConversationTransferred
}

// turnAgentState reads a turn's stored state inside the repository's transaction; version 0 matches any version.
// It returns nil when no such turn exists.
func (r *MessagingRepository) turnAgentState(ctx context.Context, tenant, turn string, version int64) (*turnAgentState, *apperrors.Error) {
	var rows []turnAgentState
	if err := r.db.WithContext(ctx).Raw(`SELECT lifecycle, version, assignee_agent_id::text AS assignee_agent_id, team_id::text AS team_id
		FROM messaging_turns WHERE tenant_id = ? AND id = ? AND (? = 0 OR version = ?)`, tenant, turn, version, version).Scan(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// turnWritten queues the agent event of a turn write, given the state before it (nil for a new turn).
func (r *MessagingRepository) turnWritten(ctx context.Context, before *turnAgentState, turn types.MessagingTurn) *apperrors.Error {
	after, err := r.turnAgentState(ctx, turn.TenantID, turn.ID, 0)
	if err != nil {
		return err
	}
	if after == nil {
		return apperrors.ErrSystemError(ctx, "written turn not found")
	}
	eventType := turnAgentEventType(before, *after)
	if eventType == "" {
		return nil
	}
	return r.queueAgentEvent(ctx, agent.AgentEvent{Meta: events.NewMeta(turn.TenantID, "", time.Now()), EventType: eventType,
		TurnID: turn.ID, ThreadID: turn.ThreadID, TurnVersion: after.Version, AssigneeAgentID: after.AssigneeAgentID, TeamID: after.TeamID})
}

// messageWritten queues message.created; its turn version and assignment are filled in at flush.
func (r *MessagingRepository) messageWritten(ctx context.Context, message types.MessagingMessage) *apperrors.Error {
	return r.queueAgentEvent(ctx, agent.AgentEvent{Meta: events.NewMeta(message.TenantID, "", time.Now()), EventType: agent.EventMessageCreated,
		TurnID: message.TurnID, ThreadID: message.ThreadID, MessageID: message.ID, Direction: message.Direction})
}

// queueAgentEvent queues the event in a transaction-scoped repository; any other repository writes it at once.
func (r *MessagingRepository) queueAgentEvent(ctx context.Context, event agent.AgentEvent) *apperrors.Error {
	if r.dirty == nil {
		return r.writeAgentEvent(ctx, event)
	}
	r.agentEvents = append(r.agentEvents, event)
	return nil
}

// flushAgentEvents writes the queued agent events to the outbox in the order they happened.
func (r *MessagingRepository) flushAgentEvents(ctx context.Context) *apperrors.Error {
	for _, event := range r.agentEvents {
		if err := r.writeAgentEvent(ctx, event); err != nil {
			return err
		}
	}
	r.agentEvents = nil
	return nil
}

func (r *MessagingRepository) writeAgentEvent(ctx context.Context, event agent.AgentEvent) *apperrors.Error {
	if event.EventType == agent.EventMessageCreated {
		state, err := r.turnAgentState(ctx, event.TenantID, event.TurnID, 0)
		if err != nil {
			return err
		}
		if state == nil {
			return apperrors.ErrSystemError(ctx, "message turn not found")
		}
		event.TurnVersion, event.AssigneeAgentID, event.TeamID = state.Version, state.AssigneeAgentID, state.TeamID
	}
	// The relay never publishes an invalid payload, so refuse to commit one.
	if event.Validate() != nil {
		return apperrors.ErrSystemError(ctx, "agent event is invalid")
	}
	payload, marshalErr := json.Marshal(event)
	if marshalErr != nil {
		return apperrors.ErrSystemError(ctx, "agent event encoding failed")
	}
	row := model.DomainEvent{ID: event.EventID, TenantID: event.TenantID, EventType: model.DomainEventAgentEvent, AggregateID: event.TurnID,
		Payload: string(payload), State: model.DomainEventStatePending}
	if err := r.db.WithContext(ctx).Table(row.OutboxTable()).Create(&row).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// flushEvents writes every event this transaction queued (agent events, then conversation snapshots) before commit.
func (r *MessagingRepository) flushEvents(ctx context.Context) *apperrors.Error {
	if err := r.flushAgentEvents(ctx); err != nil {
		return err
	}
	return r.flushConversationEvents(ctx)
}
