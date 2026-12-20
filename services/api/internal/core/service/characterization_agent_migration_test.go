package service

// Characterization tests for the agent-based conversation migration (EPIC-009, plan
// agentic-memory/plans/2026-12-03_agent-based-conversation-migration_plan.md, phase P0). They pin CURRENT behavior of
// the reply router, turn commands and expiry so phases P1–P8 can prove equivalence; they must stay green until P8
// re-expresses them as agent tests. A deliberate behavior change in a later phase updates the matching test in the
// same change and says so in its session note. Behaviors already pinned elsewhere are listed in the EPIC-009 P0
// session note instead of being duplicated here.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
)

// ---- Pure decision tables (no database) ----

func TestCharacterizationNewTurnHandlingByReplyMode(t *testing.T) {
	cases := []struct {
		mode, state string
		needsHuman  bool
	}{
		{types.ReplyModeOff, "WAITING_STAFF", true},
		{"", "WAITING_STAFF", true}, // no settings row: off is the default
		{types.ReplyModeSuggest, "BOT_ACTIVE", false},
		{types.ReplyModeAutoSend, "BOT_ACTIVE", false},
	}
	for _, tc := range cases {
		turn := types.MessagingTurn{Lifecycle: types.TurnOpen, ControlGeneration: 1}
		newTurnHandling(&turn, types.ReplySettings{Mode: tc.mode})
		if turn.HandlingState() != tc.state || turn.NeedsHuman != tc.needsHuman || turn.NeedsHumanReason != "" || turn.AssigneeID != nil || turn.ReviewPending || turn.ControlGeneration != 1 {
			t.Fatalf("mode %q: unexpected new turn %+v", tc.mode, turn)
		}
	}
}

func TestCharacterizationAutoSendGateMatrix(t *testing.T) {
	job := types.ReplyProposal{ID: uuid.NewString(), ControlGeneration: 3, ContextRevision: 5}
	versions := []types.ActiveScriptVersion{{VersionID: "v-ship", Content: types.ScriptContent{Answer: "Phí ship 30k ạ"}}}
	run := func(r types.AIRun) types.AIRun {
		r.ControlGeneration, r.ContextRevision = job.ControlGeneration, job.ContextRevision
		return r
	}
	cases := []struct {
		name          string
		candidate     types.ReplyCandidate
		route         string
		autoSend      bool
		handoffReason string
	}{
		{"trigger matched script", types.ReplyCandidate{Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: "v-ship", Text: "Phí ship 30k ạ"}, types.RouteScript, true, ""},
		{"ai selected active script", *aiCandidate(job, run(types.AIRun{Route: "script", ScriptID: "v-ship"}), versions), types.RouteScript, true, ""},
		{"ai selected unknown script", *aiCandidate(job, run(types.AIRun{Route: "script", ScriptID: "v-gone"}), versions), types.RouteHandoff, false, "insufficient_information"},
		{"static clarifying question", *aiCandidate(job, run(types.AIRun{Route: "clarify", Text: "Bạn hỏi mẫu nào ạ?"}), versions), types.RouteClarify, true, ""},
		{"clarify requires_review", *aiCandidate(job, run(types.AIRun{Route: "clarify", Text: "Bạn hỏi mẫu nào ạ?", RequiresReview: true}), versions), types.RouteClarify, true, ""},
		{"clarify generated kind", *aiCandidate(job, run(types.AIRun{Route: "clarify", Text: "Bạn hỏi mẫu nào ạ?", CandidateKind: "generated"}), versions), types.RouteClarify, true, ""},
		// Owner decision 2026-12-06: auto_send sends AI-written text too; the candidate still records RequiresReview.
		{"ai written answer", *aiCandidate(job, run(types.AIRun{Route: "generate", Text: "Dạ áo len còn ạ", RequiresReview: false, CandidateKind: "static"}), versions), types.RouteAnswer, true, ""},
		{"internal id in text", types.ReplyCandidate{Route: types.RouteAnswer, Source: types.SourceAI, Text: "x", Reason: ReasonInternalIDInText, RequiresReview: true}, types.RouteAnswer, false, ""},
		{"playbook review on an AI answer", types.ReplyCandidate{Route: types.RouteAnswer, Source: types.SourceAI, Text: "x", Reason: ReasonPlaybookReview, RequiresReview: true}, types.RouteAnswer, false, ""},
		{"playbook review on a script", types.ReplyCandidate{Route: types.RouteScript, Source: types.SourceScript, Text: "x", RequiresReview: true}, types.RouteScript, false, ""},
		{"simulated answer", types.ReplyCandidate{Route: types.RouteAnswer, Source: types.SourceAI, Text: "x", RequiresReview: true, Simulated: true}, types.RouteAnswer, false, ""},
		{"ai handoff", *aiCandidate(job, run(types.AIRun{Route: "human", HandoffReason: "business_review"}), versions), types.RouteHandoff, false, "business_review"},
		{"ai unknown route", *aiCandidate(job, run(types.AIRun{Route: "sell", Text: "x"}), versions), types.RouteHandoff, false, "insufficient_information"},
		{"ai empty clarify", *aiCandidate(job, run(types.AIRun{Route: "clarify", Text: "  "}), versions), types.RouteHandoff, false, "insufficient_information"},
		{"ai basis mismatch", *aiCandidate(job, types.AIRun{Route: "clarify", Text: "Bạn hỏi mẫu nào ạ?", ControlGeneration: 2, ContextRevision: 5}, versions), types.RouteHandoff, false, "ai_error"},
	}
	for _, tc := range cases {
		if tc.candidate.Route != tc.route || autoSendEligible(tc.candidate) != tc.autoSend || tc.candidate.HandoffReason != tc.handoffReason {
			t.Fatalf("%s: route=%q autoSend=%v handoff=%q, candidate %+v", tc.name, tc.route, tc.autoSend, tc.handoffReason, tc.candidate)
		}
		if tc.candidate.Route == types.RouteAnswer && !tc.candidate.RequiresReview {
			t.Fatalf("%s: AI-written text must require review", tc.name)
		}
	}
	// The AI may only propose these handoff categories; staff_handoff and bot_off stay Go-owned.
	want := map[string]bool{"customer_requested_staff": true, "insufficient_information": true, "ai_error": true, "business_review": true}
	if len(aiHandoffReasons) != len(want) {
		t.Fatalf("AI handoff reasons changed: %v", aiHandoffReasons)
	}
	for reason := range want {
		if !aiHandoffReasons[reason] {
			t.Fatalf("AI handoff reasons changed: %v", aiHandoffReasons)
		}
	}
}

