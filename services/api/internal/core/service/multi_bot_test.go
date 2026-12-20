package service

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Multiple bot agents, one per connection (EPIC-013 R3, replacing per-inbox bots of the P7b decisions Q4, Q5, Q7).

func storedAgent(t *testing.T, b botFixture, turn string) (agent string, version int64) {
	t.Helper()
	var row struct {
		Agent   *string
		Version int64
	}
	if err := b.db.Raw(`SELECT assignee_agent_id::text AS agent, version FROM messaging_turns WHERE id = ?`, turn).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Agent != nil {
		agent = *row.Agent
	}
	return agent, row.Version
}

func requireNoAssignmentMismatch(t *testing.T, b botFixture, step string) {
	t.Helper()
	report, err := repository.NewTurnAssignmentRepository(b.db).TurnAssignmentCheck(context.Background(), b.tenant, 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Mismatched != 0 {
		t.Fatalf("%s: dual-written assignment drifted: %+v", step, report)
	}
}

func transferredEvents(t *testing.T, b botFixture, turn string) int64 {
	t.Helper()
	var count int64
	if err := b.db.Raw(`SELECT count(*) FROM conversation_outbox WHERE aggregate_id = ? AND payload::jsonb->>'event_type' = 'conversation.transferred'`, turn).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func TestMultipleBotsAnswerPerConnection(t *testing.T) {
	ctx := context.Background()
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeSuggest)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	defaultBot, _ := b.tenantAgents(t)

	// Owner only, validated input.
	if _, err := b.settings.CreateAgent(ctx, b.tenant, b.sale, types.AgentInput{Kind: types.BotKindAI, Name: "Shop 2", TeamID: team, Enabled: true}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a member may not create agents: %v", err)
	}
	for name, input := range map[string]types.AgentInput{
		"no name":          {Kind: types.BotKindAI, TeamID: team},
		"bad kind":         {Kind: "script", Name: "x", TeamID: team},
		"no team":          {Kind: types.BotKindAI, Name: "x"},
		"unknown team":     {Kind: types.AgentKindTeam, Name: "x", TeamID: uuid.NewString()},
		"window too short": {Kind: types.BotKindAI, Name: "x", TeamID: team, InactivityMinutes: 30},
	} {
		if _, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, input); err == nil || err.GetHttpStatus() != 400 {
			t.Fatalf("%s: %v", name, err)
		}
	}
	second, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.BotKindAI, Name: " Shop 2 bot ", TeamID: team, Enabled: true,
		ReviewRequired: true, InactivityMinutes: 120})
	if err != nil || second.Name != "Shop 2 bot" || second.Default || second.Status != types.AgentStatusActive || second.ReviewPolicy != types.ReviewPolicyRequired ||
		second.InactivityMinutes != 120 || second.Kind != types.BotKindAI || len(second.ConnectionIDs) != 0 {
		t.Fatalf("create bot agent: %+v %v", second, err)
	}
	// Every agent is a bot agent (ai), a team agent or a member's row (person).
	var kinds []struct{ Type, Kind string }
	if err := b.db.Raw(`SELECT type, kind FROM agents WHERE tenant_id = ? ORDER BY type, kind`, b.tenant).Scan(&kinds).Error; err != nil {
		t.Fatal(err)
	}
	for _, k := range kinds {
		ok := (k.Type == types.AgentTypeHuman && k.Kind == types.BotKindPerson) || (k.Type == types.AgentTypeBot && k.Kind == types.BotKindAI) ||
			(k.Type == types.AgentTypeTeam && k.Kind == types.AgentKindTeam)
		if !ok {
			t.Fatalf("unexpected agent kinds: %+v", kinds)
		}
	}
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, uuid.NewString(), types.ConnectionAgentInput{AgentID: second.ID}); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("unknown connection: %v", err)
	}
	human := memberAgent(t, b, b.sale)
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: human}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("a member's agent row cannot take a connection: %v", err)
	}
	if moved, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: second.ID}); err != nil || moved.ID != second.ID {
		t.Fatalf("set connection agent: %+v %v", moved, err)
	}

	// Each channel is answered by its connection's bot agent.
	onA := receiveChannelEvent(t, f, connected[0], "psid-a", "alo").ID
	onB := receiveChannelEvent(t, f, connected[1], "psid-b", "alo").ID
	turnA, turnB := b.turnOf(t, onA), b.turnOf(t, onB)
	if turnA.HandlingState() != "BOT_ACTIVE" || turnB.HandlingState() != "BOT_ACTIVE" {
		t.Fatalf("both connections have an active bot: %+v %+v", turnA, turnB)
	}
	if routing := threadRouting(t, b, onB); routing.AgentID != second.ID || routing.BotAgentID != second.ID || routing.BotKind != types.BotKindAI || routing.InactivityMinutes != 120 {
		t.Fatalf("the second channel is routed by its agent: %+v", routing)
	}
	if agent, _ := storedAgent(t, b, turnA.ID); agent != defaultBot.ID {
		t.Fatalf("channel A belongs to the default bot: %s", agent)
	}
	if agent, _ := storedAgent(t, b, turnB.ID); agent != second.ID {
		t.Fatalf("channel B belongs to the second bot: %s", agent)
	}
	requireNoAssignmentMismatch(t, b, "two bots")
	bots, err := NewAgentService(repository.NewAgentRepository(b.db)).Bots(ctx, b.tenant, b.sale)
	if err != nil || len(bots) != 2 || !bots[0].Default || bots[1].AgentID != second.ID {
		t.Fatalf("bot list: %+v %v", bots, err)
	}
	agents, err := NewAgentService(repository.NewAgentRepository(b.db)).Agents(ctx, b.tenant, b.sale)
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range agents {
		want := 0
		switch agent.ID {
		case defaultBot.ID:
			want = 1
		case second.ID:
			want = 1
		}
		if len(agent.ConnectionIDs) != want {
			t.Fatalf("agent %s (%s) lists connections %v", agent.Name, agent.Type, agent.ConnectionIDs)
		}
	}

	// Changing the connection's agent realigns its bot-handled turn without a version bump and reports the transfer.
	_, versionB := storedAgent(t, b, turnB.ID)
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: defaultBot.ID}); err != nil {
		t.Fatal(err)
	}
	if agent, version := storedAgent(t, b, turnB.ID); agent != defaultBot.ID || version != versionB {
		t.Fatalf("realigned turn: %s v%d", agent, version)
	}
	if transferredEvents(t, b, turnB.ID) != 1 {
		t.Fatal("a realigned bot turn emits conversation.transferred")
	}
	requireNoAssignmentMismatch(t, b, "agent changed")

	// A disabled bot agent takes nothing: its bot turn is handed to staff by the next customer message.
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: second.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, second.ID, types.AgentInput{Name: second.Name, TeamID: team, Enabled: false, ReviewRequired: true,
		InactivityMinutes: 120}); err != nil {
		t.Fatal(err)
	}
	receiveChannelEvent(t, f, connected[1], "psid-b", "còn không")
	if turn := b.turnOf(t, onB); turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != types.HandoffReasonBotOff {
		t.Fatalf("disabled bot: %+v", turn)
	}
	requireNoAssignmentMismatch(t, b, "bot disabled")
	// The default agent did not change.
	if routing := threadRouting(t, b, onA); !routing.Default || routing.BotAgentID != defaultBot.ID {
		t.Fatalf("default agent: %+v", routing)
	}
}

