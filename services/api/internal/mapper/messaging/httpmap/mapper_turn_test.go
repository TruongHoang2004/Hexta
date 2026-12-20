package httpmap

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// The session inside a conversation carries its handler, open time and range (EPIC-013 R4): last_seq is null while
// the session is open, so the client can tell an open range from an empty closed one.
func TestTurnCarriesHandlerAndRange(t *testing.T) {
	opened := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	open := Turn(types.MessagingTurn{ID: "t1", Lifecycle: types.TurnOpen, HandlerKind: types.HandlerMember, HandlerMemberID: "sale", FirstSeq: 3, OpenedAt: opened})
	data, _ := json.Marshal(open)
	for _, want := range []string{`"first_seq":3`, `"last_seq":null`, `"opened_at":"2026-12-21T09:00:00Z"`, `"handler_member_id":"sale"`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("open session JSON %s lacks %s", data, want)
		}
	}
	last := int64(2)
	empty := Turn(types.MessagingTurn{ID: "t2", Lifecycle: types.TurnClosed, HandlerKind: types.HandlerBot, FirstSeq: 3, LastSeq: &last, OpenedAt: opened,
		CloseCause: types.TurnCloseHandedOff, HandoffReason: "ai_error"})
	if empty.LastSeq == nil || *empty.LastSeq != 2 || empty.HandlerMemberID != nil || empty.HandoffReason != "ai_error" {
		t.Fatalf("closed empty bot session: %+v", empty)
	}
}
