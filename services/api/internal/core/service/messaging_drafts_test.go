package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// Drafts (agent conversation migration P6a): the reply router writes a pending proposal's candidate as a draft
// message; approve, reject and ask-bot act on it with expected_turn_version; the legacy proposal routes stay
// equivalent.

// draftRow is a stored message's draft columns.
type draftRow struct {
	ID, Status, DraftState, ActorID, Body string
	AuthorAgentID                         *string
	CitedSourceIDs                        string
}

func draftsOf(t *testing.T, b botFixture, turn string) []draftRow {
	t.Helper()
	rows := []draftRow{}
	if err := b.db.Raw(`SELECT id, status, draft_state, actor_id, body, author_agent_id::text AS author_agent_id, cited_source_ids::text AS cited_source_ids
		FROM messaging_messages WHERE tenant_id = ? AND turn_id = ? AND draft_state <> 'none' ORDER BY id`, b.tenant, turn).Scan(&rows).Error; err != nil {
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

// liveDraft routes the turn's job and returns its pending proposal (with draft) and the turn.
func liveDraft(t *testing.T, b botFixture, thread string) (types.ReplyProposal, types.MessagingTurn) {
	t.Helper()
	b.route(t)
	detail := b.detail(t, thread)
	if len(detail.Proposals) != 1 || detail.Proposals[0].Proposal.Status != types.ProposalPending || detail.Proposals[0].Proposal.DraftMessageID == "" {
		t.Fatalf("want one pending proposal with a draft, got %+v", detail.Proposals)
	}
	for _, m := range detail.Messages {
		if m.Status == types.MessageStatusDraft || m.DraftState != types.DraftNone {
			t.Fatalf("a draft must not be conversation history: %+v", m)
		}
	}
	return detail.Proposals[0].Proposal, b.turnOf(t, thread)
}

func TestDraftWrittenByRouterIsNotHistory(t *testing.T) {
	b, refs := actionsFixture(t, types.ReplyModeSuggest)
	b.ai.run = types.AIRun{Route: "generate", Text: "Dạ áo giá 200k ạ", RequiresReview: true, CitedSourceIDs: []string{"fact:price"}}
	message := b.customer(t, "c1", "giá áo")
	p, turn := liveDraft(t, b, message.ThreadID)
	drafts := draftsOf(t, b, turn.ID)
	if len(drafts) != 1 || drafts[0].ID != p.DraftMessageID || drafts[0].Status != types.MessageStatusDraft || drafts[0].DraftState != types.DraftPending ||
		drafts[0].ActorID != types.BotActorID || drafts[0].Body != p.Text || drafts[0].AuthorAgentID == nil || *drafts[0].AuthorAgentID != refs.bot ||
		drafts[0].CitedSourceIDs != `["fact:price"]` {
		t.Fatalf("draft row %+v for proposal %+v", drafts, p)
	}
	if !turn.ReviewPending {
		t.Fatal("a pending bot draft keeps the turn waiting for review")
	}
	// Customer messages have no author agent; the session list does not count the draft.
	if authorOf(t, b, message.ID) != "" {
		t.Fatal("an inbound message has no author agent")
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
		t.Fatalf("one pending draft per turn: %+v", d)
	}
}

func TestDraftAutoSentCandidateHasNoDraft(t *testing.T) {
	b, _ := actionsFixture(t, types.ReplyModeAutoSend)
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	message := b.customer(t, "c1", "giá áo")
	b.route(t)
	turn := b.turnOf(t, message.ThreadID)
	if d := draftsOf(t, b, turn.ID); len(d) != 0 {
		t.Fatalf("an automatic send writes no draft: %+v", d)
	}
	if sent := outbound(b.detail(t, message.ThreadID)); len(sent) != 1 || sent[0].DraftState != types.DraftNone {
		t.Fatalf("auto-sent reply: %+v", sent)
	}
}

func TestDraftApproveAuthorityVersionAndReplay(t *testing.T) {
	ctx := context.Background()
	b, refs := actionsFixture(t, types.ReplyModeSuggest)
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần size nào ạ?"}
	message := b.customer(t, "c1", "alo")
	p, turn := liveDraft(t, b, message.ThreadID)
	approve := func(actor string, version int64, key, text string) (*types.MessagingMessage, error) {
		m, err := b.messaging.ApproveDraft(ctx, b.tenant, actor, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: version, ClientMessageID: key, Text: text})
		if err != nil {
			return m, err
		}
		return m, nil
	}

	// Input, identity and tenant scope come first.
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("missing version: %v", err)
	}
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, "nope", types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("invalid draft id: %v", err)
	}
	if _, err := b.messaging.ApproveDraft(ctx, b.other, b.owner, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()}); err == nil || (err.GetHttpStatus() != 404 && err.GetHttpStatus() != 403) {
		t.Fatalf("another tenant's draft: %v", err)
	}
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, message.ID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("a conversation message is not a draft: %v", err)
	}
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, "stranger", p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version, ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("non-member: %v", err)
	}
	// A stale version is a turn version conflict carrying the current turn; nothing is sent.
	_, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: turn.Version + 1, ClientMessageID: uuid.NewString()})
	if err == nil {
		t.Fatal("stale version accepted")
	}
	requireVersionConflict(t, "stale approve", err, turn)
	if d := draftsOf(t, b, turn.ID); d[0].DraftState != types.DraftPending {
		t.Fatal("a refused approve changes nothing")
	}

	// The approver claims the bot-handled turn with the send: a new conversation message, the draft approved.
	key := uuid.NewString()
	sent, err2 := approve(b.sale, turn.Version, key, "Bạn cần size M hay L ạ?")
	if err2 != nil || sent.Body != "Bạn cần size M hay L ạ?" || sent.ID == p.DraftMessageID || sent.Status == types.MessageStatusDraft {
		t.Fatalf("approve: %+v %v", sent, err2)
	}
	after := b.turnOf(t, message.ThreadID)
	if after.HandlingState() != "STAFF_ACTIVE" || *after.AssigneeID != b.sale || after.ReviewPending || after.ControlGeneration != turn.ControlGeneration+1 {
		t.Fatalf("approve claims the turn: %+v", after)
	}
	if d := draftsOf(t, b, turn.ID); len(d) != 1 || d[0].DraftState != types.DraftApproved || d[0].Body != p.Text {
		t.Fatalf("approved draft keeps the bot's text: %+v", d)
	}
	rows := b.proposals(t, turn.ID)
	if rows[len(rows)-1].Status != types.ProposalSent || rows[len(rows)-1].Edited == nil || !*rows[len(rows)-1].Edited || *rows[len(rows)-1].SentMessageID != sent.ID {
		t.Fatalf("the proposal records the send: %+v", rows[len(rows)-1])
	}
	if authorOf(t, b, sent.ID) != refs.agents[b.sale] {
		t.Fatal("the sent reply is authored by the approver's agent")
	}
	// A retry replays the original message even though the version moved on; also through the legacy route.
	again, err2 := approve(b.sale, turn.Version, key, "Bạn cần size M hay L ạ?")
	if err2 != nil || again.ID != sent.ID {
		t.Fatalf("replay: %+v %v", again, err2)
	}
	legacy, err3 := b.messaging.SendProposal(ctx, b.tenant, b.sale, turn.ID, p.ID, types.ProposalSendInput{ClientMessageID: key, Text: "Bạn cần size M hay L ạ?"})
	if err3 != nil || legacy.ID != sent.ID {
		t.Fatalf("legacy replay: %+v %v", legacy, err3)
	}
	if _, err := approve(b.sale, turn.Version, key, "khác"); err == nil {
		t.Fatal("same key with different text must conflict")
	}
	// Decided: a second approval is a plain conflict.
	if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: after.Version, ClientMessageID: uuid.NewString()}); err == nil || err.GetHttpStatus() != 409 {
		t.Fatalf("approved twice: %v", err)
	}
}