func TestCharacterizationExpiryDueMatrix(t *testing.T) {
	now := time.Now().UTC()
	idle := now.Add(-types.TurnInactivityWindow - time.Minute)
	assignee := "sale"
	cases := []struct {
		name string
		turn types.MessagingTurn
		due  bool
	}{
		{"bot active idle", types.MessagingTurn{Lifecycle: types.TurnOpen, Control: "system", LastActivityAt: idle}, true},
		{"bot active recent", types.MessagingTurn{Lifecycle: types.TurnOpen, Control: "system", LastActivityAt: now.Add(-time.Hour)}, false},
		{"exactly at window", types.MessagingTurn{Lifecycle: types.TurnOpen, Control: "system", LastActivityAt: now.Add(-types.TurnInactivityWindow)}, true},
		{"bot review pending", types.MessagingTurn{Lifecycle: types.TurnOpen, Control: "system", ReviewPending: true, LastActivityAt: idle}, false},
		{"waiting staff", types.MessagingTurn{Lifecycle: types.TurnOpen, Control: "sales", NeedsHuman: true, LastActivityAt: idle}, false},
		{"staff active needs human", types.MessagingTurn{Lifecycle: types.TurnOpen, Control: "sales", AssigneeID: &assignee, NeedsHuman: true, LastActivityAt: idle}, false},
		{"staff active resolved", types.MessagingTurn{Lifecycle: types.TurnOpen, Control: "sales", AssigneeID: &assignee, LastActivityAt: idle}, true},
		{"already closed", types.MessagingTurn{Lifecycle: types.TurnClosed, Control: "system", LastActivityAt: idle}, false},
	}
	for _, tc := range cases {
		if got := tc.turn.ExpiryDue(now); got != tc.due {
			t.Fatalf("%s: ExpiryDue=%v, want %v", tc.name, got, tc.due)
		}
	}
}

// ---- Database-backed characterization (isolated Atlas databases via testutil) ----

