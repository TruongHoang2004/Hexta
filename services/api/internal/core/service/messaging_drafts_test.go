//go:build w7b

package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// Drafts (agent conversation migration P6a; EPIC-013 R4): the bot's pending answer is a draft message that its
// proposal links to its session (a message carries no session). Approve, reject and ask-bot are session actions with
// expected_turn_version. Approving a draft of the bot's session takes the conversation over (E4); a draft a member
// asked for on their own session is theirs alone to send.

// draftRow is a stored message's draft columns.
type draftRow struct {
	ID, Status, DraftState, ActorID, Body string
	AuthorAgentID                         *string
	CitedSourceIDs                        string
}

// draftsOf lists the drafts of a session's proposals, oldest first.
func draftsOf(t *testing.T, b botFixture, turn string) []draftRow {
	t.Helper()
	rows := []draftRow{}
	if err := b.db.Raw(`SELECT m.id, m.status, m.draft_state, m.actor_id, m.body, m.author_agent_id::text AS author_agent_id, m.cited_source_ids::text AS cited_source_ids
		FROM messaging_messages m JOIN messaging_reply_proposals p ON p.tenant_id = m.tenant_id AND p.draft_message_id = m.id
		WHERE m.tenant_id = ? AND p.turn_id = ? AND m.draft_state <> 'none' ORDER BY m.id`, b.tenant, turn).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func authorOf(t *testing.T, b botFixture, message string) string {
	t.Helper()
	var author *string
	if err := b.db.Raw(`SELECT author_agent_id::text FROM messaging_messages WHERE tenant_id = ? AND id = ?`, b.tenant, message).Scan(&author).Error; err != nil {
		t.Fatal(err)
	}
	if author == nil {
		return ""
	}
	return *author
}

// liveDraft routes the thread's work and returns the latest session's pending proposal (with draft) and the session.
func liveDraft(t *testing.T, b botFixture, thread string) (types.ReplyProposal, types.MessagingTurn) {
	t.Helper()
	b.route(t)
	detail := b.detail(t, thread)
	if len(detail.Proposals) != 1 || detail.Proposals[0].Proposal.Status != types.ProposalPending || detail.Proposals[0].Proposal.DraftMessageID == "" {
		t.Fatalf("want one pending proposal with a draft, got %+v", detail.Proposals)
	}
	for _, m := range detail.Messages {
		if m.Status == types.MessageStatusDraft || m.DraftState != types.DraftNone || m.ThreadSeq < 1 {
			t.Fatalf("a draft must not be conversation history: %+v", m)
		}
	}
	return detail.Proposals[0].Proposal, b.turnOf(t, thread)
}

// fbNarrowTeam moves the default bot agent to a new team of exactly members, so the others are outside its team (E8).
func fbNarrowTeam(t *testing.T, b botFixture, members ...string) {
	t.Helper()
	ctx := context.Background()
	team, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Bot desk " + uuid.NewString()[:8], MemberIDs: members})
	if err != nil {
		t.Fatal(err)
	}
	bot, _ := b.tenantAgents(t)
	if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, bot.ID, types.AgentInput{Name: bot.Name, TeamID: team.ID, Enabled: bot.Status == types.AgentStatusActive,
		ReviewRequired: bot.ReviewPolicy != types.ReviewPolicyNone, InactivityMinutes: bot.InactivityMinutes, Default: bot.Default}); err != nil {
		t.Fatal(err)
	}
}

