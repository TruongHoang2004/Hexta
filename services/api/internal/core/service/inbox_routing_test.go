package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// newTurnHandling is the pre-P4 decision the P0 characterization test pins (TestCharacterizationNewTurnHandlingByReplyMode),
// re-expressed through the agent model: the reply mode becomes the default bot agent and inbox state the P2 sync
// writes (types.BotAgentStateFor), and that state is routed by routeNewTurn. The characterization test passing
// unchanged through this composition is the equivalence argument for P4's new-turn routing.
func newTurnHandling(turn *types.MessagingTurn, settings types.ReplySettings) {
	routeNewTurn(turn, routingForBotState(types.BotAgentStateFor(settings.Mode)))
}

// routingForBotState is the routing rule ThreadRouting reads for a default inbox whose bot agent has state.
func routingForBotState(state types.BotAgentState) types.InboxRouting {
	routing := types.InboxRouting{InboxID: "inbox", FallbackTeamID: "team", DefaultInbox: true}
	if state.FirstOnInbox && state.Status == types.AgentStatusActive {
		routing.BotAgentID, routing.ReviewPolicy = "bot", state.ReviewPolicy
	}
	return routing
}

func TestInboxRoutingMatchesReplyModeDecisions(t *testing.T) {
	for _, mode := range []string{"", types.ReplyModeOff, types.ReplyModeSuggest, types.ReplyModeAutoSend} {
		routing := routingForBotState(types.BotAgentStateFor(mode))
		settings := types.ReplySettings{Mode: mode}
		if routing.BotOn() != settings.BotOn() || routing.AutoSend() != (mode == types.ReplyModeAutoSend) {
			t.Fatalf("mode %q: routing %+v disagrees with the reply mode", mode, routing)
		}
		want := mode
		if want == "" {
			want = types.ReplyModeOff
		}
		if routing.ReplyMode() != want {
			t.Fatalf("mode %q: facade reads %q", mode, routing.ReplyMode())
		}
	}
	// An unknown review policy never auto-sends; an inbox without a bot is off whatever the policy.
	if (types.InboxRouting{BotAgentID: "bot", ReviewPolicy: "later"}).AutoSend() || (types.InboxRouting{ReviewPolicy: types.ReviewPolicyNone}).AutoSend() {
		t.Fatal("auto send needs an active bot with review policy none")
	}
	for _, tc := range []struct {
		bot, review bool
		mode        string
	}{{false, true, types.ReplyModeOff}, {false, false, types.ReplyModeOff}, {true, true, types.ReplyModeSuggest}, {true, false, types.ReplyModeAutoSend}} {
		if got := types.ReplyModeFor(tc.bot, tc.review); got != tc.mode {
			t.Fatalf("bot=%v review=%v: %q, want %q", tc.bot, tc.review, got, tc.mode)
		}
	}
}

func threadRouting(t *testing.T, b botFixture, thread string) types.InboxRouting {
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

// TestInboxRoutingResolvesThreadInbox pins the routing resolution for channel threads (connection in the default
// inbox), simulator threads (no connection: the default inbox) and each bot state, and that the new turn on both
// ingress paths follows it.
func TestInboxRoutingResolvesThreadInbox(t *testing.T) {
	cases := []struct {
		name, mode, state string
		bot, autoSend     bool
	}{
		{"bot disabled", types.ReplyModeOff, "WAITING_STAFF", false, false},
		{"bot active review required", types.ReplyModeSuggest, "BOT_ACTIVE", true, false},
		{"bot active no review", types.ReplyModeAutoSend, "BOT_ACTIVE", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, channels, _ := channelServiceFixture(t)
			b := botFixtureFrom(t, f)
			b.setMode(t, tc.mode)
			connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
			inbox := scanID(t, b, `SELECT id FROM inboxes WHERE tenant_id = ? AND is_default`, b.tenant)
			team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
			bot := scanID(t, b, `SELECT a.id FROM agents a JOIN bots bo ON bo.id = a.bot_id AND bo.is_default WHERE a.tenant_id = ?`, b.tenant)
			simulated := b.customer(t, "sim-1", "alo").ThreadID
			channel := receiveChannelEvent(t, f, connected[0], "psid-1", "alo").ID
			for path, thread := range map[string]string{"simulator": simulated, "channel": channel} {
				routing := threadRouting(t, b, thread)
				if routing.InboxID != inbox || !routing.DefaultInbox || routing.FallbackTeamID != team || routing.BotOn() != tc.bot || routing.AutoSend() != tc.autoSend {
					t.Fatalf("%s: unexpected routing %+v", path, routing)
				}
				if tc.bot && routing.BotAgentID != bot {
					t.Fatalf("%s: the bot agent takes the inbox: %+v", path, routing)
				}
				if turn := b.turnOf(t, thread); turn.HandlingState() != tc.state || turn.NeedsHumanReason != "" {
					t.Fatalf("%s: new turn %+v, want %s", path, turn, tc.state)
				}
			}
		})
	}
}

