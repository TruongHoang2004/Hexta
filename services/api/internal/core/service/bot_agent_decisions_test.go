package service

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
)

// Owner decisions D1–D3 (2026-11-26) on the agent model (EPIC-013 R4, E10): a new tenant answers with its default
// team agent and the bot is opt-in; a bot agent that is turned off never leaves a conversation silent (invariant 2):
// its queued work is dropped and the conversation waits for its team (bot_off); a bot draft waiting for review keeps
// its session out of expiry.

// reviewing rebuilds the read model and returns the Desk review count and the conversations listed under review.
func (b botFixture) reviewing(t *testing.T) (int64, map[string]types.MessagingConversation) {
	t.Helper()
	ctx := context.Background()
	page, err := b.messaging.Conversations(ctx, b.tenant, b.sale, types.MessagingQuery{Limit: 50, Filter: types.FilterReview})
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]types.MessagingConversation{}
	for _, item := range page.Items {
		listed[item.Thread.ID] = item
	}
	summary, err := b.messaging.Summary(ctx, b.tenant, b.sale)
	if err != nil {
		t.Fatal(err)
	}
	return summary.ReviewPending, listed
}

func TestTeamAgentIsTheDefaultAndNeverRoutes(t *testing.T) {
	b := newBotFixture(t, "")
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	message := b.customer(t, "c1", "giá áo")
	detail := b.detail(t, message.ThreadID)
	requireThreadState(t, "new conversation", detail.Conversation.Thread, types.ThreadWaiting, types.WaitingNewConversation)
	if detail.Conversation.Turn != nil || len(detail.Proposals) != 0 {
		t.Fatalf("a team agent's new conversation waits for the team without a session: %+v", detail.Conversation.Turn)
	}
	if b.route(t) != 0 || len(b.ai.started) != 0 {
		t.Fatal("a team agent creates no bot work and calls no AI")
	}
	if count, listed := b.waiting(t); count != 1 || len(listed) != 1 {
		t.Fatal("the new conversation waits for staff", count, listed)
	}
	// A team agent's conversation has no bot to ask, even for the member who handles it.
	member := *b.claim(t, b.sale, message.ThreadID).Turn
	_, err := b.messaging.AskBot(context.Background(), b.tenant, b.sale, member.ID, member.Version)
	requirePlainStatus(t, "ask-bot on a team agent's conversation", err, 409)
	_, err = b.messaging.ReturnThreadToBot(context.Background(), b.tenant, b.sale, message.ThreadID, b.thread(t, message.ThreadID).Version)
	requirePlainStatus(t, "return a team agent's conversation to a bot", err, 409)
}

func TestReturnToBotIsRefusedWhileBotIsOff(t *testing.T) {
	b := newBotFixture(t, setupBotOff)
	ctx := context.Background()
	message := b.customer(t, "c1", "xin chào")
	b.requireThread(t, "bot agent off", message.ThreadID, types.ThreadWaiting, types.HandoffReasonBotOff)
	b.claim(t, b.sale, message.ThreadID)
	claimed := b.thread(t, message.ThreadID)
	_, err := b.messaging.ReturnThreadToBot(ctx, b.tenant, b.sale, message.ThreadID, claimed.Version)
	requirePlainStatus(t, "return while the bot is off", err, 409)
	if after := b.thread(t, message.ThreadID); after.Version != claimed.Version || after.State != types.ThreadMember {
		t.Fatal("a refused return must not change the conversation", after)
	}
	b.setBot(t, true, true)
	returned := b.returnToBot(t, b.sale, message.ThreadID)
	if returned.Thread.State != types.ThreadBot || returned.Turn == nil || !returned.Turn.BotSession() {
		t.Fatal("with the bot on, the handling member may return the conversation", returned)
	}
	b.claim(t, b.owner, message.ThreadID)
	b.setBot(t, false, true)
	_, err = b.messaging.ReturnThreadToBot(ctx, b.tenant, b.owner, message.ThreadID, b.thread(t, message.ThreadID).Version)
	requirePlainStatus(t, "return after the bot was turned off again", err, 409)
}

