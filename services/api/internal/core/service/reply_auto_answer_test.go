package service

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Owner decision 2026-11-30: an opted-in tenant in auto_send mode lets the bot send fully grounded AI answers itself,
// once staff review of AI answers meets the readiness bar, up to a daily cap.

// groundedAnswer is an AI run that passes every per-answer gate.
func groundedAnswer() types.AIRun {
	return types.AIRun{Route: "generate", CandidateKind: "generated", RequiresReview: true, Reason: "knowledge_answer",
		Text: "Dạ áo thun basic giá 199000đ, còn hàng ạ", CitedSourceIDs: []string{"fact:f1"}, Router: "jev",
		RouteProbability: 0.9, Confidence: 0.9}
}

func TestAutoAnswerEligibleGates(t *testing.T) {
	base := aiCandidate(types.ReplyProposal{ID: "j"}, groundedAnswer(), nil)
	if !autoAnswerEligible(*base) {
		t.Fatalf("a grounded Jev answer must be eligible: %+v", base)
	}
	for name, change := range map[string]func(*types.ReplyCandidate){
		"simulated":           func(c *types.ReplyCandidate) { c.Simulated = true },
		"legacy fact answer":  func(c *types.ReplyCandidate) { c.Reason = "grounded_domain_candidate" },
		"no citation":         func(c *types.ReplyCandidate) { c.CitedSourceIDs = nil },
		"keyword router":      func(c *types.ReplyCandidate) { c.Router = "deterministic" },
		"router fallback":     func(c *types.ReplyCandidate) { c.RouterFallbackReason = "jev_low_probability" },
		"low probability":     func(c *types.ReplyCandidate) { c.RouteProbability = types.AutoAnswerMinRouteProbability - 0.01 },
		"low confidence":      func(c *types.ReplyCandidate) { c.Confidence = types.AutoAnswerMinConfidence - 0.01 },
		"invalid confidence":  func(c *types.ReplyCandidate) { c.Confidence = 1.5 },
		"clarify":             func(c *types.ReplyCandidate) { c.Route = types.RouteClarify },
		"script source label": func(c *types.ReplyCandidate) { c.Source = types.SourceScript },
	} {
		candidate := *base
		candidate.CitedSourceIDs = append([]string(nil), base.CitedSourceIDs...)
		change(&candidate)
		if autoAnswerEligible(candidate) {
			t.Errorf("%s: must not be eligible", name)
		}
	}
	if autoSendEligible(*base) {
		t.Fatal("the D2 gate alone must still hold AI answers")
	}
}

// reviewAnswers routes n grounded AI answers on new conversations (auto_send without the opt-in keeps them pending)
// and has staff send them, editing the first `edited` of them.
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
		if _, err := b.messaging.SendProposal(ctx, b.tenant, b.owner, detail.Conversation.Turn.ID, detail.Proposals[0].Proposal.ID, input); err != nil {
			t.Fatal(err)
		}
	}
}

func (b botFixture) optIn(t *testing.T, on bool) (types.ReplySettingsView, *apperrors.Error) {
	t.Helper()
	ctx := context.Background()
	current, err := b.settings.Get(ctx, b.tenant, b.owner)
	if err != nil {
		t.Fatal(err)
	}
	return b.settings.Update(ctx, b.tenant, b.owner, types.ReplySettingsUpdate{Mode: current.Mode, ExpectedVersion: current.Version, AutoSendAnswers: &on})
}

func TestAutoAnswerOptInNeedsAutoSendOwnerAndReadiness(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	on := true
	if _, err := b.settings.Update(ctx, b.tenant, b.owner, types.ReplySettingsUpdate{Mode: types.ReplyModeSuggest, ExpectedVersion: 1, AutoSendAnswers: &on}); err == nil || err.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("the opt-in requires auto_send: %v", err)
	}
	b.setMode(t, types.ReplyModeAutoSend)
	if _, err := b.optIn(t, true); err == nil || err.HTTPStatus != http.StatusConflict {
		t.Fatalf("the opt-in requires the readiness bar: %v", err)
	}
	// 30 reviewed, 5 edited: 83% accepted is below the 85% bar.
	b.reviewAnswers(t, types.AutoAnswerMinReviewed, 5)
	view, err := b.settings.Get(ctx, b.tenant, b.owner)
	if err != nil || view.Stats.Reviewed != types.AutoAnswerMinReviewed || view.Stats.Accepted != types.AutoAnswerMinReviewed-5 || view.Stats.Ready() {
		t.Fatalf("unexpected stats %+v (%v)", view.Stats, err)
	}
	if _, err := b.optIn(t, true); err == nil || err.HTTPStatus != http.StatusConflict {
		t.Fatalf("an 83%% accept rate must not be ready: %v", err)
	}
	// More unedited sends raise the rate.
	b.reviewAnswers(t, 5, 0)
	view, _ = b.settings.Get(ctx, b.tenant, b.owner)
	if !view.Stats.Ready() {
		t.Fatalf("30/35 accepted must be ready: %+v", view.Stats)
	}
	if _, err := NewReplySettingsService(repository.NewMessagingRepository(b.db)).Update(ctx, b.tenant, b.sale, types.ReplySettingsUpdate{Mode: types.ReplyModeAutoSend, ExpectedVersion: view.Version, AutoSendAnswers: &on}); err == nil || err.HTTPStatus != http.StatusForbidden {
		t.Fatalf("only the owner may opt in: %v", err)
	}
	saved, err := b.optIn(t, true)
	if err != nil || !saved.AutoSendAnswers {
		t.Fatalf("a ready tenant may opt in: %+v %v", saved, err)
	}
	// Leaving auto_send clears the opt-in; coming back needs a fresh one.
	b.setMode(t, types.ReplyModeSuggest)
	b.setMode(t, types.ReplyModeAutoSend)
	if view, _ := b.settings.Get(ctx, b.tenant, b.owner); view.AutoSendAnswers {
		t.Fatal("a mode change away from auto_send must clear the AI answer opt-in")
	}
}

