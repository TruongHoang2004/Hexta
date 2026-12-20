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

// agentFoundationMigration is the first migration of the agent model foundation (schema, then backfill).
const agentFoundationMigration = "20261203060251"

func seedTenant(t *testing.T, db *gorm.DB, status string, members ...string) string {
	t.Helper()
	id := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO tenants (id, name, slug, status, owner_id, created_at, updated_at) VALUES (?, 'Shop', ?, ?, ?, now(), now())`,
		id, "shop-"+id, status, members[0]).Error)
	for i, member := range members {
		role := model.RoleMember
		if i == 0 {
			role = model.RoleOwner
		}
		require.NoError(t, db.Exec(`INSERT INTO tenant_members (tenant_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, now(), now())`, id, member, role).Error)
	}
	return id
}

// seedReplyMode stores a saved reply mode as rows written before P9c did (the mode column exists only in the history
// before the contraction); later in the history it stores the settings row without a mode. The table is gone since
// EPIC-013 R4, so only a test seeding an older version calls it.
func seedReplyMode(t *testing.T, db *gorm.DB, tenant, mode string) {
	t.Helper()
	var columns int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'tenant_reply_settings' AND column_name = 'reply_mode'`).Scan(&columns).Error)
	if columns == 1 {
		require.NoError(t, db.Exec(`INSERT INTO tenant_reply_settings (tenant_id, reply_mode, version, updated_by, updated_at) VALUES (?, ?, 1, 'owner', now())`, tenant, mode).Error)
		return
	}
	require.NoError(t, db.Exec(`INSERT INTO tenant_reply_settings (tenant_id, version, updated_by, updated_at) VALUES (?, 1, 'owner', now())`, tenant).Error)
}

func seedConnection(t *testing.T, db *gorm.DB, tenant, status string) string {
	t.Helper()
	id := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO messaging_connections (id, tenant_id, version, platform, account_id, enabled, status) VALUES (?, ?, 1, 'facebook', ?, true, ?)`,
		id, tenant, "page-"+id, status).Error)
	return id
}

func count(t *testing.T, db *gorm.DB, query string, args ...any) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.Raw(query, args...).Scan(&n).Error)
	return n
}

// defaultAgent reads a tenant's default agent.
func defaultAgent(t *testing.T, db *gorm.DB, tenant string) types.Agent {
	t.Helper()
	var id string
	require.NoError(t, db.Raw(`SELECT id FROM agents WHERE tenant_id = ? AND is_default`, tenant).Scan(&id).Error)
	agent, err := NewMessagingRepository(db).Agent(context.Background(), tenant, id)
	require.Nil(t, err)
	require.NotNil(t, agent)
	return *agent
}

func connectionAgent(t *testing.T, db *gorm.DB, connection string) string {
	t.Helper()
	var id string
	require.NoError(t, db.Raw(`SELECT COALESCE((SELECT agent_id::text FROM connection_agents WHERE connection_id = ?), '')`, connection).Scan(&id).Error)
	return id
}

// The P2 backfill, the R3 conversion and the R4 reset together cover every tenant: a tenant whose reply mode was off
// (or never saved) gets a team agent of the default team as its default agent; one in suggest or auto_send gets its
// default bot agent (with or without review); every non-disconnected connection routes to the default agent; and after
// R4 only bot and team agents remain, every member is in the default team, and the reply settings are gone.
func TestAgentFoundationBackfillCoversEveryTenant(t *testing.T) {
	db, applyRest := testutil.DatabaseBefore(t, agentFoundationMigration)
	unset := seedTenant(t, db, model.TenantStatusActive, "owner-a", "sale-a")
	active := seedConnection(t, db, unset, types.ChannelStatusActive)
	gone := seedConnection(t, db, unset, types.ChannelStatusDisconnected)
	off := seedTenant(t, db, model.TenantStatusActive, "owner-b")
	seedReplyMode(t, db, off, "off")
	suggest := seedTenant(t, db, model.TenantStatusActive, "owner-c", "sale-a")
	seedReplyMode(t, db, suggest, "suggest")
	paused := seedConnection(t, db, suggest, types.ChannelStatusPaused)
	autoSend := seedTenant(t, db, model.TenantStatusSuspended, "owner-d")
	seedReplyMode(t, db, autoSend, "auto_send")

	applyRest()

	testutil.RequireAgentFoundation(t, db)
	require.Zero(t, count(t, db, `SELECT count(*) FROM agents WHERE kind NOT IN ('bot', 'team')`), "no human or script agent survives R4")
	require.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM team_members WHERE member_id = 'sale-a'`), "one default team membership per tenant")
	require.Zero(t, count(t, db, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename IN ('tenant_reply_settings', 'team_agents', 'inboxes', 'inbox_connections')`))
	for tenant, want := range map[string]struct {
		kind, status, policy string
		agents               int64
	}{
		unset:    {types.AgentKindTeam, types.AgentStatusActive, types.ReviewPolicyNone, 2},
		off:      {types.AgentKindTeam, types.AgentStatusActive, types.ReviewPolicyNone, 2},
		suggest:  {types.AgentKindBot, types.AgentStatusActive, types.ReviewPolicyRequired, 1},
		autoSend: {types.AgentKindBot, types.AgentStatusActive, types.ReviewPolicyNone, 1},
	} {
		agent := defaultAgent(t, db, tenant)
		require.Equal(t, want.kind, agent.Kind, tenant)
		require.Equal(t, want.status, agent.Status, tenant)
		require.Equal(t, want.policy, agent.ReviewPolicy, tenant)
		require.NotEmpty(t, agent.Name)
		require.Equal(t, types.InactivityDefault, agent.InactivityMinutes)
		var team string
		require.NoError(t, db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, tenant).Scan(&team).Error)
		require.Equal(t, team, agent.TeamID)
		require.Equal(t, want.agents, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ?`, tenant),
			"the default bot agent, and a team agent of the default team when it is the default agent")
	}
	require.Equal(t, defaultAgent(t, db, unset).ID, connectionAgent(t, db, active))
	require.Equal(t, defaultAgent(t, db, suggest).ID, connectionAgent(t, db, paused))
	require.Empty(t, connectionAgent(t, db, gone), "a disconnected connection had no inbox and gets no row")
}