func TestSwitchingBotOffDropsQueuedJobsAndHandsOffTheNextMessage(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}

	// proposed: routed, its draft waits for review. quiet: routed, draft rejected, no live proposal.
	proposed := b.customer(t, "proposed", "alo")
	quiet := b.customer(t, "quiet", "alo")
	b.route(t)
	quietTurn := b.turnOf(t, quiet.ThreadID)
	if _, err := b.messaging.RejectDraft(ctx, b.tenant, b.peer, b.detail(t, quiet.ThreadID).Proposals[0].Proposal.DraftMessageID, quietTurn.Version); err != nil {
		t.Fatal(err)
	}
	// queued: its bot work has not been handled yet when the owner turns the bot agent off.
	queued := b.customer(t, "queued", "alo")
	started := len(b.ai.started)
	b.setBot(t, false, true)

	// Existing conversations are not moved by the switch itself.
	for _, thread := range []string{proposed.ThreadID, quiet.ThreadID, queued.ThreadID} {
		if turn := b.turnOf(t, thread); !turn.BotSession() || b.thread(t, thread).State != types.ThreadBot {
			t.Fatal("turning the bot off must not move existing conversations", turn)
		}
	}

	// The queued job is dropped without an AI call; its unanswered message is handed to the team.
	if b.route(t) != 1 || len(b.ai.started) != started {
		t.Fatal("a queued job must be dropped without calling the AI")
	}
	queuedTurn := loadTurn(t, b.db, b.tenant, b.turnOf(t, queued.ThreadID).ID)
	b.requireThread(t, "dropped job", queued.ThreadID, types.ThreadWaiting, types.HandoffReasonBotOff)
	if queuedTurn.Open() || queuedTurn.CloseCause != types.TurnCloseHandedOff || queuedTurn.HandoffReason != types.HandoffReasonBotOff {
		t.Fatalf("a dropped job closes the bot session handed off with reason bot_off: %+v", queuedTurn)
	}
	if rows := b.proposals(t, queuedTurn.ID); len(rows) != 0 {
		t.Fatal("the dropped work must carry no candidate", rows)
	}
	if d := botDecisions(t, b, queuedTurn.ID); len(d) != 1 || d[0].Outcome != types.ProposalHandedOff || d[0].Route != types.RouteHandoff {
		t.Fatalf("the bot_off handoff is recorded: %+v", d)
	}
	if auditCount(t, b.db, b.tenant, queuedTurn.ID, "messaging.handoff") != 1 {
		t.Fatal("the bot_off handoff must be audited")
	}

	// The session whose draft waits for review keeps it; asking the bot again is refused while it is off.
	proposedTurn := b.turnOf(t, proposed.ThreadID)
	if !proposedTurn.ReviewPending || len(b.detail(t, proposed.ThreadID).Proposals) != 1 {
		t.Fatal("a pending draft survives the switch", proposedTurn)
	}
	_, err := b.messaging.AskBot(ctx, b.tenant, b.peer, proposedTurn.ID, proposedTurn.Version)
	requirePlainStatus(t, "ask-bot while the bot is off", err, 409)

	// The next customer message on a bot session hands it to the team; nothing is routed.
	for _, thread := range []string{"quiet", "proposed"} {
		before := b.turnOf(t, b.customerThreadID(t, thread))
		message := b.customer(t, thread, "còn đó không")
		b.requireThread(t, thread, message.ThreadID, types.ThreadWaiting, types.HandoffReasonBotOff)
		closed := loadTurn(t, b.db, b.tenant, before.ID)
		if closed.Open() || closed.CloseCause != types.TurnCloseHandedOff || closed.HandoffReason != types.HandoffReasonBotOff || closed.ReviewPending {
			t.Fatalf("%s: the next message must close the bot session handed off with reason bot_off: %+v", thread, closed)
		}
		for _, row := range b.proposals(t, closed.ID) {
			if row.Status == types.ProposalRouting || row.Status == types.ProposalPending {
				t.Fatalf("%s: no live bot work may remain while the bot is off", thread)
			}
		}
		if auditCount(t, b.db, b.tenant, closed.ID, "messaging.handoff") != 1 {
			t.Fatalf("%s: the bot_off handoff must be audited", thread)
		}
	}
	if detail := b.detail(t, proposed.ThreadID); len(detail.Proposals) != 0 {
		t.Fatal("the old draft is superseded by the handoff", detail.Proposals)
	}
	if b.route(t) != 0 || len(b.ai.started) != started {
		t.Fatal("bot off must not call the AI")
	}
	if count, listed := b.waiting(t); count != 3 || len(listed) != 3 {
		t.Fatal("all three conversations now wait for staff", count, listed)
	}
}