// receiveChannelEvent consumes one live inbound event from a connected page; media-only when text is empty.
func receiveChannelEvent(t *testing.T, f salesFixture, conn types.ChannelConnection, psid, text string) types.MessagingThread {
	t.Helper()
	id := uuid.NewString()
	e := messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: conn.ID, ConnectionVersion: conn.Version, AccountID: conn.AccountID, ConversationKey: psid, MessageID: id, SourceIdentity: "message:" + id, Sender: psid, Recipient: conn.AccountID, Direction: "inbound", Text: text, SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
	if text == "" {
		e.UnsupportedMedia = []string{"sticker"}
	}
	if err := NewIngressService(repository.NewIngressRepository(f.db)).Consume(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	var row messagingmodel.Thread
	if err := f.db.Where("tenant_id = ? AND recipient_id = ?", f.tenant, psid).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	return types.MessagingThread{ID: row.ID}
}

// routingJobs counts the bot's open work on a turn (P9b): customer message events on the bot-held turn the bot worker
// has not handled yet, plus its waiting decisions (AI runs, ask-bot requests).
func routingJobs(t *testing.T, b botFixture, turn string) int {
	t.Helper()
	count := 0
	var rows []struct{ ID, Payload string }
	if err := b.db.Raw(`SELECT id, payload FROM conversation_outbox WHERE tenant_id = ? AND aggregate_id = ? AND event_type = ?`,
		b.tenant, turn, model.DomainEventAgentEvent).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		var e agent.AgentEvent
		if b.seen[row.ID] || json.Unmarshal([]byte(row.Payload), &e) != nil {
			continue
		}
		if e.EventType != agent.EventMessageCreated || e.Direction != agent.DirectionInbound || e.AssigneeAgentID == nil {
			continue
		}
		routing := threadRouting(t, b, e.ThreadID)
		if routing.BotOn() && routing.BotAgentID == *e.AssigneeAgentID {
			count++
		}
	}
	var waiting int64
	if err := b.db.Raw(`SELECT count(*) FROM bot_runtime_decisions WHERE tenant_id = ? AND turn_id = ? AND status = 'waiting'`, b.tenant, turn).Scan(&waiting).Error; err != nil {
		t.Fatal(err)
	}
	return count + int(waiting)
}

// New turns from the simulator and from channel ingress start under the same rule for each reply mode; a second
// customer message on the same turn keeps the handling state, bumps the context revision and is routed only while
// the bot handles the turn.
func TestCharacterizationNewTurnByReplyModeOnBothIngressPaths(t *testing.T) {
	cases := []struct {
		mode, state string
		jobs        int
	}{
		{types.ReplyModeOff, "WAITING_STAFF", 0},
		{types.ReplyModeSuggest, "BOT_ACTIVE", 1},
		{types.ReplyModeAutoSend, "BOT_ACTIVE", 1},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			f, channels, _ := channelServiceFixture(t)
			b := botFixtureFrom(t, f)
			if tc.mode != types.ReplyModeOff {
				b.setMode(t, tc.mode)
			}
			connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
			simulated := b.customer(t, "sim-1", "alo").ThreadID
			channel := receiveChannelEvent(t, f, connected[0], "psid-1", "alo").ID
			for path, thread := range map[string]string{"simulator": simulated, "channel": channel} {
				turn := b.turnOf(t, thread)
				if turn.HandlingState() != tc.state || turn.NeedsHumanReason != "" || turn.ReviewPending || turn.ControlGeneration != 1 || turn.ContextRevision != 1 || turn.Lifecycle != types.TurnOpen {
					t.Fatalf("%s: unexpected new turn %+v", path, turn)
				}
				if got := routingJobs(t, b, turn.ID); got != tc.jobs {
					t.Fatalf("%s: routing jobs %d, want %d", path, got, tc.jobs)
				}
			}
			b.customer(t, "sim-1", "còn đó không")
			receiveChannelEvent(t, f, connected[0], "psid-1", "còn đó không")
			for path, thread := range map[string]string{"simulator": simulated, "channel": channel} {
				turn := b.turnOf(t, thread)
				rows := b.proposals(t, turn.ID)
				// P9b: each customer message on a bot turn is bot work (an agent event for the bot worker); no job row
				// is written at ingress. The older message's work is fenced when the bot acts (turn version).
				if turn.HandlingState() != tc.state || turn.ContextRevision != 2 || turn.ControlGeneration != 1 || len(rows) != 0 || routingJobs(t, b, turn.ID) != 2*tc.jobs {
					t.Fatalf("%s: second message changed handling or routing: %+v rows=%d", path, turn, len(rows))
				}
			}
			if len(b.ai.started) != 0 {
				t.Fatal("ingress never calls the AI; only the router does")
			}
		})
	}
}

