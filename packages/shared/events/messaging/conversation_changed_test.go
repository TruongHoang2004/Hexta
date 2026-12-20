package messaging

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func botSnapshot() ConversationChanged {
	return ConversationChanged{ThreadID: "thread", AgentID: "agent", State: ThreadBot, ThreadVersion: 2, LastSeq: 3,
		Session: &ConversationSession{TurnID: "turn", Lifecycle: "open", HandlerKind: HandlerBot, TurnVersion: 1, LastActivityAt: time.Now()}}
}

func TestConversationChanged(t *testing.T) {
	e := botSnapshot()
	b, _ := json.Marshal(e)
	var got ConversationChanged
	if json.Unmarshal(b, &got) != nil || got.Validate() != nil || got.Key() != "thread" || got.Session == nil || got.Session.TurnID != "turn" {
		t.Fatal("round trip")
	}
	// The session lives under "session": there is no top-level turn id (EPIC-013 R4).
	if strings.Contains(strings.Replace(string(b), `"session":{"turn_id"`, "", 1), `"turn_id"`) {
		t.Fatal("top-level turn_id", string(b))
	}
	now := time.Now()
	for name, mutate := range map[string]func(*ConversationChanged){
		"thread":             func(e *ConversationChanged) { e.ThreadID = "" },
		"agent":              func(e *ConversationChanged) { e.AgentID = "" },
		"thread version":     func(e *ConversationChanged) { e.ThreadVersion = 0 },
		"state":              func(e *ConversationChanged) { e.State = "handoff" },
		"session turn":       func(e *ConversationChanged) { e.Session.TurnID = "" },
		"session version":    func(e *ConversationChanged) { e.Session.TurnVersion = 0 },
		"session lifecycle":  func(e *ConversationChanged) { e.Session.Lifecycle = "paused" },
		"handler kind":       func(e *ConversationChanged) { e.Session.HandlerKind = "person" },
		"bot with a member":  func(e *ConversationChanged) { e.Session.HandlerMemberID = "member" },
		"member without id":  func(e *ConversationChanged) { e.State, e.Session.HandlerKind = ThreadMember, HandlerMember },
		"bot without open":   func(e *ConversationChanged) { e.Session.Lifecycle = "closed" },
		"bot without a turn": func(e *ConversationChanged) { e.Session = nil },
		"idle with open":     func(e *ConversationChanged) { e.State = ThreadIdle },
		"waiting no since":   func(e *ConversationChanged) { e.State, e.Session, e.WaitingReason = ThreadWaiting, nil, "bot_off" },
		"waiting no reason":  func(e *ConversationChanged) { e.State, e.Session, e.WaitingSince = ThreadWaiting, nil, &now },
		"since when not waiting": func(e *ConversationChanged) {
			e.WaitingSince, e.WaitingReason = &now, "bot_off"
		},
	} {
		c := botSnapshot()
		mutate(&c)
		if c.Validate() == nil {
			t.Error(name)
		}
	}
}

// Every state pairs with the session it requires: waiting and idle have no open session, bot and member have one of
// that handler. A thread that only ever waited has no session at all and still projects.
func TestConversationChangedStates(t *testing.T) {
	now := time.Now()
	closed := &ConversationSession{TurnID: "turn", Lifecycle: "closed", HandlerKind: HandlerBot, TurnVersion: 4, ClosedAt: &now, CloseCause: "handed_off"}
	for name, e := range map[string]ConversationChanged{
		"waiting without a session": {ThreadID: "t", AgentID: "a", State: ThreadWaiting, ThreadVersion: 1, WaitingSince: &now, WaitingReason: "new_conversation"},
		"waiting after a handover":  {ThreadID: "t", AgentID: "a", State: ThreadWaiting, ThreadVersion: 3, WaitingSince: &now, WaitingReason: "customer_requested_staff", Session: closed},
		"idle after close":          {ThreadID: "t", AgentID: "a", State: ThreadIdle, ThreadVersion: 3, Session: closed},
		"member":                    {ThreadID: "t", AgentID: "a", State: ThreadMember, ThreadVersion: 2, Session: &ConversationSession{TurnID: "turn", Lifecycle: "open", HandlerKind: HandlerMember, HandlerMemberID: "user", TurnVersion: 1}},
	} {
		b, _ := json.Marshal(e)
		var got ConversationChanged
		if err := json.Unmarshal(b, &got); err != nil || got.Validate() != nil {
			t.Error(name, err, got.Validate())
		}
	}
}

// A snapshot written before EPIC-013 R4 names no agent and no state: it is recognized as legacy so consumers can
// ignore it, and it never validates.
func TestConversationChangedLegacyShape(t *testing.T) {
	var old ConversationChanged
	if err := json.Unmarshal([]byte(`{"thread_id":"thread","turn_id":"turn","turn_version":1,"review_pending":true}`), &old); err != nil {
		t.Fatal(err)
	}
	if !old.LegacyShape() || old.Validate() == nil {
		t.Fatal("an old snapshot must be legacy and invalid")
	}
	if botSnapshot().LegacyShape() {
		t.Fatal("a new snapshot is not legacy")
	}
}

// review_pending is optional on the session: absent decodes as false, and a set flag round-trips.
func TestConversationChangedReviewPending(t *testing.T) {
	e := botSnapshot()
	b, _ := json.Marshal(e)
	if strings.Contains(string(b), "review_pending") {
		t.Fatal("review_pending is omitted when false", string(b))
	}
	e.Session.ReviewPending = true
	b, _ = json.Marshal(e)
	var got ConversationChanged
	if json.Unmarshal(b, &got) != nil || got.Session == nil || !got.Session.ReviewPending {
		t.Fatal("review_pending must round-trip")
	}
}
