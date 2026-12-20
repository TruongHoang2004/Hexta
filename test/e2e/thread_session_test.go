package e2e

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The EPIC-013 R4 flows (migration plan section 4, R4, W7): a conversation is a thread of one customer on one
// connection with one agent; its state is idle, bot, waiting or member; each stretch of it is a session with exactly
// one handler (the agent's bot or one member); claim, assign and return-to-bot are thread actions.

const openingHoursAnswer = "Shop mở cửa từ 8h đến 22h mỗi ngày ạ."

// sessionRow is one item of GET /conversations/{id}/sessions.
type sessionRow struct {
	Turn           session `json:"turn"`
	FirstSeq       int64   `json:"first_seq"`
	LastSeq        *int64  `json:"last_seq"`
	MessageCount   int64   `json:"message_count"`
	FirstMessageID string  `json:"first_message_id"`
}

// sessions lists a conversation's sessions, oldest first.
func (f fixture) sessions(t *testing.T, threadID string) []sessionRow {
	t.Helper()
	var page struct {
		Items []sessionRow `json:"items"`
	}
	f.owner.call("GET", f.path("/conversations/"+threadID+"/sessions?limit=100"), nil, &page, 200)
	slices.Reverse(page.Items)
	return page.Items
}

// waitDetail polls a conversation until check accepts it.
func (f fixture) waitDetail(t *testing.T, threadID, what string, check func(detail) bool) detail {
	t.Helper()
	var d detail
	eventually(t, what, 90*time.Second, func() bool {
		d = f.detail(t, threadID)
		return check(d)
	}, func() string { raw, _ := json.Marshal(d); return string(raw) })
	return d
}

// conversationsOn lists the conversations on a platform, newest first.
func (f fixture) conversationsOn(t *testing.T, platform string) []conversation {
	t.Helper()
	var page struct {
		Items []conversation `json:"items"`
	}
	f.owner.call("GET", f.path("/conversations?limit=100"), nil, &page, 200)
	var result []conversation
	for _, c := range page.Items {
		if strings.HasPrefix(c.Thread.ExternalKey, platform+":") {
			result = append(result, c)
		}
	}
	return result
}

// activateScript adds an active script so the bot answers its trigger with a fixed text.
func (f fixture) activateScript(t *testing.T, trigger, answer string) {
	t.Helper()
	var script struct {
		ID       string `json:"id"`
		Version  int64  `json:"version"`
		Versions []struct {
			ID string `json:"id"`
		} `json:"versions"`
	}
	f.owner.call("POST", f.path("/scripts"), map[string]any{"name": "Script " + uniq(""), "triggers": []string{trigger}, "answer": answer}, &script, 201)
	f.owner.call("POST", f.path("/scripts/"+script.ID+"/activate"), map[string]any{"version_id": script.Versions[0].ID, "expected_version": script.Version}, nil, 200)
}

// connectionID returns the tenant's connection on a platform.
func (f fixture) connectionID(t *testing.T, platform string) string {
	t.Helper()
	var list struct {
		Connections []struct {
			ID       string `json:"id"`
			Platform string `json:"platform"`
		} `json:"connections"`
	}
	f.owner.call("GET", f.path("/connections?platform="+platform), nil, &list, 200)
	for _, c := range list.Connections {
		if c.Platform == platform {
			return c.ID
		}
	}
	t.Fatalf("no %s connection", platform)
	return ""
}

