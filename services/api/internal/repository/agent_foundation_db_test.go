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
// before the contraction); on the current schema it stores the settings row without a mode.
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

func TestAgentFoundationBackfillCoversEveryTenant(t *testing.T) {
	db, applyRest := testutil.DatabaseBefore(t, agentFoundationMigration)
	unset := seedTenant(t, db, model.TenantStatusActive, "owner-a", "sale-a")
	active := seedConnection(t, db, unset, types.ChannelStatusActive)
	gone := seedConnection(t, db, unset, types.ChannelStatusDisconnected)
	off := seedTenant(t, db, model.TenantStatusActive, "owner-b")
	seedReplyMode(t, db, off, types.ReplyModeOff)
	suggest := seedTenant(t, db, model.TenantStatusActive, "owner-c", "sale-a")
	seedReplyMode(t, db, suggest, types.ReplyModeSuggest)
	paused := seedConnection(t, db, suggest, types.ChannelStatusPaused)
	autoSend := seedTenant(t, db, model.TenantStatusSuspended, "owner-d")
	seedReplyMode(t, db, autoSend, types.ReplyModeAutoSend)

	applyRest()

	testutil.RequireAgentFoundation(t, db)
	require.EqualValues(t, 6, count(t, db, `SELECT count(*) FROM agents WHERE type = 'human'`), "one per membership")
	require.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM agents WHERE type = 'human' AND member_id = 'sale-a'`), "one agent per tenant membership")
	require.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM team_agents ta JOIN teams tm ON tm.id = ta.team_id WHERE tm.tenant_id = ? AND tm.name = 'Sales'`, unset))
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM inbox_connections WHERE connection_id = ?`, active))
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM inbox_connections WHERE connection_id = ?`, paused))
	require.Zero(t, count(t, db, `SELECT count(*) FROM inbox_connections WHERE connection_id = ?`, gone))

	agents := NewAgentRepository(db)
	for tenant, want := range map[string]types.BotAgentState{unset: types.BotAgentStateFor(""), off: types.BotAgentStateFor(types.ReplyModeOff),
		suggest:  {Status: types.AgentStatusActive, ReviewPolicy: types.ReviewPolicyRequired, FirstOnInbox: true},
		autoSend: {Status: types.AgentStatusActive, ReviewPolicy: types.ReviewPolicyNone, FirstOnInbox: true}} {
		list, err := agents.Agents(context.Background(), tenant)
		require.Nil(t, err)
		require.Equal(t, types.AgentTypeBot, list[0].Type, "bot agents come first")
		require.Equal(t, want.Status, list[0].Status)
		require.Equal(t, want.ReviewPolicy, list[0].ReviewPolicy)
		inboxes, err := agents.Inboxes(context.Background(), tenant)
		require.Nil(t, err)
		require.Len(t, inboxes, 1)
		require.Equal(t, want.FirstOnInbox, inboxes[0].FirstAgentID == list[0].ID)
	}
}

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
	require.EqualValues(t, 3, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ?`, created.ID))

	// A duplicate member fails and leaves no extra agent behind.
	_, err = tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: created.ID, UserID: "sale", Role: model.RoleMember})
	require.NotNil(t, err)
	require.EqualValues(t, 3, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ?`, created.ID))

	// A member who rejoins after a removal (no removal path exists yet; simulated here) gets the same agent back.
	var agentID string
	require.NoError(t, db.Raw(`SELECT id FROM agents WHERE tenant_id = ? AND member_id = 'sale'`, created.ID).Scan(&agentID).Error)
	require.NoError(t, db.Exec(`DELETE FROM tenant_members WHERE tenant_id = ? AND user_id = 'sale'`, created.ID).Error)
	require.NoError(t, db.Exec(`UPDATE agents SET status = 'disabled' WHERE id = ?`, agentID).Error)
	require.NoError(t, db.Exec(`DELETE FROM team_agents WHERE agent_id = ?`, agentID).Error)
	_, err = tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: created.ID, UserID: "sale", Role: model.RoleMember})
	require.Nil(t, err)
	testutil.RequireAgentFoundation(t, db)
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM agents WHERE id = ? AND status = 'active'`, agentID))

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
	require.EqualValues(t, 3, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ?`, provisioned.ID))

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
	testutil.RequireAgentFoundation(t, db)
}