func TestDraftWrittenByRouterIsNotHistory(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	b.ai.run = types.AIRun{Route: "generate", Text: "Dạ áo giá 200k ạ", RequiresReview: true, CitedSourceIDs: []string{"fact:price"}}
	message := b.customer(t, "c1", "giá áo")
	p, turn := liveDraft(t, b, message.ThreadID)
	drafts := draftsOf(t, b, turn.ID)
	if len(drafts) != 1 || drafts[0].ID != p.DraftMessageID || drafts[0].Status != types.MessageStatusDraft || drafts[0].DraftState != types.DraftPending ||
		drafts[0].ActorID != types.BotActorID || drafts[0].Body != p.Text || drafts[0].AuthorAgentID == nil || *drafts[0].AuthorAgentID != b.botAgentID(t) ||
		drafts[0].CitedSourceIDs != `["fact:price"]` {
		t.Fatalf("draft row %+v for proposal %+v", drafts, p)
	}
	if !turn.BotSession() || !turn.ReviewPending {
		t.Fatal("a pending bot draft keeps the bot's session waiting for review", turn)
	}
	// A draft takes no thread number (E7); customer messages have no author agent; the session counts no draft.
	if authorOf(t, b, message.ID) != "" {
		t.Fatal("an inbound message has no author agent")
	}
	if thread := b.thread(t, message.ThreadID); thread.LastSeq != 1 {
		t.Fatalf("the draft must not take a thread number: %+v", thread)
	}
	sessions, err := b.messaging.Sessions(context.Background(), b.tenant, b.sale, message.ThreadID, types.MessagingQuery{Limit: 10})
	if err != nil || len(sessions.Items) != 1 || sessions.Items[0].MessageCount != 1 {
		t.Fatalf("sessions must not count drafts: %+v %v", sessions, err)
	}

	// A newer customer message supersedes the proposal and rejects its draft; the next draft is the only pending one.
	b.customer(t, "c1", "còn không")
	if d := draftsOf(t, b, turn.ID); len(d) != 1 || d[0].DraftState != types.DraftRejected {
		t.Fatalf("superseded draft: %+v", d)
	}
	next, _ := liveDraft(t, b, message.ThreadID)
	if d := draftsOf(t, b, turn.ID); len(d) != 2 || d[1].ID != next.DraftMessageID || d[1].DraftState != types.DraftPending {
		t.Fatalf("one pending draft per session: %+v", d)
	}
}

func TestDraftAutoSentCandidateHasNoDraft(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	message := b.customer(t, "c1", "giá áo")
	b.route(t)
	turn := b.turnOf(t, message.ThreadID)
	if d := draftsOf(t, b, turn.ID); len(d) != 0 {
		t.Fatalf("an automatic send writes no draft: %+v", d)
	}
	if sent := outbound(b.detail(t, message.ThreadID)); len(sent) != 1 || sent[0].DraftState != types.DraftNone || sent[0].ThreadSeq != 2 {
		t.Fatalf("auto-sent reply: %+v", sent)
	}
}

