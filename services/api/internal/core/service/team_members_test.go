package service

import (
	"context"
	"slices"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// fdTeamRows reads a team's team_members rows, ordered.
func fdTeamRows(t *testing.T, b botFixture, team string) []string {
	t.Helper()
	var members []string
	if err := b.db.Raw(`SELECT member_id FROM team_members WHERE tenant_id = ? AND team_id = ? ORDER BY member_id`, b.tenant, team).Scan(&members).Error; err != nil {
		t.Fatal(err)
	}
	return members
}

// Teams of members (EPIC-013 R2, R4): a team names its members by user ID (member_ids) and stores them in
// team_members only. Only current members of the tenant may join, at least one and each once; another tenant's member
// is refused. An update replaces the members; the default team follows the tenant's members and cannot be edited; and
// only the tenant owner changes teams.
func TestTeamsNameMembersByUserID(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, "")

	byMembers, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Shop", MemberIDs: []string{b.peer, b.sale, b.peer}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(byMembers.MemberIDs, []string{b.peer, b.sale}) || !slices.Equal(fdTeamRows(t, b, byMembers.ID), []string{b.peer, b.sale}) {
		t.Fatalf("created by member ids: %+v rows %v", byMembers, fdTeamRows(t, b, byMembers.ID))
	}
	owner, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Support", MemberIDs: []string{b.owner}})
	if err != nil || !slices.Equal(owner.MemberIDs, []string{b.owner}) {
		t.Fatalf("created with the owner: %+v %v", owner, err)
	}

	for name, input := range map[string]types.TeamInput{
		"no members":            {Name: "x"},
		"no name":               {MemberIDs: []string{b.sale}},
		"unknown member":        {Name: "x", MemberIDs: []string{"nobody"}},
		"other tenant's member": {Name: "x", MemberIDs: []string{b.sale, "owner-of-nothing"}},
		"empty member id":       {Name: "x", MemberIDs: []string{""}},
	} {
		if _, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, input); err == nil || err.GetHttpStatus() != 400 {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// The other tenant has only its owner: the fixture's sale is not its member.
	if _, err := b.settings.CreateTeam(ctx, b.other, b.owner, types.TeamInput{Name: "x", MemberIDs: []string{b.sale}}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("another tenant's member: %v", err)
	}
	// Only the owner changes teams; a stranger is not a member at all.
	if _, err := b.settings.CreateTeam(ctx, b.tenant, b.sale, types.TeamInput{Name: "x", MemberIDs: []string{b.sale}}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a member creates a team: %v", err)
	}
	if _, err := b.settings.UpdateTeam(ctx, b.tenant, "stranger", byMembers.ID, types.TeamInput{Name: "x", MemberIDs: []string{b.sale}}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a stranger updates a team: %v", err)
	}

	// An update replaces the members; dropping one removes its row.
	updated, err := b.settings.UpdateTeam(ctx, b.tenant, b.owner, byMembers.ID, types.TeamInput{Name: "Shop", MemberIDs: []string{b.owner, b.sale}})
	if err != nil || !slices.Equal(updated.MemberIDs, []string{b.owner, b.sale}) || !slices.Equal(fdTeamRows(t, b, byMembers.ID), []string{b.owner, b.sale}) {
		t.Fatalf("update: %+v %v", updated, err)
	}
	// Another tenant's team is not found here; the default team cannot be edited.
	otherTeam := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.other)
	if _, err := b.settings.UpdateTeam(ctx, b.tenant, b.owner, otherTeam, types.TeamInput{Name: "x", MemberIDs: []string{b.sale}}); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("another tenant's team: %v", err)
	}
	if _, err := b.settings.UpdateTeam(ctx, b.tenant, b.owner, b.defaultTeam(t), types.TeamInput{Name: "x", MemberIDs: []string{b.sale}}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("the default team was edited: %v", err)
	}
	if _, err := b.settings.UpdateTeam(ctx, b.tenant, b.owner, "not-a-uuid", types.TeamInput{Name: "x", MemberIDs: []string{b.sale}}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("a malformed team id: %v", err)
	}

	// Every member reads the teams from team_members; the default team holds every member.
	teams, err := NewAgentService(repository.NewAgentRepository(b.db)).Teams(ctx, b.tenant, b.peer)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, team := range teams {
		switch {
		case team.ID == byMembers.ID:
			seen++
			if !slices.Equal(team.MemberIDs, []string{b.owner, b.sale}) {
				t.Fatalf("the team list reads team_members: %+v", team)
			}
		case team.Default:
			seen++
			if !slices.Equal(team.MemberIDs, []string{b.owner, b.peer, b.sale}) {
				t.Fatalf("the default team holds every member: %+v", team)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("teams listed: %+v", teams)
	}
	if _, err := uuid.Parse(updated.ID); err != nil {
		t.Fatal(err)
	}
}