func TestDraftStaleAndStaffRules(t *testing.T) {
	ctx := context.Background()
	b, refs := actionsFixture(t, types.ReplyModeSuggest)
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	p, turn := liveDraft(t, b, message.ThreadID)

	// A claim fences the bot draft: it stays pending but can never be sent; it can be rejected.
	claimed, err := b.messaging.TransferTurn(ctx, b.tenant, b.sale, turn.ID, types.TurnTransferInput{ExpectedVersion: turn.Version, ToAgentID: refs.agents[b.sale]})
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.messaging.ApproveDraft(ctx, b.tenant, b.sale, p.DraftMessageID, types.DraftApproveInput{ExpectedVersion: claimed.Version, ClientMessageID: uuid.NewString()})
	requirePlainStatus(t, "stale draft", err, 409)
	// Another member may not reject a draft on a turn someone holds; the assignee may.
	_, err = b.messaging.RejectDraft(ctx, b.tenant, b.peer, p.DraftMessageID, claimed.Version)
	requirePlainStatus(t, "peer reject", err, 403)
	_, err = b.messaging.RejectDraft(ctx, b.tenant, b.sale, p.DraftMessageID, claimed.Version+1)
	requireVersionConflict(t, "stale reject", err, *claimed)
	rejected, err := b.messaging.RejectDraft(ctx, b.tenant, b.sale, p.DraftMessageID, claimed.Version)
	if err != nil || rejected.ID != turn.ID {
		t.Fatalf("reject: %+v %v", rejected, err)
	}
	if d := draftsOf(t, b, turn.ID); d[0].DraftState != types.DraftRejected {
		t.Fatalf("rejected draft: %+v", d)
	}
	if rows := b.proposals(t, turn.ID); rows[0].Status != types.ProposalDiscarded || *rows[0].DecidedBy != b.sale {
		t.Fatalf("the proposal records the discard: %+v", rows[0])
	}
	_, err = b.messaging.RejectDraft(ctx, b.tenant, b.sale, p.DraftMessageID, claimed.Version)
	requirePlainStatus(t, "rejected twice", err, 409)

	// ask_bot on the staffed turn: assignee only, at the current version; the new draft is never sent automatically.
	current := b.turnOf(t, message.ThreadID)
	_, err = b.messaging.AskBot(ctx, b.tenant, b.peer, turn.ID, current.Version)
	requirePlainStatus(t, "peer ask-bot", err, 403)
	_, err = b.messaging.AskBot(ctx, b.tenant, b.sale, turn.ID, current.Version+1)
	requireVersionConflict(t, "stale ask-bot", err, current)
	job, err := b.messaging.AskBot(ctx, b.tenant, b.sale, turn.ID, current.Version)
	if err != nil || job.Status != types.ProposalRouting || job.RequestedBy != b.sale {
		t.Fatalf("ask-bot: %+v %v", job, err)
	}
	next, _ := liveDraft(t, b, message.ThreadID)
	if next.ID != job.ID || next.Stale(b.turnOf(t, message.ThreadID)) {
		t.Fatalf("the requested draft answers at the current control: %+v", next)
	}
	// The legacy discard rejects the same draft.
	if _, err := b.messaging.DiscardProposal(ctx, b.tenant, b.sale, turn.ID, next.ID); err != nil {
		t.Fatal(err)
	}
	if d := draftsOf(t, b, turn.ID); len(d) != 2 || d[1].DraftState != types.DraftRejected {
		t.Fatalf("legacy discard rejects the draft: %+v", d)
	}
}