func TestAutoAnswerSendsOnlyGroundedAnswersOfOptedInTenant(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeAutoSend)
	b.reviewAnswers(t, types.AutoAnswerMinReviewed, 0)
	if _, err := b.optIn(t, true); err != nil {
		t.Fatal(err)
	}
	b.ai.run = groundedAnswer()
	message := b.customer(t, "auto-1", "áo thun giá bao nhiêu")
	b.route(t)
	detail := b.detail(t, message.ThreadID)
	rows := b.proposals(t, detail.Conversation.Turn.ID)
	if len(outbound(detail)) != 1 || rows[0].Status != types.ProposalAutoSent || detail.Conversation.Turn.ReviewPending {
		t.Fatalf("a grounded answer of an opted-in tenant must be sent by the bot: %+v", rows[0])
	}
	if turn := detail.Conversation.Turn; turn.HandlingState() != "BOT_ACTIVE" {
		t.Fatalf("the turn stays under bot handling: %+v", turn)
	}

	// After the owner opts out, the next grounded answer waits for staff again.
	if _, err := b.optIn(t, false); err != nil {
		t.Fatal(err)
	}
	b.ai.run = groundedAnswer()
	out := b.customer(t, "auto-off", "áo thun giá bao nhiêu")
	b.route(t)
	if d := b.detail(t, out.ThreadID); len(outbound(d)) != 0 || !d.Conversation.Turn.ReviewPending {
		t.Fatal("an opted-out tenant must not auto-send AI answers")
	}
	if _, err := b.optIn(t, true); err != nil {
		t.Fatal(err)
	}

	low := groundedAnswer()
	low.Confidence = 0.6
	b.ai.run = low
	held := b.customer(t, "auto-2", "áo thun giá bao nhiêu")
	b.route(t)
	detail = b.detail(t, held.ThreadID)
	if len(outbound(detail)) != 0 || !detail.Conversation.Turn.ReviewPending {
		t.Fatal("an answer below the confidence bar must wait for staff")
	}

	// Stats seen by apply decide: a tenant no longer ready, or at its daily cap, keeps answers for staff.
	for reason, stats := range map[string]types.AIAnswerStats{
		"auto_answer_not_ready":   {Reviewed: 40, Accepted: 20},
		"auto_answer_daily_limit": {Reviewed: 40, Accepted: 40, AutoSent: types.AutoAnswerDailyLimit},
	} {
		router := NewReplyRouterService(fixedStats{repository.NewMessagingRepository(b.db), stats}, b.scripts, b.instructions, b.ai)
		b.ai.run = groundedAnswer()
		m := b.customer(t, "auto-"+reason, "áo thun giá bao nhiêu")
		if _, _, err := router.RouteDue(context.Background()); err != nil {
			t.Fatal(err)
		}
		d := b.detail(t, m.ThreadID)
		rows := b.proposals(t, d.Conversation.Turn.ID)
		if len(outbound(d)) != 0 || rows[0].Status != types.ProposalPending || deref(rows[0].Reason) != reason {
			t.Fatalf("%s: the answer must wait for staff with the reason: %+v", reason, rows[0])
		}
	}
}

// fixedStats reports fixed AI answer stats to the router's decision transaction.
type fixedStats struct {
	repository.ReplyRouterStore
	stats types.AIAnswerStats
}

func (f fixedStats) Within(ctx context.Context, fn func(repository.MessagingStore) *apperrors.Error) *apperrors.Error {
	return f.ReplyRouterStore.Within(ctx, func(r repository.MessagingStore) *apperrors.Error { return fn(statsTx{r, f.stats}) })
}

type statsTx struct {
	repository.MessagingStore
	stats types.AIAnswerStats
}

func (s statsTx) AIAnswerStats(context.Context, string, time.Time, time.Time) (types.AIAnswerStats, *apperrors.Error) {
	return s.stats, nil
}