// The session inactivity window is the agent's (E5): a turn of an agent with a 1 h window expires after 1 h, one of
// the default 24 h window does not.
func TestAgentInactivityWindowExpiry(t *testing.T) {
	ctx := context.Background()
	b, _ := actionsFixture(t, types.ReplyModeSuggest)
	bot, _ := b.tenantAgents(t)
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	if err := b.db.Exec(`UPDATE messaging_turns SET last_activity_at = ? WHERE id = ?`, time.Now().UTC().Add(-2*time.Hour), turn.ID).Error; err != nil {
		t.Fatal(err)
	}
	expiry := NewTurnExpiryService(repository.NewMessagingRepository(b.db))
	if _, closed, err := expiry.ExpireDue(ctx); err != nil || closed != 0 {
		t.Fatalf("the default 24 h window keeps a 2 h idle turn open: %d %v", closed, err)
	}
	if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, bot.ID, types.AgentInput{Name: bot.Name, TeamID: bot.TeamID, Enabled: true, ReviewRequired: true,
		InactivityMinutes: 60, Default: true}); err != nil {
		t.Fatal(err)
	}
	if _, closed, err := expiry.ExpireDue(ctx); err != nil || closed != 1 {
		t.Fatalf("a 1 h window closes a 2 h idle turn: %d %v", closed, err)
	}
	if after := b.turnOf(t, message.ThreadID); after.ID == turn.ID && after.Lifecycle != types.TurnClosed {
		t.Fatalf("turn must be closed: %+v", after)
	}
}