// customerThreadID returns the simulator thread of key with the tenant's default agent.
func (b botFixture) customerThreadID(t *testing.T, key string) string {
	t.Helper()
	var row messagingmodel.Thread
	if err := b.db.Where("tenant_id = ? AND external_key = ?", b.tenant, key).Order("id DESC").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func TestBotOffHandsOffChannelMessageOnBotSession(t *testing.T) {
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setAgent(t, setupBotReview)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a")
	receive := func(id string) types.MessagingThread {
		t.Helper()
		receiveChannelText(t, f, connected[0], "psid-1", id, "alo")
		var row messagingmodel.Thread
		if err := f.db.Where("tenant_id = ? AND recipient_id = ?", f.tenant, "psid-1").First(&row).Error; err != nil {
			t.Fatal(err)
		}
		return b.thread(t, row.ID)
	}
	thread := receive("m1")
	turn := b.turnOf(t, thread.ID)
	if thread.State != types.ThreadBot || routingJobs(t, b, turn.ID) != 1 {
		t.Fatal("with an enabled bot agent, a channel message opens a bot session and is bot work", thread, turn)
	}
	b.setBot(t, false, true)
	// The queued job of m1 is still unhandled; m2 hands the conversation to the team at ingress.
	thread = receive("m2")
	requireThreadState(t, "m2", thread, types.ThreadWaiting, types.HandoffReasonBotOff)
	if closed := loadTurn(t, b.db, b.tenant, turn.ID); closed.Open() || closed.HandoffReason != types.HandoffReasonBotOff || len(b.proposals(t, turn.ID)) != 0 {
		t.Fatalf("ingress must close the bot session while the bot is off: %+v", closed)
	}
	// The old message's work is fenced by the closed session: the bot worker changes nothing.
	b.route(t)
	if after := b.thread(t, thread.ID); after.Version != thread.Version || len(b.proposals(t, turn.ID)) != 0 {
		t.Fatal("fenced work must not touch the conversation", after)
	}
}

func TestAutoSendSendsAIWrittenAnswers(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	shipping := b.activeScript(t, "phí ship", "Phí ship 30k ạ")
	cases := []struct {
		name, body string
		run        types.AIRun
		sent       string // expected bot message body
		status     string
	}{
		{"script hit", "giá áo", types.AIRun{}, "Dạ áo giá 200k ạ", types.ProposalAutoSent},
		{"ai selected script", "ship bao nhiêu", types.AIRun{Route: "script", ScriptID: shipping.ID}, "Phí ship 30k ạ", types.ProposalAutoSent},
		{"ai clarification", "alo", types.AIRun{Route: "clarify", Text: "Bạn hỏi mẫu nào ạ?"}, "Bạn hỏi mẫu nào ạ?", types.ProposalAutoSent},
		{"ai written answer", "áo len còn không", types.AIRun{Route: "generate", Text: "Dạ áo len còn ạ"}, "Dạ áo len còn ạ", types.ProposalAutoSent},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b.ai.run = tc.run
			message := b.customer(t, uuid.NewString(), tc.body)
			b.route(t)
			detail := b.detail(t, message.ThreadID)
			sent := outbound(detail)
			turn := detail.Conversation.Turn
			rows := b.proposals(t, turn.ID)
			if len(rows) == 0 || rows[0].Status != tc.status {
				t.Fatalf("case %d: unexpected proposals %+v", i, rows)
			}
			if len(sent) != 1 || sent[0].ActorID != types.BotActorID || sent[0].Body != tc.sent || turn.ReviewPending || !turn.BotSession() {
				t.Fatalf("expected an automatic send of %q on the bot session: %+v %+v", tc.sent, sent, turn)
			}
		})
	}
}

