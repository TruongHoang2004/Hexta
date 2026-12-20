package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// agentEvents returns every agent event of the session in outbox order, checking each row against its payload.
func (f *conversationFixture) agentEvents(t *testing.T, thread, turn string) []agent.AgentEvent {
	t.Helper()
	var rows []model.DomainEvent
	require.NoError(t, f.db.Table("conversation_outbox").Where("event_type = ? AND aggregate_id = ?", model.DomainEventAgentEvent, turn).
		Order("created_at, id").Find(&rows).Error)
	result := make([]agent.AgentEvent, len(rows))
	for i, row := range rows {
		require.NoError(t, json.Unmarshal([]byte(row.Payload), &result[i]))
		require.NoError(t, result[i].Validate())
		require.Equal(t, row.ID, result[i].EventID)
		require.Equal(t, f.tenant, row.TenantID)
		require.Equal(t, f.tenant, result[i].TenantID)
		require.Equal(t, thread, result[i].ThreadID)
		require.Equal(t, turn, result[i].TurnID)
		require.Equal(t, model.DomainEventStatePending, row.State)
	}
	return result
}

// agentEventCount counts the agent events of every session of the tenant.
func (f *conversationFixture) agentEventCount(t *testing.T) int64 {
	t.Helper()
	return count(t, f.db, `SELECT count(*) FROM conversation_outbox WHERE tenant_id = ? AND event_type = ?`, f.tenant, model.DomainEventAgentEvent)
}

func requireAgentEvent(t *testing.T, e agent.AgentEvent, eventType string, version int64, assignee string) {
	t.Helper()
	got := ""
	if e.AssigneeAgentID != nil {
		got = *e.AssigneeAgentID
	}
	require.Equal(t, eventType, e.EventType)
	require.Equal(t, version, e.TurnVersion)
	require.Equal(t, assignee, got, "assignee agent")
}

