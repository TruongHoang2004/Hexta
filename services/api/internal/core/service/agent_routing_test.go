//go:build w7c

package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Where a customer message goes (EPIC-013 R4, design sections 4.2 and 4.3): a connection routes to its agent (the
// default agent without its own), a simulator thread to the default agent, and the agent decides how a new
// conversation starts: a bot session for an enabled bot agent, waiting for the team otherwise.

// The new conversation follows the thread's agent on both ingress paths, for each agent setup.
func TestAgentRoutingResolvesThreadAgent(t *testing.T) {
	cases := []struct {
		setup, state, reason string
		bot, autoSend        bool
	}{
		{setupTeam, types.ThreadWaiting, types.WaitingNewConversation, false, false},
		{setupBotOff, types.ThreadWaiting, types.HandoffReasonBotOff, false, false},
		{setupBotReview, types.ThreadBot, "", true, false},
		{setupBotAuto, types.ThreadBot, "", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.setup, func(t *testing.T) {
			f, channels, _ := channelServiceFixture(t)
			b := botFixtureFrom(t, f)
			b.setAgent(t, tc.setup)
			connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
			bot, teamAgent := b.tenantAgents(t)
			want := teamAgent.ID
			if tc.setup != setupTeam {
				want = bot.ID
			}
			simulated := b.customer(t, "sim-1", "alo").ThreadID
			channel := receiveChannelEvent(t, f, connected[0], "psid-1", "alo").ID
			for path, thread := range map[string]string{"simulator": simulated, "channel": channel} {
				routing := threadRouting(t, b, thread)
				if routing.AgentID != want || !routing.Default || routing.TeamID != b.defaultTeam(t) || routing.BotOn() != tc.bot || routing.AutoSend() != tc.autoSend {
					t.Fatalf("%s: unexpected routing %+v", path, routing)
				}
				if value := b.requireThread(t, path, thread, tc.state, tc.reason); value.AgentID != want {
					t.Fatalf("%s: the thread's agent is %s, want %s", path, value.AgentID, want)
				}
				conversation := b.detail(t, thread).Conversation
				if tc.bot != (conversation.Turn != nil) || (tc.bot && (!conversation.Turn.BotSession() || conversation.Turn.FirstSeq != 1)) {
					t.Fatalf("%s: a bot agent opens a bot session, any other waits without one: %+v", path, conversation.Turn)
				}
			}
		})
	}
}

// The rule is the thread's connection agent, not a tenant flag: a connection pointed at a team agent of another team
// waits for that team (only its members, or the owner, may take it: E8) while simulator threads still go to the
// default bot; a disabled bot agent routes to its team (fails closed); a tenant without agents has no bot.
func TestAgentRoutingIsPerConnection(t *testing.T) {
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setAgent(t, setupBotReview)
	ctx := context.Background()
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	support, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Support", MemberIDs: []string{b.sale}})
	if err != nil {
		t.Fatal(err)
	}
	queue, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindTeam, Name: "Support desk", TeamID: support.ID})
	if err != nil || queue.Kind != types.AgentKindTeam || queue.TeamID != support.ID || queue.InactivityMinutes != types.InactivityDefault || queue.BotID != "" {
		t.Fatalf("create team agent: %+v %v", queue, err)
	}
	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, connected[1].ID, types.ConnectionAgentInput{AgentID: queue.ID}); err != nil {
		t.Fatal(err)
	}
	inDefault := receiveChannelEvent(t, f, connected[0], "psid-a", "alo").ID
	inQueue := receiveChannelEvent(t, f, connected[1], "psid-b", "alo").ID
	simulated := b.customer(t, "sim-1", "alo").ThreadID
	if turn := b.turnOf(t, inDefault); !turn.BotSession() || routingJobs(t, b, turn.ID) != 1 {
		t.Fatalf("the default agent's bot takes the conversation: %+v", turn)
	}
	if turn := b.turnOf(t, simulated); !turn.BotSession() {
		t.Fatalf("simulator threads use the default agent: %+v", turn)
	}
	if routing := threadRouting(t, b, inQueue); routing.AgentID != queue.ID || routing.Default || routing.BotOn() || routing.BotAgent() || routing.TeamID != support.ID {
		t.Fatalf("the connection resolves to its agent: %+v", routing)
	}
	queued := b.requireThread(t, "team agent", inQueue, types.ThreadWaiting, types.WaitingNewConversation)
	if queued.AgentID != queue.ID || b.detail(t, inQueue).Conversation.Turn != nil {
		t.Fatalf("a team agent's conversation waits for its team without a session: %+v", queued)
	}
	// E8: a member outside the agent's team may read it but not take it; the team's member and the owner may.
	if _, err := b.messaging.ClaimThread(ctx, b.tenant, b.peer, inQueue, queued.Version); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a member outside the team may not take the conversation: %v", err)
	}
	if _, err := b.messaging.Detail(ctx, b.tenant, b.peer, inQueue, types.MessagingQuery{Limit: 5}); err != nil {
		t.Fatalf("every member may read it: %v", err)
	}
	b.claim(t, b.sale, inQueue)
	// A team agent's conversation has no bot to return to, even for the owner.
	if _, err := b.messaging.ReturnThreadToBot(ctx, b.tenant, b.owner, inQueue, b.thread(t, inQueue).Version); err == nil || err.GetHttpStatus() != 409 {
		t.Fatalf("a team agent's thread has no bot: %v", err)
	}

	// The bot agent disabled: no bot (fail closed to its team).
	if err := b.db.Exec(`UPDATE agents SET status = ? WHERE tenant_id = ? AND kind = ?`, types.AgentStatusDisabled, b.tenant, types.AgentKindBot).Error; err != nil {
		t.Fatal(err)
	}
	if routing := threadRouting(t, b, inDefault); routing.BotOn() || !routing.BotAgent() || routing.AgentID == "" {
		t.Fatalf("a disabled bot agent does not take conversations: %+v", routing)
	}

	// Another tenant's thread is not resolved in this tenant; a tenant without agents has no bot.
	if routing := threadRouting(t, b, inDefault); routing.AgentID == "" {
		t.Fatal("setup: the thread resolves in its own tenant")
	}
	if routing, err := repository.NewMessagingRepository(b.db).ThreadRouting(ctx, b.other, inDefault); err != nil || routing.BotOn() || routing.AgentID != "" {
		t.Fatalf("another tenant's thread must not resolve: %+v %v", routing, err)
	}
	bare := salesTestFixture(t)
	routing, err := repository.NewMessagingRepository(bare.db).ThreadRouting(ctx, bare.tenant, uuid.NewString())
	if err != nil || routing != (types.AgentRouting{}) {
		t.Fatalf("no agent must resolve to no bot: %+v %v", routing, err)
	}
}