// basisShiftAI answers with a control generation the job was not started at.
type basisShiftAI struct{ *fakeAI }

func (a basisShiftAI) StartRun(ctx context.Context, req types.AIRunRequest) (types.AIRun, error) {
	run, err := a.fakeAI.StartRun(ctx, req)
	run.ControlGeneration++
	return run, err
}

// Router handoff reasons not pinned elsewhere (see the P0 session note for ai_failed, ai_unavailable,
// ai_run_conflict, script_inactive, bot_off and the AI-proposed categories). Each handoff is a bot handoff: the turn
// waits for staff with the reason, the control generation advances by one, the proposal records the router reason,
// the handoff is audited and nothing is sent.
func TestCharacterizationRouterHandoffReasonMatrix(t *testing.T) {
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeAutoSend)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
	repo := repository.NewMessagingRepository(f.db)
	lastAttempt := func(t *testing.T, turn string) {
		t.Helper()
		if err := f.db.Table("bot_runtime_decisions").Where("tenant_id = ? AND turn_id = ? AND status = ?", f.tenant, turn, types.BotDecisionWaiting).
			Updates(map[string]any{"attempts": replyAIMaxAttempts - 1, "available_at": time.Now().UTC().Add(-time.Second)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name, handoff, reason string
		ai                    func() (IReplyAIClient, *fakeAI)
		arrive                func(t *testing.T) string // returns the thread
		prepare               func(t *testing.T, turn string)
	}{
		{name: "unsupported media", handoff: "insufficient_information", reason: "unsupported_media",
			ai:     func() (IReplyAIClient, *fakeAI) { a := &fakeAI{}; return a, a },
			arrive: func(t *testing.T) string { return receiveChannelEvent(t, f, connected[0], "psid-media", "").ID }},
		{name: "ai timeout", handoff: "ai_error", reason: "ai_timeout",
			ai:      func() (IReplyAIClient, *fakeAI) { a := &fakeAI{pending: 100}; return a, a },
			arrive:  func(t *testing.T) string { return b.customer(t, "timeout", "alo").ThreadID },
			prepare: lastAttempt},
		{name: "ai unreachable", handoff: "ai_error", reason: "ai_unreachable",
			ai:      func() (IReplyAIClient, *fakeAI) { a := &fakeAI{err: errors.New("transport down")}; return a, a },
			arrive:  func(t *testing.T) string { return b.customer(t, "unreachable", "alo").ThreadID },
			prepare: lastAttempt},
		{name: "ai basis mismatch", handoff: "ai_error", reason: "ai_basis_mismatch",
			ai: func() (IReplyAIClient, *fakeAI) {
				a := &fakeAI{run: types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}}
				return basisShiftAI{a}, a
			},
			arrive: func(t *testing.T) string { return b.customer(t, "mismatch", "alo").ThreadID }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, fake := tc.ai()
			router := NewReplyRouterService(repo, b.scripts, b.instructions, client)
			thread := tc.arrive(t)
			before := b.turnOf(t, thread)
			if tc.prepare != nil {
				// The first pass starts the AI run and waits; prepare then puts it at its last attempt.
				if decided := b.routeWith(t, router, nil); decided != 0 {
					t.Fatalf("first pass decided=%d", decided)
				}
				tc.prepare(t, before.ID)
			}
			if decided := b.routeWith(t, router, nil); decided != 1 {
				t.Fatalf("decided=%d", decided)
			}
			detail := b.detail(t, thread)
			turn := detail.Conversation.Turn
			if turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != tc.handoff || turn.ControlGeneration != before.ControlGeneration+1 || turn.ReviewPending {
				t.Fatalf("unexpected turn after handoff: %+v", turn)
			}
			rows := b.proposals(t, turn.ID)
			p := rows[len(rows)-1]
			if p.Status != types.ProposalHandedOff || deref(p.Route) != types.RouteHandoff || deref(p.Reason) != tc.reason || deref(p.Text) != "" {
				t.Fatalf("unexpected proposal %+v", p)
			}
			if len(outbound(detail)) != 0 || auditCount(t, f.db, f.tenant, turn.ID, "messaging.handoff") != 1 {
				t.Fatal("a router handoff sends nothing and is audited once")
			}
			if tc.reason == "unsupported_media" && len(fake.started) != 0 {
				t.Fatal("media is handed off without asking the AI")
			}
			if tc.reason == "ai_timeout" && (len(fake.cancelled) != 1 || fake.cancelled[0] != p.ID) {
				t.Fatal("a timed-out run is cancelled by its run ID (the job ID)", fake.cancelled)
			}
		})
	}
}

