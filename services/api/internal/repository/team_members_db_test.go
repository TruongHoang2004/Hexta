package repository

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// teamMembersMigration creates team_members (EPIC-013 R2); its backfill follows it.
const teamMembersMigration = "20261220120051"

func teamMemberPairs(t *testing.T, db *gorm.DB, tenant string) [][2]string {
	t.Helper()
	var rows []struct{ TeamID, MemberID string }
	require.NoError(t, db.Raw(`SELECT team_id::text AS team_id, member_id FROM team_members WHERE tenant_id = ? ORDER BY team_id, member_id`, tenant).Scan(&rows).Error)
	pairs := make([][2]string, len(rows))
	for i, row := range rows {
		pairs[i] = [2]string{row.TeamID, row.MemberID}
	}
	return pairs
}

func requireNoTeamMemberFindings(t *testing.T, db *gorm.DB) {
	t.Helper()
	var findings []struct{ TenantID, TeamID, MemberID, Side string }
	require.NoError(t, db.Raw(testutil.TeamMembersCheckSQL).Scan(&findings).Error)
	require.Empty(t, findings)
}

// The R2 backfill copies every team_agents row of a person agent into team_members, keeping the team and the time;
// bot agents are not members, and a disabled human agent's rows are copied too, so the two tables match.
func TestTeamMembersBackfill(t *testing.T) {
	db, applyRest := testutil.DatabaseBefore(t, teamMembersMigration)
	tenant := seedTenant(t, db, model.TenantStatusActive, "owner", "sale", "left")
	other := seedTenant(t, db, model.TenantStatusActive, "owner-2")
	team := func(tenant, name string, isDefault bool) string {
		id := uuid.NewString()
		require.NoError(t, db.Exec(`INSERT INTO teams (id, tenant_id, name, is_default, created_at, updated_at) VALUES (?, ?, ?, ?, now(), now())`,
			id, tenant, name, isDefault).Error)
		return id
	}
	person := func(tenant, member, status string) string {
		id := uuid.NewString()
		require.NoError(t, db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, member_id, status, review_policy, created_at, updated_at)
			VALUES (?, ?, 'human', 'person', ?, ?, 'none', now(), now())`, id, tenant, member, status).Error)
		return id
	}
	link := func(tenant, team, agent string) {
		require.NoError(t, db.Exec(`INSERT INTO team_agents (tenant_id, team_id, agent_id, created_at) VALUES (?, ?, ?, '2026-12-01T10:00:00Z')`,
			tenant, team, agent).Error)
	}
	sales, support := team(tenant, "Sales", true), team(tenant, "Support", false)
	owner, sale, left := person(tenant, "owner", "active"), person(tenant, "sale", "active"), person(tenant, "left", "disabled")
	link(tenant, sales, owner)
	link(tenant, sales, sale)
	link(tenant, support, sale)
	link(tenant, support, left)
	otherSales := team(other, "Sales", true)
	link(other, otherSales, person(other, "owner-2", "active"))

	applyRest()

	want := [][2]string{{sales, "owner"}, {sales, "sale"}, {support, "left"}, {support, "sale"}}
	got := teamMemberPairs(t, db, tenant)
	require.ElementsMatch(t, want, got)
	require.Equal(t, [][2]string{{otherSales, "owner-2"}}, teamMemberPairs(t, db, other))
	var kept int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM team_members WHERE tenant_id = ? AND created_at = '2026-12-01T10:00:00Z'`, tenant).Scan(&kept).Error)
	require.EqualValues(t, 4, kept, "the membership keeps its time")
	requireNoTeamMemberFindings(t, db)
}

// A member who joins is in the default team's team_members (with its team_agents row); one who leaves is taken out
// of every team in both tables, and rejoining puts the member back in the default team only.
func TestTeamMembersFollowJoinAndLeave(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	tenants := NewTenantDBRepository(db)
	created, err := tenants.CreateTenant(ctx, &model.Tenant{ID: uuid.NewString(), Name: "Shop", Slug: "shop-" + uuid.NewString(), Plan: model.PlanFree,
		Status: model.TenantStatusActive, OwnerID: "owner"}, "owner")
	require.Nil(t, err)
	_, err = tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: created.ID, UserID: "sale", Role: model.RoleMember})
	require.Nil(t, err)
	testutil.RequireAgentFoundation(t, db)
	var defaultTeam string
	require.NoError(t, db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, created.ID).Scan(&defaultTeam).Error)
	require.ElementsMatch(t, [][2]string{{defaultTeam, "owner"}, {defaultTeam, "sale"}}, teamMemberPairs(t, db, created.ID))

	// The member is also in a second team; leaving takes it out of both, in both tables.
	repo := NewMessagingRepository(db)
	support := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO teams (id, tenant_id, name, created_at, updated_at) VALUES (?, ?, 'Support', now(), now())`, support, created.ID).Error)
	require.NoError(t, db.Exec(`INSERT INTO team_members (tenant_id, team_id, member_id, created_at) VALUES (?, ?, 'sale', now())`, created.ID, support).Error)
	require.NoError(t, db.Exec(`INSERT INTO team_agents (tenant_id, team_id, agent_id, created_at)
		SELECT tenant_id, ?, id, now() FROM agents WHERE tenant_id = ? AND member_id = 'sale'`, support, created.ID).Error)
	requireNoTeamMemberFindings(t, db)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`DELETE FROM tenant_members WHERE tenant_id = ? AND user_id = 'sale'`, created.ID).Error; err != nil {
			return err
		}
		return newAgentSync(ctx, tx).memberLeft(created.ID, "sale")
	}))
	require.Equal(t, [][2]string{{defaultTeam, "owner"}}, teamMemberPairs(t, db, created.ID))
	requireNoTeamMemberFindings(t, db)
	team, appErr := repo.Team(ctx, created.ID, support)
	require.Nil(t, appErr)
	require.Empty(t, team.MemberIDs)
	require.Empty(t, team.AgentIDs)

	// Rejoining restores the default team membership only.
	require.NoError(t, db.Exec(`UPDATE agents SET status = 'disabled' WHERE tenant_id = ? AND member_id = 'sale'`, created.ID).Error)
	_, err = tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: created.ID, UserID: "sale", Role: model.RoleMember})
	require.Nil(t, err)
	testutil.RequireAgentFoundation(t, db)
	require.ElementsMatch(t, [][2]string{{defaultTeam, "owner"}, {defaultTeam, "sale"}}, teamMemberPairs(t, db, created.ID))
}