// Approving the bot's draft takes the conversation over (E4): the bot's session closes (taken_over), the approver's
// session opens and the reply is its first message. Only a member of the thread agent's team or the owner may.
func TestDraftApproveTakesOverAuthorityVersionAndReplay(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần size nào ạ?"}
	message := b.customer(t, "c1", "alo")
	p, turn := liveDraft(t, b, message.ThreadID)
	approve := func(actor string, version int64, key, text string) (*types.DraftApproval, error) {
		result, err := b.messaging.ApproveDraft(ctx, b.tenant, actor, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: version, ClientMessageID: key, Text: text})
		if err != nil {
			return result, err
		}
		return result, nil
	}

	// Input, identity and tenant scope come first.
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("missing version: %v", err)
	}
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: "not-a-uuid"}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("invalid client message id: %v", err)
	}
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, "nope", types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("invalid draft id: %v", err)
	}
	if _, err := b.messaging.ApproveDraft(ctx, b.other, b.owner, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("another tenant's draft: %v", err)
	}
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, message.ID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("a conversation message is not a draft: %v", err)
	}
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, "stranger", p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("non-member: %v", err)
	}
	// A member outside the bot agent's team may not take the conversation (E8).
	fbNarrowTeam(t, b, b.sale)
	_, err := b.messaging.ApproveDraft(ctx, b.tenant, b.peer, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()})
	requirePlainStatus(t, "member outside the team", err, 403)
	// A stale version is a turn version conflict carrying the current session; nothing is sent.
	_, err = b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version + 1, ClientMessageID: uuid.NewString()})
	requireVersionConflict(t, "stale approve", err, turn)
	if d := draftsOf(t, b, turn.ID); d[0].DraftState != types.DraftPending || len(outbound(b.detail(t, message.ThreadID))) != 0 {
		t.Fatal("a refused approve changes nothing")
	}
	fbRequireBotSession(t, b, "refused approvals", message.ThreadID)

	// The team member approves an edited reply: the bot's session closes, the approver's session holds the reply.
	key := uuid.NewString()
	result, err := approve(b.sale, turn.Version, key, "Bạn cần size M hay L ạ?")
	if err != nil {
		t.Fatal(err)
	}
	sent, session := result.Message, result.Turn
	if sent.Body != "Bạn cần size M hay L ạ?" || sent.ID == p.DraftMessageID || sent.Status == types.MessageStatusDraft || sent.ThreadSeq != 2 {
		t.Fatalf("approve: %+v", sent)
	}
	if !session.HandledBy(b.sale) || session.ID == turn.ID || session.FirstSeq != 2 || result.Thread.State != types.ThreadMember {
		t.Fatalf("the approval answers with the approver's new session: %+v %+v", session, result.Thread)
	}
	if closed := loadTurn(t, b.db, b.tenant, turn.ID); closed.Open() || closed.CloseCause != types.TurnCloseTakenOver || closed.ClosedBy != b.sale || closed.ReviewPending {
		t.Fatalf("the bot's session closes taken over: %+v", closed)
	}
	if current := b.turnOf(t, message.ThreadID); current.ID != session.ID || !current.HandledBy(b.sale) {
		t.Fatalf("the member's session is the thread's open session: %+v", current)
	}
	if d := draftsOf(t, b, turn.ID); len(d) != 1 || d[0].DraftState != types.DraftApproved || d[0].Body != p.Text {
		t.Fatalf("approved draft keeps the bot's text: %+v", d)
	}
	rows := b.proposals(t, turn.ID)
	if last := rows[len(rows)-1]; last.Status != types.ProposalSent || last.Edited == nil || !*last.Edited || deref(last.SentMessageID) != sent.ID || deref(last.DecidedBy) != b.sale {
		t.Fatalf("the proposal records the send: %+v", last)
	}
	if authorOf(t, b, sent.ID) != "" || sent.ActorID != b.sale {
		t.Fatal("a member's reply is the member's, not the bot agent's")
	}
	if auditCount(t, b.db, b.tenant, session.ID, "messaging.proposal_sent") != 1 {
		t.Fatal("the approval is audited on the session it was sent in")
	}
	// A retry replays the original message and the session it went to, though the version moved on.
	again, err := approve(b.sale, turn.Version, key, "Bạn cần size M hay L ạ?")
	if err != nil || again.Message.ID != sent.ID || again.Turn.ID != session.ID {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if _, err := approve(b.sale, turn.Version, key, "khác"); err == nil {
		t.Fatal("same key with different text must conflict")
	}
	// Decided: a second approval of the draft is a conflict, at any version.
	for _, version := range []int64{session.Version, loadTurn(t, b.db, b.tenant, turn.ID).Version} {
		if _, err := approve(b.sale, version, uuid.NewString(), ""); err == nil || err.GetHttpStatus() != 409 {
			t.Fatalf("approved twice at %d: %v", version, err)
		}
	}
	if len(outbound(b.detail(t, message.ThreadID))) != 1 {
		t.Fatal("exactly one reply reached the customer")
	}
}

