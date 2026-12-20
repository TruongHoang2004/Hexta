package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// newTurnHandling is the pre-P4 decision the P0 characterization test pins (TestCharacterizationNewTurnHandlingByReplyMode),
// re-expressed through agent routing (EPIC-013 R3): the former reply mode becomes the default agent (a team agent for
// off, the bot agent with or without review for suggest and auto_send), and that rule is routed by routeNewTurn. The
// characterization test passing unchanged through this composition is the equivalence argument for R3's routing.
func newTurnHandling(turn *types.MessagingTurn, settings types.ReplySettings) {
	routeNewTurn(turn, routingForMode(settings.Mode))
}

// routingForMode is the routing rule ThreadRouting reads for the default agent setMode leaves for a former mode.
func routingForMode(mode string) types.AgentRouting {
	switch mode {
	case types.ReplyModeSuggest:
		return types.AgentRouting{AgentID: "bot", AgentType: types.AgentTypeBot, TeamID: "team", Default: true, BotAgentID: "bot", BotKind: types.BotKindAI, ReviewPolicy: types.ReviewPolicyRequired}
	case types.ReplyModeAutoSend:
		return types.AgentRouting{AgentID: "bot", AgentType: types.AgentTypeBot, TeamID: "team", Default: true, BotAgentID: "bot", BotKind: types.BotKindAI, ReviewPolicy: types.ReviewPolicyNone}
	default:
		return types.AgentRouting{AgentID: "team-agent", AgentType: types.AgentTypeTeam, TeamID: "team", Default: true}
	}
}

// The plan's R3 exit: a bot agent with review, a bot agent without review, a disabled bot agent and a team agent
// decide new turns as the former suggest, auto_send, off and "no bot".
func TestAgentRoutingMatchesReplyModeDecisions(t *testing.T) {
	for _, mode := range []string{"", types.ReplyModeOff, types.ReplyModeSuggest, types.ReplyModeAutoSend} {
		routing := routingForMode(mode)
		settings := types.ReplySettings{Mode: mode}
		if routing.BotOn() != settings.BotOn() || routing.AutoSend() != (mode == types.ReplyModeAutoSend) {
			t.Fatalf("mode %q: routing %+v disagrees with the reply mode", mode, routing)
		}
	}
	// An unknown review policy never auto-sends; an agent without an active bot is off whatever the policy.
	if (types.AgentRouting{BotAgentID: "bot", ReviewPolicy: "later"}).AutoSend() || (types.AgentRouting{ReviewPolicy: types.ReviewPolicyNone}).AutoSend() {
		t.Fatal("auto send needs an active bot with review policy none")
	}
}

func threadRouting(t *testing.T, b botFixture, thread string) types.AgentRouting {
	t.Helper()
	routing, err := repository.NewMessagingRepository(b.db).ThreadRouting(context.Background(), b.tenant, thread)
	if err != nil {
		t.Fatal(err)
	}
	return routing
}

func scanID(t *testing.T, b botFixture, query string, args ...any) string {
	t.Helper()
	var id string
	if err := b.db.Raw(query, args...).Scan(&id).Error; err != nil {
		t.Fatal(err)
	}
	return id
}

// TestAgentRoutingResolvesThreadAgent pins the routing resolution for channel threads (a connection routed to the
// default agent) and simulator threads (no connection: the default agent) for each agent state, and that the new turn
// on both ingress paths follows it.
func TestAgentRoutingResolvesThreadAgent(t *testing.T) {
	cases := []struct {
		name, mode, state string
		bot, autoSend     bool
	}{
		{"team agent", types.ReplyModeOff, "WAITING_STAFF", false, false},
		{"bot agent review required", types.ReplyModeSuggest, "BOT_ACTIVE", true, false},
		{"bot agent no review", types.ReplyModeAutoSend, "BOT_ACTIVE", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, channels, _ := channelServiceFixture(t)
			b := botFixtureFrom(t, f)
			b.setMode(t, tc.mode)
			connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
			bot, teamAgent := b.tenantAgents(t)
			team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
			want := teamAgent.ID
			if tc.bot {
				want = bot.ID
			}
			simulated := b.customer(t, "sim-1", "alo").ThreadID
			channel := receiveChannelEvent(t, f, connected[0], "psid-1", "alo").ID
			for path, thread := range map[string]string{"simulator": simulated, "channel": channel} {
				routing := threadRouting(t, b, thread)
				if routing.AgentID != want || !routing.Default || routing.TeamID != team || routing.BotOn() != tc.bot || routing.AutoSend() != tc.autoSend {
					t.Fatalf("%s: unexpected routing %+v", path, routing)
				}
				if tc.bot && routing.BotAgentID != bot.ID {
					t.Fatalf("%s: the bot agent takes the conversation: %+v", path, routing)
				}
				if turn := b.turnOf(t, thread); turn.HandlingState() != tc.state || turn.NeedsHumanReason != "" {
					t.Fatalf("%s: new turn %+v, want %s", path, turn, tc.state)
				}
				if turn := b.turnOf(t, thread); !tc.bot && (turn.TeamID == nil || *turn.TeamID != team) {
					t.Fatalf("%s: a queued turn belongs to the agent's team: %+v", path, turn)
				}
			}
		})
	}
}

