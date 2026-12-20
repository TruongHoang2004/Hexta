package repository

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// r4ResetMigration is the first migration of EPIC-013 R4: it deletes every conversation row (and inboxes, human and
// script bot agents, team_agents and reply settings) before the target model's schema. A test that seeds conversation
// rows at an older version and wants to observe an older data migration must stop before it (testutil.DatabaseSteps).
const r4ResetMigration = "20261220143651"

// conversationFixture is a tenant on the target model (EPIC-013 R4) created through the synced tenant paths: an owner
// and a member ("sale") in the default team, the default bot agent (disabled) and the default team agent. Conversation
// rows are written through the messaging repository's own write paths, each in its own transaction under the thread
// lock, as the messaging command process does.
type conversationFixture struct {
	db                        *gorm.DB
	repo                      *MessagingRepository
	tenant, owner, sale       string
	botAgent, teamAgent, team string
	clock                     time.Time
}

func newConversationFixture(t *testing.T, db *gorm.DB) *conversationFixture {
	t.Helper()
	ctx := context.Background()
	f := &conversationFixture{db: db, repo: NewMessagingRepository(db), tenant: uuid.NewString(), owner: "owner", sale: "sale",
		clock: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	tenants := NewTenantDBRepository(db)
	_, err := tenants.CreateTenant(ctx, &model.Tenant{ID: f.tenant, Name: "Shop", Slug: "shop-" + f.tenant, Plan: model.PlanFree,
		Status: model.TenantStatusActive, OwnerID: f.owner}, f.owner)
	require.Nil(t, err)
	_, err = tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: f.tenant, UserID: f.sale, Role: model.RoleMember})
	require.Nil(t, err)
	require.NoError(t, db.Raw(`SELECT a.id FROM agents a JOIN bots b ON b.tenant_id = a.tenant_id AND b.id = a.bot_id AND b.is_default
		WHERE a.tenant_id = ? AND a.kind = 'bot'`, f.tenant).Scan(&f.botAgent).Error)
	require.NoError(t, db.Raw(`SELECT id FROM agents WHERE tenant_id = ? AND is_default AND kind = 'team'`, f.tenant).Scan(&f.teamAgent).Error)
	require.NoError(t, db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, f.tenant).Scan(&f.team).Error)
	require.NotEmpty(t, f.botAgent)
	require.NotEmpty(t, f.teamAgent)
	require.NotEmpty(t, f.team)
	return f
}

// tick advances the fixture clock by a minute and returns it.
func (f *conversationFixture) tick() time.Time {
	f.clock = f.clock.Add(time.Minute)
	return f.clock
}

func (f *conversationFixture) within(t *testing.T, fn func(MessagingStore) *apperrors.Error) {
	t.Helper()
	require.Nil(t, f.repo.Within(context.Background(), fn))
}

// thread creates an idle simulator thread of the agent for a customer key ("" makes a new key) and returns its ID.
func (f *conversationFixture) thread(t *testing.T, agent, key string) string {
	t.Helper()
	if key == "" {
		key = "sim:" + uuid.NewString()
	}
	id := uuid.Must(uuid.NewV7()).String()
	at := f.tick()
	f.within(t, func(r MessagingStore) *apperrors.Error {
		return r.InsertThread(context.Background(), types.MessagingThread{ID: id, TenantID: f.tenant, ExternalKey: key, DisplayName: "Customer",
			CreatedAt: at, UpdatedAt: at, AgentID: agent})
	})
	return id
}

// load reads a thread and its open session (nil when it has none) outside any transaction.
func (f *conversationFixture) load(t *testing.T, thread string) (types.MessagingThread, *types.MessagingTurn) {
	t.Helper()
	ctx := context.Background()
	value, err := f.repo.Thread(ctx, f.tenant, thread, false)
	require.Nil(t, err)
	turn, err := f.repo.CurrentTurn(ctx, f.tenant, thread)
	require.Nil(t, err)
	return *value, turn
}

// open opens a session of the thread for the handler (the bot, or the member named) and returns it.
func (f *conversationFixture) open(t *testing.T, thread, handlerKind, member string) types.MessagingTurn {
	t.Helper()
	ctx := context.Background()
	at := f.tick()
	var opened types.MessagingTurn
	f.within(t, func(r MessagingStore) *apperrors.Error {
		locked, err := r.Thread(ctx, f.tenant, thread, true)
		if err != nil {
			return err
		}
		turn, err := r.OpenSession(ctx, locked, handlerKind, member, at)
		if err != nil {
			return err
		}
		opened = *turn
		return nil
	})
	return opened
}

// close closes the thread's open session with the closure.
func (f *conversationFixture) close(t *testing.T, thread string, closure types.TurnClosure) types.MessagingTurn {
	t.Helper()
	ctx := context.Background()
	at := f.tick()
	var closed types.MessagingTurn
	f.within(t, func(r MessagingStore) *apperrors.Error {
		locked, err := r.Thread(ctx, f.tenant, thread, true)
		if err != nil {
			return err
		}
		turn, err := r.CurrentTurn(ctx, f.tenant, thread)
		if err != nil {
			return err
		}
		require.NotNil(t, turn, "the thread has no open session")
		ok, err := r.CloseTurn(ctx, locked, turn, closure, at)
		if err != nil {
			return err
		}
		require.True(t, ok)
		closed = *turn
		return nil
	})
	return closed
}

// wait moves an idle thread to waiting.
func (f *conversationFixture) wait(t *testing.T, thread, reason string) {
	t.Helper()
	ctx := context.Background()
	at := f.tick()
	f.within(t, func(r MessagingStore) *apperrors.Error {
		locked, err := r.Thread(ctx, f.tenant, thread, true)
		if err != nil {
			return err
		}
		return r.SetThreadWaiting(ctx, locked, reason, at)
	})
}

// message stores a message of the thread (inbound from the customer, outbound from actor; a draft when status is
// draft) and returns it with its number.
func (f *conversationFixture) message(t *testing.T, thread, direction, actor, status string) types.MessagingMessage {
	t.Helper()
	ctx := context.Background()
	value := types.MessagingMessage{ID: uuid.Must(uuid.NewV7()).String(), TenantID: f.tenant, ThreadID: thread, Direction: direction, ActorID: actor,
		Body: "secret text", RequestKey: uuid.NewString(), RequestHash: "h", Status: status, CreatedAt: f.tick(), ContentType: types.ContentText}
	if status == types.MessageStatusDraft {
		value.DraftState = types.DraftPending
	}
	f.within(t, func(r MessagingStore) *apperrors.Error {
		if _, err := r.Thread(ctx, f.tenant, thread, true); err != nil {
			return err
		}
		return r.InsertMessage(ctx, &value)
	})
	return value
}

func (f *conversationFixture) inbound(t *testing.T, thread string) types.MessagingMessage {
	t.Helper()
	return f.message(t, thread, "inbound", "customer", "simulated")
}

// threadStateReport runs the thread state check over every tenant with ten samples per check.
func threadStateReport(t *testing.T, db *gorm.DB, tenant string) ThreadStateReport {
	t.Helper()
	report, err := NewThreadStateRepository(db).ThreadStateCheck(context.Background(), tenant, 10)
	require.Nil(t, err)
	return report
}

// requireConsistentConversations fails unless the thread state check and the R1 numbering check find nothing.
func requireConsistentConversations(t *testing.T, db *gorm.DB) {
	t.Helper()
	report := threadStateReport(t, db, "")
	require.Zero(t, report.Findings, "%+v", report.Checks)
	require.Empty(t, testutil.ThreadSeqFindings(t, db))
}
