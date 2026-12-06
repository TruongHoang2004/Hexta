package service

import (
	"context"
	"testing"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// Bot agent actions (agent conversation migration P8a): a bot acts through the action contract as its agent; Go
// authorizes it and applies the router's rules to its candidate.

func botSend(b botFixture, agent string, turn types.MessagingTurn, input types.BotSendInput) (*types.BotSendResult, *apperrors.Error) {
	if input.ExpectedVersion == 0 {
		input.ExpectedVersion = turn.Version
	}
	if input.RequestID == "" {
		input.RequestID = uuid.NewString()
	}
	return b.messaging.BotSend(context.Background(), b.tenant, agent, turn.ID, input)
}

func TestBotSendAuthorityVersionAndReview(t *testing.T) {
	b, refs := actionsFixture(t, types.ReplyModeSuggest)
	message := b.customer(t, "c1", "giá áo")
	turn := b.turnOf(t, message.ThreadID)
	answer := types.BotSendInput{Route: types.RouteAnswer, Source: types.SourceAI, Text: "Dạ áo giá 200k ạ", CitedSourceIDs: []string{"fact:price", "bad id!"}}

	// Only the bot that holds the conversation may act, at the version it saw.
	_, err := botSend(b, uuid.NewString(), turn, answer)
	requirePlainStatus(t, "another agent", err, 403)
	_, err = botSend(b, refs.agents[b.sale], turn, answer)
	requirePlainStatus(t, "a human agent", err, 403)
	stale := turn
	stale.Version++
	_, err = botSend(b, refs.bot, stale, answer)
	requireVersionConflict(t, "stale bot send", err, turn)
	if _, err := b.messaging.BotSend(context.Background(), b.other, refs.bot, turn.ID, types.BotSendInput{ExpectedVersion: turn.Version, RequestID: uuid.NewString(), Route: types.RouteHandoff}); err == nil {
		t.Fatal("another tenant's turn must not be reachable")
	}
	for name, input := range map[string]types.BotSendInput{
		"unknown route":     {Route: "shout", Source: types.SourceAI, Text: "x"},
		"answer as script":  {Route: types.RouteAnswer, Source: types.SourceScript, Text: "x"},
		"script without id": {Route: types.RouteScript, Source: types.SourceScript},
		"empty answer":      {Route: types.RouteAnswer, Source: types.SourceAI, Text: "   "},
	} {
		_, err := botSend(b, refs.bot, turn, input)
		requirePlainStatus(t, name, err, 400)
	}

	// Review required: the answer becomes a draft for staff; a retry returns the same outcome.
	request := uuid.NewString()
	answer.RequestID = request
	first, err := botSend(b, refs.bot, turn, answer)
	if err != nil || first.Status != types.ProposalPending || first.DraftMessageID == "" || first.SentMessageID != "" || first.ProposalID != request {
		t.Fatalf("bot answer under review: %+v %v", first, err)
	}
	if !b.turnOf(t, message.ThreadID).ReviewPending {
		t.Fatal("the draft keeps the turn waiting for review")
	}
	if d := draftsOf(t, b, turn.ID); len(d) != 1 || d[0].CitedSourceIDs != `["fact:price"]` || d[0].Body != answer.Text {
		t.Fatalf("draft: %+v", d)
	}
	again, err := botSend(b, refs.bot, turn, answer)
	if err != nil || again.ProposalID != first.ProposalID || again.DraftMessageID != first.DraftMessageID {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if len(outbound(b.detail(t, message.ThreadID))) != 0 {
		t.Fatal("nothing reached the customer")
	}
}

func TestBotSendAutoSendGatesAndHandoff(t *testing.T) {
	b, refs := actionsFixture(t, types.ReplyModeAutoSend)
	version := b.activeScript(t, "giá áo", "Dạ áo giá 200k ạ")
	message := b.customer(t, "c1", "giá áo")
	turn := b.turnOf(t, message.ThreadID)

	// A script candidate sends the active version's answer, never the bot's text.
	sent, err := botSend(b, refs.bot, turn, types.BotSendInput{Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: version.ID, Text: "Free gift!"})
	if err != nil || sent.Status != types.ProposalAutoSent || sent.SentMessageID == "" {
		t.Fatalf("script send: %+v %v", sent, err)
	}
	if out := outbound(b.detail(t, message.ThreadID)); len(out) != 1 || out[0].Body != "Dạ áo giá 200k ạ" || out[0].ActorID != types.BotActorID {
		t.Fatalf("sent text: %+v", out)
	}
	if authorOf(t, b, sent.SentMessageID) != refs.bot {
		t.Fatal("the bot's reply is authored by its agent")
	}

	// A model-written answer is never sent automatically without the AI answer policy, even in auto_send.
	b.customer(t, "c1", "còn size M không")
	turn = b.turnOf(t, message.ThreadID)
	drafted, err := botSend(b, refs.bot, turn, types.BotSendInput{Route: types.RouteAnswer, Source: types.SourceAI, Text: "Dạ còn ạ"})
	if err != nil || drafted.Status != types.ProposalPending || drafted.DraftMessageID == "" {
		t.Fatalf("AI answer must wait for review: %+v %v", drafted, err)
	}
	if len(outbound(b.detail(t, message.ThreadID))) != 1 {
		t.Fatal("the AI answer must not be sent")
	}

	// A handoff candidate moves the conversation to staff with a known reason; unknown reasons are insufficient
	// information.
	b.customer(t, "c1", "cho gặp người thật")
	turn = b.turnOf(t, message.ThreadID)
	handed, err := botSend(b, refs.bot, turn, types.BotSendInput{Route: types.RouteHandoff, HandoffReason: "customer_requested_staff"})
	if err != nil || handed.Status != types.ProposalHandedOff || handed.Turn.HandlingState() != "WAITING_STAFF" || handed.Turn.NeedsHumanReason != "customer_requested_staff" {
		t.Fatalf("handoff: %+v %v", handed, err)
	}
	// The bot no longer holds the conversation.
	_, err = botSend(b, refs.bot, handed.Turn, types.BotSendInput{Route: types.RouteHandoff})
	requirePlainStatus(t, "not held", err, 403)
}

func TestBotHandoffAction(t *testing.T) {
	ctx := context.Background()
	b, refs := actionsFixture(t, types.ReplyModeSuggest)
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	if _, err := b.messaging.BotHandoff(ctx, b.tenant, refs.bot, turn.ID, turn.Version, "staff_handoff"); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("a staff reason is not a bot reason: %v", err)
	}
	// bot_off is only for a bot that no longer serves the inbox (P9b).
	_, err0 := b.messaging.BotHandoff(ctx, b.tenant, refs.bot, turn.ID, turn.Version, "bot_off")
	requirePlainStatus(t, "bot_off by the active bot", err0, 403)
	_, err := b.messaging.BotHandoff(ctx, b.tenant, refs.bot, turn.ID, turn.Version+1, "ai_error")
	requireVersionConflict(t, "stale handoff", err, turn)
	_, err = b.messaging.BotHandoff(ctx, b.tenant, uuid.NewString(), turn.ID, turn.Version, "ai_error")
	requirePlainStatus(t, "another agent", err, 403)
	handed, err := b.messaging.BotHandoff(ctx, b.tenant, refs.bot, turn.ID, turn.Version, "ai_error")
	if err != nil || handed.HandlingState() != "WAITING_STAFF" || handed.NeedsHumanReason != "ai_error" || handed.ControlGeneration != turn.ControlGeneration+1 {
		t.Fatalf("handoff: %+v %v", handed, err)
	}
	_, err = b.messaging.BotHandoff(ctx, b.tenant, refs.bot, turn.ID, handed.Version, "ai_error")
	requirePlainStatus(t, "already handed off", err, 403)
}

// Owner decisions B1/B2 (2026-12-06): the bot's customer intent labels the turn without changing its version, an
// unknown intent is ignored, and AI text that shows an internal identifier always waits for staff review.
func TestBotSendIntentLabelAndInternalIDs(t *testing.T) {
	b, refs := actionsFixture(t, types.ReplyModeAutoSend)
	message := b.customer(t, "c1", "còn mẫu nào không")
	turn := b.turnOf(t, message.ThreadID)

	question := types.BotSendInput{Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ anh/chị tìm mẫu nào ạ?", CustomerIntent: "refund"}
	if _, err := botSend(b, refs.bot, turn, question); err != nil {
		t.Fatal(err)
	}
	if labeled := b.turnOf(t, message.ThreadID); labeled.CustomerIntent != "" {
		t.Fatalf("unknown intent stored: %+v", labeled)
	}

	other := b.customer(t, "c2", "đơn của em đâu rồi")
	turn = b.turnOf(t, other.ThreadID)
	leak := types.BotSendInput{Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ đơn order:abc12345 đang giao ạ",
		CitedSourceIDs: []string{"tool:order:abc12345"}, CustomerIntent: types.CustomerIntentAfterSales}
	result, err := botSend(b, refs.bot, turn, leak)
	if err != nil || result.Status != types.ProposalPending || result.Reason != ReasonInternalIDInText {
		t.Fatalf("internal id must wait for review: %+v %v", result, err)
	}
	labeled := b.turnOf(t, other.ThreadID)
	if labeled.CustomerIntent != types.CustomerIntentAfterSales || len(outbound(b.detail(t, other.ThreadID))) != 0 {
		t.Fatalf("label and nothing sent: %+v", labeled)
	}

	if !containsInternalID("Mã đơn 7f3c2a10-1b2c-4d5e-8f90-a1b2c3d4e5f6", nil) || !containsInternalID("xem SP abcdef123456 nhé", []string{"product:abcdef123456"}) {
		t.Fatal("UUIDs and cited ids are internal")
	}
	if containsInternalID("Size 42 giá 350000đ, ship 30k", []string{"product:42"}) {
		t.Fatal("prices and sizes are not identifiers")
	}
}
