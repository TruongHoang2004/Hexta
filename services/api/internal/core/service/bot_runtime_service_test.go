package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

func botRuntimeFixture(t *testing.T, mode string) (botFixture, assignmentRefs, *BotRuntimeService, *inProcessActions) {
	t.Helper()
	b, refs := actionsFixture(t, mode)
	return b, refs, b.runtime, b.actions
}

func messageEvent(b botFixture, refs assignmentRefs, message *types.MessagingMessage) agent.AgentEvent {
	var turn types.MessagingTurn
	if err := b.db.Raw(`SELECT id, thread_id, version FROM messaging_turns WHERE tenant_id = ? AND thread_id = ? ORDER BY id DESC LIMIT 1`, b.tenant, message.ThreadID).
		Scan(&turn).Error; err != nil {
		panic(err)
	}
	assignee := refs.bot
	return agent.AgentEvent{Meta: events.NewMeta(b.tenant, "", time.Now()), EventType: agent.EventMessageCreated, TurnID: turn.ID, ThreadID: turn.ThreadID,
		TurnVersion: turn.Version, AssigneeAgentID: &assignee, MessageID: message.ID, Direction: agent.DirectionInbound}
}

func botDecisions(t *testing.T, b botFixture, turn string) []types.BotDecision {
	t.Helper()
	var rows []struct {
		ID, Mode, Status, Route, Outcome string
		Attempts                         int
	}
	if err := b.db.Raw(`SELECT id, mode, status, COALESCE(route, '') AS route, COALESCE(outcome, '') AS outcome, attempts FROM bot_runtime_decisions WHERE turn_id = ? ORDER BY created_at`, turn).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	result := make([]types.BotDecision, len(rows))
	for i, row := range rows {
		result[i] = types.BotDecision{ID: row.ID, Mode: row.Mode, Status: row.Status, Route: row.Route, Outcome: row.Outcome, Attempts: row.Attempts}
	}
	return result
}

