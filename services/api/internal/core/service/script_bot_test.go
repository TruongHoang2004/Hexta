package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// Channel routing plan A3: a bot answers by its kind. A script bot answers only with a matching script and hands
// everything else to staff without starting an AI run.
func TestScriptBotNeverAsksTheAI(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, types.ReplyModeAutoSend)
	b.activeScript(t, "giờ mở cửa", "Dạ shop mở cửa 8h đến 22h ạ")
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	inbox := scanID(t, b, `SELECT id FROM inboxes WHERE tenant_id = ? AND is_default`, b.tenant)
	bot, err := b.settings.CreateBot(ctx, b.tenant, b.owner, types.BotInput{Name: "Rules", Brain: types.BotBrainScript, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.settings.UpdateInbox(ctx, b.tenant, b.owner, inbox, types.InboxInput{Name: "Default", BotID: bot.ID, FallbackTeamID: team}); err != nil {
		t.Fatal(err)
	}
	// The AI would answer if it were asked.
	b.ai.run = groundedAnswer()

	matched := b.customer(t, "script-hit", "giờ mở cửa")
	b.route(t)
	detail := b.detail(t, matched.ThreadID)
	rows := b.proposals(t, detail.Conversation.Turn.ID)
	if len(outbound(detail)) != 1 || len(rows) != 1 || rows[0].Status != types.ProposalAutoSent || deref(rows[0].Route) != types.RouteScript {
		t.Fatalf("a matching script is sent by the script bot: %+v", rows)
	}
	if deref(rows[0].BotAgentID) != bot.AgentID {
		t.Fatalf("the decision record names its bot: %+v", rows[0])
	}

	missed := b.customer(t, "script-miss", "áo thun giá bao nhiêu")
	b.route(t)
	turn := b.turnOf(t, missed.ThreadID)
	if turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != "insufficient_information" {
		t.Fatalf("a message without a script goes to staff: %+v", turn)
	}
	if len(b.ai.started) != 0 {
		t.Fatalf("a script bot must never start an AI run: %d runs", len(b.ai.started))
	}
	if detail := b.detail(t, missed.ThreadID); len(outbound(detail)) != 0 {
		t.Fatal("nothing is sent to the customer on a miss")
	}
}

// Channel routing plan A5: a bot whose reply is refused while it still holds the conversation hands it to staff.
func TestRefusedBotReplyEndsWithStaff(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeAutoSend)
	b.activeScript(t, "giờ mở cửa", "Dạ shop mở cửa 8h đến 22h ạ")
	b.actions.fail = ErrBotActionRefused
	message := b.customer(t, "refused", "giờ mở cửa")
	b.route(t)
	turn := b.turnOf(t, message.ThreadID)
	if turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != "ai_error" {
		t.Fatalf("a refused bot reply must leave the conversation with staff: %+v", turn)
	}
}
