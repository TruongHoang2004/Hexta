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
	"gorm.io/gorm"
)

func TestTurnAgentEventType(t *testing.T) {
	a, b := "a", "b"
	open := func(agent, team *string) turnAgentState {
		return turnAgentState{Lifecycle: types.TurnOpen, Version: 2, AssigneeAgentID: agent, TeamID: team}
	}
	closed := turnAgentState{Lifecycle: types.TurnClosed, Version: 3, AssigneeAgentID: &a}
	for name, c := range map[string]struct {
		before *turnAgentState
		after  turnAgentState
		want   string
	}{
		"new turn with an agent":   {nil, open(&a, nil), agent.EventConversationAssigned},
		"new turn in a team queue": {nil, open(nil, &b), agent.EventConversationAssigned},
		"new turn unresolved":      {nil, open(nil, nil), ""},
		"first assignment":         {&turnAgentState{Lifecycle: types.TurnOpen}, open(&a, nil), agent.EventConversationAssigned},
		"no change":                {&turnAgentState{Lifecycle: types.TurnOpen, AssigneeAgentID: &a}, open(&a, nil), ""},
		"agent change":             {&turnAgentState{Lifecycle: types.TurnOpen, AssigneeAgentID: &a}, open(&b, nil), agent.EventConversationTransferred},
		"queue to agent":           {&turnAgentState{Lifecycle: types.TurnOpen, TeamID: &b}, open(&a, &b), agent.EventConversationTransferred},
		"agent to queue":           {&turnAgentState{Lifecycle: types.TurnOpen, AssigneeAgentID: &a}, open(nil, &b), agent.EventConversationTransferred},
		"close":                    {&turnAgentState{Lifecycle: types.TurnOpen, TeamID: &b}, closed, agent.EventConversationResolved},
		"closed turn rewritten":    {&closed, closed, ""},
	} {
		if got := turnAgentEventType(c.before, c.after); got != c.want {
			t.Errorf("%s: got %q want %q", name, got, c.want)
		}
	}
}

type agentEventsFixture struct {
	db                                  *gorm.DB
	repo                                *MessagingRepository
	tenant, thread, bot, team, saleUser string
	sale                                string // the sale member's human agent
}

func newAgentEventsFixture(t *testing.T) agentEventsFixture {
	t.Helper()
	ctx := context.Background()
	db := testutil.Database(t)
	f := agentEventsFixture{db: db, repo: NewMessagingRepository(db), tenant: uuid.NewString(), thread: uuid.NewString(), saleUser: "sale"}
	tenants := NewTenantDBRepository(db)
	if _, err := tenants.CreateTenant(ctx, &model.Tenant{ID: f.tenant, Name: "Shop", Slug: f.tenant, OwnerID: "owner", Status: model.TenantStatusActive}, "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: f.tenant, UserID: f.saleUser, Role: model.RoleMember}); err != nil {
		t.Fatal(err)
	}
	require.NoError(t, db.Raw(`SELECT a.id FROM agents a JOIN bots b ON b.id = a.bot_id AND b.is_default WHERE a.tenant_id = ?`, f.tenant).Scan(&f.bot).Error)
	require.NoError(t, db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, f.tenant).Scan(&f.team).Error)
	require.NoError(t, db.Raw(`SELECT id FROM agents WHERE tenant_id = ? AND member_id = ?`, f.tenant, f.saleUser).Scan(&f.sale).Error)
	require.NotEmpty(t, f.bot)
	require.NotEmpty(t, f.team)
	require.NotEmpty(t, f.sale)
	require.NoError(t, db.Exec(`INSERT INTO messaging_threads (id, tenant_id, external_key, display_name, created_at, updated_at) VALUES (?, ?, ?, 'Customer', now(), now())`,
		f.thread, f.tenant, "key-"+f.thread).Error)
	return f
}

