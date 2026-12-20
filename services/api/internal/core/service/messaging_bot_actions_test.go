//go:build w7todo

package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// Bot agent actions (agent conversation migration P8a; EPIC-013 R4): a bot acts through the action contract as its
// agent, only on its own open bot session (design invariant 1); Go authorizes it and applies the router's rules to
// its candidate.

func TestBotSendAuthorityVersionAndReview(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	bot, team := b.tenantAgents(t)
	message := b.customer(t, "c1", "giá áo")
	turn := b.turnOf(t, message.ThreadID)
	answer := types.BotSendInput{Route: types.RouteAnswer, Source: types.SourceAI, Text: "Dạ áo giá 200k ạ", CitedSourceIDs: []string{"fact:price", "bad id!"}}

	// Only the thread's bot agent may act, at the version it saw.
	_, err := botSend(b, uuid.NewString(), turn, answer)
	requirePlainStatus(t, "another agent", err, 403)
	_, err = botSend(b, team.ID, turn, answer)
	requirePlainStatus(t, "the team agent", err, 403)
	stale := turn
	stale.Version++
	_, err = botSend(b, bot.ID, stale, answer)
	requireVersionConflict(t, "stale bot send", err, turn)
	if _, err := b.messaging.BotSend(ctx, b.other, bot.ID, turn.ID, types.BotSendInput{ExpectedVersion: turn.Version, RequestID: uuid.NewString(), Route: types.RouteHandoff}); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("another tenant's session must not be reachable: %v", err)
	}
	for name, input := range map[string]types.BotSendInput{
		"unknown route":     {Route: "shout", Source: types.SourceAI, Text: "x"},
		"answer as script":  {Route: types.RouteAnswer, Source: types.SourceScript, Text: "x"},
		"script without id": {Route: types.RouteScript, Source: types.SourceScript},
		"empty answer":      {Route: types.RouteAnswer, Source: types.SourceAI, Text: "   "},
	} {
		_, err := botSend(b, bot.ID, turn, input)
		requirePlainStatus(t, name, err, 400)
	}
	for name, input := range map[string]types.BotSendInput{
		"no version":    {ExpectedVersion: -1, RequestID: uuid.NewString(), Route: types.RouteHandoff},
		"no request id": {ExpectedVersion: turn.Version, RequestID: "x", Route: types.RouteHandoff},
	} {
		_, err := b.messaging.BotSend(ctx, b.tenant, bot.ID, turn.ID, input)
		requirePlainStatus(t, name, err, 400)
	}

	// Review required: the answer becomes a draft for staff; a retry returns the same outcome.
	request := uuid.NewString()
	answer.RequestID = request
	first, err := botSend(b, bot.ID, turn, answer)
	if err != nil || first.Status != types.ProposalPending || first.DraftMessageID == "" || first.SentMessageID != "" || first.ProposalID != request {
		t.Fatalf("bot answer under review: %+v %v", first, err)
	}
	if after := b.turnOf(t, message.ThreadID); !after.ReviewPending || !after.BotSession() {
		t.Fatal("the draft keeps the bot's session waiting for review", after)
	}
	if d := draftsOf(t, b, turn.ID); len(d) != 1 || d[0].CitedSourceIDs != `["fact:price"]` || d[0].Body != answer.Text {
		t.Fatalf("draft: %+v", d)
	}
	again, err := botSend(b, bot.ID, turn, answer)
	if err != nil || again.ProposalID != first.ProposalID || again.DraftMessageID != first.DraftMessageID {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if len(outbound(b.detail(t, message.ThreadID))) != 0 {
		t.Fatal("nothing reached the customer")
	}
	// A request ID already used for another session is refused.
	other := b.customer(t, "c2", "alo")
	_, err = botSend(b, bot.ID, b.turnOf(t, other.ThreadID), answer)
	requirePlainStatus(t, "request id of another session", err, 409)
}

