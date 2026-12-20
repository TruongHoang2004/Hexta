package controller

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	"github.com/google/uuid"
)

// requireConflict fails unless body is a plain 409 CONFLICT: a business refusal, not a version conflict, without data.
func requireConflict(t *testing.T, body []byte) {
	t.Helper()
	if strings.Contains(string(body), types.TurnVersionConflictCode) || strings.Contains(string(body), types.ThreadVersionConflictCode) || strings.Contains(string(body), `"data"`) {
		t.Fatalf("a business conflict is not a version conflict: %s", body)
	}
}

// The thread actions (EPIC-013 R4, design 6.1): claim, assign and return-to-bot are addressed by conversation and
// fenced by expected_thread_version. A stale version answers 409 THREAD_VERSION_CONFLICT whose data is the current
// conversation in its transport shape; the other refusals are 400, 401, 403 and plain 409s.
func TestThreadActionHTTPContract(t *testing.T) {
	f := newConversationHTTP(t)
	f.useDesk()
	message := f.customer("customer-1", "Hello")
	thread := "/conversations/" + message.ThreadID + "/actions/"

	// A team agent's conversation waits for a member of its team: no session at all.
	detail := f.detail(message.ThreadID)
	waiting := detail.Conversation
	if waiting.Thread.State != types.ThreadWaiting || waiting.Thread.WaitingReason != types.WaitingNewConversation || waiting.Thread.WaitingSince == nil ||
		waiting.Thread.AgentID != f.deskAgent || waiting.Turn != nil || waiting.Thread.LastSeq != 1 || waiting.Thread.Version < 1 {
		t.Fatalf("a new conversation of a team agent waits: %+v", waiting)
	}
	if len(detail.Messages) != 1 || detail.Messages[0].ThreadSeq != 1 || detail.Agent.ID != f.deskAgent || detail.Agent.Kind != types.AgentKindTeam || detail.Agent.BotAgentID != nil {
		t.Fatalf("detail contract: %+v", detail)
	}
	version := waiting.Thread.Version

	// Transport validation, before the service.
	for _, body := range []string{`{`, `{}`, `{"expected_thread_version":0}`, `{"expected_turn_version":1}`} {
		f.post(thread+"claim", "sale", body, 400, nil)
		f.post(thread+"return-to-bot", "owner", body, 400, nil)
	}
	for _, body := range []string{
		threadVersion(version),
		`{"expected_thread_version":1,"member_id":""}`,
		`{"expected_thread_version":0,"member_id":"sale"}`,
		`{"expected_thread_version":1,"member_id":"` + strings.Repeat("m", 256) + `"}`,
	} {
		f.post(thread+"assign", "owner", body, 400, nil)
	}
	f.post("/conversations/not-a-uuid/actions/claim", "sale", threadVersion(version), 400, nil)
	f.post(thread+"claim", "", threadVersion(version), 401, nil)
	f.post("/conversations/"+uuid.NewString()+"/actions/claim", "sale", threadVersion(1), 404, nil)

	// A stale version: 409 THREAD_VERSION_CONFLICT whose data is the current conversation as a DTO.
	body := f.post(thread+"claim", "sale", threadVersion(version+7), 409, nil)
	var conflict dto.ThreadVersionConflict
	if err := json.Unmarshal(body, &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict.Code != types.ThreadVersionConflictCode || conflict.HTTPStatus != 409 || conflict.Data.Thread.ID != message.ThreadID ||
		conflict.Data.Thread.Version != version || conflict.Data.Thread.State != types.ThreadWaiting || conflict.Data.Turn != nil {
		t.Fatalf("bad conflict body: %s", body)
	}
	if strings.Contains(string(body), "TenantID") || strings.Contains(string(body), "tenant_id") {
		t.Fatalf("the conflict data must be the transport conversation: %s", body)
	}

	// Authorization (design 4.6): a member outside the agent's team cannot take it; only the owner assigns, and only to
	// a member of the agent's team; only the owner returns a waiting conversation to the bot, and a team agent has none.
	f.post(thread+"claim", "other", threadVersion(version), 403, nil)
	f.post(thread+"assign", "sale", `{"expected_thread_version":`+strconv.FormatInt(version, 10)+`,"member_id":"sale"}`, 403, nil)
	f.post(thread+"assign", "owner", `{"expected_thread_version":`+strconv.FormatInt(version, 10)+`,"member_id":"other"}`, 400, nil)
	f.post(thread+"assign", "owner", `{"expected_thread_version":`+strconv.FormatInt(version, 10)+`,"member_id":"stranger"}`, 400, nil)
	f.post(thread+"return-to-bot", "sale", threadVersion(version), 403, nil)
	requireConflict(t, f.post(thread+"return-to-bot", "owner", threadVersion(version), 409, nil))
	if f.detail(message.ThreadID).Conversation.Thread.Version != version {
		t.Fatal("a refused action changes nothing")
	}

	// Claim: the member gets a session of their own; the conversation answers with it.
	var claimed dto.MessagingConversation
	f.post(thread+"claim", "sale", threadVersion(version), 200, &claimed)
	if claimed.Thread.State != types.ThreadMember || claimed.Thread.Version <= version || claimed.Thread.WaitingSince != nil || claimed.Thread.WaitingReason != "" ||
		claimed.Turn == nil || claimed.Turn.Lifecycle != "open" || claimed.Turn.HandlerKind != types.HandlerMember || claimed.Turn.HandlerMemberID == nil ||
		*claimed.Turn.HandlerMemberID != "sale" || claimed.Turn.Version != 1 {
		t.Fatalf("claim contract: %+v", claimed)
	}
	// The old version is stale now; the current one is a plain conflict (the member already holds it).
	f.post(thread+"claim", "sale", threadVersion(version), 409, nil)
	requireConflict(t, f.post(thread+"claim", "sale", threadVersion(claimed.Thread.Version), 409, nil))
	requireConflict(t, f.post(thread+"assign", "owner", `{"expected_thread_version":`+strconv.FormatInt(claimed.Thread.Version, 10)+`,"member_id":"sale"}`, 409, nil))
	// Another team member cannot take a member's conversation over; the owner reassigns instead.
	requireConflict(t, f.post(thread+"claim", "owner", threadVersion(claimed.Thread.Version), 409, nil))

	// The owner may assign only members of the agent's team, and the owner is not in the Desk team.
	f.post(thread+"assign", "owner", `{"expected_thread_version":`+strconv.FormatInt(claimed.Thread.Version, 10)+`,"member_id":"owner"}`, 400, nil)
}

// Assign moves a conversation from the bot or from another member to a team member; the previous session closes with
// taken_over or reassigned.
func TestThreadAssignHTTPContract(t *testing.T) {
	f := newConversationHTTP(t)
	f.useBot(false)
	message := f.customer("customer-1", "Hello")
	thread := "/conversations/" + message.ThreadID + "/actions/"
	start := f.detail(message.ThreadID).Conversation
	if start.Thread.State != types.ThreadBot || start.Turn == nil || start.Turn.HandlerKind != types.HandlerBot || start.Turn.HandlerMemberID != nil {
		t.Fatalf("an enabled bot agent's conversation starts with the bot: %+v", start)
	}
	var assigned dto.MessagingConversation
	f.post(thread+"assign", "owner", `{"expected_thread_version":`+strconv.FormatInt(start.Thread.Version, 10)+`,"member_id":"sale"}`, 200, &assigned)
	if assigned.Thread.State != types.ThreadMember || assigned.Turn == nil || assigned.Turn.ID == start.Turn.ID || *assigned.Turn.HandlerMemberID != "sale" {
		t.Fatalf("assign from the bot: %+v", assigned)
	}
	var reassigned dto.MessagingConversation
	f.post(thread+"assign", "owner", `{"expected_thread_version":`+strconv.FormatInt(assigned.Thread.Version, 10)+`,"member_id":"other"}`, 200, &reassigned)
	if reassigned.Turn == nil || reassigned.Turn.ID == assigned.Turn.ID || *reassigned.Turn.HandlerMemberID != "other" {
		t.Fatalf("reassign: %+v", reassigned)
	}
	var sessions dto.MessagingSessionPage
	if err := json.Unmarshal(envelopeData(t, f.call("GET", "/conversations/"+message.ThreadID+"/sessions", "sale", "", 200)), &sessions); err != nil {
		t.Fatal(err)
	}
	causes := map[string]string{}
	for _, session := range sessions.Items {
		causes[session.Turn.ID] = session.Turn.CloseCause
	}
	if len(sessions.Items) != 3 || causes[start.Turn.ID] != types.TurnCloseTakenOver || causes[assigned.Turn.ID] != types.TurnCloseReassigned || causes[reassigned.Turn.ID] != "" {
		t.Fatalf("each handler has its own session: %+v", sessions.Items)
	}
}

// Return to the bot (thread action): from a member's session (the handling member or the owner) or from waiting
// (owner only); a bot agent's conversation only, while the bot is enabled.
func TestThreadReturnToBotHTTPContract(t *testing.T) {
	f := newConversationHTTP(t)
	f.useBot(false)
	ctx := context.Background()
	message := f.customer("customer-1", "Hello")
	thread := "/conversations/" + message.ThreadID + "/actions/"
	start := f.detail(message.ThreadID).Conversation
	requireConflict(t, f.post(thread+"return-to-bot", "owner", threadVersion(start.Thread.Version), 409, nil))

	// Take over from the bot (claim on a bot conversation), then return it.
	var taken dto.MessagingConversation
	f.post(thread+"claim", "sale", threadVersion(start.Thread.Version), 200, &taken)
	if taken.Thread.State != types.ThreadMember || taken.Turn == nil || taken.Turn.ID == start.Turn.ID {
		t.Fatalf("take over: %+v", taken)
	}
	f.post(thread+"return-to-bot", "other", threadVersion(taken.Thread.Version), 403, nil)
	var returned dto.MessagingConversation
	f.post(thread+"return-to-bot", "sale", threadVersion(taken.Thread.Version), 200, &returned)
	if returned.Thread.State != types.ThreadBot || returned.Turn == nil || returned.Turn.HandlerKind != types.HandlerBot || returned.Turn.ID == taken.Turn.ID {
		t.Fatalf("return to the bot: %+v", returned)
	}
	requireConflict(t, f.post(thread+"return-to-bot", "owner", threadVersion(returned.Thread.Version), 409, nil))

	// The bot hands over: the conversation waits; only the owner returns a waiting conversation to the bot.
	if _, err := f.commands.BotHandoff(ctx, f.tenant, f.botAgent, returned.Turn.ID, returned.Turn.Version, "customer_requested_staff"); err != nil {
		t.Fatal(err)
	}
	waiting := f.detail(message.ThreadID).Conversation
	if waiting.Thread.State != types.ThreadWaiting || waiting.Thread.WaitingReason != "customer_requested_staff" || waiting.Turn == nil ||
		waiting.Turn.CloseCause != types.TurnCloseHandedOff || waiting.Turn.HandoffReason != "customer_requested_staff" {
		t.Fatalf("bot handover: %+v", waiting)
	}
	f.post(thread+"return-to-bot", "sale", threadVersion(waiting.Thread.Version), 403, nil)
	f.post(thread+"return-to-bot", "owner", threadVersion(waiting.Thread.Version), 200, &returned)
	if returned.Thread.State != types.ThreadBot || returned.Thread.WaitingSince != nil {
		t.Fatalf("owner returns a waiting conversation: %+v", returned)
	}

	// With the bot off nobody would answer: refused.
	f.post(thread+"claim", "sale", threadVersion(returned.Thread.Version), 200, &taken)
	f.useAgent(f.botAgent, types.AgentInput{Name: types.DefaultBotName, TeamID: f.salesTeam, Enabled: false})
	requireConflict(t, f.post(thread+"return-to-bot", "sale", threadVersion(taken.Thread.Version), 409, nil))
}

// The session actions send and transfer (EPIC-013 R4): the transfer body is {expected_turn_version, to: team|bot,
// reason?}; a stale session version answers 409 TURN_VERSION_CONFLICT whose data is the current session.
func TestSessionActionHTTPContract(t *testing.T) {
	f := newConversationHTTP(t)
	f.useDesk()
	message := f.customer("customer-1", "Hello")
	var claimed dto.MessagingConversation
	f.post("/conversations/"+message.ThreadID+"/actions/claim", "sale", threadVersion(f.detail(message.ThreadID).Conversation.Thread.Version), 200, &claimed)
	session := "/turns/" + claimed.Turn.ID + "/actions/"

	// Transport validation.
	for _, body := range []string{
		`{`,
		`{"expected_turn_version":1}`,
		`{"to":"team"}`,
		`{"expected_turn_version":1,"to":"agent"}`,
		`{"expected_turn_version":1,"to_agent_id":"` + uuid.NewString() + `"}`,
		`{"expected_turn_version":1,"to":"team","reason":"bored"}`,
		`{"expected_turn_version":1,"to":"team","reason":"bot_off"}`,
		`{"expected_turn_version":1,"to":"bot","reason":"staff_handoff"}`,
	} {
		f.post(session+"transfer", "sale", body, 400, nil)
	}
	f.post(session+"send", "sale", `{"expected_turn_version":1,"client_message_id":"x","text":"Hi"}`, 400, nil)
	f.post(session+"send", "sale", `{"expected_turn_version":1,"client_message_id":"`+uuid.NewString()+`","text":"`+strings.Repeat("a", 2001)+`"}`, 400, nil)
	f.post(session+"send", "sale", `{"client_message_id":"`+uuid.NewString()+`","text":"Hi"}`, 400, nil)
	f.post(session+"transfer", "", `{"expected_turn_version":1,"to":"team"}`, 401, nil)
	f.post("/turns/"+uuid.NewString()+"/actions/transfer", "sale", `{"expected_turn_version":1,"to":"team"}`, 404, nil)

	// A stale version: 409 TURN_VERSION_CONFLICT whose data is the current session as a DTO.
	body := f.post(session+"transfer", "sale", `{"expected_turn_version":7,"to":"team"}`, 409, nil)
	var conflict dto.TurnVersionConflict
	if err := json.Unmarshal(body, &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict.Code != types.TurnVersionConflictCode || conflict.HTTPStatus != 409 || conflict.Data.ID != claimed.Turn.ID || conflict.Data.Version != 1 ||
		conflict.Data.HandlerKind != types.HandlerMember || conflict.Data.HandlerMemberID == nil || *conflict.Data.HandlerMemberID != "sale" {
		t.Fatalf("bad conflict body: %s", body)
	}
	if strings.Contains(string(body), "tenant_id") || strings.Contains(string(body), "handling_state") || strings.Contains(string(body), "control") {
		t.Fatalf("the conflict data must be the transport session: %s", body)
	}

	// Only the handling member (or the owner) hands a session on; a team agent has no bot to return to.
	f.post(session+"transfer", "other", `{"expected_turn_version":1,"to":"team"}`, 403, nil)
	requireConflict(t, f.post(session+"transfer", "sale", `{"expected_turn_version":1,"to":"bot"}`, 409, nil))
	// A simulator conversation has no channel to send on.
	requireConflict(t, f.post(session+"send", "sale", `{"expected_turn_version":1,"client_message_id":"`+uuid.NewString()+`","text":"Hi"}`, 409, nil))

	// Release to the team with a reason: the session closes (released) and the conversation waits again.
	var released dto.MessagingConversation
	f.post(session+"transfer", "sale", `{"expected_turn_version":1,"to":"team","reason":"customer_requested_staff"}`, 200, &released)
	if released.Thread.State != types.ThreadWaiting || released.Thread.WaitingReason != "customer_requested_staff" || released.Turn == nil ||
		released.Turn.ID != claimed.Turn.ID || released.Turn.Lifecycle != "closed" || released.Turn.CloseCause != types.TurnCloseReleased ||
		released.Turn.HandoffReason != "customer_requested_staff" || released.Turn.ClosedBy != "sale" {
		t.Fatalf("release contract: %+v", released)
	}
	// The closed session takes no action at its current version.
	requireConflict(t, f.post(session+"transfer", "sale", `{"expected_turn_version":`+strconv.FormatInt(released.Turn.Version, 10)+`,"to":"team"}`, 409, nil))

	// The owner may release a member's session too; without a reason it is staff_handoff.
	f.post("/conversations/"+message.ThreadID+"/actions/claim", "sale", threadVersion(released.Thread.Version), 200, &claimed)
	f.post("/turns/"+claimed.Turn.ID+"/actions/transfer", "owner", `{"expected_turn_version":1,"to":"team"}`, 200, &released)
	if released.Thread.WaitingReason != types.WaitingStaffHandoff || released.Turn.HandoffReason != types.WaitingStaffHandoff || released.Turn.ClosedBy != "owner" {
		t.Fatalf("owner release: %+v", released)
	}
}

// A member's session goes back to the bot with the session action transfer to bot; a bot session is not transferred
// by people (they take it over with claim).
func TestSessionTransferToBotHTTPContract(t *testing.T) {
	f := newConversationHTTP(t)
	f.useBot(false)
	message := f.customer("customer-1", "Hello")
	start := f.detail(message.ThreadID).Conversation
	requireConflict(t, f.post("/turns/"+start.Turn.ID+"/actions/transfer", "owner", `{"expected_turn_version":`+strconv.FormatInt(start.Turn.Version, 10)+`,"to":"team"}`, 409, nil))
	var taken dto.MessagingConversation
	f.post("/conversations/"+message.ThreadID+"/actions/claim", "sale", threadVersion(start.Thread.Version), 200, &taken)
	var returned dto.MessagingConversation
	f.post("/turns/"+taken.Turn.ID+"/actions/transfer", "sale", `{"expected_turn_version":1,"to":"bot"}`, 200, &returned)
	if returned.Thread.State != types.ThreadBot || returned.Turn == nil || returned.Turn.HandlerKind != types.HandlerBot || returned.Turn.ID == taken.Turn.ID {
		t.Fatalf("transfer to the bot: %+v", returned)
	}
	var sessions dto.MessagingSessionPage
	if err := json.Unmarshal(envelopeData(t, f.call("GET", "/conversations/"+message.ThreadID+"/sessions", "sale", "", 200)), &sessions); err != nil {
		t.Fatal(err)
	}
	for _, session := range sessions.Items {
		if session.Turn.ID == taken.Turn.ID && session.Turn.CloseCause != types.TurnCloseReturnedToBot {
			t.Fatalf("the member's session closes with returned_to_bot: %+v", session.Turn)
		}
	}
}

// The draft endpoints: request validation, unknown drafts, the ask-bot version conflict body, approve answering with
// {message, conversation} after taking the conversation over (E4), and reject.
func TestDraftActionHTTPContract(t *testing.T) {
	f := newConversationHTTP(t)
	ctx := context.Background()
	f.useBot(true)
	message := f.customer("customer-1", "Hello")
	start := f.detail(message.ThreadID).Conversation

	draft := "/drafts/" + uuid.NewString() + "/"
	f.post("/drafts/not-a-uuid/approve", "owner", `{"expected_turn_version":1,"client_message_id":"`+uuid.NewString()+`"}`, 400, nil)
	f.post(draft+"approve", "owner", `{"client_message_id":"`+uuid.NewString()+`"}`, 400, nil)
	f.post(draft+"approve", "owner", `{"expected_turn_version":1,"client_message_id":"x"}`, 400, nil)
	f.post(draft+"approve", "owner", `{"expected_turn_version":1,"client_message_id":"`+uuid.NewString()+`","text":"`+strings.Repeat("a", 2001)+`"}`, 400, nil)
	f.post(draft+"reject", "owner", `{}`, 400, nil)
	f.post(draft+"approve", "owner", `{"expected_turn_version":1,"client_message_id":"`+uuid.NewString()+`"}`, 404, nil)
	f.post(draft+"reject", "owner", turnVersion(1), 404, nil)
	// A conversation message is not a draft.
	f.post("/drafts/"+message.ID+"/reject", "owner", turnVersion(1), 404, nil)

	askBot := "/turns/" + start.Turn.ID + "/actions/ask-bot"
	f.post(askBot, "owner", `{}`, 400, nil)
	var conflict dto.TurnVersionConflict
	if err := json.Unmarshal(f.post(askBot, "owner", turnVersion(9), 409, nil), &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict.Code != types.TurnVersionConflictCode || conflict.Data.ID != start.Turn.ID || conflict.Data.Version != start.Turn.Version {
		t.Fatalf("bad conflict body: %+v", conflict)
	}

	// The bot drafts an answer that waits for review (review required).
	result, err := f.commands.BotSend(ctx, f.tenant, f.botAgent, start.Turn.ID, types.BotSendInput{ExpectedVersion: start.Turn.Version, RequestID: uuid.NewString(),
		Route: types.RouteClarify, Source: types.SourceAI, Text: "Bạn cần gì ạ?"})
	if err != nil || result.Status != types.ProposalPending || result.DraftMessageID == "" {
		t.Fatalf("bot draft: %+v %v", result, err)
	}
	draft = "/drafts/" + result.DraftMessageID + "/"
	pending := result.Turn
	// Stale version, a non-member, then the approval by a member of the agent's team.
	if err := json.Unmarshal(f.post(draft+"approve", "sale", `{"expected_turn_version":`+strconv.FormatInt(pending.Version+3, 10)+`,"client_message_id":"`+uuid.NewString()+`"}`, 409, nil), &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict.Code != types.TurnVersionConflictCode || conflict.Data.ID != start.Turn.ID || !conflict.Data.ReviewPending {
		t.Fatalf("approve conflict: %+v", conflict)
	}
	f.post(draft+"approve", "stranger", `{"expected_turn_version":`+strconv.FormatInt(pending.Version, 10)+`,"client_message_id":"`+uuid.NewString()+`"}`, 403, nil)
	key := uuid.NewString()
	approve := `{"expected_turn_version":` + strconv.FormatInt(pending.Version, 10) + `,"client_message_id":"` + key + `"}`
	var approval dto.DraftApproval
	f.post(draft+"approve", "sale", approve, 200, &approval)
	if approval.Message.Body != "Bạn cần gì ạ?" || approval.Message.Direction != "outbound" || approval.Message.ThreadSeq != 2 || approval.Message.ThreadID != message.ThreadID {
		t.Fatalf("approve message: %+v", approval.Message)
	}
	got := approval.Conversation
	if got.Thread.ID != message.ThreadID || got.Thread.State != types.ThreadMember || got.Turn == nil || got.Turn.ID == start.Turn.ID ||
		got.Turn.HandlerKind != types.HandlerMember || got.Turn.HandlerMemberID == nil || *got.Turn.HandlerMemberID != "sale" || got.Turn.Lifecycle != "open" {
		t.Fatalf("approving the bot's draft takes the conversation over: %+v", got)
	}
	// A retry with the same client_message_id replays the sent message.
	var replay dto.DraftApproval
	f.post(draft+"approve", "sale", approve, 200, &replay)
	if replay.Message.ID != approval.Message.ID || replay.Conversation.Turn == nil || replay.Conversation.Turn.ID != got.Turn.ID {
		t.Fatalf("approve replay: %+v", replay)
	}
	// The sent draft is not pending any more: rejecting it at its (closed) session's current version is a conflict.
	var sessions dto.MessagingSessionPage
	if err := json.Unmarshal(envelopeData(t, f.call("GET", "/conversations/"+message.ThreadID+"/sessions", "sale", "", 200)), &sessions); err != nil {
		t.Fatal(err)
	}
	for _, session := range sessions.Items {
		if session.Turn.ID == start.Turn.ID {
			if session.Turn.CloseCause != types.TurnCloseTakenOver || session.Turn.ReviewPending {
				t.Fatalf("the bot's session closes when the draft is approved: %+v", session.Turn)
			}
			requireConflict(t, f.post(draft+"reject", "sale", turnVersion(session.Turn.Version), 409, nil))
		}
	}

	// Reject: a new conversation's draft is dropped and nothing is sent.
	other := f.customer("customer-2", "Alo")
	second := f.detail(other.ThreadID).Conversation
	result, err = f.commands.BotSend(ctx, f.tenant, f.botAgent, second.Turn.ID, types.BotSendInput{ExpectedVersion: second.Turn.Version, RequestID: uuid.NewString(),
		Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ?"})
	if err != nil || result.Status != types.ProposalPending {
		t.Fatalf("second draft: %+v %v", result, err)
	}
	f.post("/drafts/"+result.DraftMessageID+"/reject", "stranger", turnVersion(result.Turn.Version), 403, nil)
	var rejected dto.MessagingTurn
	f.post("/drafts/"+result.DraftMessageID+"/reject", "sale", turnVersion(result.Turn.Version), 200, &rejected)
	if rejected.ID != second.Turn.ID || rejected.ReviewPending || rejected.HandlerKind != types.HandlerBot || rejected.Lifecycle != "open" {
		t.Fatalf("reject keeps the bot's session: %+v", rejected)
	}
	if messages := f.detail(other.ThreadID).Messages; len(messages) != 1 {
		t.Fatalf("a rejected draft sends nothing: %+v", messages)
	}

	// ask-bot on a team agent's conversation: the conversation has no bot to ask.
	f.useDesk()
	desk := f.customer("customer-3", "Hi")
	var claimed dto.MessagingConversation
	f.post("/conversations/"+desk.ThreadID+"/actions/claim", "sale", threadVersion(f.detail(desk.ThreadID).Conversation.Thread.Version), 200, &claimed)
	requireConflict(t, f.post("/turns/"+claimed.Turn.ID+"/actions/ask-bot", "sale", turnVersion(1), 409, nil))
}