// A control change while an AI run is in flight fences the routing job by control generation: the next poll
// supersedes the job without reading the run, nothing is proposed or sent, and the turn is not touched. The fence is
// the generation, not the handling state: a turn returned to the bot in the meantime does not revive the old job. A
// new customer message supersedes the in-flight job when its own job is inserted, and only the new job is routed.
func TestCharacterizationControlGenerationFencesInFlightAIRun(t *testing.T) {
	type action func(t *testing.T, b botFixture, turn types.MessagingTurn)
	command := func(actor func(botFixture) string, name string, assignee func(botFixture) *string, reason string) action {
		return func(t *testing.T, b botFixture, turn types.MessagingTurn) {
			t.Helper()
			cmd := types.MessagingCommand{ExpectedVersion: turn.Version, Reason: reason}
			if assignee != nil {
				cmd.AssigneeID = assignee(b)
			}
			if _, err := b.messaging.Command(context.Background(), b.tenant, actor(b), turn.ID, name, cmd); err != nil {
				t.Fatal(err)
			}
		}
	}
	sale := func(b botFixture) string { return b.sale }
	owner := func(b botFixture) string { return b.owner }
	peer := func(b botFixture) *string { p := b.peer; return &p }
	cases := []struct {
		name   string
		act    action
		state  string
		newJob bool
	}{
		{name: "claim", act: command(sale, "claim", nil, ""), state: "STAFF_ACTIVE"},
		{name: "assign", act: command(owner, "assign", peer, ""), state: "STAFF_ACTIVE"},
		{name: "staff handoff", act: command(sale, "handoff", nil, "staff_handoff"), state: "WAITING_STAFF"},
		{name: "claim then return to bot", act: func(t *testing.T, b botFixture, turn types.MessagingTurn) {
			command(sale, "claim", nil, "")(t, b, turn)
			command(sale, "return-to-bot", nil, "")(t, b, b.turnOf(t, turn.ThreadID))
		}, state: "BOT_ACTIVE"},
		{name: "new customer message", act: func(t *testing.T, b botFixture, turn types.MessagingTurn) {
			b.customer(t, "c1", "alo alo")
		}, state: "BOT_ACTIVE", newJob: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newBotFixture(t, types.ReplyModeAutoSend)
			b.ai.pending = 1
			b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
			message := b.customer(t, "c1", "alo")
			if b.route(t) != 0 || len(b.ai.started) != 1 {
				t.Fatal("the first pass must start the AI run and wait for it")
			}
			start := b.turnOf(t, message.ThreadID)
			tc.act(t, b, start)
			acted := b.turnOf(t, message.ThreadID)
			later := func() time.Time { return time.Now().UTC().Add(time.Minute) }
			b.router.now, b.runtime.now = later, later
			b.route(t)
			after := b.turnOf(t, message.ThreadID)
			rows := b.proposals(t, start.ID)
			// P9b: the in-flight run is fenced by the turn version when the bot worker resumes it: dropped (stale)
			// without reading its AI result and without a proposal.
			decisions := botDecisions(t, b, start.ID)
			if decisions[0].Status != types.BotDecisionDone || decisions[0].Outcome != "stale" {
				t.Fatalf("the in-flight work must be dropped: %+v", decisions[0])
			}
			if b.ai.polled != 0 {
				t.Fatal("a fenced job must not read its AI run")
			}
			if !tc.newJob {
				if len(rows) != 0 || after.Version != acted.Version || after.HandlingState() != tc.state || len(outbound(b.detail(t, message.ThreadID))) != 0 {
					t.Fatalf("the fenced job must not touch the turn or send: %+v rows=%d", after, len(rows))
				}
				return
			}
			// The newer message's own work is decided at the current basis and, being a static clarification, auto-sent.
			if len(rows) != 1 || rows[0].Status != types.ProposalAutoSent || rows[0].ContextRevision != acted.ContextRevision || len(b.ai.started) != 2 {
				t.Fatalf("the newer message must be routed on its own basis: %+v", rows)
			}
			if sent := outbound(b.detail(t, message.ThreadID)); len(sent) != 1 || sent[0].ActorID != types.BotActorID {
				t.Fatalf("exactly one bot reply, for the newer message: %+v", sent)
			}
		})
	}
}

