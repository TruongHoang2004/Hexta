package service

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/knowledgemodel"
	"github.com/google/uuid"
)

// Owner decisions 2026-12-04: opted-in tenants let the bot send its own written answers, and every staff review of an
// AI answer becomes a masked example the answer model reads.

// writtenAnswer is a model-written AI run that passes every per-answer gate of the written opt-in.
func writtenAnswer() types.AIRun {
	run := groundedAnswer()
	run.Reason = "knowledge_answer_review"
	run.Text = "Dạ mẫu này còn hàng size L, giá 199000đ ạ"
	return run
}

func TestAutoWrittenEligibleGates(t *testing.T) {
	base := aiCandidate(types.ReplyProposal{ID: "j"}, writtenAnswer(), nil)
	if !autoWrittenEligible(*base) || autoAnswerEligible(*base) {
		t.Fatalf("a written answer is eligible only for the written opt-in: %+v", base)
	}
	for name, change := range map[string]func(*types.ReplyCandidate){
		"masked contact":  func(c *types.ReplyCandidate) { c.Reason = "knowledge_answer_masked" },
		"template":        func(c *types.ReplyCandidate) { c.Reason = "knowledge_answer" },
		"simulated":       func(c *types.ReplyCandidate) { c.Simulated = true },
		"no citation":     func(c *types.ReplyCandidate) { c.CitedSourceIDs = nil },
		"keyword router":  func(c *types.ReplyCandidate) { c.Router = "deterministic" },
		"router fallback": func(c *types.ReplyCandidate) { c.RouterFallbackReason = "jev_low_probability" },
		"low probability": func(c *types.ReplyCandidate) { c.RouteProbability = types.AutoAnswerMinRouteProbability - 0.01 },
		"low confidence":  func(c *types.ReplyCandidate) { c.Confidence = types.AutoAnswerMinConfidence - 0.01 },
		"clarify":         func(c *types.ReplyCandidate) { c.Route = types.RouteClarify },
	} {
		candidate := *base
		candidate.CitedSourceIDs = append([]string(nil), base.CitedSourceIDs...)
		change(&candidate)
		if autoWrittenEligible(candidate) {
			t.Errorf("%s: must not be eligible", name)
		}
	}
}

func TestMaskReviewText(t *testing.T) {
	text := "Chào chị Lan, Nguyễn Thị Lan ơi đơn HX-1042 giao tới 0912 345 678 hoặc +84912345678, mail lan.nguyen@gmail.com. Lanh lợi"
	got := maskReviewText(text, customerNames("Nguyễn Thị Lan"), []string{"HX-1042"})
	for _, leaked := range []string{"Lan,", "Nguyễn", "HX-1042", "0912", "+849", "gmail"} {
		if strings.Contains(got, leaked) {
			t.Errorf("%q leaked in %q", leaked, got)
		}
	}
	for _, kept := range []string{reviewMaskName, reviewMaskOrder, reviewMaskPhone, reviewMaskEmail, "Lanh lợi", "Chào chị"} {
		if !strings.Contains(got, kept) {
			t.Errorf("%q missing in %q", kept, got)
		}
	}
	if got := maskReviewText("giá 199000đ, còn 35 cái", nil, nil); got != "giá 199000đ, còn 35 cái" {
		t.Errorf("prices and counts must stay: %q", got)
	}
}