// TestInboxRoutingIsPerInbox shows that the rule is the thread's inbox, not a tenant flag: a connection moved to an
// inbox without a bot routes its new conversations to that inbox's team queue while simulator threads (default inbox)
// still go to the bot; a first agent that is a disabled bot routes to the team (fails closed); a tenant without an
// inbox has no bot.
func TestInboxRoutingIsPerInbox(t *testing.T) {
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeSuggest)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	queue := uuid.NewString()
	if err := b.db.Exec(`INSERT INTO inboxes (id, tenant_id, name, is_default, fallback_team_id, created_at, updated_at) VALUES (?, ?, 'Queue', false, ?, now(), now())`, queue, b.tenant, team).Error; err != nil {
		t.Fatal(err)
	}
	if err := b.db.Exec(`UPDATE inbox_connections SET inbox_id = ? WHERE tenant_id = ? AND connection_id = ?`, queue, b.tenant, connected[1].ID).Error; err != nil {
		t.Fatal(err)
	}
	inDefault := receiveChannelEvent(t, f, connected[0], "psid-a", "alo").ID
	inQueue := receiveChannelEvent(t, f, connected[1], "psid-b", "alo").ID
	simulated := b.customer(t, "sim-1", "alo").ThreadID
	if turn := b.turnOf(t, inDefault); turn.HandlingState() != "BOT_ACTIVE" || routingJobs(t, b, turn.ID) != 1 {
		t.Fatalf("the default inbox routes to the bot: %+v", turn)
	}
	if turn := b.turnOf(t, simulated); turn.HandlingState() != "BOT_ACTIVE" {
		t.Fatalf("simulator threads use the default inbox: %+v", turn)
	}
	if routing := threadRouting(t, b, inQueue); routing.InboxID != queue || routing.DefaultInbox || routing.BotOn() {
		t.Fatalf("the moved connection resolves to its inbox: %+v", routing)
	}
	if turn := b.turnOf(t, inQueue); turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != "" || routingJobs(t, b, turn.ID) != 0 {
		t.Fatalf("an inbox without a bot routes straight to its team queue: %+v", turn)
	}

	// First agent set but the bot agent disabled: no bot (Q5 default, fail closed).
	if err := b.db.Exec(`UPDATE agents SET status = ? WHERE tenant_id = ? AND type = ?`, types.AgentStatusDisabled, b.tenant, types.AgentTypeBot).Error; err != nil {
		t.Fatal(err)
	}
	if routing := threadRouting(t, b, inDefault); routing.BotOn() || routing.InboxID == "" {
		t.Fatalf("a disabled first agent does not take conversations: %+v", routing)
	}

	// A tenant with no agent model foundation has no inbox and therefore no bot.
	bare := salesTestFixture(t)
	routing, err := repository.NewMessagingRepository(bare.db).ThreadRouting(context.Background(), bare.tenant, uuid.NewString())
	if err != nil || routing != (types.InboxRouting{}) {
		t.Fatalf("no inbox must resolve to no bot: %+v %v", routing, err)
	}
}

// TestInboxBotOffHandsBotTurnToTeam: turning the bot off through the inbox endpoint is a routing rule change; the next
// customer message on a turn the bot still holds transfers it to the fallback team queue with reason bot_off, and a new
// conversation waits for staff.
func TestInboxBotOffHandsBotTurnToTeam(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	held := b.customer(t, "c1", "alo")
	if turn := b.turnOf(t, held.ThreadID); turn.HandlingState() != "BOT_ACTIVE" {
		t.Fatalf("suggest: the bot takes the conversation: %+v", turn)
	}
	inbox := scanID(t, b, `SELECT id FROM inboxes WHERE tenant_id = ? AND is_default`, b.tenant)
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	updated, err := b.settings.UpdateInbox(ctx, b.tenant, b.owner, inbox, types.InboxUpdate{BotEnabled: false, ReviewRequired: true, FallbackTeamID: team})
	if err != nil || updated.Routing.BotOn() || updated.Inbox.FirstAgentID != "" {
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
	if view, err := b.settings.Get(ctx, b.tenant, b.sale); err != nil || view.Mode != types.ReplyModeOff {
		t.Fatalf("the reply mode reads the inbox: %+v %v", view, err)
	}
}
