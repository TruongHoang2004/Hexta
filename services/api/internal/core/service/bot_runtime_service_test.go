package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// inProcessActions calls the bot action service directly, as the HTTP endpoint would.
type inProcessActions struct {
	b     botFixture
	sends []types.BotSendInput
	fail  error
}

func (a *inProcessActions) Send(ctx context.Context, tenant, agentID, turn string, input types.BotSendInput) (string, error) {
	a.sends = append(a.sends, input)
	if a.fail != nil {
		return "", a.fail
	}
	result, err := a.b.messaging.BotSend(ctx, tenant, agentID, turn, input)
	switch {
	case err == nil:
		return result.Status, nil
	case string(err.Code) == types.TurnVersionConflictCode:
		return "", ErrBotActionStale
	case err.GetHttpStatus() >= 400 && err.GetHttpStatus() < 500:
		return "", ErrBotActionRefused
	default:
		return "", err
	}
}

func (a *inProcessActions) Handoff(ctx context.Context, tenant, agentID, turn string, version int64, reason string) error {
	if _, err := a.b.messaging.BotHandoff(ctx, tenant, agentID, turn, version, reason); err != nil {
		return err
	}
	return nil
}

func botRuntimeFixture(t *testing.T, mode string) (botFixture, assignmentRefs, *BotRuntimeService, *inProcessActions) {
	t.Helper()
	b, refs := actionsFixture(t, mode)
	actions := &inProcessActions{b: b}
	repo := repository.NewMessagingRepository(b.db)
	router := NewReplyRouterService(repo, b.scripts, b.instructions, b.ai)
	return b, refs, NewBotRuntimeService(repo, router, actions), actions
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
		Attempts                          int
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

func TestBotRuntimeShadowMatchesRouter(t *testing.T) {
	ctx := context.Background()
	b, refs, runtime, actions := botRuntimeFixture(t, types.ReplyModeSuggest)
	version := b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}

	scripted := b.customer(t, "c1", "giá áo")
	event := messageEvent(b, refs, scripted)
	if err := runtime.HandleEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	if err := runtime.HandleEvent(ctx, event); err != nil {
		t.Fatal("a redelivered event is deduplicated", err)
	}
	turn := b.turnOf(t, scripted.ThreadID)
	if d := botDecisions(t, b, turn.ID); len(d) != 1 || d[0].Mode != types.BotDecisionShadow || d[0].Route != types.RouteScript {
		t.Fatalf("shadow script decision: %+v", d)
	}
	other := b.customer(t, "c2", "tư vấn giúp mình")
	if err := runtime.HandleEvent(ctx, messageEvent(b, refs, other)); err != nil {
		t.Fatal(err)
	}
	if len(actions.sends) != 0 || len(b.ai.started) != 0 {
		t.Fatal("shadow mode never acts and never calls the AI")
	}
	b.route(t)
	report, err := repository.NewBotShadowRepository(b.db).BotShadowReport(ctx, b.tenant, time.Now().Add(-time.Hour), 10)
	if err != nil || report.Decisions != 2 || report.Compared != 2 || report.Matched != 2 || report.MatchRate != 1 {
		t.Fatalf("shadow report: %+v %v (script %s)", report, err, version.ID)
	}
	// Events of turns the bot does not hold are ignored.
	staff := b.customer(t, "c3", "alo")
	held := b.turnOf(t, staff.ThreadID)
	if _, err := b.messaging.TransferTurn(ctx, b.tenant, b.sale, held.ID, types.TurnTransferInput{ExpectedVersion: held.Version, ToAgentID: refs.agents[b.sale]}); err != nil {
		t.Fatal(err)
	}
	foreign := messageEvent(b, refs, staff)
	sale := refs.agents[b.sale]
	foreign.AssigneeAgentID = &sale
	if err := runtime.HandleEvent(ctx, foreign); err != nil || len(botDecisions(t, b, held.ID)) != 0 {
		t.Fatalf("a staff-held turn is ignored: %v", err)
	}
}

func TestBotRuntimeActsForV2Tenant(t *testing.T) {
	ctx := context.Background()
	b, refs, runtime, actions := botRuntimeFixture(t, types.ReplyModeAutoSend)
	b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	if previous, err := repository.NewBotShadowRepository(b.db).SetBotRuntime(ctx, b.tenant, types.BotRuntimeV2); err != nil || previous != types.BotRuntimeV1 {
		t.Fatalf("switch: %q %v", previous, err)
	}

	// The router creates no job for a v2 tenant; the bot worker answers through the bot action.
	message := b.customer(t, "c1", "giá áo")
	turn := b.turnOf(t, message.ThreadID)
	if routingJobs(t, b, turn.ID) != 0 {
		t.Fatal("no router job for a v2 tenant")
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
	if last := decisions[len(decisions)-1]; last.Status != types.BotDecisionDone || last.Outcome != types.ProposalPending {
		t.Fatalf("AI answer drafted for review: %+v", last)
	}
	if len(outbound(b.detail(t, second.ThreadID))) != 1 {
		t.Fatal("the AI answer is not sent automatically")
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

	// A refused send is final; a transient failure is retried later.
	actions.fail = ErrBotActionRefused
	fourth := b.customer(t, "c1", "giá áo")
	if err := runtime.HandleEvent(ctx, messageEvent(b, refs, fourth)); err != nil {
		t.Fatal(err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Outcome != "refused" {
		t.Fatalf("refused: %+v", last)
	}
	actions.fail = errors.New("connection refused")
	fifth := b.customer(t, "c1", "giá áo")
	if err := runtime.HandleEvent(ctx, messageEvent(b, refs, fifth)); err != nil {
		t.Fatal(err)
	}
	decisions = botDecisions(t, b, turn.ID)
	if last := decisions[len(decisions)-1]; last.Status != types.BotDecisionWaiting || last.Attempts != 1 {
		t.Fatalf("transient failure retried: %+v", last)
	}
}

