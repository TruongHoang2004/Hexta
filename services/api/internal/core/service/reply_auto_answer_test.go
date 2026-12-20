package service

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Owner decision 2026-12-06 (replacing the 2026-11-30 and 2026-12-04 opt-ins): in auto_send mode the bot sends every
// real candidate itself, with no readiness bar, per-bot opt-in, playbook test gate or daily cap.

// groundedAnswer is a fully grounded AI answer run.
func groundedAnswer() types.AIRun {
	return types.AIRun{Route: "generate", CandidateKind: "generated", RequiresReview: true, Reason: "knowledge_answer",
		Text: "Dạ áo thun basic giá 199000đ, còn hàng ạ", CitedSourceIDs: []string{"fact:f1"}, Router: "jev",
		RouteProbability: 0.9, Confidence: 0.9}
}

// writtenAnswer is a model-written AI run that passes every per-answer gate of the written opt-in.
func writtenAnswer() types.AIRun {
	run := groundedAnswer()
	run.Reason = "knowledge_answer_review"
	run.Text = "Dạ mẫu này còn hàng size L, giá 199000đ ạ"
	return run
}

func TestAutoSendEligibleGates(t *testing.T) {
	base := aiCandidate(types.ReplyProposal{ID: "j"}, groundedAnswer(), nil)
	if !autoSendEligible(*base) {
		t.Fatalf("a real AI answer is sent in auto_send mode: %+v", base)
	}
	for name, change := range map[string]func(*types.ReplyCandidate){
		"simulated": func(c *types.ReplyCandidate) { c.Simulated = true },
		"handoff":   func(c *types.ReplyCandidate) { c.Route = types.RouteHandoff },
	} {
		candidate := *base
		change(&candidate)
		if autoSendEligible(candidate) {
			t.Errorf("%s: must never be sent automatically", name)
		}
	}
	for name, change := range map[string]func(*types.ReplyCandidate){
		"clarify":        func(c *types.ReplyCandidate) { c.Route = types.RouteClarify },
		"low confidence": func(c *types.ReplyCandidate) { c.Confidence = 0.1 },
		"written answer": func(c *types.ReplyCandidate) { c.Reason = "knowledge_answer_review" },
		"no citation":    func(c *types.ReplyCandidate) { c.CitedSourceIDs = nil },
	} {
		candidate := *base
		change(&candidate)
		if !autoSendEligible(candidate) {
			t.Errorf("%s: a real candidate must be sent in auto_send mode", name)
		}
	}
}

// reviewAnswers routes n grounded AI answers on new conversations of a bot-with-review fixture (they stay pending as
// drafts) and has the owner approve them, editing the first `edited` of them; each approval takes its conversation over.
func (b botFixture) reviewAnswers(t *testing.T, n, edited int) {
	t.Helper()
	ctx := context.Background()
	b.ai.run = groundedAnswer()
	for i := 0; i < n; i++ {
		message := b.customer(t, fmt.Sprintf("review-%d-%s", i, uuid.NewString()[:8]), "áo thun giá bao nhiêu")
		b.route(t)
		detail := b.detail(t, message.ThreadID)
		if len(detail.Proposals) != 1 {
			t.Fatalf("expected one pending AI answer: %+v", detail.Proposals)
		}
		input := types.ProposalSendInput{ClientMessageID: uuid.NewString()}
		if i < edited {
			input.Text = "Dạ áo thun basic giá 199000đ ạ, shop còn đủ size"
		}
		if _, err := b.messaging.ApproveDraft(ctx, b.tenant, b.owner, detail.Proposals[0].Proposal.DraftMessageID, types.DraftApproveInput{
			ClientMessageID: input.ClientMessageID, Text: input.Text, ExpectedVersion: detail.Conversation.Turn.Version}); err != nil {
			t.Fatal(err)
		}
	}
}

// optIn sets the default bot's AI answer opt-in through PUT /bots/:id, keeping its enabled and review state (the
// reply-mode facade that did this is gone since EPIC-013 R3).
func (b botFixture) optIn(t *testing.T, on bool) (types.Bot, *apperrors.Error) {
	t.Helper()
	ctx := context.Background()
	id := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)
	current, err := repository.NewMessagingRepository(b.db).Bot(ctx, b.tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return b.settings.UpdateBot(ctx, b.tenant, b.owner, id, types.BotInput{Name: current.Name, Enabled: current.Enabled, ReviewRequired: current.ReviewRequired, AutoSendAnswers: &on})
}

func TestAutoSendModeSendsEveryRealCandidate(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	low := groundedAnswer()
	low.Confidence = 0.1
	for name, run := range map[string]types.AIRun{"grounded": groundedAnswer(), "written": writtenAnswer(), "low confidence": low} {
		b.ai.run = run
		message := b.customer(t, "auto-"+name, "áo thun giá bao nhiêu")
		b.route(t)
		detail := b.detail(t, message.ThreadID)
		rows := b.proposals(t, detail.Conversation.Turn.ID)
		if len(outbound(detail)) != 1 || rows[0].Status != types.ProposalAutoSent || detail.Conversation.Turn.ReviewPending {
			t.Fatalf("%s: the bot must send it without an opt-in or readiness: %+v", name, rows[0])
		}
		if turn := detail.Conversation.Turn; !turn.BotSession() || detail.Conversation.Thread.State != types.ThreadBot {
			t.Fatalf("%s: the conversation stays with the bot: %+v %+v", name, detail.Conversation.Thread, turn)
		}
	}
	// The retained opt-in field is accepted without readiness but still requires the bot enabled without review.
	if bot, err := b.optIn(t, true); err != nil || !bot.AutoSendAnswers {
		t.Fatalf("the opt-in needs no readiness: %+v %v", bot, err)
	}
	b.setAgent(t, setupBotReview)
	if _, err := b.optIn(t, true); err == nil || err.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("the opt-in requires the bot without review: %v", err)
	}
}
