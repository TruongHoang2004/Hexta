package service

// Turn assignment dual write (agent conversation migration P3): every write path of a turn's control fields also
// writes assignee_agent_id, team_id and inbox_id, and the read-only checker (repository.TurnAssignmentRepository,
// cmd/turn-assignment-check) finds no mismatch after each one. Behavior itself is pinned by the P0
// characterization tests, which stay unchanged.

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
)

// agentFoundationFixture is salesTestFixture with tenants and members created through the repository paths that
// keep the agent model in sync (default bot agent, Sales team, inbox and one human agent per member).
func agentFoundationFixture(t *testing.T) salesFixture {
	t.Helper()
	ctx := context.Background()
	db := testutil.Database(t)
	f := salesFixture{db: db, service: NewSalesService(repository.NewSalesRepository(db)), tenant: uuid.NewString(), other: uuid.NewString(), owner: "owner", sale: "sale", peer: "peer"}
	tenants := repository.NewTenantDBRepository(db)
	for _, id := range []string{f.tenant, f.other} {
		if _, err := tenants.CreateTenant(ctx, &model.Tenant{ID: id, Name: id, Slug: id, OwnerID: f.owner, Status: model.TenantStatusActive}, f.owner); err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range []string{f.sale, f.peer} {
		if _, err := tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: f.tenant, UserID: user, Role: model.RoleMember}); err != nil {
			t.Fatal(err)
		}
	}
	testutil.RequireAgentFoundation(t, db)
	return f
}

type assignmentRefs struct {
	bot, team, inbox string
	agents           map[string]string // member -> human agent
}

func loadAssignmentRefs(t *testing.T, b botFixture) assignmentRefs {
	t.Helper()
	refs := assignmentRefs{agents: map[string]string{}}
	if err := b.db.Raw(`SELECT a.id FROM agents a JOIN bots bo ON bo.tenant_id = a.tenant_id AND bo.id = a.bot_id AND bo.is_default WHERE a.tenant_id = ?`, b.tenant).Scan(&refs.bot).Error; err != nil {
		t.Fatal(err)
	}
	if err := b.db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant).Scan(&refs.team).Error; err != nil {
		t.Fatal(err)
	}
	// refs.inbox stays empty: the dual write no longer stores an inbox (EPIC-013 R3), so every turn's inbox_id is NULL.
	var rows []struct{ MemberID, ID string }
	if err := b.db.Raw(`SELECT member_id, id FROM agents WHERE tenant_id = ? AND type = 'human'`, b.tenant).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		refs.agents[row.MemberID] = row.ID
	}
	if refs.bot == "" || refs.team == "" || len(refs.agents) != 3 {
		t.Fatalf("setup: incomplete agent foundation %+v", refs)
	}
	return refs
}

// requireAssignment checks one turn's stored agent-model assignment ("" = NULL) and that the checker finds every turn
// of the tenant consistent.
func requireAssignment(t *testing.T, b botFixture, step, turn, agent, team, inbox string) {
	t.Helper()
	var row struct{ Agent, Team, Inbox string }
	if err := b.db.Raw(`SELECT COALESCE(assignee_agent_id::text, '') AS agent, COALESCE(team_id::text, '') AS team, COALESCE(inbox_id::text, '') AS inbox
		FROM messaging_turns WHERE tenant_id = ? AND id = ?`, b.tenant, turn).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Agent != agent || row.Team != team || row.Inbox != inbox {
		t.Fatalf("%s: stored assignment %+v, want agent=%q team=%q inbox=%q", step, row, agent, team, inbox)
	}
	report := checkAssignments(t, b, b.tenant)
	if report.Mismatched != 0 || report.Unresolved != 0 {
		t.Fatalf("%s: checker found inconsistent turns: %+v", step, report)
	}
}