// teamMemberIDs lists the members of the tenant's default team.
func teamMemberIDs(t *testing.T, db *gorm.DB, tenant string) []string {
	t.Helper()
	var ids []string
	require.NoError(t, db.Raw(`SELECT tmm.member_id FROM team_members tmm JOIN teams tm ON tm.tenant_id = tmm.tenant_id AND tm.id = tmm.team_id AND tm.is_default
		WHERE tmm.tenant_id = ? ORDER BY tmm.member_id`, tenant).Scan(&ids).Error)
	return ids
}

// A tenant gets its default bot agent and default team agent once; members join the default team (no agent row of
// their own since R4), in the same transaction as the membership.
func TestAgentFoundationFollowsTenantAndMemberWrites(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	tenants := NewTenantDBRepository(db)

	// A tenant created by the owner, then a member added by the owner.
	created, err := tenants.CreateTenant(ctx, &model.Tenant{ID: uuid.NewString(), Name: "Shop", Slug: "shop-" + uuid.NewString(), Plan: model.PlanFree, Status: model.TenantStatusActive, OwnerID: "owner"}, "owner")
	require.Nil(t, err)
	_, err = tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: created.ID, UserID: "sale", Role: model.RoleMember})
	require.Nil(t, err)
	testutil.RequireAgentFoundation(t, db)
	require.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ?`, created.ID), "bot agent and default team agent")
	require.Equal(t, []string{"owner", "sale"}, teamMemberIDs(t, db, created.ID))
	agent := defaultAgent(t, db, created.ID)
	require.Equal(t, types.AgentKindTeam, agent.Kind, "staff answers first; the bot is opt-in (E10)")
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ? AND kind = 'bot' AND status = 'disabled' AND NOT is_default`, created.ID))

	// A duplicate member fails and leaves nothing behind.
	_, err = tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: created.ID, UserID: "sale", Role: model.RoleMember})
	require.NotNil(t, err)
	require.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ?`, created.ID))
	require.Equal(t, []string{"owner", "sale"}, teamMemberIDs(t, db, created.ID))

	// A member who rejoins after a removal (no removal path exists yet; simulated here) is back in the default team.
	require.NoError(t, db.Exec(`DELETE FROM tenant_members WHERE tenant_id = ? AND user_id = 'sale'`, created.ID).Error)
	require.NoError(t, db.Exec(`DELETE FROM team_members WHERE tenant_id = ? AND member_id = 'sale'`, created.ID).Error)
	testutil.RequireAgentFoundation(t, db)
	_, err = tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: created.ID, UserID: "sale", Role: model.RoleMember})
	require.Nil(t, err)
	testutil.RequireAgentFoundation(t, db)
	require.Equal(t, []string{"owner", "sale"}, teamMemberIDs(t, db, created.ID))

	// Onboarding: an approved registration provisions a tenant; an accepted invitation adds a member.
	onboarding := NewTenantOnboardingRepository(db)
	provisioned := &model.Tenant{ID: uuid.NewString(), Name: "Other", Slug: "other-" + uuid.NewString(), Plan: model.PlanFree, Status: model.TenantStatusActive, OwnerID: "owner-2"}
	require.Nil(t, onboarding.Transaction(ctx, func(r *TenantOnboardingRepository) *apperrors.Error {
		if err := r.Provision(ctx, provisioned); err != nil {
			return err
		}
		return r.AddMember(ctx, provisioned.ID, "invited")
	}))
	testutil.RequireAgentFoundation(t, db)
	require.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ?`, provisioned.ID), "bot agent and default team agent")
	require.Equal(t, []string{"invited", "owner-2"}, teamMemberIDs(t, db, provisioned.ID))

	// A failed onboarding transaction leaves neither the tenant nor its foundation.
	failed := &model.Tenant{ID: uuid.NewString(), Name: "Failed", Slug: "failed-" + uuid.NewString(), Plan: model.PlanFree, Status: model.TenantStatusActive, OwnerID: "owner-3"}
	require.NotNil(t, onboarding.Transaction(ctx, func(r *TenantOnboardingRepository) *apperrors.Error {
		if err := r.Provision(ctx, failed); err != nil {
			return err
		}
		return apperrors.ErrConflict(ctx, "test", "forced rollback")
	}))
	require.Zero(t, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ?`, failed.ID))
	require.Zero(t, count(t, db, `SELECT count(*) FROM bots WHERE tenant_id = ?`, failed.ID))
	require.Zero(t, count(t, db, `SELECT count(*) FROM team_members WHERE tenant_id = ?`, failed.ID))
	testutil.RequireAgentFoundation(t, db)
}

func TestAgentFoundationRepairsATenantWithoutOne(t *testing.T) {
	db := testutil.Database(t)
	// A tenant written outside the synced paths (raw SQL).
	tenant := seedTenant(t, db, model.TenantStatusActive, "owner")
	_, err := NewTenantDBRepository(db).AddTenantMember(context.Background(), &model.TenantMember{TenantID: tenant, UserID: "sale", Role: model.RoleMember})
	require.Nil(t, err)
	// The owner predates the sync, so only the new member is in the default team; the defaults now exist (E10): a
	// disabled default bot agent and a team agent of the default team as the default agent.
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ? AND kind = 'bot' AND status = 'disabled'`, tenant))
	require.Equal(t, types.AgentKindTeam, defaultAgent(t, db, tenant).Kind)
	require.Equal(t, []string{"sale"}, teamMemberIDs(t, db, tenant))
}

