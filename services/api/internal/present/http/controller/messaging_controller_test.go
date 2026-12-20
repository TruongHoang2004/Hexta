package controller

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// The conversation read and simulator flow (EPIC-013 R4): a team agent's conversation waits, a member claims it and
// replies, closes it with an outcome, and the session list shows the member's session by its range of message numbers;
// the customer's message that arrived while the conversation waited belongs to no session.
func TestMessagingHTTPFlowAndValidation(t *testing.T) {
	f := newConversationHTTP(t)
	f.useDesk()
	get := func(path, actor string, status int, into any) {
		t.Helper()
		body := f.call("GET", path, actor, "", status)
		if strings.Contains(string(body), "request_hash") || strings.Contains(string(body), "request_key") {
			t.Fatal("internal request metadata exposed")
		}
		if into != nil {
			if err := json.Unmarshal(envelopeData(t, body), into); err != nil {
				t.Fatal(err)
			}
		}
	}
	get("/conversations", "", 401, nil)
	for _, query := range []string{"limit=101", "cursor=bad", "filter=other", "filter=handoff", "filter=staff", "agent_id=x", "sort=oldest"} {
		get("/conversations?"+query, "sale", 400, nil)
	}
	for _, filter := range []string{"all", "mine", "waiting", "bot", "review"} {
		get("/conversations?filter="+filter+"&agent_id="+f.deskAgent, "sale", 200, nil)
	}
	get("/conversations/not-a-uuid/messages", "sale", 400, nil)
	f.post("/simulator/messages", "sale", "{", 400, nil)
	f.post("/simulator/messages", "sale", `{"body":"Hello"}`, 400, nil)
	f.post("/simulator/messages", "sale", `{"external_key":"a","display_name":"A","body":"`+strings.Repeat("a", 33000)+`","request_key":"`+uuid.NewString()+`"}`, 400, nil)

	key := uuid.NewString()
	input := `{"external_key":"customer-1","display_name":"Customer","body":"Hello","request_key":"` + key + `"}`
	var message, replay dto.MessagingMessage
	f.post("/simulator/messages", "sale", input, 200, &message)
	f.post("/simulator/messages", "sale", input, 200, &replay)
	if replay.ID != message.ID || message.ThreadSeq != 1 || strings.Contains(string(f.call("GET", "/conversations/"+message.ThreadID+"/messages", "sale", "", 200)), `"turn_id"`) {
		t.Fatalf("simulated inbound: %+v %+v", message, replay)
	}
	var detail dto.MessagingDetail
	get("/conversations/"+message.ThreadID+"/messages", "sale", 200, &detail)
	if detail.Conversation.Source != "simulator" || len(detail.Messages) != 1 || detail.Conversation.Turn != nil || detail.Conversation.Thread.State != types.ThreadWaiting ||
		detail.Conversation.Thread.AgentID != f.deskAgent || detail.Proposals == nil {
		t.Fatalf("bad detail contract: %+v", detail)
	}

	var claimed dto.MessagingConversation
	f.post("/conversations/"+message.ThreadID+"/actions/claim", "sale", threadVersion(detail.Conversation.Thread.Version), 200, &claimed)
	turn := claimed.Turn
	send := func(version, revision int64) string {
		return `{"expected_version":` + strconv.FormatInt(version, 10) + `,"context_revision":` + strconv.FormatInt(revision, 10) + `,"body":"Reply","request_key":"` + uuid.NewString() + `"}`
	}
	// Only the member who handles the session replies; the owner does not send without taking the conversation.
	f.post("/turns/"+turn.ID+"/send-simulation", "owner", send(turn.Version, turn.ContextRevision), 403, nil)
	f.post("/turns/"+turn.ID+"/send-simulation", "sale", send(turn.Version+1, turn.ContextRevision), 409, nil)
	var reply dto.MessagingMessage
	f.post("/turns/"+turn.ID+"/send-simulation", "sale", send(turn.Version, turn.ContextRevision), 200, &reply)
	if reply.ThreadSeq != 2 || reply.Direction != "outbound" || reply.ActorID != "sale" {
		t.Fatalf("simulated reply: %+v", reply)
	}
	version := turn.Version + 1

	// Conversation sessions: manual close, outcome edit and the session list.
	closeBody := func(version int64, rest string) string {
		return `{"expected_version":` + strconv.FormatInt(version, 10) + rest + `}`
	}
	f.post("/turns/"+turn.ID+"/close", "owner", closeBody(version, ``), 400, nil)
	f.post("/turns/"+turn.ID+"/close", "owner", closeBody(version, `,"outcome":"sold"`), 400, nil)
	f.post("/turns/"+turn.ID+"/close", "owner", closeBody(version, `,"outcome":"other","note":"`+strings.Repeat("n", 1001)+`"`), 400, nil)
	f.post("/turns/"+turn.ID+"/close", "other", closeBody(version, `,"outcome":"consulted"`), 403, nil)
	var closed dto.MessagingTurn
	f.post("/turns/"+turn.ID+"/close", "owner", closeBody(version, `,"outcome":"consulted","note":"Sizes"`), 200, &closed)
	if closed.Lifecycle != "closed" || closed.CloseCause != types.TurnCloseManual || closed.Outcome != "consulted" || closed.Note != "Sizes" || closed.ClosedBy != "owner" ||
		closed.HandlerKind != types.HandlerMember || closed.HandlerMemberID == nil || *closed.HandlerMemberID != "sale" {
		t.Fatalf("bad session close contract: %+v", closed)
	}
	f.post("/turns/"+turn.ID+"/close", "owner", closeBody(closed.Version, `,"outcome":"consulted"`), 409, nil)
	if state := f.detail(message.ThreadID).Conversation.Thread.State; state != types.ThreadIdle {
		t.Fatalf("a closed conversation is idle, got %s", state)
	}
	// The note bound applies after trimming, like the service: 1000 runes with surrounding spaces are accepted.
	note := strings.Repeat("ư", 1000)
	f.post("/turns/"+turn.ID+"/outcome", "other", closeBody(closed.Version, `,"outcome":"order_placed"`), 403, nil)
	var edited dto.MessagingTurn
	f.post("/turns/"+turn.ID+"/outcome", "sale", closeBody(closed.Version, `,"outcome":"order_placed","note":"  `+note+`  "`), 200, &edited)
	if edited.Note != note || edited.Lifecycle != "closed" {
		t.Fatal("the stored note must be trimmed and the session stays closed")
	}
	f.post("/turns/"+turn.ID+"/outcome", "sale", closeBody(edited.Version, `,"outcome":"order_placed","note":"  `+note+`x  "`), 400, nil)

	get("/conversations/not-a-uuid/sessions", "sale", 400, nil)
	get("/conversations/"+message.ThreadID+"/sessions?limit=0", "sale", 400, nil)
	get("/conversations/"+uuid.NewString()+"/sessions", "sale", 404, nil)
	var sessions dto.MessagingSessionPage
	get("/conversations/"+message.ThreadID+"/sessions", "sale", 200, &sessions)
	if len(sessions.Items) != 1 {
		t.Fatalf("one session: %+v", sessions.Items)
	}
	session := sessions.Items[0]
	// The customer's first message arrived while the conversation waited: the session's range starts at the reply.
	if session.Turn.Outcome != "order_placed" || session.Turn.HandlerKind != types.HandlerMember || session.FirstSeq != 2 || session.LastSeq == nil ||
		*session.LastSeq != 2 || session.MessageCount != 1 || session.FirstMessageID != reply.ID || session.Orders == nil || session.OpenedAt.IsZero() {
		t.Fatalf("bad session list contract: %+v", session)
	}

	// The customer's next message starts the same conversation again: a team agent's conversation waits (D12).
	next := f.customer("customer-1", "Again")
	again := f.detail(next.ThreadID).Conversation
	if next.ThreadID != message.ThreadID || next.ThreadSeq != 3 || again.Thread.State != types.ThreadWaiting || again.Thread.LastSeq != 3 ||
		again.Turn == nil || again.Turn.ID != turn.ID || again.Turn.Lifecycle != "closed" {
		t.Fatalf("the next message after close: %+v %+v", next, again)
	}

	// The list reads the conversation read model (projected asynchronously; rebuilt here) and filters by agent and
	// state.
	if err := repository.NewMessagingRepository(f.db).ConversationViews().Rebuild(context.Background(), f.tenant); err != nil {
		t.Fatal(err)
	}
	list := func(query string) dto.MessagingPage {
		t.Helper()
		var page dto.MessagingPage
		get("/conversations?"+query, "sale", 200, &page)
		return page
	}
	if page := list("filter=waiting&agent_id=" + f.deskAgent); len(page.Items) != 1 || page.Items[0].Thread.ID != message.ThreadID || page.Items[0].Thread.AgentID != f.deskAgent {
		t.Fatalf("waiting conversations of the Desk agent: %+v", page.Items)
	}
	for _, query := range []string{"agent_id=" + f.botAgent, "filter=mine", "filter=bot", "filter=review"} {
		if page := list(query); len(page.Items) != 0 {
			t.Fatalf("%s lists %+v", query, page.Items)
		}
	}
	var summary dto.MessagingSummary
	get("/conversations/summary", "sale", 200, &summary)
	if summary.WaitingStaffCount != 1 || summary.ReviewPendingCount != 0 {
		t.Fatalf("summary: %+v", summary)
	}
}
