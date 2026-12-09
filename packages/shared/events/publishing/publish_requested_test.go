package publishing

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/google/uuid"
)

func requested() PublishRequested {
	id := uuid.NewString()
	return PublishRequested{Meta: events.NewMeta(id, id, time.Now()), PostID: id, AttemptID: id, ChannelID: id,
		Platform: events.PlatformFacebook, AccountID: "1", Format: FormatText, Text: "hello", ExpiresAt: time.Now()}
}

func TestPublishRequested(t *testing.T) {
	e := requested()
	body, _ := json.Marshal(e)
	if err := e.Validate(); err != nil || e.Key() != e.ChannelID || strings.Contains(string(body), "token") {
		t.Fatal("valid request", err)
	}
	link := requested()
	link.Format, link.Text, link.LinkURL = FormatLink, "", "https://example.com"
	if err := link.Validate(); err != nil {
		t.Fatal("link without text", err)
	}
	for name, change := range map[string]func(*PublishRequested){
		"empty text":     func(e *PublishRequested) { e.Text = " " },
		"text with link": func(e *PublishRequested) { e.LinkURL = "https://example.com" },
		"bad link":       func(e *PublishRequested) { e.Format, e.LinkURL = FormatLink, "file:///etc/passwd" },
		"format":         func(e *PublishRequested) { e.Format = "reel" },
		"platform":       func(e *PublishRequested) { e.Platform = "x" },
		"channel":        func(e *PublishRequested) { e.ChannelID = "page" },
		"correlation":    func(e *PublishRequested) { e.CorrelationID = "" },
		"expiry":         func(e *PublishRequested) { e.ExpiresAt = time.Time{} },
		"too long":       func(e *PublishRequested) { e.Text = strings.Repeat("a", MaxTextRunes+1) },
	} {
		bad := requested()
		change(&bad)
		if bad.Validate() == nil {
			t.Error(name)
		}
	}
}