// agentEvents returns every agent event of the turn in outbox order, checking each row against its payload.
func (f agentEventsFixture) agentEvents(t *testing.T, turn string) []agent.AgentEvent {
	t.Helper()
	var rows []model.DomainEvent
	require.NoError(t, f.db.Table("conversation_outbox").Where("event_type = ? AND aggregate_id = ?", model.DomainEventAgentEvent, turn).Order("created_at, id").Find(&rows).Error)
	result := make([]agent.AgentEvent, len(rows))
	for i, row := range rows {
		require.NoError(t, json.Unmarshal([]byte(row.Payload), &result[i]))
		require.NoError(t, result[i].Validate())
		require.Equal(t, row.ID, result[i].EventID)
		require.Equal(t, f.tenant, row.TenantID)
		require.Equal(t, f.tenant, result[i].TenantID)
		require.Equal(t, f.thread, result[i].ThreadID)
		require.Equal(t, model.DomainEventStatePending, row.State)
	}
	return result
}

func (f agentEventsFixture) within(t *testing.T, fn func(MessagingStore) *apperrors.Error) {
	t.Helper()
	if err := f.repo.Within(context.Background(), fn); err != nil {
		t.Fatal(err)
	}
}

func requireAgentEvent(t *testing.T, e agent.AgentEvent, eventType string, version int64, agentID, team string) {
	t.Helper()
	id := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	require.Equal(t, eventType, e.EventType)
	require.Equal(t, version, e.TurnVersion)
	require.Equal(t, agentID, id(e.AssigneeAgentID), "assignee agent")
	require.Equal(t, team, id(e.TeamID), "team")
}