func checkAssignments(t *testing.T, b botFixture, tenant string) types.TurnAssignmentReport {
	t.Helper()
	report, err := repository.NewTurnAssignmentRepository(b.db).TurnAssignmentCheck(context.Background(), tenant, 10)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestTurnAssignmentDualWriteOnEveryWritePath(t *testing.T) {
	ctx := context.Background()
	f := agentFoundationFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeSuggest)
	refs := loadAssignmentRefs(t, b)
	cmd := func(actor, action string, turn types.MessagingTurn, assignee *string) types.MessagingTurn {
		t.Helper()
		next, err := b.messaging.Command(ctx, b.tenant, actor, turn.ID, action, types.MessagingCommand{ExpectedVersion: turn.Version, AssigneeID: assignee, Reason: "staff_handoff"})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return *next
	}

	// Simulator inbound, new turn with the bot on: the bot agent, no team, the default inbox (no connection).
	thread := b.customer(t, "c1", "alo").ThreadID
	turn := b.turnOf(t, thread)
	requireAssignment(t, b, "new simulator turn (bot on)", turn.ID, refs.bot, "", refs.inbox)

	// Router apply leaves a pending proposal (review_pending); discarding it saves the turn again.
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	b.route(t)
	turn = b.turnOf(t, thread)
	if !turn.ReviewPending {
		t.Fatal("setup: the router must leave a pending proposal")
	}
	requireAssignment(t, b, "router pending proposal", turn.ID, refs.bot, "", refs.inbox)
	proposal := b.detail(t, thread).Proposals[0].Proposal
	if _, err := b.messaging.DiscardProposal(ctx, b.tenant, b.sale, turn.ID, proposal.ID); err != nil {
		t.Fatal(err)
	}
	requireAssignment(t, b, "discard proposal", turn.ID, refs.bot, "", refs.inbox)

	// Claim, staff reply, assign, owner unassignment, resolve, handoff and return-to-bot.
	turn = cmd(b.sale, "claim", b.turnOf(t, thread), nil)
	requireAssignment(t, b, "claim", turn.ID, refs.agents[b.sale], refs.team, refs.inbox)
	if _, err := b.messaging.SendSimulation(ctx, b.tenant, b.sale, turn.ID, types.MessagingCommand{ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision, Body: "Dạ", RequestKey: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	requireAssignment(t, b, "staff reply", turn.ID, refs.agents[b.sale], refs.team, refs.inbox)
	turn = cmd(b.owner, "assign", b.turnOf(t, thread), &b.peer)
	requireAssignment(t, b, "assign", turn.ID, refs.agents[b.peer], refs.team, refs.inbox)
	turn = cmd(b.owner, "assign", turn, nil)
	if turn.HandlingState() != "WAITING_STAFF" || !turn.NeedsHuman {
		t.Fatalf("setup: owner unassignment %+v", turn)
	}
	requireAssignment(t, b, "owner unassignment", turn.ID, "", refs.team, refs.inbox)
	turn = cmd(b.sale, "claim", turn, nil)
	turn = cmd(b.sale, "resolve", turn, nil)
	if turn.NeedsHuman || turn.HandlingState() != "STAFF_ACTIVE" {
		t.Fatalf("setup: resolve %+v", turn)
	}
	requireAssignment(t, b, "resolve", turn.ID, refs.agents[b.sale], refs.team, refs.inbox)
	turn = cmd(b.sale, "handoff", turn, nil)
	requireAssignment(t, b, "handoff", turn.ID, "", refs.team, refs.inbox)
	turn = cmd(b.owner, "return-to-bot", turn, nil)
	requireAssignment(t, b, "return-to-bot", turn.ID, refs.bot, "", refs.inbox)

	// A customer message appended to the bot turn, then a manual close: the session keeps its last handler's agent.
	b.customer(t, "c1", "còn đó không")
	requireAssignment(t, b, "inbound append", turn.ID, refs.bot, "", refs.inbox)
	turn = b.turnOf(t, thread)
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.owner, turn.ID, types.SessionInput{ExpectedVersion: turn.Version, Outcome: "other"}); err != nil {
		t.Fatal(err)
	}
	requireAssignment(t, b, "manual close", turn.ID, refs.agents[b.sale], "", refs.inbox)
	// The next message on the thread opens a new bot turn; the closed one keeps its assignment.
	next := b.turnOf(t, b.customer(t, "c1", "alo lần nữa").ThreadID)
	if next.ID == turn.ID {
		t.Fatal("setup: a new turn must open after the close")
	}
	requireAssignment(t, b, "new turn after close", next.ID, refs.bot, "", refs.inbox)

	// Router handoff (bot handoff): waiting for staff in the Sales queue.
	b.ai.run = types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}
	handed := b.turnOf(t, b.customer(t, "c2", "cho gặp nhân viên").ThreadID)
	b.route(t)
	if got := b.turnOf(t, handed.ThreadID); got.HandlingState() != "WAITING_STAFF" {
		t.Fatalf("setup: router handoff %+v", got)
	}
	requireAssignment(t, b, "router handoff", handed.ID, "", refs.team, refs.inbox)

	// Sending a pending bot proposal as staff hands the turn to the sender.
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	sent := b.customer(t, "c3", "alo").ThreadID
	b.route(t)
	sentTurn := b.turnOf(t, sent)
	if _, err := b.messaging.SendProposal(ctx, b.tenant, b.sale, sentTurn.ID, b.detail(t, sent).Proposals[0].Proposal.ID, types.ProposalSendInput{ClientMessageID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	if got := b.turnOf(t, sent); got.HandlingState() != "STAFF_ACTIVE" || *got.AssigneeID != b.sale {
		t.Fatalf("setup: send proposal %+v", got)
	}
	requireAssignment(t, b, "send proposal", sentTurn.ID, refs.agents[b.sale], refs.team, refs.inbox)

	// Expiry closes an idle bot turn that never had a handler: no agent, no team.
	idle := b.turnOf(t, b.customer(t, "c4", "alo").ThreadID)
	intake := b.turnOf(t, b.customer(t, "c5", "alo").ThreadID)
	backdate(t, b.db, b.tenant, idle.ID, 25*time.Hour)
	if closed := expireOnce(t, b.db); closed != 1 {
		t.Fatalf("setup: expiry closed %d turns", closed)
	}
	requireAssignment(t, b, "expiry", idle.ID, "", "", refs.inbox)

	// Bot turned off: a customer message on a bot turn hands it to staff (botIntake, bot_off), and a new turn waits
	// for staff from the start.
	b.setMode(t, types.ReplyModeOff)
	b.customer(t, "c5", "còn đó không")
	if got := b.turnOf(t, intake.ThreadID); got.NeedsHumanReason != types.HandoffReasonBotOff {
		t.Fatalf("setup: bot_off intake %+v", got)
	}
	requireAssignment(t, b, "bot_off intake", intake.ID, "", refs.team, refs.inbox)
	off := b.turnOf(t, b.customer(t, "c6", "alo").ThreadID)
	requireAssignment(t, b, "new simulator turn (bot off)", off.ID, "", refs.team, refs.inbox)

	// Channel ingress: a queued turn takes the team of its connection's agent (EPIC-013 R3).
	channels := NewChannelService(repository.NewChannelRepository(b.db), &fakeConnector{pages: []types.ChannelPage{{PageID: "page-a", PageName: "Shop A"}}},
		ChannelSettings{AppID: "app", AllowedOrigins: []string{"http://localhost:3000"}})
	connected, _ := connectPages(t, channels, b.tenant, b.owner, "page-a")
	channelThread := receiveChannelEvent(t, f, connected[0], "psid-1", "alo").ID
	channelTurn := b.turnOf(t, channelThread)
	requireAssignment(t, b, "new channel turn", channelTurn.ID, "", refs.team, refs.inbox)
	// The connection moves to a team agent of another team behind the settings' back (no realignment): the checker
	// surfaces the turn's stale team, and the next write derives the new one.
	support, queue := uuid.NewString(), uuid.NewString()
	if err := b.db.Exec(`INSERT INTO teams (id, tenant_id, name, created_at, updated_at) VALUES (?, ?, 'Support', now(), now())`, support, b.tenant).Error; err != nil {
		t.Fatal(err)
	}
	if err := b.db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, status, review_policy, name, team_id, created_at, updated_at)
		VALUES (?, ?, 'team', 'team', 'active', 'none', 'Support', ?, now(), now())`, queue, b.tenant, support).Error; err != nil {
		t.Fatal(err)
	}
	if err := b.db.Exec(`UPDATE connection_agents SET agent_id = ? WHERE tenant_id = ? AND connection_id = ?`, queue, b.tenant, connected[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if report := checkAssignments(t, b, b.tenant); report.Mismatched != 1 || len(report.Samples) != 1 || report.Samples[0].TurnID != channelTurn.ID || !report.Samples[0].TeamMismatch {
		t.Fatalf("moving the connection must surface the turn's stale team: %+v", report)
	}
	receiveChannelEvent(t, f, connected[0], "psid-1", "còn đó không")
	requireAssignment(t, b, "channel inbound append", channelTurn.ID, "", support, refs.inbox)
	channelTurn = cmd(b.sale, "claim", b.turnOf(t, channelThread), nil)
	if _, err := b.messaging.SendChannel(ctx, b.tenant, b.sale, channelTurn.ID, types.ChannelSendInput{ClientMessageID: uuid.NewString(), Text: "Dạ", ExpectedVersion: channelTurn.Version, ContextRevision: channelTurn.ContextRevision}); err != nil {
		t.Fatal(err)
	}
	requireAssignment(t, b, "channel send", channelTurn.ID, refs.agents[b.sale], support, refs.inbox)

	report := checkAssignments(t, b, b.tenant)
	// The c2 routing pass also handed off the bot turn opened after the manual close (its job saw the same AI answer).
	if len(report.ByState) != 3 || report.ByState["closed"].Turns != 2 || report.ByState["WAITING_STAFF"].Turns != 4 || report.ByState["STAFF_ACTIVE"].Turns != 2 {
		t.Fatalf("unexpected turn census %+v", report.ByState)
	}
	if other := checkAssignments(t, b, b.other); other.Turns != 0 {
		t.Fatalf("the check is tenant-scoped: %+v", other)
	}
}

// A drifted row is reported as a mismatch, and an assignee without a human agent is written as NULL (the write
// still succeeds, so behavior is unchanged) and reported as unresolved.
func TestTurnAssignmentCheckerReportsDriftAndUnresolved(t *testing.T) {
	ctx := context.Background()
	f := agentFoundationFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeSuggest)
	refs := loadAssignmentRefs(t, b)
	turn := b.turnOf(t, b.customer(t, "c1", "alo").ThreadID)
	if err := b.db.Exec(`UPDATE messaging_turns SET assignee_agent_id = NULL WHERE tenant_id = ? AND id = ?`, b.tenant, turn.ID).Error; err != nil {
		t.Fatal(err)
	}
	report := checkAssignments(t, b, "")
	if report.Mismatched != 1 || report.ByState["BOT_ACTIVE"].AgentMismatch != 1 || len(report.Samples) != 1 || report.Samples[0].TurnID != turn.ID {
		t.Fatalf("drift not reported: %+v", report)
	}
	b.customer(t, "c1", "còn đó không")
	requireAssignment(t, b, "the next write repairs the drifted row", turn.ID, refs.bot, "", refs.inbox)

	// A member row without its agent (created outside the sync paths).
	if err := b.db.Create(&model.TenantMember{TenantID: b.tenant, UserID: "legacy", Role: model.RoleMember}).Error; err != nil {
		t.Fatal(err)
	}
	legacy := "legacy"
	turn = b.turnOf(t, turn.ThreadID)
	if _, err := b.messaging.Command(ctx, b.tenant, b.owner, turn.ID, "assign", types.MessagingCommand{ExpectedVersion: turn.Version, AssigneeID: &legacy}); err != nil {
		t.Fatal("the assignment write must not fail on a missing agent", err)
	}
	report = checkAssignments(t, b, b.tenant)
	if report.Mismatched != 0 || report.Unresolved != 1 || report.ByState["STAFF_ACTIVE"].Unresolved != 1 || !report.Samples[0].Unresolved {
		t.Fatalf("missing agent not reported as unresolved: %+v", report)
	}
}