// Disabling the bot agent is a routing rule change: the next customer message on a session the bot still holds closes
// it (handed_off, bot_off) and the thread waits for the agent's team; the message belongs to no session; a new
// conversation waits for the team with bot_off (design 4.2).
func TestBotAgentOffHandsBotTurnToTeam(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	held := b.customer(t, "c1", "alo")
	session := b.turnOf(t, held.ThreadID)
	if !session.BotSession() {
		t.Fatalf("the bot takes the conversation: %+v", session)
	}
	bot, _ := b.tenantAgents(t)
	updated, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, bot.ID, types.AgentInput{Name: bot.Name, TeamID: bot.TeamID, Enabled: false, ReviewRequired: true, Default: true})
	if err != nil || updated.Status != types.AgentStatusDisabled || !updated.Default {
		t.Fatalf("the bot must be off: %+v %v", updated, err)
	}
	// The settings change itself touches no conversation.
	if now := b.turnOf(t, held.ThreadID); now.Version != session.Version || !now.BotSession() {
		t.Fatalf("disabling the bot must not move a conversation by itself: %+v", now)
	}
	late := b.customer(t, "c1", "còn đó không")
	closed := loadTurn(t, b.db, b.tenant, session.ID)
	if closed.Lifecycle != types.TurnClosed || closed.CloseCause != types.TurnCloseHandedOff || closed.HandoffReason != types.HandoffReasonBotOff || closed.LastSeq == nil {
		t.Fatalf("the bot session must be handed to the team with bot_off: %+v", closed)
	}
	b.requireThread(t, "bot off", held.ThreadID, types.ThreadWaiting, types.HandoffReasonBotOff)
	if stored, err := b.messaging.Detail(ctx, b.tenant, b.sale, held.ThreadID, types.MessagingQuery{Limit: 5}); err != nil || stored.Messages[0].ID != late.ID || stored.Messages[0].ThreadSeq <= *closed.LastSeq {
		t.Fatal("the customer's message is kept outside the closed session", err)
	}
	if auditCount(t, b.db, b.tenant, session.ID, "messaging.handoff") != 1 {
		t.Fatal("the bot_off handover is audited")
	}
	if b.route(t) != 0 || len(b.ai.started) != 0 {
		t.Fatal("no bot work after the handover")
	}
	fresh := b.customer(t, "c2", "alo")
	b.requireThread(t, "new conversation", fresh.ThreadID, types.ThreadWaiting, types.HandoffReasonBotOff)
	if b.detail(t, fresh.ThreadID).Conversation.Turn != nil {
		t.Fatal("a new conversation of a disabled bot agent opens no session")
	}
}