// The tenant owner may approve the bot's draft even outside the bot agent's team (E8), and takes the conversation.
func TestDraftOwnerApprovesOutsideTheTeam(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	fbNarrowTeam(t, b, b.sale)
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	p, turn := liveDraft(t, b, message.ThreadID)
	result, err := b.messaging.ApproveDraft(ctx, b.tenant, b.owner, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()})
	if err != nil || !result.Turn.HandledBy(b.owner) || result.Message.Body != p.Text {
		t.Fatalf("owner approval: %+v %v", result, err)
	}
	b.requireThread(t, "owner approval", message.ThreadID, types.ThreadMember, "")
	if rows := b.proposals(t, turn.ID); rows[0].Edited == nil || *rows[0].Edited {
		t.Fatalf("an unedited approval: %+v", rows[0])
	}
}

func TestDraftStaleAndStaffRules(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	p, bot := liveDraft(t, b, message.ThreadID)

	// A claim closes the bot's session and rejects its draft: it can never be sent nor rejected again.
	claimed := b.claim(t, b.sale, message.ThreadID)
	member := *claimed.Turn
	if d := draftsOf(t, b, bot.ID); d[0].DraftState != types.DraftRejected {
		t.Fatalf("the takeover rejects the bot's draft: %+v", d)
	}
	closed := loadTurn(t, b.db, b.tenant, bot.ID)
	for _, version := range []int64{member.Version, closed.Version} {
		_, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: version, ClientMessageID: uuid.NewString()})
		if err == nil || err.GetHttpStatus() != 409 {
			t.Fatalf("a draft of a closed session at %d: %v", version, err)
		}
	}
	_, err := b.messaging.RejectDraft(ctx, b.tenant, b.sale, p.DraftMessageID, closed.Version+1)
	requireVersionConflict(t, "stale reject", err, closed)
	_, err = b.messaging.RejectDraft(ctx, b.tenant, b.sale, p.DraftMessageID, closed.Version)
	requirePlainStatus(t, "superseded draft", err, 409)
	if len(outbound(b.detail(t, message.ThreadID))) != 0 {
		t.Fatal("nothing was sent")
	}

	// Ask-bot on the member's session: the handling member only, at the current version; never sent automatically.
	_, err = b.messaging.AskBot(ctx, b.tenant, b.peer, member.ID, member.Version)
	requirePlainStatus(t, "another member's ask-bot", err, 403)
	_, err = b.messaging.AskBot(ctx, b.tenant, b.owner, member.ID, member.Version)
	requirePlainStatus(t, "owner ask-bot on a member's session", err, 403)
	_, err = b.messaging.AskBot(ctx, b.tenant, b.sale, member.ID, member.Version+1)
	requireVersionConflict(t, "stale ask-bot", err, member)
	_, err = b.messaging.AskBot(ctx, b.tenant, b.sale, bot.ID, closed.Version)
	requirePlainStatus(t, "ask-bot on the closed bot session", err, 409)
	job, err := b.messaging.AskBot(ctx, b.tenant, b.sale, member.ID, member.Version)
	if err != nil || job.Status != types.ProposalRouting || job.RequestedBy != b.sale || job.TurnID != member.ID || job.TriggerMessageID != message.ID {
		t.Fatalf("ask-bot answers the thread's newest customer message: %+v %v", job, err)
	}
	next, current := liveDraft(t, b, message.ThreadID)
	if next.ID != job.ID || next.Stale(current) || next.RequestedBy != b.sale || current.ID != member.ID || !current.HandledBy(b.sale) {
		t.Fatalf("the requested draft is for the member's own session: %+v %+v", next, current)
	}
	if len(outbound(b.detail(t, message.ThreadID))) != 0 {
		t.Fatal("a requested draft is never sent automatically")
	}
	// Only that member sends it; another member may not reject it, the owner may.
	for _, actor := range []string{b.peer, b.owner} {
		_, err = b.messaging.ApproveDraft(ctx, b.tenant, actor, next.DraftMessageID, types.DraftApproveInput{ExpectedVersion: current.Version, ClientMessageID: uuid.NewString()})
		requirePlainStatus(t, actor+" approves the member's draft", err, 403)
	}
	_, err = b.messaging.RejectDraft(ctx, b.tenant, b.peer, next.DraftMessageID, current.Version)
	requirePlainStatus(t, "another member rejects", err, 403)
	rejected, err := b.messaging.RejectDraft(ctx, b.tenant, b.owner, next.DraftMessageID, current.Version)
	if err != nil || rejected.ID != member.ID || !rejected.HandledBy(b.sale) {
		t.Fatalf("owner reject: %+v %v", rejected, err)
	}
	if d := draftsOf(t, b, member.ID); len(d) != 1 || d[0].DraftState != types.DraftRejected {
		t.Fatalf("rejected draft: %+v", d)
	}
	if rows := b.proposals(t, member.ID); rows[0].Status != types.ProposalDiscarded || deref(rows[0].DecidedBy) != b.owner {
		t.Fatalf("the proposal records the discard: %+v", rows[0])
	}
	_, err = b.messaging.RejectDraft(ctx, b.tenant, b.owner, next.DraftMessageID, rejected.Version)
	requirePlainStatus(t, "rejected twice", err, 409)

	// A second request: the member sends it edited, in their own session; nothing changes hands.
	current = b.turnOf(t, message.ThreadID)
	if _, err := b.messaging.AskBot(ctx, b.tenant, b.sale, member.ID, current.Version); err != nil {
		t.Fatal(err)
	}
	again, current := liveDraft(t, b, message.ThreadID)
	result, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, again.DraftMessageID, types.DraftApproveInput{ExpectedVersion: current.Version, ClientMessageID: uuid.NewString(), Text: "Dạ mình cần gì ạ?"})
	if err != nil || result.Turn.ID != member.ID || result.Message.Body != "Dạ mình cần gì ạ?" || result.Message.ActorID != b.sale {
		t.Fatalf("the member sends their draft in their own session: %+v %v", result, err)
	}
	b.requireThread(t, "member's draft sent", message.ThreadID, types.ThreadMember, "")
}