// Every turn and message write commits exactly its agent event in the same transaction: assignment on a new turn,
// nothing on a write that leaves the assignment alone, a transfer, a message carrying the turn version its
// transaction committed, nothing from a rolled-back transaction, and a resolution on close (not on a stale close).
func TestAgentEventsFollowTurnAndMessageWrites(t *testing.T) {
	ctx := context.Background()
	f := newAgentEventsFixture(t)
	now := time.Now().UTC()
	turn := types.MessagingTurn{ID: uuid.NewString(), TenantID: f.tenant, ThreadID: f.thread, Lifecycle: types.TurnOpen, Control: "system",
		ContextRevision: 1, ControlGeneration: 1, Version: 1, LastActivityAt: now}

	// New bot turn: assigned to the bot agent.
	f.within(t, func(r MessagingStore) *apperrors.Error { return r.SaveTurn(ctx, turn, true) })
	got := f.agentEvents(t, turn.ID)
	require.Len(t, got, 1)
	requireAgentEvent(t, got[0], agent.EventConversationAssigned, 1, f.bot, "")
	require.Equal(t, f.tenant+":"+turn.ID, got[0].Key())

	// A write that keeps the assignment emits nothing.
	turn.Version, turn.ContextRevision, turn.LastActivityAt = 2, 2, now.Add(time.Second)
	f.within(t, func(r MessagingStore) *apperrors.Error { return r.SaveTurn(ctx, turn, false) })
	require.Len(t, f.agentEvents(t, turn.ID), 1)

	// A staff claim moves the turn from the bot to the member's agent in the Sales team.
	turn.Version, turn.Control, turn.AssigneeID = 3, "sales", &f.saleUser
	f.within(t, func(r MessagingStore) *apperrors.Error { return r.SaveTurn(ctx, turn, false) })
	got = f.agentEvents(t, turn.ID)
	require.Len(t, got, 2)
	requireAgentEvent(t, got[1], agent.EventConversationTransferred, 3, f.sale, f.team)

	// A staff send inserts the message before bumping the turn: the event carries the committed version.
	message := types.MessagingMessage{ID: uuid.NewString(), TenantID: f.tenant, ThreadID: f.thread, TurnID: turn.ID, Direction: agent.DirectionOutbound,
		ActorID: f.saleUser, Body: "secret text", RequestKey: uuid.NewString(), RequestHash: "h", Status: "simulated", CreatedAt: now, ContentType: types.ContentText}
	turn.Version = 4
	f.within(t, func(r MessagingStore) *apperrors.Error {
		if err := r.InsertMessage(ctx, &message); err != nil {
			return err
		}
		return r.SaveTurn(ctx, turn, false)
	})
	got = f.agentEvents(t, turn.ID)
	require.Len(t, got, 3)
	requireAgentEvent(t, got[2], agent.EventMessageCreated, 4, f.sale, f.team)
	require.Equal(t, message.ID, got[2].MessageID)
	require.Equal(t, agent.DirectionOutbound, got[2].Direction)
	var payload string
	require.NoError(t, f.db.Raw(`SELECT payload::text FROM conversation_outbox WHERE id = ?`, got[2].EventID).Scan(&payload).Error)
	require.NotContains(t, payload, "secret text")
	require.NotContains(t, payload, f.saleUser)

	// A rolled-back transaction leaves no event (nor the change).
	failed := turn
	failed.Version, failed.Control, failed.AssigneeID, failed.NeedsHuman = 5, "sales", nil, true
	err := f.repo.Within(ctx, func(r MessagingStore) *apperrors.Error {
		if err := r.SaveTurn(ctx, failed, false); err != nil {
			return err
		}
		return apperrors.ErrConflict(ctx, "test", "rollback")
	})
	require.NotNil(t, err)
	require.Len(t, f.agentEvents(t, turn.ID), 3)

	// A stale write conflicts and emits nothing.
	stale := turn
	stale.Version = 4
	require.NotNil(t, f.repo.Within(ctx, func(r MessagingStore) *apperrors.Error { return r.SaveTurn(ctx, stale, false) }))
	require.Len(t, f.agentEvents(t, turn.ID), 3)

	// Closing resolves the turn once; the session keeps its handler's agent and leaves the queue.
	f.within(t, func(r MessagingStore) *apperrors.Error {
		ok, err := r.CloseTurn(ctx, turn, types.TurnClosure{Cause: types.TurnCloseManual, ClosedBy: "owner", Outcome: "other"}, now)
		require.True(t, ok)
		return err
	})
	got = f.agentEvents(t, turn.ID)
	require.Len(t, got, 4)
	requireAgentEvent(t, got[3], agent.EventConversationResolved, 5, f.sale, "")
	f.within(t, func(r MessagingStore) *apperrors.Error {
		ok, err := r.CloseTurn(ctx, turn, types.TurnClosure{Cause: types.TurnCloseManual, ClosedBy: "owner"}, now)
		require.False(t, ok, "a stale close applies nothing")
		return err
	})
	require.Len(t, f.agentEvents(t, turn.ID), 4)

	// A history message on the closed turn is still a created message, at the closed version.
	inbound := message
	inbound.ID, inbound.RequestKey, inbound.Direction, inbound.Status, inbound.ActorID = uuid.NewString(), uuid.NewString(), agent.DirectionInbound, "received", "customer"
	f.within(t, func(r MessagingStore) *apperrors.Error { return r.InsertMessage(ctx, &inbound) })
	got = f.agentEvents(t, turn.ID)
	require.Len(t, got, 5)
	requireAgentEvent(t, got[4], agent.EventMessageCreated, 5, f.sale, "")
	require.Equal(t, agent.DirectionInbound, got[4].Direction)
}

// A turn that opens waiting for staff is assigned to the Sales team queue; a write outside a transaction-scoped
// repository still writes its event.
func TestAgentEventsQueueAssignmentAndNonTransactionalWrites(t *testing.T) {
	ctx := context.Background()
	f := newAgentEventsFixture(t)
	turn := types.MessagingTurn{ID: uuid.NewString(), TenantID: f.tenant, ThreadID: f.thread, Lifecycle: types.TurnOpen, Control: "sales", NeedsHuman: true,
		NeedsHumanReason: types.HandoffReasonBotOff, ContextRevision: 1, ControlGeneration: 1, Version: 1, LastActivityAt: time.Now().UTC()}
	require.Nil(t, f.repo.SaveTurn(ctx, turn, true))
	got := f.agentEvents(t, turn.ID)
	require.Len(t, got, 1)
	requireAgentEvent(t, got[0], agent.EventConversationAssigned, 1, "", f.team)
}