func TestPendingProposalWaitsForReviewAndBlocksExpiry(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	if count, _ := b.reviewing(t); count != 0 {
		t.Fatal("a session still being routed has nothing to review")
	}
	b.route(t)
	turn := b.turnOf(t, message.ThreadID)
	if !turn.BotSession() || !turn.ReviewPending {
		t.Fatalf("a pending draft on a bot session marks it for review: %+v", turn)
	}
	count, listed := b.reviewing(t)
	if listed[message.ThreadID].Turn == nil || listed[message.ThreadID].Turn.ID != turn.ID || !listed[message.ThreadID].Turn.ReviewPending || count != 1 {
		t.Fatal("the session must be counted and listed for review", count, listed)
	}
	if waiting, _ := b.waiting(t); waiting != 0 {
		t.Fatal("a bot session in review is not waiting for staff", waiting)
	}

	// The pending draft blocks the inactivity expiry.
	backdate(t, b.db, b.tenant, turn.ID, types.TurnInactivityWindow+time.Hour)
	if expireOnce(t, b.db) != 0 || b.turnOf(t, message.ThreadID).Lifecycle != types.TurnOpen {
		t.Fatal("a session whose draft waits for review must not expire")
	}

	// A newer customer message supersedes the draft: the session leaves review until the new draft is ready.
	b.customer(t, "c1", "alo alo")
	if turn = b.turnOf(t, message.ThreadID); turn.ReviewPending {
		t.Fatal("a superseded draft no longer holds the session")
	}
	b.route(t)
	turn = b.turnOf(t, message.ThreadID)
	p := b.detail(t, message.ThreadID).Proposals[0].Proposal
	if !turn.ReviewPending || p.Status != types.ProposalPending {
		t.Fatal("the new pending draft marks the session again", turn, p)
	}

	// Rejecting it resumes the normal rules: not in review, and the inactive session expires.
	if _, err := b.messaging.RejectDraft(ctx, b.tenant, b.peer, p.DraftMessageID, turn.Version); err != nil {
		t.Fatal(err)
	}
	turn = b.turnOf(t, message.ThreadID)
	if turn.ReviewPending || !turn.BotSession() || !turn.Open() {
		t.Fatal("rejecting must clear the review mark and keep the bot session", turn)
	}
	if count, listed := b.reviewing(t); count != 0 || len(listed) != 0 {
		t.Fatal("a rejected draft no longer counts for review", count, listed)
	}
	// The read model follows the conversation events, including out-of-order replays.
	projectAllEvents(t, b, true)
	if view := conversationView(t, b, message.ThreadID); view.ReviewPending || view.TurnVersion == nil || *view.TurnVersion != turn.Version {
		t.Fatal("replayed events must leave the projected review mark at the latest state", view)
	}
	backdate(t, b.db, b.tenant, turn.ID, types.TurnInactivityWindow+time.Hour)
	if expireOnce(t, b.db) != 1 || b.turnOf(t, message.ThreadID).Lifecycle != types.TurnClosed {
		t.Fatal("after the rejection the inactive session must expire")
	}
}

// Approving the draft takes the conversation over (E4): the bot's session closes and the approver's session has no
// review mark. The projected view ends at that state whatever order the snapshots arrive in.
func TestReviewMarkIsClearedByApprovalAndProjectedFromEvents(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	b.route(t)
	pending := b.turnOf(t, message.ThreadID)
	projectAllEvents(t, b, false)
	if view := conversationView(t, b, message.ThreadID); !view.ReviewPending || view.TurnVersion == nil || *view.TurnVersion != pending.Version {
		t.Fatal("the projected view must carry the review mark", view)
	}
	p := b.detail(t, message.ThreadID).Proposals[0].Proposal
	approval, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: pending.Version, ClientMessageID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	session := b.turnOf(t, message.ThreadID)
	if session.ID != approval.Turn.ID || session.ReviewPending || !session.HandledBy(b.sale) || b.thread(t, message.ThreadID).State != types.ThreadMember {
		t.Fatal("approving the draft opens the approver's session without a review mark", session)
	}
	// Replaying every snapshot newest-first, then oldest-first, must still end at the latest state.
	projectAllEvents(t, b, true)
	projectAllEvents(t, b, false)
	if view := conversationView(t, b, message.ThreadID); view.ReviewPending || deref(view.TurnID) != session.ID || view.State != types.ThreadMember {
		t.Fatal("an older snapshot with the review mark must not overwrite the newer state", view)
	}
}