// On the bot's session a team member (or the owner) may reject the bot's draft; that clears the review mark without
// changing the handler. A member outside the agent's team may not.
func TestDraftRejectOnBotSession(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	fbNarrowTeam(t, b, b.sale)
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	p, turn := liveDraft(t, b, message.ThreadID)
	_, err := b.messaging.RejectDraft(ctx, b.tenant, b.peer, p.DraftMessageID, turn.Version)
	requirePlainStatus(t, "member outside the team", err, 403)
	_, err = b.messaging.RejectDraft(ctx, b.tenant, "stranger", p.DraftMessageID, turn.Version)
	requirePlainStatus(t, "non-member", err, 403)
	_, err = b.messaging.RejectDraft(ctx, b.tenant, b.sale, p.DraftMessageID, 0)
	requirePlainStatus(t, "missing version", err, 400)
	rejected, err := b.messaging.RejectDraft(ctx, b.tenant, b.sale, p.DraftMessageID, turn.Version)
	if err != nil || !rejected.BotSession() || rejected.ReviewPending || rejected.Version != turn.Version+1 {
		t.Fatalf("reject keeps the bot's session and clears the review mark: %+v %v", rejected, err)
	}
	if after := fbRequireBotSession(t, b, "rejected", message.ThreadID); after.ID != turn.ID || after.ReviewPending {
		t.Fatalf("the handler does not change: %+v", after)
	}
	if rows := b.proposals(t, turn.ID); rows[0].Status != types.ProposalDiscarded || deref(rows[0].DecidedBy) != b.sale {
		t.Fatalf("the discard is recorded: %+v", rows[0])
	}
	if len(outbound(b.detail(t, message.ThreadID))) != 0 {
		t.Fatal("a rejected draft sends nothing")
	}
}