// closeSession closes the owner's open session with an outcome, retried with a fresh read while the session changes
// under it (a customer message bumps its version).
func (f fixture) closeSession(t *testing.T, threadID, outcome string) session {
	t.Helper()
	for attempt := 1; ; attempt++ {
		turn := f.detail(t, threadID).Conversation.Turn
		if turn == nil || turn.Lifecycle != "open" {
			t.Fatalf("close %s: no open session: %+v", threadID, turn)
		}
		status, raw := f.owner.do("POST", f.path("/turns/"+turn.ID+"/close"), map[string]any{"expected_version": turn.Version, "outcome": outcome})
		if status/100 == 2 {
			var env struct {
				Data session `json:"data"`
			}
			if err := json.Unmarshal(raw, &env); err != nil {
				t.Fatalf("close %s: decode: %s", threadID, raw)
			}
			return env.Data
		}
		if status != 409 || attempt == actionAttempts {
			t.Fatalf("close %s: %d %s", threadID, status, raw)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// sentTexts lists the texts the provider mock accepted from the shop for one customer, oldest first.
func sentTexts(t *testing.T, platform, account, customer string) []string {
	t.Helper()
	var texts []string
	for _, m := range mockMessages(t, platform, account, customer) {
		if m.Direction == "outbound" && m.Status == 200 {
			texts = append(texts, m.Text)
		}
	}
	return texts
}

// waitSent waits until the provider received text for the customer count times.
func waitSent(t *testing.T, platform, account, customer, text string, count int) {
	t.Helper()
	eventually(t, "provider received "+text, 90*time.Second, func() bool {
		n := 0
		for _, sent := range sentTexts(t, platform, account, customer) {
			if sent == text {
				n++
			}
		}
		return n == count
	}, func() string { return strings.Join(sentTexts(t, platform, account, customer), " | ") })
}

// requireDenseSequence checks invariant 5 on what the Desk shows: message numbers run 1..last_seq without a gap, and
// the sessions' ranges are disjoint and increasing.
func requireDenseSequence(t *testing.T, d detail, sessions []sessionRow) {
	t.Helper()
	seqs := make([]int64, 0, len(d.Messages))
	for _, m := range d.Messages {
		seqs = append(seqs, m.ThreadSeq)
	}
	slices.Sort(seqs)
	for i, seq := range seqs {
		if seq != int64(i+1) {
			t.Fatalf("thread_seq is not dense: %v", seqs)
		}
	}
	if int64(len(seqs)) != d.Conversation.Thread.LastSeq {
		t.Fatalf("last_seq %d with %d messages", d.Conversation.Thread.LastSeq, len(seqs))
	}
	var end int64
	for i, s := range sessions {
		if s.FirstSeq <= end {
			t.Fatalf("session %d starts at %d, inside the previous range ending at %d", i, s.FirstSeq, end)
		}
		end = s.FirstSeq - 1
		if s.LastSeq != nil {
			end = *s.LastSeq
		} else if i != len(sessions)-1 {
			t.Fatalf("only the latest session may be open: %+v", sessions)
		}
	}
}

func memberHandles(c conversation) bool {
	return c.Thread.State == "member" && c.Turn != nil && c.Turn.Lifecycle == "open" && c.Turn.HandlerKind == "member" &&
		c.Turn.HandlerMemberID != nil
}

func botHandles(c conversation) bool {
	return c.Thread.State == "bot" && c.Turn != nil && c.Turn.Lifecycle == "open" && c.Turn.HandlerKind == "bot" && c.Turn.HandlerMemberID == nil
}

// TestBotHandsOverMemberClaimsRepliesClosesAndTheBotTakesTheNextMessage: the bot answers, then hands over; the
// conversation waits; the owner claims it, replies and closes it; the customer's next message goes back to the bot in
// a new session of the same conversation.
func TestBotHandsOverMemberClaimsRepliesClosesAndTheBotTakesTheNextMessage(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	bot := f.setBotMode(t, "auto_send")
	f.activateScript(t, "giờ mở cửa", openingHoursAnswer)
	customer := uniqDigits(9)

	// The bot answers.
	customerSends(t, "telegram", f.botID, customer, "", "giờ mở cửa")
	waitSent(t, "telegram", f.botID, customer, openingHoursAnswer, 1)
	thread := f.conversationFor(t, "telegram").Thread.ID
	first := f.waitDetail(t, thread, "bot session", func(d detail) bool { return botHandles(d.Conversation) })
	if first.Conversation.Thread.AgentID != bot.ID || first.Agent.Kind != "bot" {
		t.Fatalf("the conversation belongs to the bot agent: %+v", first.Conversation.Thread)
	}

	// The bot hands over: its session closes and the conversation waits for the team.
	customerSends(t, "telegram", f.botID, customer, "", "cho mình gặp nhân viên với")
	waiting := f.waitDetail(t, thread, "handover", func(d detail) bool { return d.Conversation.Thread.State == "waiting" })
	if waiting.Conversation.Thread.WaitingReason != "customer_requested_staff" || waiting.Conversation.Turn == nil ||
		waiting.Conversation.Turn.ID != first.Conversation.Turn.ID || waiting.Conversation.Turn.CloseCause != "handed_off" ||
		waiting.Conversation.Turn.HandoffReason != "customer_requested_staff" {
		t.Fatalf("handover: %+v", waiting.Conversation)
	}

	// The owner claims it, replies and closes it.
	claimed := f.claim(t, thread)
	if !memberHandles(claimed) || claimed.Turn.ID == first.Conversation.Turn.ID {
		t.Fatalf("claim: %+v", claimed)
	}
	reply := "Dạ em là nhân viên của shop, em hỗ trợ mình ngay ạ."
	f.sendOn(t, thread, reply, nil)
	waitSent(t, "telegram", f.botID, customer, reply, 1)
	closed := f.closeSession(t, thread, "consulted")
	if closed.ID != claimed.Turn.ID || closed.CloseCause != "closed_manually" {
		t.Fatalf("close: %+v", closed)
	}
	if state := f.detail(t, thread).Conversation.Thread.State; state != "idle" {
		t.Fatalf("a closed conversation is idle, got %s", state)
	}

	// The next message goes back to the bot, in a new session of the same conversation.
	customerSends(t, "telegram", f.botID, customer, "", "giờ mở cửa")
	waitSent(t, "telegram", f.botID, customer, openingHoursAnswer, 2)
	again := f.waitDetail(t, thread, "the bot's new session", func(d detail) bool { return botHandles(d.Conversation) })
	if again.Conversation.Turn.ID == first.Conversation.Turn.ID || again.Conversation.Turn.ID == claimed.Turn.ID {
		t.Fatalf("a session is never reopened: %+v", again.Conversation.Turn)
	}
	if others := f.conversationsOn(t, "telegram"); len(others) != 1 || others[0].Thread.ID != thread {
		t.Fatalf("one conversation for one customer and one agent: %+v", others)
	}
	sessions := f.sessions(t, thread)
	if len(sessions) != 3 || sessions[0].Turn.CloseCause != "handed_off" || sessions[1].Turn.HandlerKind != "member" ||
		sessions[1].Turn.CloseCause != "closed_manually" || sessions[2].Turn.Lifecycle != "open" || sessions[2].Turn.HandlerKind != "bot" {
		t.Fatalf("sessions: %+v", sessions)
	}
	requireDenseSequence(t, again, sessions)
	record("r4_handover_claim_close", map[string]any{"thread_id": thread, "sessions": sessions})
}

// TestTeamAgentConversationWaitsForAMember: a team agent's conversation (a new tenant's default agent) waits for a
// member without any session or bot answer; a member claims it and handles it.
func TestTeamAgentConversationWaitsForAMember(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	customer := uniqDigits(16)
	customerSends(t, "facebook", f.pageID, customer, "", "Shop ơi tư vấn giúp mình với")
	thread := f.conversationFor(t, "facebook").Thread.ID
	d := f.waitDetail(t, thread, "waiting conversation", func(d detail) bool { return d.Conversation.Thread.State == "waiting" })
	if d.Conversation.Thread.WaitingReason != "new_conversation" || d.Conversation.Turn != nil || d.Agent.Kind != "team" || d.Agent.BotAgentID != nil {
		t.Fatalf("a team agent's new conversation waits with no session: %+v %+v", d.Conversation, d.Agent)
	}
	eventually(t, "waiting count", 30*time.Second, func() bool {
		var summary struct {
			WaitingStaffCount int64 `json:"waiting_staff_count"`
		}
		f.owner.call("GET", f.path("/conversations/summary"), nil, &summary, 200)
		return summary.WaitingStaffCount == 1
	})

	claimed := f.claim(t, thread)
	if !memberHandles(claimed) {
		t.Fatalf("claim: %+v", claimed)
	}
	reply := "Dạ shop chào bạn, bạn cần tư vấn mẫu nào ạ?"
	f.sendOn(t, thread, reply, nil)
	waitSent(t, "facebook", f.pageID, customer, reply, 1)
	if texts := sentTexts(t, "facebook", f.pageID, customer); len(texts) != 1 {
		t.Fatalf("only the member answered: %v", texts)
	}
	// The customer's next message stays in the member's session.
	customerSends(t, "facebook", f.pageID, customer, "", "Mẫu áo trắng size M")
	after := f.waitDetail(t, thread, "the customer's reply", func(d detail) bool { return d.Conversation.Thread.LastSeq == 3 })
	if !memberHandles(after.Conversation) || after.Conversation.Turn.ID != claimed.Turn.ID {
		t.Fatalf("the member keeps the conversation: %+v", after.Conversation)
	}
	sessions := f.sessions(t, thread)
	// The first message arrived while the conversation waited: it belongs to no session.
	if len(sessions) != 1 || sessions[0].FirstSeq != 2 || sessions[0].MessageCount != 2 {
		t.Fatalf("sessions: %+v", sessions)
	}
	requireDenseSequence(t, after, sessions)
	eventually(t, "waiting count cleared", 30*time.Second, func() bool {
		var summary struct {
			WaitingStaffCount int64 `json:"waiting_staff_count"`
		}
		f.owner.call("GET", f.path("/conversations/summary"), nil, &summary, 200)
		return summary.WaitingStaffCount == 0
	})
	record("r4_team_agent", map[string]any{"thread_id": thread, "sessions": sessions})
}

// TestTakeOverFromTheBotAndReturnToTheBot: with review required the bot's answer waits as a draft; the owner takes
// the conversation over (the draft is dropped, nothing is sent), replies, and returns it to the bot, which answers the
// customer's next message in a new session.
func TestTakeOverFromTheBotAndReturnToTheBot(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	f.setBotMode(t, "suggest")
	f.activateScript(t, "giờ mở cửa", openingHoursAnswer)
	customer := uniqDigits(9)
	customerSends(t, "telegram", f.botID, customer, "", "giờ mở cửa")
	thread := f.conversationFor(t, "telegram").Thread.ID
	drafted := f.waitDetail(t, thread, "bot draft", func(d detail) bool {
		return botHandles(d.Conversation) && d.Conversation.Turn.ReviewPending && len(d.Proposals) == 1 && d.Proposals[0].Status == "pending"
	})
	botSession := drafted.Conversation.Turn.ID

	// Take over: claim on a conversation the bot handles.
	taken := f.claim(t, thread)
	if !memberHandles(taken) || taken.Turn.ID == botSession {
		t.Fatalf("take over: %+v", taken)
	}
	if d := f.detail(t, thread); len(d.Proposals) != 0 {
		t.Fatalf("the bot's draft is dropped with its session: %+v", d.Proposals)
	}
	reply := "Dạ shop mở cửa đến 22h, bạn ghé lúc nào cũng được ạ."
	f.sendOn(t, thread, reply, nil)
	waitSent(t, "telegram", f.botID, customer, reply, 1)

	// Return to the bot (thread action): the member's session closes and a bot session opens.
	returned := f.threadAction(t, thread, "return-to-bot", nil)
	if !botHandles(returned) || returned.Turn.ID == botSession {
		t.Fatalf("return to the bot: %+v", returned)
	}
	// The bot answers the customer's next message, as a draft (review required).
	customerSends(t, "telegram", f.botID, customer, "", "giờ mở cửa")
	next := f.waitDetail(t, thread, "the bot's next draft", func(d detail) bool {
		return botHandles(d.Conversation) && len(d.Proposals) == 1 && d.Proposals[0].Status == "pending"
	})
	if next.Conversation.Turn.ID != returned.Turn.ID || next.Proposals[0].Text != openingHoursAnswer {
		t.Fatalf("the bot answers in the session it got back: %+v %+v", next.Conversation.Turn, next.Proposals)
	}
	if texts := sentTexts(t, "telegram", f.botID, customer); len(texts) != 1 || texts[0] != reply {
		t.Fatalf("no draft reached the customer: %v", texts)
	}
	sessions := f.sessions(t, thread)
	if len(sessions) != 3 || sessions[0].Turn.ID != botSession || sessions[0].Turn.CloseCause != "taken_over" ||
		sessions[1].Turn.CloseCause != "returned_to_bot" || sessions[2].Turn.ID != returned.Turn.ID {
		t.Fatalf("sessions: %+v", sessions)
	}
	requireDenseSequence(t, next, sessions)
	record("r4_take_over_return", map[string]any{"thread_id": thread, "sessions": sessions})
}

// TestApproveADraftInReviewMode: approving the bot's draft sends it to the customer and takes the conversation over
// (E4); the response carries the sent message and the conversation with the approver's new session.
func TestApproveADraftInReviewMode(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	f.setBotMode(t, "suggest")
	f.activateScript(t, "giờ mở cửa", openingHoursAnswer)
	customer := uniqDigits(16)
	customerSends(t, "facebook", f.pageID, customer, "", "giờ mở cửa")
	thread := f.conversationFor(t, "facebook").Thread.ID
	drafted := f.waitDetail(t, thread, "bot draft", func(d detail) bool {
		return botHandles(d.Conversation) && len(d.Proposals) == 1 && d.Proposals[0].Status == "pending"
	})
	draft := drafted.Proposals[0]
	if draft.DraftMessageID == "" || draft.Text != openingHoursAnswer || len(sentTexts(t, "facebook", f.pageID, customer)) != 0 {
		t.Fatalf("a reviewed answer waits: %+v", draft)
	}
	body := map[string]any{"expected_turn_version": drafted.Conversation.Turn.Version, "client_message_id": uuid.NewString()}
	var approval struct {
		Message      message      `json:"message"`
		Conversation conversation `json:"conversation"`
	}
	f.owner.call("POST", f.path("/drafts/"+draft.DraftMessageID+"/approve"), body, &approval, 200)
	if approval.Message.Body != openingHoursAnswer || approval.Message.Direction != "outbound" || approval.Message.ThreadSeq != 2 ||
		!memberHandles(approval.Conversation) || approval.Conversation.Turn.ID == drafted.Conversation.Turn.ID {
		t.Fatalf("approve: %+v", approval)
	}
	waitSent(t, "facebook", f.pageID, customer, openingHoursAnswer, 1)
	// A retry with the same client_message_id answers with the same message and sends nothing more.
	var replay struct {
		Message message `json:"message"`
	}
	f.owner.call("POST", f.path("/drafts/"+draft.DraftMessageID+"/approve"), body, &replay, 200)
	if replay.Message.ID != approval.Message.ID {
		t.Fatalf("approve replay: %+v", replay.Message)
	}
	sessions := f.sessions(t, thread)
	if len(sessions) != 2 || sessions[0].Turn.CloseCause != "taken_over" || sessions[1].Turn.ID != approval.Conversation.Turn.ID ||
		sessions[1].FirstMessageID != approval.Message.ID {
		t.Fatalf("sessions: %+v", sessions)
	}
	time.Sleep(2 * time.Second)
	waitSent(t, "facebook", f.pageID, customer, openingHoursAnswer, 1)
	requireDenseSequence(t, f.detail(t, thread), sessions)
	record("r4_approve_draft", map[string]any{"thread_id": thread, "message_id": approval.Message.ID, "sessions": sessions})
}

// TestChannelAgentChangeWhileAMemberHoldsTheConversation (E2, D13): after a connection is pointed at another agent,
// a conversation a member holds keeps receiving the customer's messages on its old agent; once it is closed, the
// customer's next message starts a new conversation with the connection's new agent.
func TestChannelAgentChangeWhileAMemberHoldsTheConversation(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	f.activateScript(t, "giờ mở cửa", openingHoursAnswer)
	customer := uniqDigits(9)
	customerSends(t, "telegram", f.botID, customer, "", "Shop ơi")
	held := f.conversationFor(t, "telegram")
	teamAgent := held.Thread.AgentID
	claimed := f.claim(t, held.Thread.ID)
	if !memberHandles(claimed) {
		t.Fatalf("claim: %+v", claimed)
	}

	// The connection now points to the enabled bot agent.
	_, bot := f.botAgent(t)
	f.owner.call("PUT", f.path("/agents/"+bot.ID), map[string]any{"name": bot.Name, "team_id": bot.TeamID, "enabled": true,
		"review_required": false, "session_inactivity_minutes": bot.SessionInactivityMinutes, "is_default": bot.IsDefault}, nil, 200)
	f.owner.call("PUT", f.path("/connections/"+f.connectionID(t, "telegram")+"/agent"), map[string]string{"agent_id": bot.ID}, nil, 200)

	// E2: a person is involved, so the conversation finishes on its old agent.
	customerSends(t, "telegram", f.botID, customer, "", "giờ mở cửa")
	still := f.waitDetail(t, held.Thread.ID, "the message on the held conversation", func(d detail) bool { return d.Conversation.Thread.LastSeq == 2 })
	if !memberHandles(still.Conversation) || still.Conversation.Turn.ID != claimed.Turn.ID || still.Conversation.Thread.AgentID != teamAgent {
		t.Fatalf("the held conversation keeps the customer: %+v", still.Conversation)
	}
	time.Sleep(2 * time.Second)
	if texts := sentTexts(t, "telegram", f.botID, customer); len(texts) != 0 {
		t.Fatalf("the new agent's bot must not answer a held conversation: %v", texts)
	}
	if list := f.conversationsOn(t, "telegram"); len(list) != 1 {
		t.Fatalf("no second conversation while a member holds the first: %+v", list)
	}

	// Closed, the conversation is idle; the next message starts a new conversation with the bot agent (D13).
	f.closeSession(t, held.Thread.ID, "consulted")
	customerSends(t, "telegram", f.botID, customer, "", "giờ mở cửa")
	waitSent(t, "telegram", f.botID, customer, openingHoursAnswer, 1)
	var fresh conversation
	eventually(t, "the new agent's conversation", 60*time.Second, func() bool {
		for _, c := range f.conversationsOn(t, "telegram") {
			if c.Thread.ID != held.Thread.ID {
				fresh = c
				return true
			}
		}
		return false
	})
	if fresh.Thread.AgentID != bot.ID || fresh.Thread.ExternalKey != held.Thread.ExternalKey {
		t.Fatalf("the customer's new conversation belongs to the new agent: %+v", fresh.Thread)
	}
	newDetail := f.waitDetail(t, fresh.Thread.ID, "bot session", func(d detail) bool { return botHandles(d.Conversation) })
	if newDetail.Conversation.Thread.LastSeq != 2 || newDetail.Messages[len(newDetail.Messages)-1].ThreadSeq != 1 {
		t.Fatalf("the new conversation numbers its own messages: %+v", newDetail.Conversation.Thread)
	}
	old := f.detail(t, held.Thread.ID)
	if old.Conversation.Thread.State != "idle" || old.Conversation.Thread.LastSeq != 2 || old.Conversation.Thread.AgentID != teamAgent {
		t.Fatalf("the old conversation keeps its history and agent: %+v", old.Conversation.Thread)
	}
	record("r4_connection_agent_change", map[string]any{"held_thread_id": held.Thread.ID, "new_thread_id": fresh.Thread.ID})
}