// E2 and D13 (design 4.3): after a connection's agent changes, a customer a person is involved with (waiting for the
// team, or handled by a member) keeps writing to the old agent's thread; a running bot session of the old agent is
// closed (rerouted) at the customer's next message, which goes to the new agent's thread; and once the person's
// conversation ends, the customer's next conversation starts on the new agent's thread. Old threads keep their history.
func TestRoutingKeepsEngagedCustomersAfterTheConnectionAgentChanges(t *testing.T) {
	ctx := context.Background()
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setAgent(t, setupBotReview)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
	conn := connected[0]
	bot, teamAgent := b.tenantAgents(t)

	waiting := receiveChannelEvent(t, f, conn, "psid-wait", "alo")
	session := b.turnOf(t, waiting.ID)
	if _, err := b.messaging.BotHandoff(ctx, b.tenant, bot.ID, session.ID, session.Version, "customer_requested_staff"); err != nil {
		t.Fatal(err)
	}
	member := receiveChannelEvent(t, f, conn, "psid-member", "alo")
	held := b.claim(t, b.sale, member.ID)
	running := receiveChannelEvent(t, f, conn, "psid-bot", "alo")
	runningSession := b.turnOf(t, running.ID)

	if _, err := b.settings.SetConnectionAgent(ctx, b.tenant, b.owner, conn.ID, types.ConnectionAgentInput{AgentID: teamAgent.ID}); err != nil {
		t.Fatal(err)
	}
	threadsOf := func(psid string) int64 {
		var n int64
		b.db.Table("messaging_threads").Where("tenant_id = ? AND recipient_id = ?", b.tenant, psid).Count(&n)
		return n
	}

	// Waiting for the team: the message stays on the old agent's thread, which keeps waiting.
	if next := receiveChannelEvent(t, f, conn, "psid-wait", "còn đó không"); next.ID != waiting.ID || threadsOf("psid-wait") != 1 {
		t.Fatalf("a waiting customer must stay on their thread: %+v", next)
	}
	b.requireThread(t, "waiting kept", waiting.ID, types.ThreadWaiting, "customer_requested_staff")
	// Handled by a member: the message joins the member's session.
	if next := receiveChannelEvent(t, f, conn, "psid-member", "còn đó không"); next.ID != member.ID || threadsOf("psid-member") != 1 {
		t.Fatalf("a member's customer must stay on their thread: %+v", next)
	}
	if now := b.turnOf(t, member.ID); now.ID != held.Turn.ID || now.ContextRevision != held.Turn.ContextRevision+1 || !now.HandledBy(b.sale) {
		t.Fatalf("the message continues the member's session: %+v", now)
	}
	// A running bot session of the old agent is closed and the customer moves to the new agent's thread.
	moved := receiveChannelEvent(t, f, conn, "psid-bot", "còn đó không")
	if moved.ID == running.ID || moved.AgentID != teamAgent.ID || threadsOf("psid-bot") != 2 {
		t.Fatalf("the bot's customer moves to the new agent's thread: %+v", moved)
	}
	b.requireThread(t, "new agent's thread", moved.ID, types.ThreadWaiting, types.WaitingNewConversation)
	b.requireThread(t, "rerouted", running.ID, types.ThreadIdle, "")
	if old := loadTurn(t, b.db, b.tenant, runningSession.ID); old.CloseCause != types.TurnCloseRerouted || old.Lifecycle != types.TurnClosed {
		t.Fatalf("the old bot session closes as rerouted: %+v", old)
	}
	if len(b.detail(t, running.ID).Messages) != 1 || len(b.detail(t, moved.ID).Messages) != 1 {
		t.Fatal("each thread keeps only its own messages")
	}

	// The member closes the conversation: the customer's next conversation starts on the new agent's thread (D13).
	current := b.turnOf(t, member.ID)
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.sale, current.ID, types.SessionInput{ExpectedVersion: current.Version, Outcome: "consulted"}); err != nil {
		t.Fatal(err)
	}
	after := receiveChannelEvent(t, f, conn, "psid-member", "alo lần nữa")
	if after.ID == member.ID || after.AgentID != teamAgent.ID || threadsOf("psid-member") != 2 {
		t.Fatalf("the next conversation goes to the new agent: %+v", after)
	}
	b.requireThread(t, "old thread", member.ID, types.ThreadIdle, "")
	if len(b.detail(t, member.ID).Messages) != 2 {
		t.Fatal("the old thread keeps its history")
	}
	// At most one engaged thread per customer (design invariant 3).
	var engaged []struct {
		RecipientID string
		Count       int64
	}
	if err := b.db.Raw(`SELECT recipient_id, count(*) AS count FROM messaging_threads WHERE tenant_id = ? AND state <> 'idle' GROUP BY recipient_id HAVING count(*) > 1`, b.tenant).
		Scan(&engaged).Error; err != nil || len(engaged) != 0 {
		t.Fatalf("a customer has more than one engaged thread: %+v %v", engaged, err)
	}
}

