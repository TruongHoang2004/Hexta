package service

// Session rules of the target model (EPIC-013 R4, design sections 4 and 8), re-expressed from the EPIC-009
// characterization tests (R0 fate table: "rewrite R3 and R5"): how a new conversation starts per agent on both ingress
// paths, which bot candidates may be sent without review (invariant 6), why the bot hands over, how a closed session
// fences the bot's in-flight work, which thread actions conflict, and what the reply baseline report counts. The pure
// expiry matrix lives in core/types (ExpiryDue).

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// ---- Pure decision tables (no database) ----

// Invariant 6: AI-written text reaches a customer only through the bot agent's review policy. The candidate decides
// whether it could be auto-sent; the agent's review policy decides whether it is.
func TestAutoSendGateMatrix(t *testing.T) {
	job := types.ReplyProposal{ID: uuid.NewString(), ContextRevision: 5}
	versions := []types.ActiveScriptVersion{{VersionID: "v-ship", Content: types.ScriptContent{Answer: "Phí ship 30k ạ"}}}
	run := func(r types.AIRun) types.AIRun {
		r.ContextRevision = job.ContextRevision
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
		// Owner decision 2026-12-06: a bot without review sends AI-written text too; the candidate still records RequiresReview.
		{"ai written answer", *aiCandidate(job, run(types.AIRun{Route: "generate", Text: "Dạ áo len còn ạ", RequiresReview: false, CandidateKind: "static"}), versions), types.RouteAnswer, true, ""},
		{"internal id in text", types.ReplyCandidate{Route: types.RouteAnswer, Source: types.SourceAI, Text: "x", Reason: ReasonInternalIDInText, RequiresReview: true}, types.RouteAnswer, false, ""},
		{"playbook review on an AI answer", types.ReplyCandidate{Route: types.RouteAnswer, Source: types.SourceAI, Text: "x", Reason: ReasonPlaybookReview, RequiresReview: true}, types.RouteAnswer, false, ""},
		{"playbook review on a script", types.ReplyCandidate{Route: types.RouteScript, Source: types.SourceScript, Text: "x", RequiresReview: true}, types.RouteScript, false, ""},
		{"simulated answer", types.ReplyCandidate{Route: types.RouteAnswer, Source: types.SourceAI, Text: "x", RequiresReview: true, Simulated: true}, types.RouteAnswer, false, ""},
		{"ai handoff", *aiCandidate(job, run(types.AIRun{Route: "human", HandoffReason: "business_review"}), versions), types.RouteHandoff, false, "business_review"},
		{"ai unknown route", *aiCandidate(job, run(types.AIRun{Route: "sell", Text: "x"}), versions), types.RouteHandoff, false, "insufficient_information"},
		{"ai empty clarify", *aiCandidate(job, run(types.AIRun{Route: "clarify", Text: "  "}), versions), types.RouteHandoff, false, "insufficient_information"},
		{"ai basis mismatch", *aiCandidate(job, types.AIRun{Route: "clarify", Text: "Bạn hỏi mẫu nào ạ?", ContextRevision: 4}, versions), types.RouteHandoff, false, "ai_error"},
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

// ---- Database-backed (isolated Atlas databases via testutil) ----

// A new conversation starts by its agent, the same way from the simulator and from channel ingress: an enabled bot
// agent opens a bot session (one piece of bot work per customer message), a team agent or a disabled bot agent leaves
// the thread waiting without a session. A second customer message continues what the first started.
func TestNewConversationByAgentOnBothIngressPaths(t *testing.T) {
	cases := []struct {
		setup, state, reason string
		jobs                 int
	}{
		{setupTeam, types.ThreadWaiting, types.WaitingNewConversation, 0},
		{setupBotOff, types.ThreadWaiting, types.HandoffReasonBotOff, 0},
		{setupBotReview, types.ThreadBot, "", 1},
		{setupBotAuto, types.ThreadBot, "", 1},
	}
	for _, tc := range cases {
		t.Run(tc.setup, func(t *testing.T) {
			f, channels, _ := channelServiceFixture(t)
			b := botFixtureFrom(t, f)
			b.setAgent(t, tc.setup)
			connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
			simulated := b.customer(t, "sim-1", "alo").ThreadID
			channel := receiveChannelEvent(t, f, connected[0], "psid-1", "alo").ID
			check := func(step string, revision int64, jobs int) {
				t.Helper()
				for path, thread := range map[string]string{"simulator": simulated, "channel": channel} {
					detail := b.detail(t, thread)
					requireThreadState(t, step+" "+path, detail.Conversation.Thread, tc.state, tc.reason)
					turn := detail.Conversation.Turn
					if tc.jobs == 0 {
						if turn != nil {
							t.Fatalf("%s %s: a waiting conversation has no session: %+v", step, path, turn)
						}
						continue
					}
					if turn == nil || !turn.BotSession() || turn.ReviewPending || turn.ContextRevision != revision || len(b.proposals(t, turn.ID)) != 0 {
						t.Fatalf("%s %s: unexpected bot session %+v", step, path, turn)
					}
					if got := routingJobs(t, b, turn.ID); got != jobs {
						t.Fatalf("%s %s: bot work %d, want %d", step, path, got, jobs)
					}
				}
			}
			check("first message", 1, tc.jobs)
			b.customer(t, "sim-1", "còn đó không")
			receiveChannelEvent(t, f, connected[0], "psid-1", "còn đó không")
			// The older message's work is fenced when the bot acts (session version and context revision).
			check("second message", 2, 2*tc.jobs)
			if len(b.ai.started) != 0 {
				t.Fatal("ingress never calls the AI; only the bot worker does")
			}
		})
	}
}

// basisShiftAI answers for a context revision the job was not started at.
type basisShiftAI struct{ *fakeAI }

func (a basisShiftAI) StartRun(ctx context.Context, req types.AIRunRequest) (types.AIRun, error) {
	run, err := a.fakeAI.StartRun(ctx, req)
	run.ContextRevision++
	return run, err
}

// Bot handover reasons not pinned elsewhere. Each is a bot handover (invariant 2): the bot session closes handed_off
// with the reason, the thread waits for the agent's team with the same reason, the proposal records the router's
// reason, the handover is audited and nothing is sent.
func TestBotHandoverReasonMatrix(t *testing.T) {
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setAgent(t, setupBotAuto)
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
			requireThreadState(t, tc.name, detail.Conversation.Thread, types.ThreadWaiting, tc.handoff)
			closed := loadTurn(t, f.db, f.tenant, before.ID)
			if closed.Open() || closed.CloseCause != types.TurnCloseHandedOff || closed.HandoffReason != tc.handoff || closed.ReviewPending {
				t.Fatalf("unexpected session after the handover: %+v", closed)
			}
			rows := b.proposals(t, closed.ID)
			p := rows[len(rows)-1]
			if p.Status != types.ProposalHandedOff || deref(p.Route) != types.RouteHandoff || deref(p.Reason) != tc.reason || deref(p.Text) != "" {
				t.Fatalf("unexpected proposal %+v", p)
			}
			if len(outbound(detail)) != 0 || auditCount(t, f.db, f.tenant, closed.ID, "messaging.handoff") != 1 {
				t.Fatal("a bot handover sends nothing and is audited once")
			}
			if tc.reason == "unsupported_media" && len(fake.started) != 0 {
				t.Fatal("media is handed over without asking the AI")
			}
			if tc.reason == "ai_timeout" && (len(fake.cancelled) != 1 || fake.cancelled[0] != p.ID) {
				t.Fatal("a timed-out run is cancelled by its run ID (the job ID)", fake.cancelled)
			}
		})
	}
}

