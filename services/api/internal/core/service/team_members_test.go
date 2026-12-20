package service

import (
	"context"
	"slices"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
)

// requireTeamTablesEqual fails unless team_members and team_agents (through agents) name the same people.
func requireTeamTablesEqual(t *testing.T, b botFixture) {
	t.Helper()
	var findings []struct{ TenantID, TeamID, MemberID, Side string }
	if err := b.db.Raw(testutil.TeamMembersCheckSQL).Scan(&findings).Error; err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("team_members and team_agents differ: %+v", findings)
	}
}

// Teams of members (EPIC-013 R2): a team names its members by user ID (member_ids) or by the older agent ID
// (agent_ids); either way both lists come back filled and both tables hold the same people. Only current members
// with an active human agent may join; two lists that name different people are refused.
func TestTeamsNameMembersByUserID(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, "")
	sale, peer := memberAgent(t, b, b.sale), memberAgent(t, b, b.peer)
	owner := memberAgent(t, b, b.owner)
	// A person agent whose membership is gone (no removal path exists; simulated) may not join a team.
	gone := "gone"
	goneAgent := memberAgent(t, b, gone)

	byMembers, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Shop", MemberIDs: []string{b.peer, b.sale, b.peer}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(byMembers.MemberIDs, []string{b.peer, b.sale}) || !slices.Equal(byMembers.AgentIDs, sortedIDs(sale, peer)) {
		t.Fatalf("created by member ids: %+v", byMembers)
	}
	byAgents, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Support", AgentIDs: []string{owner}})
	if err != nil || !slices.Equal(byAgents.MemberIDs, []string{b.owner}) || !slices.Equal(byAgents.AgentIDs, []string{owner}) {
		t.Fatalf("created by agent ids: %+v %v", byAgents, err)
	}
	both, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Both", MemberIDs: []string{b.sale}, AgentIDs: []string{sale}})
	if err != nil || !slices.Equal(both.MemberIDs, []string{b.sale}) {
		t.Fatalf("created by matching lists: %+v %v", both, err)
	}
	requireTeamTablesEqual(t, b)

	for name, input := range map[string]types.TeamInput{
		"no members":             {Name: "x"},
		"unknown member":         {Name: "x", MemberIDs: []string{"nobody"}},
		"member without tenancy": {Name: "x", MemberIDs: []string{gone}},
		"agent without tenancy":  {Name: "x", AgentIDs: []string{goneAgent}},
		"other tenant's member":  {Name: "x", MemberIDs: []string{b.sale, "owner-of-nothing"}},
		"lists disagree":         {Name: "x", MemberIDs: []string{b.sale}, AgentIDs: []string{peer}},
		"lists differ in size":   {Name: "x", MemberIDs: []string{b.sale, b.peer}, AgentIDs: []string{sale}},
		"empty member id":        {Name: "x", MemberIDs: []string{""}},
		"malformed agent id":     {Name: "x", AgentIDs: []string{"not-a-uuid"}},
	} {
		if _, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, input); err == nil || err.GetHttpStatus() != 400 {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := b.settings.CreateTeam(ctx, b.other, b.owner, types.TeamInput{Name: "x", MemberIDs: []string{b.sale}}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("another tenant's member: %v", err)
	}

	// An update replaces the members in both tables; dropping one removes it from both.
	updated, err := b.settings.UpdateTeam(ctx, b.tenant, b.owner, byMembers.ID, types.TeamInput{Name: "Shop", MemberIDs: []string{b.owner, b.sale}})
	if err != nil || !slices.Equal(updated.MemberIDs, []string{b.owner, b.sale}) || !slices.Equal(updated.AgentIDs, sortedIDs(owner, sale)) {
		t.Fatalf("update: %+v %v", updated, err)
	}
	requireTeamTablesEqual(t, b)
	teams, err := NewAgentService(repository.NewAgentRepository(b.db)).Teams(ctx, b.tenant, b.peer)
	if err != nil {
		t.Fatal(err)
	}
	for _, team := range teams {
		if team.ID == byMembers.ID && !slices.Equal(team.MemberIDs, []string{b.owner, b.sale}) {
			t.Fatalf("the team list reads team_members: %+v", team)
		}
	}
	if _, err := uuid.Parse(updated.ID); err != nil {
		t.Fatal(err)
	}
}

func sortedIDs(ids ...string) []string {
	slices.Sort(ids)
	return ids
}
