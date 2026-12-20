package service

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Multiple bots and per-inbox settings (agent conversation migration P7b, owner decisions Q4, Q5, Q7).

func storedAgent(t *testing.T, b botFixture, turn string) (agent, inbox string, version int64) {
	t.Helper()
	var row struct {
		Agent, Inbox *string
		Version      int64
	}
	if err := b.db.Raw(`SELECT assignee_agent_id::text AS agent, inbox_id::text AS inbox, version FROM messaging_turns WHERE id = ?`, turn).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Agent != nil {
		agent = *row.Agent
	}
	if row.Inbox != nil {
		inbox = *row.Inbox
	}
	return agent, inbox, row.Version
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

func TestMultipleBotsAnswerPerInbox(t *testing.T) {
	ctx := context.Background()
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeSuggest)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	defaultInbox := scanID(t, b, `SELECT id FROM inboxes WHERE tenant_id = ? AND is_default`, b.tenant)
	defaultBotAgent := scanID(t, b, `SELECT a.id FROM agents a JOIN bots bo ON bo.id = a.bot_id AND bo.is_default WHERE a.tenant_id = ?`, b.tenant)

	// Owner only, validated input.
	if _, err := b.settings.CreateBot(ctx, b.tenant, b.sale, types.BotInput{Name: "Shop 2", Brain: types.BotBrainAI, Enabled: true}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a member may not create bots: %v", err)
	}
	for name, input := range map[string]types.BotInput{"no name": {Brain: types.BotBrainAI}, "bad brain": {Name: "x", Brain: "llm"}} {
		if _, err := b.settings.CreateBot(ctx, b.tenant, b.owner, input); err == nil || err.GetHttpStatus() != 400 {
			t.Fatalf("%s: %v", name, err)
		}
	}
	second, err := b.settings.CreateBot(ctx, b.tenant, b.owner, types.BotInput{Name: " Shop 2 bot ", Brain: types.BotBrainScript, Enabled: true, ReviewRequired: true})
	if err != nil || second.Name != "Shop 2 bot" || second.Default || !second.Enabled || !second.ReviewRequired || len(second.InboxIDs) != 0 {
		t.Fatalf("create bot: %+v %v", second, err)
	}
	// Every agent is a bot of one kind (channel routing plan A1): the new bot is a script bot, the default bot an AI
	// bot and every member a person.
	if second.Kind != types.BotKindScript {
		t.Fatalf("a script brain is a script bot: %+v", second)
	}
	var kinds []struct{ Type, Kind string }
	if err := b.db.Raw(`SELECT type, kind FROM agents WHERE tenant_id = ? ORDER BY type, kind`, b.tenant).Scan(&kinds).Error; err != nil {
		t.Fatal(err)
	}
	for _, k := range kinds {
		if (k.Type == types.AgentTypeHuman) != (k.Kind == types.BotKindPerson) || !(k.Kind == types.BotKindPerson || k.Kind == types.BotKindAI || k.Kind == types.BotKindScript) {
			t.Fatalf("unexpected agent kinds: %+v", kinds)
		}
	}
	for name, input := range map[string]types.InboxInput{
		"window too short": {Name: "Shop 2", FallbackTeamID: team, InactivityMinutes: 30},
		"unknown bot":      {Name: "Shop 2", FallbackTeamID: team, BotID: uuid.NewString()},
		"no team":          {Name: "Shop 2"},
	} {
		if _, err := b.settings.CreateInbox(ctx, b.tenant, b.owner, input); err == nil || err.GetHttpStatus() != 400 {
			t.Fatalf("%s: %v", name, err)
		}
	}
	created, err := b.settings.CreateInbox(ctx, b.tenant, b.owner, types.InboxInput{Name: "Shop 2", BotID: second.ID, FallbackTeamID: team, InactivityMinutes: 120})
	if err != nil || created.Inbox.Default || created.Inbox.FirstAgentID != second.AgentID || created.Inbox.InactivityMinutes != 120 || len(created.Inbox.ConnectionIDs) != 0 {
		t.Fatalf("create inbox: %+v %v", created, err)
	}
	inbox2 := created.Inbox.ID
	if _, err := b.settings.MoveConnection(ctx, b.tenant, b.owner, inbox2, uuid.NewString()); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("unknown connection: %v", err)
	}
	moved, err := b.settings.MoveConnection(ctx, b.tenant, b.owner, inbox2, connected[1].ID)
	if err != nil || len(moved.Inbox.ConnectionIDs) != 1 || moved.Inbox.ConnectionIDs[0] != connected[1].ID {
		t.Fatalf("move connection: %+v %v", moved, err)
	}

	// Each channel is answered by its inbox's bot.
	onA := receiveChannelEvent(t, f, connected[0], "psid-a", "alo").ID
	onB := receiveChannelEvent(t, f, connected[1], "psid-b", "alo").ID
	// The routing rule carries the kind of the inbox's bot.
	for thread, kind := range map[string]string{onA: types.BotKindAI, onB: types.BotKindScript} {
		routing, err := repository.NewMessagingRepository(b.db).ThreadRouting(ctx, b.tenant, thread)
		if err != nil || routing.BotKind != kind || routing.BotAgentID == "" {
			t.Fatalf("thread %s: routing %+v (%v), want bot kind %s", thread, routing, err, kind)
		}
	}
	turnA, turnB := b.turnOf(t, onA), b.turnOf(t, onB)
	if turnA.HandlingState() != "BOT_ACTIVE" || turnB.HandlingState() != "BOT_ACTIVE" {
		t.Fatalf("both inboxes have an active bot: %+v %+v", turnA, turnB)
	}
	if routing := threadRouting(t, b, onB); routing.InboxID != inbox2 || routing.BotAgentID != second.AgentID || routing.InactivityMinutes != 120 {
		t.Fatalf("the second channel is routed by its inbox: %+v", routing)
	}
	if agent, inbox, _ := storedAgent(t, b, turnA.ID); agent != defaultBotAgent || inbox != defaultInbox {
		t.Fatalf("channel A belongs to the default bot: %s %s", agent, inbox)
	}
	if agent, inbox, _ := storedAgent(t, b, turnB.ID); agent != second.AgentID || inbox != inbox2 {
		t.Fatalf("channel B belongs to the second bot: %s %s", agent, inbox)
	}
	requireNoAssignmentMismatch(t, b, "two bots")
	bots, err := NewAgentService(repository.NewAgentRepository(b.db)).Bots(ctx, b.tenant, b.sale)
	if err != nil || len(bots) != 2 || !bots[0].Default || len(bots[0].InboxIDs) != 1 || bots[0].InboxIDs[0] != defaultInbox ||
		bots[1].ID != second.ID || len(bots[1].InboxIDs) != 1 || bots[1].InboxIDs[0] != inbox2 {
		t.Fatalf("bot list: %+v %v", bots, err)
	}

	// Changing the inbox's bot realigns its bot-handled turn without a version bump and reports the transfer.
	_, _, versionB := storedAgent(t, b, turnB.ID)
	defaultBot := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)
	if _, err := b.settings.UpdateInbox(ctx, b.tenant, b.owner, inbox2, types.InboxInput{Name: "Shop 2", BotID: defaultBot, FallbackTeamID: team, InactivityMinutes: 120}); err != nil {
		t.Fatal(err)
	}
	if agent, _, version := storedAgent(t, b, turnB.ID); agent != defaultBotAgent || version != versionB {
		t.Fatalf("realigned turn: %s v%d", agent, version)
	}
	if transferredEvents(t, b, turnB.ID) != 1 {
		t.Fatal("a realigned bot turn emits conversation.transferred")
	}
	requireNoAssignmentMismatch(t, b, "bot changed")

	// Moving channel A into the second inbox moves its turns there.
	if _, err := b.settings.MoveConnection(ctx, b.tenant, b.owner, inbox2, connected[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, inbox, _ := storedAgent(t, b, turnA.ID); inbox != inbox2 {
		t.Fatalf("moved connection: turn inbox %s", inbox)
	}
	requireNoAssignmentMismatch(t, b, "connection moved")

	// A disabled bot takes nothing: its inbox's bot turn is handed to staff by the next customer message.
	if _, err := b.settings.UpdateInbox(ctx, b.tenant, b.owner, inbox2, types.InboxInput{Name: "Shop 2", BotID: second.ID, FallbackTeamID: team, InactivityMinutes: 120}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, second.ID, types.BotInput{Name: "Shop 2 bot", Enabled: false, ReviewRequired: true}); err != nil {
		t.Fatal(err)
	}
	receiveChannelEvent(t, f, connected[1], "psid-b", "còn không")
	if turn := b.turnOf(t, onB); turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != types.HandoffReasonBotOff {
		t.Fatalf("disabled bot: %+v", turn)
	}
	requireNoAssignmentMismatch(t, b, "bot disabled")
	// The default inbox still has the default bot: the reply mode did not change.
	if view, err := b.settings.Get(ctx, b.tenant, b.owner); err != nil || view.Mode != types.ReplyModeSuggest {
		t.Fatalf("reply mode: %+v %v", view, err)
	}
}

// The reply mode stays a facade over the default inbox: naming another bot there, or no bot, changes the mode, its
// version and the auto_send_answers opt-in exactly like a reply-mode change; the reply-mode endpoint takes whichever
// bot off the default inbox.
func TestDefaultInboxBotDrivesReplyMode(t *testing.T) {
	ctx := context.Background()
	b, _ := actionsFixture(t, types.ReplyModeAutoSend)
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	inbox := scanID(t, b, `SELECT id FROM inboxes WHERE tenant_id = ? AND is_default`, b.tenant)
	before, err := b.settings.Get(ctx, b.tenant, b.owner)
	if err != nil || before.Mode != types.ReplyModeAutoSend {
		t.Fatal(before, err)
	}
	other, err := b.settings.CreateBot(ctx, b.tenant, b.owner, types.BotInput{Name: "Reviewer", Brain: types.BotBrainAI, Enabled: true, ReviewRequired: true})
	if err != nil {
		t.Fatal(err)
	}
	if after, err := b.settings.Get(ctx, b.tenant, b.owner); err != nil || after.Version != before.Version {
		t.Fatalf("a bot that serves no inbox does not change the mode: %+v %v", after, err)
	}
	if _, err := b.settings.UpdateInbox(ctx, b.tenant, b.owner, inbox, types.InboxInput{Name: "Default", BotID: other.ID, FallbackTeamID: team}); err != nil {
		t.Fatal(err)
	}
	if view, err := b.settings.Get(ctx, b.tenant, b.owner); err != nil || view.Mode != types.ReplyModeSuggest || view.Version != before.Version+1 {
		t.Fatalf("a reviewing bot on the default inbox is suggest: %+v %v", view, err)
	}
	view, err := b.settings.Update(ctx, b.tenant, b.owner, types.ReplySettingsUpdate{Mode: types.ReplyModeOff, ExpectedVersion: before.Version + 1})
	if err != nil || view.Mode != types.ReplyModeOff {
		t.Fatalf("off: %+v %v", view, err)
	}
	if first := scanID(t, b, `SELECT COALESCE(first_agent_id::text, '') FROM inboxes WHERE id = ?`, inbox); first != "" {
		t.Fatalf("reply mode off takes any bot off the default inbox: %q", first)
	}
	message := b.customer(t, "c1", "alo")
	if turn := b.turnOf(t, message.ThreadID); turn.HandlingState() != "WAITING_STAFF" {
		t.Fatalf("off: %+v", turn)
	}
}

// The turn inactivity window is the inbox's (Q7): a turn of an inbox with a 1 h window expires after 1 h, one of the
// default 24 h window does not.
func TestInboxInactivityWindowExpiry(t *testing.T) {
	ctx := context.Background()
	b, _ := actionsFixture(t, types.ReplyModeSuggest)
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	inbox := scanID(t, b, `SELECT id FROM inboxes WHERE tenant_id = ? AND is_default`, b.tenant)
	bot := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	if err := b.db.Exec(`UPDATE messaging_turns SET last_activity_at = ? WHERE id = ?`, time.Now().UTC().Add(-2*time.Hour), turn.ID).Error; err != nil {
		t.Fatal(err)
	}
	expiry := NewTurnExpiryService(repository.NewMessagingRepository(b.db))
	if _, closed, err := expiry.ExpireDue(ctx); err != nil || closed != 0 {
		t.Fatalf("the default 24 h window keeps a 2 h idle turn open: %d %v", closed, err)
	}
	if _, err := b.settings.UpdateInbox(ctx, b.tenant, b.owner, inbox, types.InboxInput{Name: "Default", BotID: bot, FallbackTeamID: team, InactivityMinutes: 60}); err != nil {
		t.Fatal(err)
	}
	if _, closed, err := expiry.ExpireDue(ctx); err != nil || closed != 1 {
		t.Fatalf("a 1 h window closes a 2 h idle turn: %d %v", closed, err)
	}
	if after := b.turnOf(t, message.ThreadID); after.ID == turn.ID && after.Lifecycle != types.TurnClosed {
		t.Fatalf("turn must be closed: %+v", after)
	}
}