func TestBotRuntimeActs(t *testing.T) {
	ctx := context.Background()
	b, refs, runtime, actions := botRuntimeFixture(t, types.ReplyModeAutoSend)
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")

	// Conversation records no job for a customer message; the bot worker answers through the bot action.
	message := b.customer(t, "c1", "giá áo")
	turn := b.turnOf(t, message.ThreadID)
	if len(b.proposals(t, turn.ID)) != 0 {
		t.Fatal("no job is recorded for the customer message")
	}
	if err := runtime.HandleEvent(ctx, messageEvent(b, refs, message)); err != nil {
		t.Fatal(err)
	}
	if d := botDecisions(t, b, turn.ID); len(d) != 1 || d[0].Mode != types.BotDecisionAct || d[0].Status != types.BotDecisionDone || d[0].Outcome != types.ProposalAutoSent {
		t.Fatalf("act decision: %+v", d)
	}
	if out := outbound(b.detail(t, message.ThreadID)); len(out) != 1 || out[0].Body != "Dạ áo giá 200k ạ" {
		t.Fatalf("the script answer is sent: %+v", out)
	}

	// An AI answer waits for its run: the callback wakes it, the next step reads the run and drafts it for review.
	b.ai.pending = 1
	b.ai.run = types.AIRun{Route: "generate", Text: "Dạ còn size M ạ", RequiresReview: true}
	second := b.customer(t, "c1", "còn size M không")
	turn = b.turnOf(t, second.ThreadID)
	if err := runtime.HandleEvent(ctx, messageEvent(b, refs, second)); err != nil {
		t.Fatal(err)
	}
	decisions := botDecisions(t, b, turn.ID)
	waiting := decisions[len(decisions)-1]
	if waiting.Status != types.BotDecisionWaiting || waiting.Attempts != 1 {
		t.Fatalf("waiting for the AI run: %+v", waiting)
	}
	if n, err := runtime.RunDue(ctx); err != nil || n != 0 {
		t.Fatalf("not due before the callback: %d %v", n, err)
	}
	if err := runtime.router.Wake(ctx, b.tenant, waiting.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := runtime.RunDue(ctx); err != nil || n != 1 {
		t.Fatalf("woken run advances: %d %v", n, err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Status != types.BotDecisionDone || last.Outcome != types.ProposalAutoSent {
		t.Fatalf("AI answer sent by the bot in auto_send: %+v", last)
	}
	if len(outbound(b.detail(t, second.ThreadID))) != 2 {
		t.Fatal("the AI answer is sent automatically")
	}

	// A stale event (the conversation moved on) is recorded and dropped without acting.
	third := b.customer(t, "c1", "ok")
	stale := messageEvent(b, refs, third)
	stale.TurnVersion--
	sends := len(actions.sends)
	if err := runtime.HandleEvent(ctx, stale); err != nil {
		t.Fatal(err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Outcome != "stale" || len(actions.sends) != sends {
		t.Fatalf("stale event: %+v", last)
	}

	// A transient failure is retried later; a refused send is final and hands the conversation to staff (A5).
	actions.fail = errors.New("connection refused")
	fourth := b.customer(t, "c1", "giá áo")
	if err := runtime.HandleEvent(ctx, messageEvent(b, refs, fourth)); err != nil {
		t.Fatal(err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Status != types.BotDecisionWaiting || last.Attempts != 1 {
		t.Fatalf("transient failure retried: %+v", last)
	}
	actions.fail = ErrBotActionRefused
	fifth := b.customer(t, "c1", "giá áo")
	if err := runtime.HandleEvent(ctx, messageEvent(b, refs, fifth)); err != nil {
		t.Fatal(err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Outcome != "refused" {
		t.Fatalf("refused: %+v", last)
	}
	if held := b.turnOf(t, fifth.ThreadID); held.HandlingState() != "WAITING_STAFF" {
		t.Fatalf("a refused bot reply hands the conversation to staff: %+v", held)
	}
}

// Ask-bot (P9b): the member's request is recorded for the bot worker, which answers with a draft for that member on
// the turn they hold; the request is shown as the bot preparing a reply meanwhile.
func TestBotRuntimeAnswersAskBot(t *testing.T) {
	ctx := context.Background()
	b, refs, _, _ := botRuntimeFixture(t, types.ReplyModeAutoSend)
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần size nào ạ?"}
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	claimed, err := b.messaging.TransferTurn(ctx, b.tenant, b.sale, turn.ID, types.TurnTransferInput{ExpectedVersion: turn.Version, ToAgentID: refs.agents[b.sale]})
	if err != nil {
		t.Fatal(err)
	}
	b.route(t)
	job, err := b.messaging.AskBot(ctx, b.tenant, b.sale, turn.ID, claimed.Version)
	if err != nil || job.Status != types.ProposalRouting || job.RequestedBy != b.sale {
		t.Fatalf("ask-bot: %+v %v", job, err)
	}
	if d := b.detail(t, message.ThreadID); len(d.Proposals) != 1 || d.Proposals[0].Proposal.Status != types.ProposalRouting {
		t.Fatalf("the desk shows the bot preparing a reply: %+v", d.Proposals)
	}
	if b.route(t) != 1 {
		t.Fatal("the bot answers the request")
	}
	d := b.detail(t, message.ThreadID)
	if len(d.Proposals) != 1 || d.Proposals[0].Proposal.Status != types.ProposalPending || d.Proposals[0].Proposal.RequestedBy != b.sale || len(outbound(d)) != 0 {
		t.Fatalf("a draft for the member, never sent: %+v", d.Proposals)
	}
	// A forged request is refused: no such request for another member.
	_, sendErr := b.messaging.BotSend(ctx, b.tenant, refs.bot, turn.ID, types.BotSendInput{ExpectedVersion: b.turnOf(t, message.ThreadID).Version,
		RequestID: uuid.NewString(), RequestedBy: b.peer, Route: types.RouteClarify, Source: types.SourceAI, Text: "x"})
	requirePlainStatus(t, "forged request", sendErr, 403)
}
