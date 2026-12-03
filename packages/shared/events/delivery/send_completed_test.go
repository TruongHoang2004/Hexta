package delivery

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/google/uuid"
)

func completed(status, category string) SendCompleted {
	return SendCompleted{Meta: events.NewMeta(uuid.NewString(), "", time.Now()), IntentID: uuid.NewString(), AttemptID: uuid.NewString(), ConnectionID: uuid.NewString(), Status: status, ErrorCategory: category}
}

func TestSendCompleted(t *testing.T) {
	ok := completed(StatusSent, "")
	b, _ := json.Marshal(ok)
	var got SendCompleted
	if json.Unmarshal(b, &got) != nil || got.Validate() != nil || got.Key() != ok.IntentID {
		t.Fatal("round trip")
	}
	for _, e := range []SendCompleted{completed(StatusFailed, ErrorBotBlocked), completed(StatusUnknown, ErrorTransport)} {
		if e.Validate() != nil {
			t.Fatal(e.Status)
		}
	}
	versioned := completed(StatusFailed, ErrorAuthExpired)
	versioned.ConnectionVersion = 3
	b, _ = json.Marshal(versioned)
	if !strings.Contains(string(b), `"connection_version":3`) || json.Unmarshal(b, &got) != nil || got.Validate() != nil || got.ConnectionVersion != 3 {
		t.Fatal("connection version round trip")
	}
	// Events from connectors that predate connection_version keep their wire shape and stay valid.
	b, _ = json.Marshal(completed(StatusFailed, ErrorAuthExpired))
	if strings.Contains(string(b), "connection_version") {
		t.Fatal("absent connection version must be omitted")
	}
	got = SendCompleted{}
	if json.Unmarshal(b, &got) != nil || got.Validate() != nil || got.ConnectionVersion != 0 {
		t.Fatal("old event without connection version")
	}
	long := completed(StatusFailed, ErrorTransport)
	long.ErrorCode = strings.Repeat("e", 65)
	for name, e := range map[string]SendCompleted{
		"sent with error":     completed(StatusSent, ErrorTransport),
		"failed without why":  completed(StatusFailed, ""),
		"unknown status":      completed("queued", ""),
		"long error code":     long,
		"non uuid connection": func() SendCompleted { c := completed(StatusSent, ""); c.ConnectionID = "x"; return c }(),
		"negative version":    func() SendCompleted { c := completed(StatusSent, ""); c.ConnectionVersion = -1; return c }(),
	} {
		if e.Validate() == nil {
			t.Error(name)
		}
	}
}
