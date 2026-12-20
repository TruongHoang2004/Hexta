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

// Agent events (hexta.agent.events.v1; design section 6.2). The messaging repository is the only writer of sessions
// (OpenSession, CloseTurn) and messages (InsertMessage), so it derives the events here, centrally, for every service
// path:
//   - OpenSession → conversation.assigned (a session opened);
//   - CloseTurn → conversation.resolved (a session closed);
//   - InsertMessage → message.created, only when the thread has an open session: a message stored while the thread
//     waits or is idle belongs to no session and has no event.
//
// Events are queued during the transaction and written to the conversation outbox (conversation_outbox) by
// flushEvents just before commit, so they commit or roll back with the change. A session event carries the session's
// version right after its own write; a message event takes its session's version as committed by its transaction (an
// outbound send inserts the message before bumping the session). assignee_agent_id is the thread's agent when the
// session's handler is the bot, and null for a member's session.

// botAssignee is the agent an event names: the thread's agent for a bot session, nobody for a member's.
func botAssignee(handlerKind, agentID string) *string {
	if handlerKind != types.HandlerBot || agentID == "" {
		return nil
	}
	return &agentID
}

// sessionWritten queues the event of a session that just opened or closed; agentID is its thread's agent.
func (r *MessagingRepository) sessionWritten(ctx context.Context, turn types.MessagingTurn, agentID string) *apperrors.Error {
	eventType := agent.EventConversationAssigned
	if !turn.Open() {
		eventType = agent.EventConversationResolved
	}
	return r.queueAgentEvent(ctx, agent.AgentEvent{Meta: events.NewMeta(turn.TenantID, "", time.Now()), EventType: eventType,
		TurnID: turn.ID, ThreadID: turn.ThreadID, TurnVersion: turn.Version, AssigneeAgentID: botAssignee(turn.HandlerKind, agentID)})
}

// messageWritten queues message.created for a message stored inside an open session; its session version and
// assignee are filled in at flush. A message outside a session queues nothing.
func (r *MessagingRepository) messageWritten(ctx context.Context, message types.MessagingMessage) *apperrors.Error {
	var sessions []string
	if err := r.db.WithContext(ctx).Raw(`SELECT id::text FROM messaging_turns WHERE tenant_id = ? AND thread_id = ? AND lifecycle = ?`,
		message.TenantID, message.ThreadID, types.TurnOpen).Scan(&sessions).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if len(sessions) == 0 {
		return nil
	}
	return r.queueAgentEvent(ctx, agent.AgentEvent{Meta: events.NewMeta(message.TenantID, "", time.Now()), EventType: agent.EventMessageCreated,
		TurnID: sessions[0], ThreadID: message.ThreadID, MessageID: message.ID, Direction: message.Direction})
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
		var rows []struct {
			Version              int64
			HandlerKind, AgentID string
		}
		if err := r.db.WithContext(ctx).Raw(`SELECT t.version, t.handler_kind, th.agent_id::text AS agent_id
			FROM messaging_turns t JOIN messaging_threads th ON th.tenant_id = t.tenant_id AND th.id = t.thread_id
			WHERE t.tenant_id = ? AND t.id = ?`, event.TenantID, event.TurnID).Scan(&rows).Error; err != nil {
			return salesDBError(ctx, err)
		}
		if len(rows) == 0 {
			return apperrors.ErrSystemError(ctx, "message session not found")
		}
		event.TurnVersion, event.AssigneeAgentID = rows[0].Version, botAssignee(rows[0].HandlerKind, rows[0].AgentID)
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