// D14: a thread reads its team through its agent at action time, so changing a team agent's team applies to the
// agent's waiting conversations at once; and team membership counts only for current tenant members (design 4.6).
func TestTeamChangeAppliesToTheAgentsThreads(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupTeam)
	_, teamAgent := b.tenantAgents(t)
	sales, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Sales floor", MemberIDs: []string{b.sale}})
	if err != nil {
		t.Fatal(err)
	}
	support, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Support", MemberIDs: []string{b.peer}})
	if err != nil {
		t.Fatal(err)
	}
	setTeam := func(team string) {
		t.Helper()
		if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, teamAgent.ID, types.AgentInput{Name: teamAgent.Name, TeamID: team,
			InactivityMinutes: teamAgent.InactivityMinutes, Default: true}); err != nil {
			t.Fatal(err)
		}
	}
	setTeam(sales.ID)
	first := b.customer(t, "c1", "alo").ThreadID
	second := b.customer(t, "c2", "alo").ThreadID
	if _, err := b.messaging.ClaimThread(ctx, b.tenant, b.peer, first, b.thread(t, first).Version); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("the peer is not in the agent's team: %v", err)
	}
	// The owner moves the agent to the Support team: its waiting conversations are now for Support's members.
	setTeam(support.ID)
	if threadRouting(t, b, first).TeamID != support.ID {
		t.Fatal("the thread follows its agent's new team")
	}
	if _, err := b.messaging.ClaimThread(ctx, b.tenant, b.sale, first, b.thread(t, first).Version); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("the sale left the agent's team with the change: %v", err)
	}
	b.claim(t, b.peer, first)
	// Assignment follows the new team too, and the owner may always assign within it.
	if _, err := b.messaging.AssignThread(ctx, b.tenant, b.owner, second, types.ThreadAssignInput{ExpectedVersion: b.thread(t, second).Version, MemberID: b.sale}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("an assignee outside the agent's team is refused: %v", err)
	}
	b.assign(t, second, b.peer)
	// A member who left the tenant cannot act, whatever team rows remain.
	third := b.customer(t, "c3", "alo").ThreadID
	if err := b.db.Where("tenant_id = ? AND user_id = ?", b.tenant, b.peer).Delete(&model.TenantMember{}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := b.messaging.ClaimThread(ctx, b.tenant, b.peer, third, b.thread(t, third).Version); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a former member may not take a conversation: %v", err)
	}
	if _, err := b.messaging.AssignThread(ctx, b.tenant, b.owner, third, types.ThreadAssignInput{ExpectedVersion: b.thread(t, third).Version, MemberID: b.peer}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("a former member may not be assigned: %v", err)
	}
	b.requireThread(t, "untouched", third, types.ThreadWaiting, types.WaitingNewConversation)
}
