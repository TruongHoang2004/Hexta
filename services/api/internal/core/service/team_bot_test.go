package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// memberAgent gives a fixture member the human agent that joining the tenant creates and returns its ID.
func memberAgent(t *testing.T, b botFixture, member string) string {
	t.Helper()
	if err := b.db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, member_id, status, review_policy, created_at, updated_at)
		VALUES (?, ?, 'human', 'person', ?, 'active', 'none', now(), now()) ON CONFLICT ON CONSTRAINT agents_tenant_member_key DO NOTHING`,
		uuid.NewString(), b.tenant, member).Error; err != nil {
		t.Fatal(err)
	}
	return scanID(t, b, `SELECT id FROM agents WHERE tenant_id = ? AND member_id = ?`, b.tenant, member)
}

// Owner decision 2026-12-06: a person bot is a whole team of one or more members. A team bot gives each new
// conversation of its inboxes to the team's active member with the fewest open conversations.
func TestTeamBotSharesNewConversations(t *testing.T) {
	ctx := context.Background()
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeAutoSend)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	defaultTeam := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	sale, peer := memberAgent(t, b, b.sale), memberAgent(t, b, b.peer)

	// Teams: owner only, 1+ active members, the default team is not editable.
	if _, err := b.settings.CreateTeam(ctx, b.tenant, b.sale, types.TeamInput{Name: "Shop", AgentIDs: []string{sale}}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("only the owner creates teams: %v", err)
	}
	for name, input := range map[string]types.TeamInput{
		"no members":     {Name: "Shop"},
		"unknown member": {Name: "Shop", AgentIDs: []string{uuid.NewString()}},
		"no name":        {AgentIDs: []string{sale}},
	} {
		if _, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, input); err == nil || err.GetHttpStatus() != 400 {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := b.settings.UpdateTeam(ctx, b.tenant, b.owner, defaultTeam, types.TeamInput{Name: "x", AgentIDs: []string{sale}}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("the default team is not editable: %v", err)
	}
	team, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: " Shop ", AgentIDs: []string{sale, peer, sale}})
	if err != nil || team.Name != "Shop" || len(team.AgentIDs) != 2 {
		t.Fatalf("create team: %+v %v", team, err)
	}

	// Team bots: brain team needs a team of the tenant; other bots take none.
	if _, err := b.settings.CreateBot(ctx, b.tenant, b.owner, types.BotInput{Name: "x", Brain: types.BotBrainTeam, Enabled: true}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("a team bot needs a team: %v", err)
	}
	if _, err := b.settings.CreateBot(ctx, b.tenant, b.owner, types.BotInput{Name: "x", Brain: types.BotBrainAI, TeamID: team.ID, Enabled: true}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("an AI bot has no team: %v", err)
	}
	bot, err := b.settings.CreateBot(ctx, b.tenant, b.owner, types.BotInput{Name: "Shop staff", Brain: types.BotBrainTeam, TeamID: team.ID, Enabled: true})
	if err != nil || bot.Kind != types.BotKindTeam || bot.TeamID != team.ID {
		t.Fatalf("create team bot: %+v %v", bot, err)
	}
	inbox, err := b.settings.CreateInbox(ctx, b.tenant, b.owner, types.InboxInput{Name: "Shop", BotID: bot.ID, FallbackTeamID: defaultTeam})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.settings.MoveConnection(ctx, b.tenant, b.owner, inbox.Inbox.ID, connected[1].ID); err != nil {
		t.Fatal(err)
	}

	// Two new conversations go to the two members, one each; the other channel stays with the AI bot.
	if turn := b.turnOf(t, receiveChannelEvent(t, f, connected[0], "psid-ai", "alo").ID); turn.HandlingState() != "BOT_ACTIVE" {
		t.Fatalf("the AI inbox keeps its bot: %+v", turn)
	}
	first := b.turnOf(t, receiveChannelEvent(t, f, connected[1], "psid-1", "alo").ID)
	second := b.turnOf(t, receiveChannelEvent(t, f, connected[1], "psid-2", "alo").ID)
	if first.HandlingState() != "STAFF_ACTIVE" || second.HandlingState() != "STAFF_ACTIVE" || first.AssigneeID == nil || second.AssigneeID == nil ||
		*first.AssigneeID == *second.AssigneeID {
		t.Fatalf("the team shares new conversations: %+v %+v", first, second)
	}
	requireNoAssignmentMismatch(t, b, "team bot")

	// A team of one active member always gets the conversation; a team with none leaves it in the queue.
	if err := b.db.Exec(`UPDATE agents SET status = 'disabled' WHERE id = ?`, peer).Error; err != nil {
		t.Fatal(err)
	}
	if turn := b.turnOf(t, receiveChannelEvent(t, f, connected[1], "psid-3", "alo").ID); turn.AssigneeID == nil || *turn.AssigneeID != b.sale {
		t.Fatalf("the only active member gets it: %+v", turn)
	}
	if err := b.db.Exec(`UPDATE agents SET status = 'disabled' WHERE id = ?`, sale).Error; err != nil {
		t.Fatal(err)
	}
	if turn := b.turnOf(t, receiveChannelEvent(t, f, connected[1], "psid-4", "alo").ID); turn.HandlingState() != "WAITING_STAFF" {
		t.Fatalf("a team without active members leaves the conversation in the queue: %+v", turn)
	}
}