// A closed bot session fences the bot's in-flight AI run (design 4.5: control_generation is retired): when the bot
// worker resumes the run it drops it as stale without reading the result, proposes and sends nothing, and changes
// neither the thread nor any session. A conversation returned to the bot in the meantime has a new session, which does
// not revive the old work. A new customer message in the same session fences the run by context revision, and only the
// new message's work is decided.
func TestClosedSessionFencesInFlightAIRun(t *testing.T) {
	cases := []struct {
		name   string
		act    func(t *testing.T, b botFixture, thread string)
		state  string
		newJob bool
	}{
		{name: "take over", act: func(t *testing.T, b botFixture, thread string) { b.claim(t, b.sale, thread) }, state: types.ThreadMember},
		{name: "assign", act: func(t *testing.T, b botFixture, thread string) { b.assign(t, thread, b.peer) }, state: types.ThreadMember},
		{name: "owner close", act: func(t *testing.T, b botFixture, thread string) {
			turn := b.turnOf(t, thread)
			if _, err := b.messaging.CloseSession(context.Background(), b.tenant, b.owner, turn.ID, closeInput(turn.Version)); err != nil {
				t.Fatal(err)
			}
		}, state: types.ThreadIdle},
		{name: "take over then return to the bot", act: func(t *testing.T, b botFixture, thread string) {
			b.claim(t, b.sale, thread)
			b.returnToBot(t, b.sale, thread)
		}, state: types.ThreadBot},
		{name: "new customer message", act: func(t *testing.T, b botFixture, thread string) {
			b.customer(t, "c1", "alo alo")
		}, state: types.ThreadBot, newJob: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newBotFixture(t, setupBotAuto)
			b.ai.pending = 1
			b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
			message := b.customer(t, "c1", "alo")
			if b.route(t) != 0 || len(b.ai.started) != 1 {
				t.Fatal("the first pass must start the AI run and wait for it")
			}
			start := b.turnOf(t, message.ThreadID)
			tc.act(t, b, message.ThreadID)
			acted := b.thread(t, message.ThreadID)
			later := func() time.Time { return time.Now().UTC().Add(time.Minute) }
			b.router.now, b.runtime.now = later, later
			b.route(t)
			after := b.thread(t, message.ThreadID)
			rows := b.proposals(t, start.ID)
			decisions := botDecisions(t, b, start.ID)
			if decisions[0].Status != types.BotDecisionDone || decisions[0].Outcome != "stale" {
				t.Fatalf("the in-flight work must be dropped: %+v", decisions[0])
			}
			if b.ai.polled != 0 {
				t.Fatal("fenced work must not read its AI run")
			}
			if !tc.newJob {
				if len(rows) != 0 || after.Version != acted.Version || after.State != tc.state || len(outbound(b.detail(t, message.ThreadID))) != 0 {
					t.Fatalf("the fenced work must not touch the conversation or send: %+v rows=%d", after, len(rows))
				}
				if current := b.detail(t, message.ThreadID).Conversation.Turn; current != nil && current.ID != start.ID && len(b.proposals(t, current.ID)) != 0 {
					t.Fatal("the old work must not reach the next session", current)
				}
				return
			}
			// The newer message's own work is decided at the current basis and, being a static clarification, auto-sent.
			current := b.turnOf(t, message.ThreadID)
			if len(rows) != 1 || rows[0].Status != types.ProposalAutoSent || rows[0].ContextRevision != current.ContextRevision-1 || len(b.ai.started) != 2 {
				t.Fatalf("the newer message must be decided on its own basis: %+v (session %+v)", rows, current)
			}
			if sent := outbound(b.detail(t, message.ThreadID)); len(sent) != 1 || sent[0].ActorID != types.BotActorID {
				t.Fatalf("exactly one bot reply, for the newer message: %+v", sent)
			}
		})
	}
}