// Turn command conflicts not pinned elsewhere (see the P0 session note for concurrent claims, concurrent
// assign/return, handoff on a waiting turn and return by a non-assignee).
func TestCharacterizationTurnCommandConflictMatrix(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	b.route(t)
	pending := b.turnOf(t, message.ThreadID)
	if !pending.ReviewPending {
		t.Fatal("setup: the turn must hold a pending proposal")
	}
	cmd := func(actor, action string, turn types.MessagingTurn, assignee *string) (*types.MessagingTurn, *apperrors.Error) {
		return b.messaging.Command(ctx, b.tenant, actor, turn.ID, action, types.MessagingCommand{ExpectedVersion: turn.Version, AssigneeID: assignee, Reason: "staff_handoff"})
	}
	status := requireSalesStatus

	// return-to-bot on a turn the bot already handles is a conflict.
	_, err := cmd(b.owner, "return-to-bot", pending, nil)
	status(t, err, 409)

	// Claiming a bot turn with a pending proposal takes control, clears the review mark and stales the proposal.
	claimed, err := cmd(b.sale, "claim", pending, nil)
	if err != nil || claimed.HandlingState() != "STAFF_ACTIVE" || claimed.ReviewPending || claimed.ControlGeneration != pending.ControlGeneration+1 {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	if detail := b.detail(t, message.ThreadID); len(detail.Proposals) != 1 || !detail.Proposals[0].Stale {
		t.Fatal("the claim must stale the pending proposal", detail.Proposals)
	}

	// A stale expected version is a conflict for every command.
	for _, action := range []string{"claim", "assign", "return-to-bot", "handoff"} {
		_, err = cmd(b.owner, action, pending, &b.peer)
		status(t, err, 409)
	}

	// Another sale, and the owner, cannot claim a turn someone holds; the holder may claim again (a fence bump).
	for _, actor := range []string{b.peer, b.owner} {
		_, err = cmd(actor, "claim", *claimed, nil)
		status(t, err, 409)
	}
	reclaimed, err := cmd(b.sale, "claim", *claimed, nil)
	if err != nil || *reclaimed.AssigneeID != b.sale || reclaimed.ControlGeneration != claimed.ControlGeneration+1 {
		t.Fatalf("re-claim by the holder: %+v %v", reclaimed, err)
	}

	// The owner may return a waiting turn (no assignee) to the bot; it clears needs_human and its reason.
	waiting, err := cmd(b.sale, "handoff", *reclaimed, nil)
	if err != nil || waiting.HandlingState() != "WAITING_STAFF" || waiting.NeedsHumanReason != "staff_handoff" {
		t.Fatalf("handoff: %+v %v", waiting, err)
	}
	returned, err := cmd(b.owner, "return-to-bot", *waiting, nil)
	if err != nil || returned.HandlingState() != "BOT_ACTIVE" || returned.NeedsHuman || returned.NeedsHumanReason != "" || returned.ControlGeneration != waiting.ControlGeneration+1 {
		t.Fatalf("owner return from the waiting queue: %+v %v", returned, err)
	}

	// No command applies to a closed turn.
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.owner, returned.ID, types.SessionInput{ExpectedVersion: returned.Version, Outcome: "other"}); err != nil {
		t.Fatal(err)
	}
	closed := b.turnOf(t, message.ThreadID)
	if closed.Lifecycle != types.TurnClosed {
		t.Fatal("setup: the turn must be closed", closed)
	}
	for _, action := range []string{"claim", "assign", "return-to-bot", "handoff"} {
		_, err = cmd(b.owner, action, closed, &b.peer)
		status(t, err, 409)
	}
}