func TestAgentFoundationRepairsATenantWithoutOne(t *testing.T) {
	db := testutil.Database(t)
	// A tenant written outside the synced paths (raw SQL) with a saved suggest mode.
	tenant := seedTenant(t, db, model.TenantStatusActive, "owner")
	seedReplyMode(t, db, tenant, types.ReplyModeSuggest)
	_, err := NewTenantDBRepository(db).AddTenantMember(context.Background(), &model.TenantMember{TenantID: tenant, UserID: "sale", Role: model.RoleMember})
	require.Nil(t, err)
	// The owner predates the sync, so only the new member has an agent; the defaults now exist. No mode is stored
	// since P9c, so a repaired bot starts off and the default inbox has no bot until the owner turns it on.
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ? AND type = 'bot' AND status = 'disabled'`, tenant))
	require.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM inboxes i JOIN agents a ON a.id = i.first_agent_id WHERE i.tenant_id = ? AND a.type = 'bot'`, tenant))
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM agents WHERE tenant_id = ? AND member_id = 'sale'`, tenant))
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
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM inbox_connections ic JOIN inboxes i ON i.id = ic.inbox_id WHERE ic.connection_id = ? AND i.is_default`, connection.ID))

	// Pausing keeps it in the inbox; disconnecting takes it out.
	paused := connection
	paused.Version, paused.Status = 2, types.ChannelStatusPaused
	require.Nil(t, channels.Within(ctx, func(r ChannelStore) *apperrors.Error { return r.SaveConnection(ctx, paused, 1) }))
	testutil.RequireAgentFoundation(t, db)
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM inbox_connections WHERE connection_id = ?`, connection.ID))
	gone := paused
	gone.Version, gone.Status = 3, types.ChannelStatusDisconnected
	require.Nil(t, channels.Within(ctx, func(r ChannelStore) *apperrors.Error { return r.SaveConnection(ctx, gone, 2) }))
	testutil.RequireAgentFoundation(t, db)
	require.Zero(t, count(t, db, `SELECT count(*) FROM inbox_connections WHERE connection_id = ?`, connection.ID))

	// A connect that fails later in its transaction leaves neither the connection nor its inbox row.
	rolledBack := types.ChannelConnection{ID: uuid.NewString(), TenantID: created.ID, Platform: types.ChannelPlatformFacebook, AccountID: "page-2", AccountName: "Page 2", Status: types.ChannelStatusActive, Version: 1, Enabled: true, UpdatedAt: now}
	require.NotNil(t, channels.Within(ctx, func(r ChannelStore) *apperrors.Error {
		if err := r.InsertConnection(ctx, rolledBack); err != nil {
			return err
		}
		return apperrors.ErrConflict(ctx, "test", "forced rollback")
	}))
	require.Zero(t, count(t, db, `SELECT count(*) FROM inbox_connections WHERE connection_id = ?`, rolledBack.ID))
	testutil.RequireAgentFoundation(t, db)

	// The checker itself reports a connection that left its inbox and an inbox whose first agent is a person who is no
	// longer a member (a member as first agent is valid since channel routing A2).
	live := types.ChannelConnection{ID: uuid.NewString(), TenantID: created.ID, Platform: types.ChannelPlatformFacebook, AccountID: "page-3", AccountName: "Page 3", Status: types.ChannelStatusActive, Version: 1, Enabled: true, UpdatedAt: now}
	require.Nil(t, channels.Within(ctx, func(r ChannelStore) *apperrors.Error { return r.InsertConnection(ctx, live) }))
	require.NoError(t, db.Exec(`DELETE FROM inbox_connections WHERE connection_id = ?`, live.ID).Error)
	require.NoError(t, db.Exec(`UPDATE inboxes SET first_agent_id = (SELECT id FROM agents WHERE tenant_id = ? AND type = 'human' LIMIT 1) WHERE tenant_id = ? AND is_default`, created.ID, created.ID).Error)
	testutil.RequireAgentFoundation(t, db)
	require.NoError(t, db.Exec(`UPDATE agents SET status = 'disabled' WHERE id = (SELECT first_agent_id FROM inboxes WHERE tenant_id = ? AND is_default)`, created.ID).Error)
	require.NoError(t, db.Exec(`DELETE FROM tenant_members WHERE tenant_id = ? AND user_id = (SELECT a.member_id FROM agents a JOIN inboxes i ON i.first_agent_id = a.id WHERE i.tenant_id = ? AND i.is_default)`, created.ID, created.ID).Error)
	violations, checkErr := testutil.AgentFoundationViolations(db)
	require.NoError(t, checkErr)
	require.Len(t, violations, 2, "%v", violations)
}