func TestAgentFoundationFollowsConnectionWrites(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	created, err := NewTenantDBRepository(db).CreateTenant(ctx, &model.Tenant{ID: uuid.NewString(), Name: "Shop", Slug: "shop-" + uuid.NewString(), Plan: model.PlanFree, Status: model.TenantStatusActive, OwnerID: "owner"}, "owner")
	require.Nil(t, err)
	channels := NewChannelRepository(db)
	now := time.Now().UTC()
	connection := types.ChannelConnection{ID: uuid.NewString(), TenantID: created.ID, Platform: types.ChannelPlatformFacebook, AccountID: "page-1", AccountName: "Page", Status: types.ChannelStatusActive, Version: 1, Enabled: true, UpdatedAt: now}
	require.Nil(t, channels.Within(ctx, func(r ChannelStore) *apperrors.Error { return r.InsertConnection(ctx, connection) }))
	testutil.RequireAgentFoundation(t, db)
	agent := defaultAgent(t, db, created.ID)
	require.Equal(t, agent.ID, connectionAgent(t, db, connection.ID), "a new connection routes to the default agent")

	// Pausing and disconnecting keep its agent (a reconnect creates a new connection; the old row is inert).
	paused := connection
	paused.Version, paused.Status = 2, types.ChannelStatusPaused
	require.Nil(t, channels.Within(ctx, func(r ChannelStore) *apperrors.Error { return r.SaveConnection(ctx, paused, 1) }))
	testutil.RequireAgentFoundation(t, db)
	require.Equal(t, agent.ID, connectionAgent(t, db, connection.ID))
	gone := paused
	gone.Version, gone.Status = 3, types.ChannelStatusDisconnected
	require.Nil(t, channels.Within(ctx, func(r ChannelStore) *apperrors.Error { return r.SaveConnection(ctx, gone, 2) }))
	testutil.RequireAgentFoundation(t, db)
	require.Equal(t, agent.ID, connectionAgent(t, db, connection.ID))

	// A connect that fails later in its transaction leaves neither the connection nor its agent row.
	rolledBack := types.ChannelConnection{ID: uuid.NewString(), TenantID: created.ID, Platform: types.ChannelPlatformFacebook, AccountID: "page-2", AccountName: "Page 2", Status: types.ChannelStatusActive, Version: 1, Enabled: true, UpdatedAt: now}
	require.NotNil(t, channels.Within(ctx, func(r ChannelStore) *apperrors.Error {
		if err := r.InsertConnection(ctx, rolledBack); err != nil {
			return err
		}
		return apperrors.ErrConflict(ctx, "test", "forced rollback")
	}))
	require.Empty(t, connectionAgent(t, db, rolledBack.ID))
	testutil.RequireAgentFoundation(t, db)

	// The checker itself reports a team member who is no longer a tenant member and a tenant without a default agent.
	_, err = NewTenantDBRepository(db).AddTenantMember(ctx, &model.TenantMember{TenantID: created.ID, UserID: "sale", Role: model.RoleMember})
	require.Nil(t, err)
	testutil.RequireAgentFoundation(t, db)
	require.NoError(t, db.Exec(`DELETE FROM tenant_members WHERE tenant_id = ? AND user_id = 'sale'`, created.ID).Error)
	require.NoError(t, db.Exec(`UPDATE agents SET is_default = false WHERE tenant_id = ?`, created.ID).Error)
	violations, checkErr := testutil.AgentFoundationViolations(db)
	require.NoError(t, checkErr)
	require.Len(t, violations, 2, "%v", violations)
}