// A person-requested proposal on a staffed turn is fenced only by control generation: a newer customer message on
// that turn creates no routing job and does NOT supersede it, so the assigned sale can still send it. Current
// behavior, pinned so the drafts phase (P6) changes it deliberately if at all.
func TestCharacterizationStaffRequestedProposalSurvivesNewCustomerMessage(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	claimed, err := b.messaging.Command(ctx, b.tenant, b.sale, turn.ID, "claim", types.MessagingCommand{ExpectedVersion: turn.Version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.messaging.RegenerateProposal(ctx, b.tenant, b.sale, claimed.ID); err != nil {
		t.Fatal(err)
	}
	b.route(t)
	b.customer(t, "c1", "còn đó không")
	after := b.turnOf(t, message.ThreadID)
	if after.HandlingState() != "STAFF_ACTIVE" || routingJobs(t, b, turn.ID) != 0 || after.ContextRevision != claimed.ContextRevision+1 {
		t.Fatalf("a customer message on a staffed turn is not routed: %+v", after)
	}
	detail := b.detail(t, message.ThreadID)
	if len(detail.Proposals) != 1 || detail.Proposals[0].Stale || detail.Proposals[0].Proposal.Status != types.ProposalPending {
		t.Fatal("the staff-requested proposal stays live", detail.Proposals)
	}
	if _, err := b.messaging.SendProposal(ctx, b.tenant, b.sale, turn.ID, detail.Proposals[0].Proposal.ID, types.ProposalSendInput{ClientMessageID: uuid.NewString()}); err != nil {
		t.Fatal("the assigned sale can still send it", err)
	}
}

// 24-hour expiry by handling state, end to end. A bot turn whose routing job has not been decided yet expires like
// any idle bot turn; the close fences the job, which is then superseded without an AI call or a send. Turns waiting
// for staff (new turn with the bot off, router handoff) never expire. The review_pending case is pinned by
// TestPendingProposalWaitsForStaffAndBlocksExpiry.
func TestCharacterizationExpiryByHandlingState(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeAutoSend)
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	b.ai.run = types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}

	answered := b.customer(t, "answered", "giá áo") // auto-sent script answer: idle bot turn, no live proposal
	handed := b.customer(t, "handed", "cho gặp nhân viên")
	b.route(t)
	queued := b.customer(t, "queued", "alo") // routing job not yet decided; would ask the AI if it were not fenced
	started := len(b.ai.started)

	if turn := b.turnOf(t, handed.ThreadID); turn.HandlingState() != "WAITING_STAFF" {
		t.Fatal("setup: router handoff", turn)
	}
	for _, thread := range []string{answered.ThreadID, handed.ThreadID, queued.ThreadID} {
		backdate(t, b.db, b.tenant, b.turnOf(t, thread).ID, 25*time.Hour)
	}
	if closed := expireOnce(t, b.db); closed != 2 {
		t.Fatalf("expected the two bot turns to expire, closed=%d", closed)
	}
	for thread, lifecycle := range map[string]string{answered.ThreadID: types.TurnClosed, queued.ThreadID: types.TurnClosed, handed.ThreadID: types.TurnOpen} {
		if got := b.turnOf(t, thread).Lifecycle; got != lifecycle {
			t.Fatalf("thread %s: lifecycle %s, want %s", thread, got, lifecycle)
		}
	}
	b.route(t)
	queuedTurn := b.turnOf(t, queued.ThreadID)
	// P9b: the bot worker sees the message after the turn closed and drops it (stale), writing no proposal.
	if rows := b.proposals(t, queuedTurn.ID); len(rows) != 0 {
		t.Fatalf("the closed turn gets no proposal: %+v", rows)
	}
	if d := botDecisions(t, b, queuedTurn.ID); len(d) != 1 || d[0].Outcome != "stale" {
		t.Fatalf("the closed turn's work must be dropped: %+v", d)
	}
	if len(outbound(b.detail(t, queued.ThreadID))) != 0 || len(b.ai.started) != started {
		t.Fatal("a job fenced by expiry sends nothing and calls no AI")
	}
}

