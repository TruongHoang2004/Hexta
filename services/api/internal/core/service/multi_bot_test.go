//go:build w7c

package service

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Several bot agents, one per connection (EPIC-013, design sections 3 and 4.3): each connection's conversations go to
// threads of its own agent, a thread never changes agent (D11), and changing a connection's agent moves the customer's
// next conversation to a thread of the new agent (D13) while the old thread keeps its history.

func TestMultipleBotsAnswerPerConnection(t *testing.T) {
	ctx := context.Background()
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setAgent(t, setupBotReview)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	team := b.defaultTeam(t)
	defaultBot, _ := b.tenantAgents(t)

	// Owner only, validated input.
	if _, err := b.settings.CreateAgent(ctx, b.tenant, b.sale, types.AgentInput{Kind: types.AgentKindBot, Name: "Shop 2", TeamID: team, Enabled: true}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a member may not create agents: %v", err)
	}
	for name, input := range map[string]types.AgentInput{
		"no name":          {Kind: types.AgentKindBot, TeamID: team},
		"script kind":      {Kind: "script", Name: "x", TeamID: team},
		"person kind":      {Kind: "person", Name: "x", TeamID: team},
		"no team":          {Kind: types.AgentKindBot, Name: "x"},
		"unknown team":     {Kind: types.AgentKindTeam, Name: "x", TeamID: uuid.NewString()},
		"window too short": {Kind: types.AgentKindBot, Name: "x", TeamID: team, InactivityMinutes: 30},
		"window too long":  {Kind: types.AgentKindBot, Name: "x", TeamID: team, InactivityMinutes: types.InactivityMax + 1},
	} {
		if _, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, input); err == nil || err.GetHttpStatus() != 400 {
			t.Fatalf("%s: %v", name, err)
		}
	}
	otherTeam := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.other)
	if _, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindBot, Name: "x", TeamID: otherTeam}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("another tenant's team is not a fallback team: %v", err)
	}
	second, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindBot, Name: " Shop 2 bot ", TeamID: team, Enabled: true,
		ReviewRequired: true, InactivityMinutes: 120})
	if err != nil || second.Name != "Shop 2 bot" || second.Default || second.Status != types.AgentStatusActive || second.ReviewPolicy != types.ReviewPolicyRequired ||
		second.InactivityMinutes != 120 || second.Kind != types.AgentKindBot || second.BotID == "" || second.TeamID != team || len(second.ConnectionIDs) != 0 {
		t.Fatalf("create bot agent: %+v %v", second, err)
	}
	// Every agent is a bot agent or a team agent (D4); there are no member rows.
	var kinds []string
	if err := b.db.Raw(`SELECT DISTINCT kind FROM agents WHERE tenant_id = ? ORDER BY kind`, b.tenant).Scan(&kinds).Error; err != nil {
		t.Fatal(err)
	}
	if len(kinds) != 2 || kinds[0] != types.AgentKindBot || kinds[1] != types.AgentKindTeam {
		t.Fatalf("unexpected agent kinds: %v", kinds)
	}
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, uuid.NewString(), types.ConnectionAgentInput{AgentID: second.ID}); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("unknown connection: %v", err)
	}
	otherAgent := scanID(t, b, `SELECT id FROM agents WHERE tenant_id = ? AND is_default`, b.other)
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: otherAgent}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("another tenant's agent cannot take a connection: %v", err)
	}
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.sale, connected[1].ID, types.ConnectionAgentInput{AgentID: second.ID}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a member may not route a connection: %v", err)
	}
	if moved, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: second.ID}); err != nil || moved.ID != second.ID {
		t.Fatalf("set connection agent: %+v %v", moved, err)
	}

	// Each channel is answered by its connection's bot agent, on a thread of that agent.
	onA := receiveChannelEvent(t, f, connected[0], "psid-a", "alo")
	onB := receiveChannelEvent(t, f, connected[1], "psid-b", "alo")
	if onA.AgentID != defaultBot.ID || onB.AgentID != second.ID {
		t.Fatalf("each thread belongs to its connection's agent: %s %s", onA.AgentID, onB.AgentID)
	}
	if turnA, turnB := b.turnOf(t, onA.ID), b.turnOf(t, onB.ID); !turnA.BotSession() || !turnB.BotSession() {
		t.Fatalf("both connections have an active bot: %+v %+v", turnA, turnB)
	}
	if routing := threadRouting(t, b, onB.ID); routing.AgentID != second.ID || routing.BotAgentID != second.ID || routing.AgentKind != types.AgentKindBot || routing.InactivityMinutes != 120 || routing.Default {
		t.Fatalf("the second channel is routed by its agent: %+v", routing)
	}
	if routingJobs(t, b, b.turnOf(t, onA.ID).ID) != 1 || routingJobs(t, b, b.turnOf(t, onB.ID).ID) != 1 {
		t.Fatal("each customer message is work for the bot of its own thread")
	}
	bots, err := NewAgentService(repository.NewAgentRepository(b.db)).Bots(ctx, b.tenant, b.sale)
	if err != nil || len(bots) != 2 || !bots[0].Default || bots[1].AgentID != second.ID {
		t.Fatalf("bot list: %+v %v", bots, err)
	}
	agents, err := NewAgentService(repository.NewAgentRepository(b.db)).Agents(ctx, b.tenant, b.sale)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range agents {
		want := []string{}
		switch value.ID {
		case defaultBot.ID:
			want = []string{connected[0].ID}
		case second.ID:
			want = []string{connected[1].ID}
		}
		if len(value.ConnectionIDs) != len(want) || (len(want) == 1 && value.ConnectionIDs[0] != want[0]) {
			t.Fatalf("agent %s (%s) lists connections %v", value.Name, value.Kind, value.ConnectionIDs)
		}
	}

	// Changing the connection's agent touches no conversation by itself (D11).
	sessionB := b.turnOf(t, onB.ID)
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: defaultBot.ID}); err != nil {
		t.Fatal(err)
	}
	if now := b.turnOf(t, onB.ID); now.ID != sessionB.ID || now.Version != sessionB.Version || !now.BotSession() {
		t.Fatalf("a settings change must not touch the conversation: %+v", now)
	}
	// The customer's next message closes the old agent's bot session (rerouted) and continues on a thread of the new
	// agent; the old thread keeps its history (D13, design 4.3 rule 3).
	moved := receiveChannelEvent(t, f, connected[1], "psid-b", "còn không")
	if moved.ID == onB.ID || moved.AgentID != defaultBot.ID || moved.State != types.ThreadBot {
		t.Fatalf("the next message goes to the new agent's thread: %+v", moved)
	}
	if old := loadTurn(t, b.db, b.tenant, sessionB.ID); old.Lifecycle != types.TurnClosed || old.CloseCause != types.TurnCloseRerouted {
		t.Fatalf("the old bot session closes as rerouted: %+v", old)
	}
	b.requireThread(t, "rerouted", onB.ID, types.ThreadIdle, "")
	if auditCount(t, b.db, b.tenant, sessionB.ID, "messaging.rerouted") != 1 || len(b.detail(t, onB.ID).Messages) != 1 || len(b.detail(t, moved.ID).Messages) != 1 {
		t.Fatal("the reroute is audited once and each thread keeps its own messages")
	}

	// A disabled bot agent takes nothing: back on the second agent's connection, the customer's next message leaves the
	// running bot session of the default bot (rerouted) and returns to the second agent's thread, which waits (bot_off).
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: second.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, second.ID, types.AgentInput{Name: second.Name, TeamID: team, Enabled: false, ReviewRequired: true,
		InactivityMinutes: 120}); err != nil {
		t.Fatal(err)
	}
	back := receiveChannelEvent(t, f, connected[1], "psid-b", "alo lần nữa")
	if back.ID != onB.ID {
		t.Fatalf("the customer returns to the second agent's thread (D13): %+v", back)
	}
	b.requireThread(t, "disabled bot", onB.ID, types.ThreadWaiting, types.HandoffReasonBotOff)
	b.requireThread(t, "rerouted again", moved.ID, types.ThreadIdle, "")
	// The default agent did not change.
	if routing := threadRouting(t, b, onA.ID); !routing.Default || routing.BotAgentID != defaultBot.ID {
		t.Fatalf("default agent: %+v", routing)
	}
}