// Thread action conflicts (design 4.5 and 4.6): a stale expected_thread_version is a thread version conflict carrying
// the current conversation; claim, assign and return-to-bot each apply to the states of design 4.2 only.
func TestThreadActionConflictMatrix(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	thread := message.ThreadID
	b.route(t)
	pending := b.turnOf(t, thread)
	if !pending.ReviewPending {
		t.Fatal("setup: the bot session must hold a pending draft")
	}
	bot := b.thread(t, thread)

	// return-to-bot on a conversation the bot already handles is a conflict.
	_, err := b.messaging.ReturnThreadToBot(ctx, b.tenant, b.owner, thread, bot.Version)
	requirePlainStatus(t, "return a bot conversation to the bot", err, 409)

	// Taking over a bot session with a pending draft closes it taken over and supersedes the draft.
	b.claim(t, b.sale, thread)
	if closed := loadTurn(t, b.db, b.tenant, pending.ID); closed.Open() || closed.CloseCause != types.TurnCloseTakenOver || closed.ReviewPending {
		t.Fatalf("take over: %+v", closed)
	}
	if detail := b.detail(t, thread); len(detail.Proposals) != 0 {
		t.Fatal("the takeover must supersede the pending draft", detail.Proposals)
	}
	member := b.thread(t, thread)

	// A stale expected thread version is a thread version conflict for every thread action.
	_, err = b.messaging.ClaimThread(ctx, b.tenant, b.peer, thread, bot.Version)
	requireThreadConflict(t, "stale claim", err, member)
	_, err = b.messaging.AssignThread(ctx, b.tenant, b.owner, thread, types.ThreadAssignInput{ExpectedVersion: bot.Version, MemberID: b.peer})
	requireThreadConflict(t, "stale assign", err, member)
	_, err = b.messaging.ReturnThreadToBot(ctx, b.tenant, b.sale, thread, bot.Version)
	requireThreadConflict(t, "stale return", err, member)

	// Nobody claims a conversation a member handles, the member included; the owner assigns instead.
	for _, actor := range []string{b.peer, b.owner, b.sale} {
		_, err = b.messaging.ClaimThread(ctx, b.tenant, actor, thread, member.Version)
		requirePlainStatus(t, "claim by "+actor, err, 409)
	}
	if after := b.thread(t, thread); after.Version != member.Version {
		t.Fatal("refused claims must not change the conversation", after)
	}

	// The owner may return a waiting conversation to the bot; the waiting fields are cleared.
	b.release(t, b.sale, thread, "")
	b.requireThread(t, "release", thread, types.ThreadWaiting, types.WaitingStaffHandoff)
	returned := b.returnToBot(t, b.owner, thread)
	requireThreadState(t, "owner return from waiting", returned.Thread, types.ThreadBot, "")
	if returned.Turn == nil || !returned.Turn.BotSession() || returned.Turn.ID == pending.ID {
		t.Fatalf("the return opens a new bot session: %+v", returned.Turn)
	}

	// An idle conversation has no thread action until the customer writes again.
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.owner, returned.Turn.ID, types.SessionInput{ExpectedVersion: returned.Turn.Version, Outcome: "other"}); err != nil {
		t.Fatal(err)
	}
	idle := b.requireThread(t, "closed", thread, types.ThreadIdle, "")
	_, err = b.messaging.ClaimThread(ctx, b.tenant, b.sale, thread, idle.Version)
	requirePlainStatus(t, "claim an idle conversation", err, 409)
	_, err = b.messaging.AssignThread(ctx, b.tenant, b.owner, thread, types.ThreadAssignInput{ExpectedVersion: idle.Version, MemberID: b.peer})
	requirePlainStatus(t, "assign an idle conversation", err, 409)
	_, err = b.messaging.ReturnThreadToBot(ctx, b.tenant, b.owner, thread, idle.Version)
	requirePlainStatus(t, "return an idle conversation", err, 409)
}