// Design section 6.2: a session that opens is conversation.assigned, a session that closes is conversation.resolved,
// a message stored inside an open session is message.created at the version its transaction committed, and nothing
// else is an event: no transfer (a session never changes handler), no event for a write inside a session that is not
// a message, none for a message stored while the thread waits or is idle, none for a draft, none from a rolled-back
// transaction or a stale close. A bot session names the thread's bot agent; a member's session names nobody.
func TestAgentEventsFollowSessionsAndMessages(t *testing.T) {
	ctx := context.Background()
	f := newConversationFixture(t, testutil.Database(t))
	thread := f.thread(t, f.botAgent, "")

	// A message of an idle thread belongs to no session: no event.
	f.inbound(t, thread)
	require.Zero(t, f.agentEventCount(t))

	// A bot session opens: assigned to the thread's bot agent, keyed by tenant and session.
	bot := f.open(t, thread, types.HandlerBot, "")
	got := f.agentEvents(t, thread, bot.ID)
	require.Len(t, got, 1)
	requireAgentEvent(t, got[0], agent.EventConversationAssigned, 1, f.botAgent)
	require.Equal(t, f.tenant+":"+bot.ID, got[0].Key())

	// The customer writes inside the session; the bot's send inserts its message before bumping the session, so the
	// event carries the version the transaction committed. The payload holds no text and no actor.
	inbound := f.inbound(t, thread)
	reply := types.MessagingMessage{ID: uuid.Must(uuid.NewV7()).String(), TenantID: f.tenant, ThreadID: thread, Direction: agent.DirectionOutbound,
		ActorID: types.BotActorID, Body: "secret reply", RequestKey: uuid.NewString(), RequestHash: "h", Status: "simulated", CreatedAt: f.tick(),
		ContentType: types.ContentText}
	f.within(t, func(r MessagingStore) *apperrors.Error {
		if _, err := r.Thread(ctx, f.tenant, thread, true); err != nil {
			return err
		}
		if err := r.InsertMessage(ctx, &reply); err != nil {
			return err
		}
		session := bot
		session.Version, session.ContextRevision, session.LastActivityAt = 2, 2, reply.CreatedAt
		return r.SaveTurn(ctx, session)
	})
	got = f.agentEvents(t, thread, bot.ID)
	require.Len(t, got, 3)
	requireAgentEvent(t, got[1], agent.EventMessageCreated, 1, f.botAgent)
	require.Equal(t, inbound.ID, got[1].MessageID)
	require.Equal(t, agent.DirectionInbound, got[1].Direction)
	requireAgentEvent(t, got[2], agent.EventMessageCreated, 2, f.botAgent)
	require.Equal(t, reply.ID, got[2].MessageID)
	require.Equal(t, agent.DirectionOutbound, got[2].Direction)
	var payload string
	require.NoError(t, f.db.Raw(`SELECT payload::text FROM conversation_outbox WHERE id = ?`, got[2].EventID).Scan(&payload).Error)
	require.NotContains(t, payload, "secret")
	require.NotContains(t, payload, types.BotActorID)

	// A session write that is not a message (the review mark) and a draft are no events.
	f.within(t, func(r MessagingStore) *apperrors.Error {
		if _, err := r.Thread(ctx, f.tenant, thread, true); err != nil {
			return err
		}
		session, err := r.CurrentTurn(ctx, f.tenant, thread)
		if err != nil {
			return err
		}
		session.Version, session.ReviewPending = session.Version+1, true
		return r.SaveTurn(ctx, *session)
	})
	f.message(t, thread, "outbound", types.BotActorID, types.MessageStatusDraft)
	require.Len(t, f.agentEvents(t, thread, bot.ID), 3)

	// A rolled-back transaction leaves no event (nor the change).
	require.NotNil(t, f.repo.Within(ctx, func(r MessagingStore) *apperrors.Error {
		locked, err := r.Thread(ctx, f.tenant, thread, true)
		if err != nil {
			return err
		}
		session, err := r.CurrentTurn(ctx, f.tenant, thread)
		if err != nil {
			return err
		}
		if _, err := r.CloseTurn(ctx, locked, session, types.TurnClosure{Cause: types.TurnCloseHandedOff, HandoffReason: "ai_error"}, f.tick()); err != nil {
			return err
		}
		return apperrors.ErrConflict(ctx, "test", "rollback")
	}))
	require.Len(t, f.agentEvents(t, thread, bot.ID), 3)
	value, open := f.load(t, thread)
	require.Equal(t, types.ThreadBot, value.State)
	require.NotNil(t, open)

	// The bot hands over: the session closes (resolved, still the bot's), the thread waits, and a message stored while
	// it waits has no event.
	handed := f.close(t, thread, types.TurnClosure{Cause: types.TurnCloseHandedOff, HandoffReason: "customer_requested_staff"})
	got = f.agentEvents(t, thread, bot.ID)
	require.Len(t, got, 4)
	requireAgentEvent(t, got[3], agent.EventConversationResolved, handed.Version, f.botAgent)
	before := f.agentEventCount(t)
	f.inbound(t, thread)
	require.Equal(t, before, f.agentEventCount(t))

	// A stale close (the version the caller read is gone) applies nothing and writes no event.
	f.within(t, func(r MessagingStore) *apperrors.Error {
		locked, err := r.Thread(ctx, f.tenant, thread, true)
		if err != nil {
			return err
		}
		stale := bot
		ok, err := r.CloseTurn(ctx, locked, &stale, types.TurnClosure{Cause: types.TurnCloseExpired}, f.tick())
		require.False(t, ok, "a stale close applies nothing")
		return err
	})
	require.Len(t, f.agentEvents(t, thread, bot.ID), 4)

	// A member takes the waiting thread: a new session, assigned to nobody (a member is not an agent); the member's
	// reply and the close carry no assignee either.
	member := f.open(t, thread, types.HandlerMember, f.sale)
	f.message(t, thread, "outbound", f.sale, "simulated")
	closed := f.close(t, thread, types.TurnClosure{Cause: types.TurnCloseManual, ClosedBy: f.sale, Outcome: "other"})
	got = f.agentEvents(t, thread, member.ID)
	require.Len(t, got, 3)
	requireAgentEvent(t, got[0], agent.EventConversationAssigned, 1, "")
	requireAgentEvent(t, got[1], agent.EventMessageCreated, 1, "")
	requireAgentEvent(t, got[2], agent.EventConversationResolved, closed.Version, "")
	require.Len(t, f.agentEvents(t, thread, bot.ID), 4, "the bot's closed session gets nothing more")

	// Every event of the tenant is one of the three types: no transfer, ever.
	var eventTypes []string
	require.NoError(t, f.db.Raw(`SELECT DISTINCT payload->>'event_type' FROM conversation_outbox WHERE tenant_id = ? AND event_type = ?`,
		f.tenant, model.DomainEventAgentEvent).Scan(&eventTypes).Error)
	require.ElementsMatch(t, []string{agent.EventConversationAssigned, agent.EventMessageCreated, agent.EventConversationResolved}, eventTypes)
}

// A team agent's thread waits without a session and has no event until a member opens one; a write outside a
// transaction-scoped repository still writes its event at once.
func TestAgentEventsWaitingThreadAndNonTransactionalWrites(t *testing.T) {
	ctx := context.Background()
	f := newConversationFixture(t, testutil.Database(t))
	thread := f.thread(t, f.teamAgent, "")
	f.wait(t, thread, types.WaitingNewConversation)
	f.inbound(t, thread)
	require.Zero(t, f.agentEventCount(t), "waiting is a thread state, not a session")

	locked, err := f.repo.Thread(ctx, f.tenant, thread, false)
	require.Nil(t, err)
	session, err := f.repo.OpenSession(ctx, locked, types.HandlerMember, f.owner, time.Now().UTC())
	require.Nil(t, err)
	got := f.agentEvents(t, thread, session.ID)
	require.Len(t, got, 1)
	requireAgentEvent(t, got[0], agent.EventConversationAssigned, 1, "")
}