// The baseline report (cmd/reply-baseline) counts what the router and staff did: one auto-sent script answer, one
// AI handoff, one proposal sent by staff, one discarded, one superseded by a newer message, and a staff handoff.
func TestCharacterizationReplyBaselineReport(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeAutoSend)
	ctx := context.Background()
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	b.customer(t, "auto", "giá áo") // auto_sent (script)
	b.ai.run = types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}
	b.customer(t, "handoff", "cho gặp nhân viên") // handed_off
	b.route(t)
	// A playbook review hold keeps these AI answers pending (auto_send sends every other real candidate).
	b.ai.run = types.AIRun{Route: "generate", Text: "Dạ áo len còn ạ", Reason: ReasonPlaybookReview}
	sent := b.customer(t, "sent", "áo len còn không")
	discarded := b.customer(t, "discarded", "áo len còn không")
	b.customer(t, "superseded", "áo len còn không")
	b.route(t)
	b.customer(t, "superseded", "còn màu đen không") // supersedes the pending proposal; its own job stays queued
	for _, m := range []*types.MessagingMessage{sent, discarded} {
		detail := b.detail(t, m.ThreadID)
		turn, p := detail.Conversation.Turn, detail.Proposals[0].Proposal
		if m == sent {
			if _, err := b.messaging.SendProposal(ctx, b.tenant, b.sale, turn.ID, p.ID, types.ProposalSendInput{ClientMessageID: uuid.NewString(), Text: "Dạ còn ạ"}); err != nil {
				t.Fatal(err)
			}
		} else if _, err := b.messaging.DiscardProposal(ctx, b.tenant, b.sale, turn.ID, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	staffTurn := b.turnOf(t, sent.ThreadID)
	if _, err := b.messaging.Command(ctx, b.tenant, b.sale, staffTurn.ID, "handoff", types.MessagingCommand{ExpectedVersion: staffTurn.Version, Reason: "business_review"}); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	report, err := repository.NewReplyBaselineRepository(b.db).ReplyBaseline(ctx, b.tenant, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	// P9b: the newest message's work waits in the bot worker (no routing row), so it is not counted.
	wantOutcomes := map[string]int64{types.ProposalAutoSent: 1, types.ProposalHandedOff: 1, types.ProposalSent: 1, types.ProposalDiscarded: 1, types.ProposalSuperseded: 1}
	for status, n := range wantOutcomes {
		if report.Outcomes[status] != n {
			t.Fatalf("outcome %s: %d, want %d (%v)", status, report.Outcomes[status], n, report.Outcomes)
		}
	}
	if report.Proposals.Total != 5 || report.Proposals.CustomerTriggered != 5 || report.AutoSent.Total != 1 || report.AutoSent.ByRoute[types.RouteScript] != 1 {
		t.Fatalf("unexpected counts: %+v %+v", report.Proposals, report.AutoSent)
	}
	if report.Sent.Edited != 1 || report.OutcomesByRoute[types.RouteAnswer][types.ProposalSent] != 1 {
		t.Fatalf("unexpected staff send split: %+v %v", report.Sent, report.OutcomesByRoute)
	}
	// Decided: auto_sent, handed_off, sent, discarded, superseded-after-decision; the queued job is not decided.
	if report.DecidedCustomerJobs != 5 || report.RouterHandoffs != 1 || report.HandoffRate != 0.2 {
		t.Fatalf("unexpected handoff rate: decided=%d handoffs=%d rate=%v", report.DecidedCustomerJobs, report.RouterHandoffs, report.HandoffRate)
	}
	if h := report.HandoffsByReason["customer_requested_staff"]; h.Bot != 1 || h.Staff != 0 {
		t.Fatalf("bot handoff by reason: %+v", report.HandoffsByReason)
	}
	if h := report.HandoffsByReason["business_review"]; h.Bot != 0 || h.Staff != 1 {
		t.Fatalf("staff handoff by reason: %+v", report.HandoffsByReason)
	}
	if report.OpenTurnsByNeedsHumanReason["customer_requested_staff"] != 1 || report.OpenTurnsByNeedsHumanReason["business_review"] != 1 {
		t.Fatalf("open turns by reason: %v", report.OpenTurnsByNeedsHumanReason)
	}
	// auto_sent and handed_off have exact decision times; the superseded pending one does not count.
	if report.InboundToDecision.Count != 2 || report.InboundToDecision.Max < 0 || report.InboundToReply["auto_sent"].Count != 1 || report.InboundToReply["staff_sent"].Count != 1 {
		t.Fatalf("unexpected latency samples: %+v %+v", report.InboundToDecision, report.InboundToReply)
	}
	// Another tenant's window is empty.
	other, err := repository.NewReplyBaselineRepository(b.db).ReplyBaseline(ctx, b.other, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil || other.Proposals.Total != 0 || len(other.HandoffsByReason) != 0 {
		t.Fatalf("tenant filter leaked: %+v %v", other, err)
	}
}