// A draft the handling member asked the bot for is theirs (decision 12): a newer customer message in their session
// creates no bot work and does not supersede it, and the member can still send it.
func TestMemberRequestedDraftSurvivesNewCustomerMessage(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	member := *b.claim(t, b.sale, message.ThreadID).Turn
	if _, err := b.messaging.AskBot(ctx, b.tenant, b.sale, member.ID, member.Version); err != nil {
		t.Fatal(err)
	}
	b.route(t)
	asked := b.turnOf(t, message.ThreadID)
	b.customer(t, "c1", "còn đó không")
	after := b.turnOf(t, message.ThreadID)
	if after.ID != member.ID || !after.HandledBy(b.sale) || routingJobs(t, b, member.ID) != 0 || after.ContextRevision != asked.ContextRevision+1 {
		t.Fatalf("a customer message in a member session is not bot work: %+v", after)
	}
	detail := b.detail(t, message.ThreadID)
	if len(detail.Proposals) != 1 || detail.Proposals[0].Stale || detail.Proposals[0].Proposal.Status != types.ProposalPending ||
		detail.Proposals[0].Proposal.RequestedBy != b.sale {
		t.Fatal("the member-requested draft stays live", detail.Proposals)
	}
	approval, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, detail.Proposals[0].Proposal.DraftMessageID, types.DraftApproveInput{ExpectedVersion: after.Version, ClientMessageID: uuid.NewString()})
	if err != nil || approval.Turn.ID != member.ID || approval.Message.ActorID != b.sale {
		t.Fatal("the handling member can still send it, in their own session", approval, err)
	}
}

// Inactivity expiry by thread state, end to end. A bot session whose work has not been decided yet expires like any
// idle bot session; the close fences the work, which is then dropped without an AI call or a send. A waiting thread
// has no session and never expires (E3). The review case is pinned by TestPendingProposalWaitsForReviewAndBlocksExpiry,
// the unanswered member session by the turn expiry tests.
func TestExpiryByThreadState(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	b.ai.run = types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}

	answered := b.customer(t, "answered", "giá áo") // auto-sent script answer: idle bot session, no live proposal
	handed := b.customer(t, "handed", "cho gặp nhân viên")
	b.route(t)
	queued := b.customer(t, "queued", "alo") // bot work not yet decided; would ask the AI if it were not fenced
	started := len(b.ai.started)

	b.requireThread(t, "setup: bot handover", handed.ThreadID, types.ThreadWaiting, "customer_requested_staff")
	for _, thread := range []string{answered.ThreadID, handed.ThreadID, queued.ThreadID} {
		backdate(t, b.db, b.tenant, b.turnOf(t, thread).ID, types.TurnInactivityWindow+time.Hour)
	}
	if closed := expireOnce(t, b.db); closed != 2 {
		t.Fatalf("expected the two bot sessions to expire, closed=%d", closed)
	}
	for thread, state := range map[string]string{answered.ThreadID: types.ThreadIdle, queued.ThreadID: types.ThreadIdle, handed.ThreadID: types.ThreadWaiting} {
		if got := b.thread(t, thread).State; got != state {
			t.Fatalf("thread %s: state %s, want %s", thread, got, state)
		}
	}
	b.route(t)
	queuedTurn := b.turnOf(t, queued.ThreadID)
	if rows := b.proposals(t, queuedTurn.ID); len(rows) != 0 {
		t.Fatalf("the closed session gets no proposal: %+v", rows)
	}
	if d := botDecisions(t, b, queuedTurn.ID); len(d) != 1 || d[0].Outcome != "stale" {
		t.Fatalf("the closed session's work must be dropped: %+v", d)
	}
	if len(outbound(b.detail(t, queued.ThreadID))) != 0 || len(b.ai.started) != started {
		t.Fatal("work fenced by expiry sends nothing and calls no AI")
	}
}