func TestReviewKnowledgeAndRankCursor(t *testing.T) {
	example := &types.ReviewExample{ID: "e1", Outcome: types.ReviewOutcomeEdited, Question: "còn size L không", AIText: "Dạ còn ạ",
		FinalText: "Dạ còn size L ạ", Priority: types.ReviewPriorityHigh, Revision: 3}
	source := reviewKnowledge(example)
	if source.Upsert == nil || source.Upsert.SourceType != types.KnowledgeSourceReview || source.Revision != 3 ||
		source.Upsert.Attributes["priority"] != "high" || source.Upsert.Attributes["staff_reply"] != "Dạ còn size L ạ" ||
		!strings.Contains(source.Upsert.Body, "còn size L không") {
		t.Fatalf("unexpected review source %+v", source.Upsert)
	}
	if gone := reviewKnowledge(nil); gone.Upsert != nil || gone.Revision != knowledgeGoneRevision {
		t.Fatal("a missing example is removed")
	}
	example.DeletedAt = &example.CreatedAt
	if deleted := reviewKnowledge(example); deleted.Upsert != nil {
		t.Fatal("a deleted example is removed")
	}
	id := uuid.NewString()
	if rank, thread, ok := types.ParseRankCursor(types.RankCursor(2, id)); !ok || rank != 2 || thread != id {
		t.Fatal("rank cursor round trip")
	}
	for _, bad := range []string{id, "9_" + id, "x_" + id, "12_" + id} {
		if _, _, ok := types.ParseRankCursor(bad); ok {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func (b botFixture) optInWritten(t *testing.T, on bool) (types.ReplySettingsView, error) {
	t.Helper()
	ctx := context.Background()
	current, err := b.settings.Get(ctx, b.tenant, b.owner)
	if err != nil {
		t.Fatal(err)
	}
	view, appErr := b.settings.Update(ctx, b.tenant, b.owner, types.ReplySettingsUpdate{Mode: current.Mode, ExpectedVersion: current.Version, AutoSendWrittenAnswers: &on})
	if appErr != nil {
		return view, appErr
	}
	return view, nil
}

func TestWrittenAnswersAutoSendOnlyForOptedInReadyTenant(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeAutoSend)
	if _, err := b.optInWritten(t, true); err == nil {
		t.Fatal("the written opt-in requires the readiness bar")
	}
	b.reviewAnswers(t, int(types.AutoAnswerMinReviewed), 0)
	// The template opt-in alone does not send written answers.
	if _, err := b.optIn(t, true); err != nil {
		t.Fatal(err)
	}
	b.ai.run = writtenAnswer()
	held := b.customer(t, "written-held", "size L còn không")
	b.route(t)
	if d := b.detail(t, held.ThreadID); len(outbound(d)) != 0 || !d.Conversation.Turn.ReviewPending {
		t.Fatal("a written answer must wait for staff without the written opt-in")
	}
	view, err := b.optInWritten(t, true)
	if err != nil || !view.AutoSendWrittenAnswers {
		t.Fatalf("a ready tenant may opt in: %+v %v", view, err)
	}
	b.ai.run = writtenAnswer()
	sent := b.customer(t, "written-sent", "size L còn không")
	b.route(t)
	detail := b.detail(t, sent.ThreadID)
	rows := b.proposals(t, detail.Conversation.Turn.ID)
	if len(outbound(detail)) != 1 || rows[0].Status != types.ProposalAutoSent {
		t.Fatalf("an opted-in written answer must be sent by the bot: %+v", rows[0])
	}
	masked := writtenAnswer()
	masked.Reason = "knowledge_answer_masked"
	b.ai.run = masked
	m := b.customer(t, "written-masked", "size L còn không")
	b.route(t)
	if d := b.detail(t, m.ThreadID); len(outbound(d)) != 0 {
		t.Fatal("an answer with a masked contact must wait for staff")
	}
	// Leaving auto_send clears both opt-ins.
	b.setMode(t, types.ReplyModeSuggest)
	if view, _ := b.settings.Get(context.Background(), b.tenant, b.owner); view.AutoSendWrittenAnswers || view.AutoSendAnswers {
		t.Fatal("leaving auto_send must clear the opt-ins")
	}
	on := true
	if _, err := b.settings.Update(context.Background(), b.tenant, b.owner, types.ReplySettingsUpdate{Mode: types.ReplyModeSuggest, ExpectedVersion: view.Version + 1, AutoSendWrittenAnswers: &on}); err == nil || err.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("the written opt-in requires auto_send: %v", err)
	}
}

func (b botFixture) examples(t *testing.T) []knowledgemodel.ReviewExample {
	t.Helper()
	rows := []knowledgemodel.ReviewExample{}
	if err := b.db.Where("tenant_id = ?", b.tenant).Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestStaffReviewsBecomeMaskedExamples(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	// Sent unedited and edited (reviewAnswers edits the first one).
	b.reviewAnswers(t, 2, 1)
	// Discarded, with the customer's name and phone in the question.
	b.ai.run = writtenAnswer()
	message := b.customer(t, "discard-"+uuid.NewString()[:8], "Customer đây, gọi 0912345678 giúp mình nhé")
	b.route(t)
	detail := b.detail(t, message.ThreadID)
	if _, err := b.messaging.DiscardProposal(ctx, b.tenant, b.owner, detail.Conversation.Turn.ID, detail.Proposals[0].Proposal.ID); err != nil {
		t.Fatal(err)
	}
	// A script proposal is not an example.
	b.activeScript(t, "giờ mở cửa", "Shop mở cửa 8h-22h ạ")
	script := b.customer(t, "script-"+uuid.NewString()[:8], "giờ mở cửa")
	b.route(t)
	if d := b.detail(t, script.ThreadID); len(d.Proposals) == 1 {
		if _, err := b.messaging.SendProposal(ctx, b.tenant, b.owner, d.Conversation.Turn.ID, d.Proposals[0].Proposal.ID, types.ProposalSendInput{ClientMessageID: uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
	}

	rows := b.examples(t)
	if len(rows) != 3 {
		t.Fatalf("expected 3 examples (edited, sent, discarded), got %d", len(rows))
	}
	outcomes := map[string]knowledgemodel.ReviewExample{}
	for _, row := range rows {
		outcomes[row.Outcome] = row
	}
	if outcomes[types.ReviewOutcomeEdited].FinalText == outcomes[types.ReviewOutcomeEdited].AIText || outcomes[types.ReviewOutcomeSent].FinalText != outcomes[types.ReviewOutcomeSent].AIText {
		t.Fatalf("sent and edited texts: %+v", outcomes)
	}
	discarded := outcomes[types.ReviewOutcomeDiscarded]
	if discarded.FinalText != "" || strings.Contains(discarded.Question, "0912") || strings.Contains(discarded.Question, "Customer") ||
		!strings.Contains(discarded.Question, reviewMaskName) || !strings.Contains(discarded.Question, reviewMaskPhone) {
		t.Fatalf("the discarded example must be masked: %+v", discarded)
	}
	var jobs int64
	if err := b.db.Table("knowledge_sync_jobs").Where("tenant_id = ? AND source_type = ?", b.tenant, types.KnowledgeSourceReview).Count(&jobs).Error; err != nil || jobs != 3 {
		t.Fatalf("each example enqueues a knowledge sync: %d %v", jobs, err)
	}

	// Owner list, filter, priority sort, priority change and delete.
	knowledge := NewKnowledgeService(repository.NewKnowledgeRepository(b.db))
	page, err := knowledge.ListReviewExamples(ctx, b.tenant, b.sale, types.ReviewExampleQuery{Outcome: types.ReviewOutcomeDiscarded})
	if err != nil || page.Total != 1 || page.CanManage || page.Items[0].ID != discarded.ID {
		t.Fatalf("filtered list: %+v %v", page, err)
	}
	if _, err := knowledge.UpdateReviewExamplePriority(ctx, b.tenant, b.sale, discarded.ID, types.ReviewPriorityHigh, 1); err == nil || err.HTTPStatus != http.StatusForbidden {
		t.Fatalf("only the owner changes priority: %v", err)
	}
	updated, err := knowledge.UpdateReviewExamplePriority(ctx, b.tenant, b.owner, discarded.ID, types.ReviewPriorityHigh, 1)
	if err != nil || updated.Priority != types.ReviewPriorityHigh || updated.Revision != 2 {
		t.Fatalf("priority change: %+v %v", updated, err)
	}
	if _, err := knowledge.UpdateReviewExamplePriority(ctx, b.tenant, b.owner, discarded.ID, types.ReviewPriorityLow, 1); err == nil || err.HTTPStatus != http.StatusConflict {
		t.Fatalf("a stale revision conflicts: %v", err)
	}
	sorted, err := knowledge.ListReviewExamples(ctx, b.tenant, b.owner, types.ReviewExampleQuery{Sort: "priority"})
	if err != nil || len(sorted.Items) != 3 || sorted.Items[0].ID != discarded.ID || !sorted.CanManage {
		t.Fatalf("priority sort puts the high example first: %+v %v", sorted, err)
	}
	if _, err := knowledge.ListReviewExamples(ctx, b.tenant, b.owner, types.ReviewExampleQuery{Outcome: "other"}); err == nil {
		t.Fatal("an unknown outcome is rejected")
	}
	if err := knowledge.DeleteReviewExample(ctx, b.tenant, b.owner, discarded.ID, 2); err != nil {
		t.Fatal(err)
	}
	if page, _ := knowledge.ListReviewExamples(ctx, b.tenant, b.owner, types.ReviewExampleQuery{}); page.Total != 2 {
		t.Fatalf("a deleted example leaves the list: %+v", page)
	}
	// The sync job reads the tombstone and removes it from the AI knowledge.
	source, err := repository.NewKnowledgeRepository(b.db).KnowledgeReviewExample(ctx, b.tenant, discarded.ID)
	if err != nil || reviewKnowledge(source).Upsert != nil {
		t.Fatalf("a deleted example syncs as a removal: %+v %v", source, err)
	}
	// Another tenant never sees the examples.
	if _, err := knowledge.UpdateReviewExamplePriority(ctx, b.other, b.owner, rows[0].ID, 2, 1); err == nil {
		t.Fatal("another tenant's example must not be found")
	}
}

func TestConversationFiltersAndPrioritySort(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	// A bot answer waiting for review, a handoff, and a conversation the sale claimed.
	b.ai.run = writtenAnswer()
	review := b.customer(t, "prio-review", "size L còn không")
	b.route(t)
	b.ai.run = types.AIRun{Route: "human", CandidateKind: "handoff", NeedsHuman: true, HandoffReason: "insufficient_information", Reason: "knowledge_insufficient"}
	handoff := b.customer(t, "prio-handoff", "cho mình gặp nhân viên")
	b.route(t)
	mine := b.customer(t, "prio-mine", "xin chào")
	b.route(t)
	d := b.detail(t, mine.ThreadID)
	if _, err := b.messaging.Command(ctx, b.tenant, b.sale, d.Conversation.Turn.ID, "claim", types.MessagingCommand{ExpectedVersion: d.Conversation.Turn.Version}); err != nil {
		t.Fatal(err)
	}
	list := func(filter, sort, cursor string, limit int) types.MessagingPage {
		t.Helper()
		page, err := b.messaging.Conversations(ctx, b.tenant, b.sale, types.MessagingQuery{Filter: filter, Sort: sort, Cursor: cursor, Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	if page := list("review", "", "", 20); len(page.Items) != 1 || page.Items[0].Thread.ID != review.ThreadID {
		t.Fatalf("review filter: %+v", page.Items)
	}
	if page := list("handoff", "", "", 20); len(page.Items) != 1 || page.Items[0].Thread.ID != handoff.ThreadID {
		t.Fatalf("handoff filter: %+v", page.Items)
	}
	// Priority: review, handoff, mine; one per page through the keyset cursor.
	want := []string{review.ThreadID, handoff.ThreadID, mine.ThreadID}
	cursor := ""
	for i, thread := range want {
		page := list("all", "priority", cursor, 1)
		if len(page.Items) != 1 || page.Items[0].Thread.ID != thread {
			t.Fatalf("priority position %d: %+v", i, page.Items)
		}
		cursor = page.NextCursor
		if i < len(want)-1 && !strings.Contains(cursor, "_") {
			t.Fatalf("priority cursor carries the rank: %q", cursor)
		}
	}
	if _, err := b.messaging.Conversations(ctx, b.tenant, b.sale, types.MessagingQuery{Sort: "priority", Cursor: uuid.NewString(), Limit: 5}); err == nil {
		t.Fatal("a newest cursor is not a priority cursor")
	}
}