// The session inactivity window is the agent's (E5): a bot session of an agent with a 1 h window expires after 1 h,
// one of the default 24 h window does not; another agent's window does not apply.
func TestAgentInactivityWindowExpiry(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	bot, _ := b.tenantAgents(t)
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	backdate(t, b.db, b.tenant, turn.ID, 2*time.Hour)
	if closed := expireOnce(t, b.db); closed != 0 {
		t.Fatalf("the default 24 h window keeps a 2 h idle session open: %d", closed)
	}
	// A short window on another agent does not apply to this thread.
	if _, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindTeam, Name: "Quick", TeamID: bot.TeamID, InactivityMinutes: 60}); err != nil {
		t.Fatal(err)
	}
	if closed := expireOnce(t, b.db); closed != 0 {
		t.Fatalf("another agent's window applied: %d", closed)
	}
	if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, bot.ID, types.AgentInput{Name: bot.Name, TeamID: bot.TeamID, Enabled: true, ReviewRequired: true,
		InactivityMinutes: 60, Default: true}); err != nil {
		t.Fatal(err)
	}
	if closed := expireOnce(t, b.db); closed != 1 {
		t.Fatalf("a 1 h window closes a 2 h idle session: %d", closed)
	}
	if after := loadTurn(t, b.db, b.tenant, turn.ID); after.Lifecycle != types.TurnClosed || after.CloseCause != types.TurnCloseExpired {
		t.Fatalf("session must be closed: %+v", after)
	}
}
