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

func (b botFixture) examples(t *testing.T) []knowledgemodel.ReviewExample {
	t.Helper()
	rows := []knowledgemodel.ReviewExample{}
	if err := b.db.Where("tenant_id = ?", b.tenant).Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestStaffReviewsBecomeMaskedExamples(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	// Sent unedited and edited (reviewAnswers edits the first one).
	b.reviewAnswers(t, 2, 1)
	// Discarded, with the customer's name and phone in the question.
	b.ai.run = writtenAnswer()
	message := b.customer(t, "discard-"+uuid.NewString()[:8], "Customer đây, gọi 0912345678 giúp mình nhé")
	b.route(t)
	detail := b.detail(t, message.ThreadID)
	turn, draft := *detail.Conversation.Turn, detail.Proposals[0].Proposal.DraftMessageID
	// A refused or stale rejection records nothing: a stranger, another tenant, a stale session version.
	if _, err := b.messaging.RejectDraft(ctx, b.tenant, "stranger", draft, turn.Version); err == nil || err.GetHttpStatus() != http.StatusForbidden {
		t.Fatalf("a stranger rejected a draft: %v", err)
	}
	if _, err := b.messaging.RejectDraft(ctx, b.other, b.owner, draft, turn.Version); err == nil || err.GetHttpStatus() != http.StatusNotFound {
		t.Fatalf("another tenant rejected a draft: %v", err)
	}
	if _, err := b.messaging.RejectDraft(ctx, b.tenant, b.owner, draft, turn.Version+1); err == nil || string(err.Code) != types.TurnVersionConflictCode {
		t.Fatalf("a stale rejection: %v", err)
	}
	if len(b.examples(t)) != 2 {
		t.Fatalf("a refused rejection recorded an example: %+v", b.examples(t))
	}
	if _, err := b.messaging.RejectDraft(ctx, b.tenant, b.owner, draft, turn.Version); err != nil {
		t.Fatal(err)
	}
	// A script proposal is not an example.
	b.activeScript(t, "giờ mở cửa", "Shop mở cửa 8h-22h ạ")
	script := b.customer(t, "script-"+uuid.NewString()[:8], "giờ mở cửa")
	b.route(t)
	if d := b.detail(t, script.ThreadID); len(d.Proposals) == 1 {
		if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.owner, d.Proposals[0].Proposal.DraftMessageID, types.DraftApproveInput{
			ClientMessageID: uuid.NewString(), ExpectedVersion: d.Conversation.Turn.Version}); err != nil {
			t.Fatal(err)
		}
	} else {
		t.Fatalf("the script answer waits for review: %+v", d.Proposals)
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

// The Desk lists conversations by thread state (design section 6.1, EPIC-013 R4): waiting lists the threads waiting
// for a member, review the bot sessions whose draft waits for review, bot every thread the bot handles, mine the
// threads whose open session the caller handles, all of them including idle ones; agent_id narrows any filter to one
// agent's threads. Priority ranks a draft waiting for review, then waiting threads, the caller's own, the bot's,
// another member's and idle ones, paged by a rank keyset. The summary counts waiting threads and drafts separately.
func TestConversationFiltersAndPrioritySort(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	// A bot answer waiting for review.
	b.ai.run = writtenAnswer()
	review := b.customer(t, "prio-review", "size L còn không")
	b.route(t)
	// The bot hands a conversation over: it waits for the team.
	b.ai.run = types.AIRun{Route: "human", CandidateKind: "handoff", NeedsHuman: true, HandoffReason: "insufficient_information", Reason: "knowledge_insufficient"}
	handoff := b.customer(t, "prio-handoff", "cho mình gặp nhân viên")
	b.route(t)
	// The sale and the peer each take a conversation over from the bot.
	b.ai.run = types.AIRun{Route: "clarify", Text: "Dạ anh/chị cần gì ạ?"}
	mine := b.customer(t, "prio-mine", "xin chào")
	other := b.customer(t, "prio-other", "alo")
	b.route(t)
	b.claim(t, b.sale, mine.ThreadID)
	b.claim(t, b.peer, other.ThreadID)
	// The owner closes a bot session: the conversation is idle.
	idle := b.customer(t, "prio-idle", "cảm ơn")
	b.route(t)
	closing := b.turnOf(t, idle.ThreadID)
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.owner, closing.ID, types.SessionInput{ExpectedVersion: closing.Version, Outcome: "consulted"}); err != nil {
		t.Fatal(err)
	}
	// The bot has not answered yet: the bot handles it with no draft.
	botThread := b.customer(t, "prio-bot", "shop ơi")
	// A conversation of the team agent: the default agent moves to it, and the new customer waits for its team.
	bot, team := b.tenantAgents(t)
	if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, team.ID, types.AgentInput{Name: team.Name, TeamID: team.TeamID,
		Enabled: true, ReviewRequired: true, InactivityMinutes: team.InactivityMinutes, Default: true}); err != nil {
		t.Fatal(err)
	}
	queued := b.customer(t, "prio-team", "có ai không")
	b.requireThread(t, "team agent thread", queued.ThreadID, types.ThreadWaiting, types.WaitingNewConversation)
	b.requireThread(t, "bot thread", botThread.ThreadID, types.ThreadBot, "")
	b.requireThread(t, "idle thread", idle.ThreadID, types.ThreadIdle, "")

	list := func(actor string, query types.MessagingQuery) []string {
		t.Helper()
		if query.Limit == 0 {
			query.Limit = 20
		}
		page, err := b.messaging.Conversations(ctx, b.tenant, actor, query)
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, item := range page.Items {
			ids = append(ids, item.Thread.ID)
		}
		return ids
	}
	for name, tc := range map[string]struct {
		actor string
		query types.MessagingQuery
		want  []string
	}{
		"review":            {b.sale, types.MessagingQuery{Filter: types.FilterReview}, []string{review.ThreadID}},
		"waiting":           {b.sale, types.MessagingQuery{Filter: types.FilterWaiting}, []string{queued.ThreadID, handoff.ThreadID}},
		"bot":               {b.sale, types.MessagingQuery{Filter: types.FilterBot}, []string{botThread.ThreadID, review.ThreadID}},
		"mine":              {b.sale, types.MessagingQuery{Filter: types.FilterMine}, []string{mine.ThreadID}},
		"mine of the peer":  {b.peer, types.MessagingQuery{Filter: types.FilterMine}, []string{other.ThreadID}},
		"mine of the owner": {b.owner, types.MessagingQuery{Filter: types.FilterMine}, []string{}},
		"all":               {b.sale, types.MessagingQuery{Filter: types.FilterAll}, []string{queued.ThreadID, botThread.ThreadID, idle.ThreadID, other.ThreadID, mine.ThreadID, handoff.ThreadID, review.ThreadID}},
		"team agent":        {b.sale, types.MessagingQuery{AgentID: team.ID}, []string{queued.ThreadID}},
		"bot agent waiting": {b.sale, types.MessagingQuery{AgentID: bot.ID, Filter: types.FilterWaiting}, []string{handoff.ThreadID}},
		"unknown agent":     {b.sale, types.MessagingQuery{AgentID: uuid.NewString()}, []string{}},
	} {
		if got := list(tc.actor, tc.query); strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
	// Priority for the sale: review, waiting (newest first), mine, bot, another member's, idle; one per page.
	want := []string{review.ThreadID, queued.ThreadID, handoff.ThreadID, mine.ThreadID, botThread.ThreadID, other.ThreadID, idle.ThreadID}
	cursor := ""
	for i, thread := range want {
		page, err := b.messaging.Conversations(ctx, b.tenant, b.sale, types.MessagingQuery{Filter: types.FilterAll, Sort: "priority", Cursor: cursor, Limit: 1})
		if err != nil || len(page.Items) != 1 || page.Items[0].Thread.ID != thread {
			t.Fatalf("priority position %d: %+v %v", i, page.Items, err)
		}
		cursor = page.NextCursor
		if i < len(want)-1 && !strings.Contains(cursor, "_") {
			t.Fatalf("priority cursor carries the rank: %q", cursor)
		}
	}
	// The summary counts the waiting threads and the drafts waiting for review apart.
	summary, err := b.messaging.Summary(ctx, b.tenant, b.peer)
	if err != nil || summary.WaitingStaff != 2 || summary.ReviewPending != 1 {
		t.Fatalf("summary: %+v %v", summary, err)
	}
	// Refusals: a newest cursor is not a priority cursor, an unknown or retired filter is refused, a stranger reads
	// nothing, and another tenant sees none of these conversations.
	if _, err := b.messaging.Conversations(ctx, b.tenant, b.sale, types.MessagingQuery{Sort: "priority", Cursor: uuid.NewString(), Limit: 5}); err == nil {
		t.Fatal("a newest cursor is not a priority cursor")
	}
	for _, filter := range []string{"handoff", "unassigned", "nope"} {
		if _, err := b.messaging.Conversations(ctx, b.tenant, b.sale, types.MessagingQuery{Filter: filter, Limit: 5}); err == nil || err.GetHttpStatus() != http.StatusBadRequest {
			t.Fatalf("filter %q: %v", filter, err)
		}
	}
	if _, err := b.messaging.Conversations(ctx, b.tenant, "stranger", types.MessagingQuery{Limit: 5}); err == nil || err.GetHttpStatus() != http.StatusForbidden {
		t.Fatalf("a stranger listed conversations: %v", err)
	}
	if _, err := b.messaging.Summary(ctx, b.tenant, "stranger"); err == nil || err.GetHttpStatus() != http.StatusForbidden {
		t.Fatalf("a stranger read the summary: %v", err)
	}
	if page, err := b.messaging.Conversations(ctx, b.other, b.owner, types.MessagingQuery{Limit: 20}); err != nil || len(page.Items) != 0 {
		t.Fatalf("another tenant's list: %+v %v", page.Items, err)
	}
}