// TestAgentRoutingIsPerConnection shows that the rule is the thread's connection agent, not a tenant flag: a
// connection pointed at a team agent of another team routes its new conversations to that team's queue while
// simulator threads (default agent) still go to the bot; a disabled bot agent routes to its team (fails closed); a
// tenant without an agent model foundation has no bot.
func TestAgentRoutingIsPerConnection(t *testing.T) {
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeSuggest)
	ctx := context.Background()
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	memberAgent(t, b, b.sale)
	support, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Support", MemberIDs: []string{b.sale}})
	if err != nil {
		t.Fatal(err)
	}
	queue, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindTeam, Name: "Support desk", TeamID: support.ID})
	if err != nil || queue.Type != types.AgentTypeTeam || queue.Kind != types.AgentKindTeam || queue.TeamID != support.ID || queue.InactivityMinutes != types.InactivityDefault {
		t.Fatalf("create team agent: %+v %v", queue, err)
	}
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: queue.ID}); err != nil {
		t.Fatal(err)
	}
	inDefault := receiveChannelEvent(t, f, connected[0], "psid-a", "alo").ID
	inQueue := receiveChannelEvent(t, f, connected[1], "psid-b", "alo").ID
	simulated := b.customer(t, "sim-1", "alo").ThreadID
	if turn := b.turnOf(t, inDefault); turn.HandlingState() != "BOT_ACTIVE" || routingJobs(t, b, turn.ID) != 1 {
		t.Fatalf("the default agent's bot takes the conversation: %+v", turn)
	}
	if turn := b.turnOf(t, simulated); turn.HandlingState() != "BOT_ACTIVE" {
		t.Fatalf("simulator threads use the default agent: %+v", turn)
	}
	if routing := threadRouting(t, b, inQueue); routing.AgentID != queue.ID || routing.Default || routing.BotOn() || routing.TeamID != support.ID {
		t.Fatalf("the connection resolves to its agent: %+v", routing)
	}
	if turn := b.turnOf(t, inQueue); turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != "" || routingJobs(t, b, turn.ID) != 0 ||
		turn.TeamID == nil || *turn.TeamID != support.ID {
		t.Fatalf("a team agent routes straight to its team queue: %+v", turn)
	}

	// The bot agent disabled: no bot (fail closed to its team).
	if err := b.db.Exec(`UPDATE agents SET status = ? WHERE tenant_id = ? AND type = ?`, types.AgentStatusDisabled, b.tenant, types.AgentTypeBot).Error; err != nil {
		t.Fatal(err)
	}
	if routing := threadRouting(t, b, inDefault); routing.BotOn() || routing.AgentID == "" {
		t.Fatalf("a disabled bot agent does not take conversations: %+v", routing)
	}

	// A tenant with no agent model foundation has no agent and therefore no bot.
	bare := salesTestFixture(t)
	routing, err := repository.NewMessagingRepository(bare.db).ThreadRouting(context.Background(), bare.tenant, uuid.NewString())
	if err != nil || routing != (types.AgentRouting{}) {
		t.Fatalf("no agent must resolve to no bot: %+v %v", routing, err)
	}
}

// TestBotAgentOffHandsBotTurnToTeam: disabling the bot agent is a routing rule change; the next customer message on a
// turn the bot still holds transfers it to the agent's team queue with reason bot_off, and a new conversation waits
// for staff.
func TestBotAgentOffHandsBotTurnToTeam(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	held := b.customer(t, "c1", "alo")
	if turn := b.turnOf(t, held.ThreadID); turn.HandlingState() != "BOT_ACTIVE" {
		t.Fatalf("suggest: the bot takes the conversation: %+v", turn)
	}
	bot, _ := b.tenantAgents(t)
	updated, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, bot.ID, types.AgentInput{Name: bot.Name, TeamID: bot.TeamID, Enabled: false, ReviewRequired: true, Default: true})
	if err != nil || updated.Status != types.AgentStatusDisabled || !updated.Default {
		t.Fatalf("the bot must be off: %+v %v", updated, err)
	}
	b.customer(t, "c1", "còn đó không")
	if turn := b.turnOf(t, held.ThreadID); turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != types.HandoffReasonBotOff || turn.ControlGeneration != 2 {
		t.Fatalf("the bot turn must go to the team queue with bot_off: %+v", turn)
	}
	fresh := b.customer(t, "c2", "alo")
	if turn := b.turnOf(t, fresh.ThreadID); turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != "" {
		t.Fatalf("a new conversation waits for staff: %+v", turn)
	}
}