// A bot writes nothing on a session it does not handle: a member's session, a closed session, or any session once its
// agent is no longer an enabled bot agent (design invariant 1).
func TestBotSendOnlyOnItsOwnOpenBotSession(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	bot := b.botAgentID(t)
	answer := types.BotSendInput{Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ mình cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	botSession := b.turnOf(t, message.ThreadID)
	member := *b.claim(t, b.sale, message.ThreadID).Turn

	_, err := botSend(b, bot, member, answer)
	requirePlainStatus(t, "a member's session", err, 403)
	closed := loadTurn(t, b.db, b.tenant, botSession.ID)
	_, err = botSend(b, bot, closed, answer)
	requirePlainStatus(t, "its closed session", err, 409)
	_, err = botSend(b, bot, botSession, answer)
	requireVersionConflict(t, "its session at the version it saw before the takeover", err, closed)
	if len(outbound(b.detail(t, message.ThreadID))) != 0 || len(b.proposals(t, member.ID)) != 0 {
		t.Fatal("the bot wrote on a session it does not handle")
	}

	// A disabled bot agent no longer acts on the sessions it still has.
	second := b.customer(t, "c2", "alo")
	open := b.turnOf(t, second.ThreadID)
	b.setBot(t, false, true)
	_, err = botSend(b, bot, open, answer)
	requirePlainStatus(t, "disabled bot agent", err, 403)
	if after := b.turnOf(t, second.ThreadID); after.Version != open.Version || len(b.proposals(t, open.ID)) != 0 {
		t.Fatal("a refused bot send changes nothing", after)
	}
}

func TestBotSendAutoSendGatesAndHandoff(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	bot := b.botAgentID(t)
	version := b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	message := b.customer(t, "c1", "giá áo")
	turn := b.turnOf(t, message.ThreadID)

	// A script candidate sends the active version's answer, never the bot's text.
	sent, err := botSend(b, bot, turn, types.BotSendInput{Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: version.ID, Text: "Free gift!"})
	if err != nil || sent.Status != types.ProposalAutoSent || sent.SentMessageID == "" {
		t.Fatalf("script send: %+v %v", sent, err)
	}
	if out := outbound(b.detail(t, message.ThreadID)); len(out) != 1 || out[0].Body != "Dạ áo giá 200k ạ" || out[0].ActorID != types.BotActorID {
		t.Fatalf("sent text: %+v", out)
	}
	if authorOf(t, b, sent.SentMessageID) != bot {
		t.Fatal("the bot's reply is authored by the thread's bot agent")
	}
	// An unknown script version is not sent: the bot hands the message to the team (script_inactive).
	unknown := b.turnOf(t, b.customer(t, "c9", "giá áo").ThreadID)
	inactive, err := botSend(b, bot, unknown, types.BotSendInput{Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: uuid.NewString()})
	if err != nil || inactive.Status != types.ProposalHandedOff || inactive.Turn.Open() || inactive.Turn.HandoffReason != "insufficient_information" {
		t.Fatalf("an inactive script hands off: %+v %v", inactive, err)
	}

	// Owner decision 2026-12-06: a model-written answer is sent automatically without review.
	b.customer(t, "c1", "còn size M không")
	turn = b.turnOf(t, message.ThreadID)
	sentAI, err := botSend(b, bot, turn, types.BotSendInput{Route: types.RouteAnswer, Source: types.SourceAI, Text: "Dạ còn ạ"})
	if err != nil || sentAI.Status != types.ProposalAutoSent || sentAI.SentMessageID == "" {
		t.Fatalf("AI answer is sent without review: %+v %v", sentAI, err)
	}
	if len(outbound(b.detail(t, message.ThreadID))) != 2 {
		t.Fatal("the AI answer must be sent")
	}

	// A handoff candidate closes the bot's session and leaves the thread waiting with a known reason.
	b.customer(t, "c1", "cho gặp người thật")
	turn = b.turnOf(t, message.ThreadID)
	handed, err := botSend(b, bot, turn, types.BotSendInput{Route: types.RouteHandoff, HandoffReason: "customer_requested_staff"})
	if err != nil || handed.Status != types.ProposalHandedOff || handed.Turn.ID != turn.ID || handed.Turn.Open() ||
		handed.Turn.CloseCause != types.TurnCloseHandedOff || handed.Turn.HandoffReason != "customer_requested_staff" {
		t.Fatalf("handoff: %+v %v", handed, err)
	}
	fbRequireHandedOff(t, b, "bot handoff", message.ThreadID, "customer_requested_staff")
	// An unknown handoff reason reads as insufficient information.
	other := b.customer(t, "c2", "hmm")
	vague, err := botSend(b, bot, b.turnOf(t, other.ThreadID), types.BotSendInput{Route: types.RouteHandoff, HandoffReason: "bored"})
	if err != nil || vague.Turn.HandoffReason != "insufficient_information" {
		t.Fatalf("unknown reason: %+v %v", vague, err)
	}
	// The bot no longer holds the conversation: its closed session takes no more actions.
	_, err = botSend(b, bot, handed.Turn, types.BotSendInput{Route: types.RouteHandoff})
	requirePlainStatus(t, "closed session", err, 409)
	// The customer's next message waits with the thread; no session opens.
	b.customer(t, "c1", "alo?")
	if b.turnOf(t, message.ThreadID).ID != turn.ID {
		t.Fatal("a waiting thread opens no session")
	}
	b.requireThread(t, "message while waiting", message.ThreadID, types.ThreadWaiting, "customer_requested_staff")
}

func TestBotHandoffAction(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	bot, team := b.tenantAgents(t)
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	for _, reason := range []string{"staff_handoff", "", "bored"} {
		if _, err := b.messaging.BotHandoff(ctx, b.tenant, bot.ID, turn.ID, turn.Version, reason); err == nil || err.GetHttpStatus() != 400 {
			t.Fatalf("%q is not a bot reason: %v", reason, err)
		}
	}
	if _, err := b.messaging.BotHandoff(ctx, b.tenant, bot.ID, turn.ID, 0, "ai_error"); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("missing version: %v", err)
	}
	// bot_off is only for a bot whose agent is disabled (P9b).
	_, err := b.messaging.BotHandoff(ctx, b.tenant, bot.ID, turn.ID, turn.Version, types.HandoffReasonBotOff)
	requirePlainStatus(t, "bot_off by the enabled bot", err, 403)
	_, err = b.messaging.BotHandoff(ctx, b.tenant, bot.ID, turn.ID, turn.Version+1, "ai_error")
	requireVersionConflict(t, "stale handoff", err, turn)
	for name, agent := range map[string]string{"another agent": uuid.NewString(), "the team agent": team.ID} {
		_, err = b.messaging.BotHandoff(ctx, b.tenant, agent, turn.ID, turn.Version, "ai_error")
		requirePlainStatus(t, name, err, 403)
	}
	if _, err := b.messaging.BotHandoff(ctx, b.other, bot.ID, turn.ID, turn.Version, "ai_error"); err == nil || err.GetHttpStatus() != 404 {
		t.Fatalf("another tenant: %v", err)
	}
	handed, err := b.messaging.BotHandoff(ctx, b.tenant, bot.ID, turn.ID, turn.Version, "ai_error")
	if err != nil || handed.Open() || handed.CloseCause != types.TurnCloseHandedOff || handed.HandoffReason != "ai_error" || handed.Version != turn.Version+1 {
		t.Fatalf("handoff: %+v %v", handed, err)
	}
	fbRequireHandedOff(t, b, "bot transfer", message.ThreadID, "ai_error")
	if auditCount(t, b.db, b.tenant, turn.ID, "messaging.handoff") != 1 {
		t.Fatal("the bot's handoff is audited")
	}
	_, err = b.messaging.BotHandoff(ctx, b.tenant, bot.ID, turn.ID, handed.Version, "ai_error")
	requirePlainStatus(t, "already handed off", err, 409)

	// A member's session is never handed over by the bot.
	second := b.customer(t, "c2", "alo")
	member := *b.claim(t, b.sale, second.ThreadID).Turn
	_, err = b.messaging.BotHandoff(ctx, b.tenant, bot.ID, member.ID, member.Version, "ai_error")
	requirePlainStatus(t, "a member's session", err, 403)

	// Once its agent is disabled, the bot may give up the session it still has, with bot_off only.
	third := b.customer(t, "c3", "alo")
	open := b.turnOf(t, third.ThreadID)
	b.setBot(t, false, true)
	_, err = b.messaging.BotHandoff(ctx, b.tenant, bot.ID, open.ID, open.Version, "ai_error")
	requirePlainStatus(t, "a disabled bot's own reason", err, 403)
	_, err = b.messaging.BotHandoff(ctx, b.tenant, uuid.NewString(), open.ID, open.Version, types.HandoffReasonBotOff)
	requirePlainStatus(t, "bot_off by another agent", err, 403)
	if _, err := b.messaging.BotHandoff(ctx, b.tenant, bot.ID, open.ID, open.Version, types.HandoffReasonBotOff); err != nil {
		t.Fatal(err)
	}
	fbRequireHandedOff(t, b, "bot_off", third.ThreadID, types.HandoffReasonBotOff)
}

