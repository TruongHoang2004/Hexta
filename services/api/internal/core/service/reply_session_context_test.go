package service

import (
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

func sessionMessage(id, direction, delivery, body string) types.MessagingMessage {
	return types.MessagingMessage{ID: id, Direction: direction, DeliveryStatus: delivery, Body: body}
}

func TestSessionHistorySendsTheWholeSessionWithIDs(t *testing.T) {
	var previous []types.MessagingMessage
	for i := 0; i < 60; i++ {
		direction, delivery := "inbound", "received"
		if i%2 == 1 {
			direction, delivery = "outbound", "sent"
		}
		previous = append(previous, sessionMessage("m"+string(rune('A'+i%26))+strings.Repeat("x", i/26), direction, delivery, "tin nhắn "+string(rune('a'+i%26))))
	}
	history := sessionHistory(previous)
	if len(history) != 60 {
		t.Fatalf("whole session: got %d items, want 60 (the former cap was 20)", len(history))
	}
	if history[0].ID != previous[0].ID || history[59].ID != previous[59].ID || history[0].Role != "user" || history[1].Role != "assistant" {
		t.Fatalf("order, ids and roles: %+v ... %+v", history[0], history[59])
	}
}

func TestSessionHistorySkipsUndeliveredAndEmptyMessages(t *testing.T) {
	history := sessionHistory([]types.MessagingMessage{
		sessionMessage("1", "inbound", "received", "Áo này giá bao nhiêu?"),
		sessionMessage("2", "outbound", "failed", "Dạ 250.000đ ạ"),
		sessionMessage("3", "outbound", "unknown", "Dạ 250.000đ ạ"),
		sessionMessage("4", "inbound", "received", "   "),
		sessionMessage("5", "inbound", "received", "Còn size M không?"),
	})
	ids := []string{}
	for _, h := range history {
		ids = append(ids, h.ID)
	}
	// A failed send never reached the customer; an unknown one may have, so it stays.
	if strings.Join(ids, ",") != "1,3,5" {
		t.Fatalf("history ids %v", ids)
	}
}

func TestSessionHistoryKeepsTheNewestWithinTheCharacterBudget(t *testing.T) {
	long := strings.Repeat("á", replyTextLimit+500)
	var previous []types.MessagingMessage
	for i := 0; i < replySessionChars/replyTextLimit+10; i++ {
		previous = append(previous, sessionMessage(string(rune('a'+i%26))+strings.Repeat("z", i/26), "inbound", "received", long))
	}
	history := sessionHistory(previous)
	total := 0
	for _, h := range history {
		if n := len([]rune(h.Text)); n > replyTextLimit {
			t.Fatalf("item over the text limit: %d", n)
		}
		total += len([]rune(h.Text))
	}
	if total > replySessionChars || len(history) != replySessionChars/replyTextLimit {
		t.Fatalf("budget: %d chars in %d items", total, len(history))
	}
	if history[len(history)-1].ID != previous[len(previous)-1].ID {
		t.Fatal("the newest message must be kept")
	}
}

func TestAIPollDelayStartsFastAndBacksOff(t *testing.T) {
	want := []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 2 * time.Second}
	var total time.Duration
	for attempts := 1; attempts <= len(want); attempts++ {
		if got := aiPollDelay(attempts); got != want[attempts-1] {
			t.Fatalf("attempt %d: %v, want %v", attempts, got, want[attempts-1])
		}
	}
	for attempts := 1; attempts < replyAIMaxAttempts; attempts++ {
		total += aiPollDelay(attempts)
	}
	// Polling must outlast the AI service's 65 s execution budget and stay near the former ~80 s.
	if total < 70*time.Second || total > 85*time.Second {
		t.Fatalf("polling window %v", total)
	}
}