// The baseline report (cmd/reply-baseline) counts what the bot and the members did: one auto-sent script answer, one
// bot handover, one draft approved (edited), one rejected, one superseded by a newer message, and a member's release.
func TestReplyBaselineReport(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	ctx := context.Background()
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	b.customer(t, "auto", "giá áo") // auto_sent (script)
	b.ai.run = types.AIRun{Route: "human", HandoffReason: "customer_requested_staff"}
	b.customer(t, "handoff", "cho gặp nhân viên") // handed_off
	b.route(t)
	// A playbook review hold keeps these AI answers pending (a bot without review sends every other real candidate).
	b.ai.run = types.AIRun{Route: "generate", Text: "Dạ áo len còn ạ", Reason: ReasonPlaybookReview}
	sent := b.customer(t, "sent", "áo len còn không")
	rejected := b.customer(t, "rejected", "áo len còn không")
	b.customer(t, "superseded", "áo len còn không")
	b.route(t)
	b.customer(t, "superseded", "còn màu đen không") // supersedes the pending draft; its own work stays queued
	for _, m := range []*types.MessagingMessage{sent, rejected} {
		detail := b.detail(t, m.ThreadID)
		turn, p := detail.Conversation.Turn, detail.Proposals[0].Proposal
		if m == sent {
			if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString(), Text: "Dạ còn ạ"}); err != nil {
				t.Fatal(err)
			}
		} else if _, err := b.messaging.RejectDraft(ctx, b.tenant, b.sale, p.DraftMessageID, turn.Version); err != nil {
			t.Fatal(err)
		}
	}
	b.release(t, b.sale, sent.ThreadID, "business_review")

	now := time.Now().UTC()
	report, err := repository.NewReplyBaselineRepository(b.db).ReplyBaseline(ctx, b.tenant, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	// The newest message's work waits in the bot worker (no proposal row), so it is not counted.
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
	if report.DecidedCustomerJobs != 5 || report.RouterHandoffs != 1 || report.HandoffRate != 0.2 {
		t.Fatalf("unexpected handoff rate: decided=%d handoffs=%d rate=%v", report.DecidedCustomerJobs, report.RouterHandoffs, report.HandoffRate)
	}
	if h := report.HandoffsByReason["customer_requested_staff"]; h.Bot != 1 || h.Staff != 0 {
		t.Fatalf("bot handover by reason: %+v", report.HandoffsByReason)
	}
	if h := report.HandoffsByReason["business_review"]; h.Bot != 0 || h.Staff != 1 {
		t.Fatalf("member release by reason: %+v", report.HandoffsByReason)
	}
	if report.WaitingThreadsByReason["customer_requested_staff"] != 1 || report.WaitingThreadsByReason["business_review"] != 1 {
		t.Fatalf("waiting threads by reason: %v", report.WaitingThreadsByReason)
	}
	// auto_sent and handed_off have exact decision times; the superseded pending one does not count.
	if report.InboundToDecision.Count != 2 || report.InboundToDecision.Max < 0 || report.InboundToReply["auto_sent"].Count != 1 || report.InboundToReply["staff_sent"].Count != 1 {
		t.Fatalf("unexpected latency samples: %+v %+v", report.InboundToDecision, report.InboundToReply)
	}
	other, err := repository.NewReplyBaselineRepository(b.db).ReplyBaseline(ctx, b.other, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil || other.Proposals.Total != 0 || len(other.HandoffsByReason) != 0 {
		t.Fatalf("tenant filter leaked: %+v %v", other, err)
	}
}