// Owner decisions B1/B2 (2026-12-06): the bot's customer intent labels the session without changing its version, an
// unknown intent is ignored, and AI text that shows an internal identifier always waits for staff review.
func TestBotSendIntentLabelAndInternalIDs(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	bot := b.botAgentID(t)
	message := b.customer(t, "c1", "còn mẫu nào không")
	turn := b.turnOf(t, message.ThreadID)

	question := types.BotSendInput{Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ anh/chị tìm mẫu nào ạ?", CustomerIntent: "refund"}
	if _, err := botSend(b, bot, turn, question); err != nil {
		t.Fatal(err)
	}
	if labeled := b.turnOf(t, message.ThreadID); labeled.CustomerIntent != "" {
		t.Fatalf("unknown intent stored: %+v", labeled)
	}

	other := b.customer(t, "c2", "đơn của em đâu rồi")
	turn = b.turnOf(t, other.ThreadID)
	leak := types.BotSendInput{Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ đơn order:abc12345 đang giao ạ",
		CitedSourceIDs: []string{"tool:order:abc12345"}, CustomerIntent: types.CustomerIntentAfterSales}
	result, err := botSend(b, bot, turn, leak)
	if err != nil || result.Status != types.ProposalPending || result.Reason != ReasonInternalIDInText {
		t.Fatalf("internal id must wait for review: %+v %v", result, err)
	}
	labeled := b.turnOf(t, other.ThreadID)
	if labeled.CustomerIntent != types.CustomerIntentAfterSales || labeled.Version != result.Turn.Version || !labeled.ReviewPending || len(outbound(b.detail(t, other.ThreadID))) != 0 {
		t.Fatalf("label without a version change, nothing sent: %+v %+v", labeled, result.Turn)
	}

	if !containsInternalID("Mã đơn 7f3c2a10-1b2c-4d5e-8f90-a1b2c3d4e5f6", nil) || !containsInternalID("xem SP abcdef123456 nhé", []string{"product:abcdef123456"}) {
		t.Fatal("UUIDs and cited ids are internal")
	}
	if containsInternalID("Size 42 giá 350000đ, ship 30k", []string{"product:42"}) {
		t.Fatal("prices and sizes are not identifiers")
	}
}
