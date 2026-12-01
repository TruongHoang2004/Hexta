package messaging

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/google/uuid"
)

func message() MessageReceived {
	now := time.Now().UTC().Truncate(time.Second)
	return MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: "tenant", OccurredAt: now}, Platform: events.PlatformFacebook, ConnectionID: uuid.NewString(), ConnectionVersion: 1, AccountID: "page", ConversationKey: "psid", MessageID: "m1", SourceIdentity: "message:m1", Sender: "psid", Recipient: "page", Direction: DirectionInbound, Text: "hello", SourceAt: now, Acquisition: "webhook", Purpose: "live"}
}

func TestMessageReceivedRoundTripsFlatJSON(t *testing.T) {
	e := message()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	for _, field := range []string{"event_id", "tenant_id", "occurred_at", "connection_id", "external_conversation_key", "text"} {
		if _, ok := raw[field]; !ok {
			t.Fatal("missing flat field", field)
		}
	}
	for _, field := range []string{"event_type", "schema_version", "attachments", "data"} {
		if _, ok := raw[field]; ok {
			t.Fatal("unexpected field", field)
		}
	}
	var got MessageReceived
	if err = json.Unmarshal(b, &got); err != nil || got.Validate() != nil || got.Identity() != e.Identity() || got.Key() != e.Key() {
		t.Fatal("round trip", err)
	}
}

func TestMessageReceivedKeysPerConnectionConversation(t *testing.T) {
	a, b := message(), message()
	b.ConnectionID = a.ConnectionID
	if a.Key() != b.Key() {
		t.Fatal("same conversation must share a partition key")
	}
	b.ConnectionID = uuid.NewString()
	if a.Key() == b.Key() || a.Identity() == b.Identity() {
		t.Fatal("two connections of one tenant must stay independent")
	}
}

func TestMessageReceivedValidate(t *testing.T) {
	media := message()
	media.Text, media.UnsupportedMedia = "", []string{"image", "sticker"}
	echo := message()
	echo.Direction = DirectionOutbound
	for name, e := range map[string]MessageReceived{"text": message(), "media": media, "echo": echo} {
		if err := e.Validate(); err != nil {
			t.Error(name, err)
		}
	}
	cases := map[string]func(*MessageReceived){
		"meta":             func(e *MessageReceived) { e.EventID = "" },
		"platform":         func(e *MessageReceived) { e.Platform = "fixture" },
		"connection":       func(e *MessageReceived) { e.ConnectionID = "x" },
		"version":          func(e *MessageReceived) { e.ConnectionVersion = 0 },
		"source":           func(e *MessageReceived) { e.SourceIdentity = "" },
		"direction":        func(e *MessageReceived) { e.Direction = "sideways" },
		"acquisition":      func(e *MessageReceived) { e.Acquisition = "push" },
		"purpose":          func(e *MessageReceived) { e.Purpose = "test" },
		"empty":            func(e *MessageReceived) { e.Text = "" },
		"too long":         func(e *MessageReceived) { e.Text = strings.Repeat("a", MaxTextRunes+1) },
		"text with media":  func(e *MessageReceived) { e.UnsupportedMedia = []string{"image"} },
		"unknown media":    func(e *MessageReceived) { e.Text, e.UnsupportedMedia = "", []string{"template"} },
		"too much media":   func(e *MessageReceived) { e.Text, e.UnsupportedMedia = "", make([]string, MaxUnsupportedMedia+1) },
		"invalid encoding": func(e *MessageReceived) { e.Text = "\xff" },
		"name encoding":    func(e *MessageReceived) { e.SenderName = "An\xff" },
		"name too long":    func(e *MessageReceived) { e.SenderName = strings.Repeat("ắ", MaxSenderNameRunes+1) },
		"name control":     func(e *MessageReceived) { e.SenderName = "An\nB" },
		"name format char": func(e *MessageReceived) { e.SenderName = "An‮B" },
		"name padded":      func(e *MessageReceived) { e.SenderName = " An" },
		"name on media":    func(e *MessageReceived) { e.Text, e.UnsupportedMedia, e.SenderName = "", []string{"image"}, "\x00" },
	}
	for name, mutate := range cases {
		e := message()
		mutate(&e)
		if e.Validate() == nil {
			t.Error(name)
		}
	}
}

func TestMessageReceivedSenderNameIsOptionalAndAdditive(t *testing.T) {
	// An event written before the field existed carries no sender_name and stays valid.
	legacy := message()
	b, _ := json.Marshal(legacy)
	if strings.Contains(string(b), "sender_name") {
		t.Fatal("empty sender name must be omitted from the wire")
	}
	var got MessageReceived
	if json.Unmarshal(b, &got) != nil || got.Validate() != nil || got.SenderName != "" {
		t.Fatal("legacy event")
	}
	named := message()
	named.SenderName = "Nguyễn Văn A"
	b, _ = json.Marshal(named)
	if json.Unmarshal(b, &got) != nil || got.Validate() != nil || got.SenderName != "Nguyễn Văn A" || got.Identity() != named.Identity() {
		t.Fatal("named event round trip")
	}
}

func TestSanitizeSenderName(t *testing.T) {
	for in, want := range map[string]string{
		"":                     "",
		"   ":                  "",
		"  Nguyễn   Văn\tA \n": "Nguyễn Văn A",
		"An\x00\x1b[31mB":      "An[31mB",
		"Bad\xffUTF":           "BadUTF",
		"Zero​Width‮!":         "ZeroWidth!",
	} {
		if got := SanitizeSenderName(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	long := SanitizeSenderName(strings.Repeat("ắ", 150))
	if n := len([]rune(long)); n != MaxSenderNameRunes {
		t.Fatal("not truncated", n)
	}
	// Truncation never leaves a trailing space.
	spaced := SanitizeSenderName(strings.Repeat("a", MaxSenderNameRunes-1) + " bcd")
	if strings.HasSuffix(spaced, " ") || len([]rune(spaced)) != MaxSenderNameRunes-1 {
		t.Fatalf("trailing space %q", spaced)
	}
	for _, in := range []string{"  Nguyễn   Văn\tA \n", "An\x00B", strings.Repeat("ắ ", 120), "‮​"} {
		e := message()
		e.SenderName = SanitizeSenderName(in)
		if e.Validate() != nil {
			t.Errorf("sanitized %q invalid", in)
		}
	}
}

func TestMessageReceivedMediaIsOptionalAndAdditive(t *testing.T) {
	legacy := message()
	legacy.Text, legacy.UnsupportedMedia = "", []string{"image", "sticker"}
	b, _ := json.Marshal(legacy)
	if strings.Contains(string(b), `"media"`) || strings.Contains(string(b), "sender_avatar_media_id") {
		t.Fatal("absent media fields must be omitted from the wire")
	}
	withMedia := legacy
	withMedia.Media = []MediaItem{{MediaID: uuid.NewString(), Kind: "image"}}
	withMedia.SenderAvatarMediaID = uuid.NewString()
	b, _ = json.Marshal(withMedia)
	var got MessageReceived
	if json.Unmarshal(b, &got) != nil || got.Validate() != nil || len(got.Media) != 1 || got.Media[0] != withMedia.Media[0] || got.SenderAvatarMediaID != withMedia.SenderAvatarMediaID {
		t.Fatal("media round trip")
	}
	// An older consumer reading only unsupported_media_kinds still sees every placeholder kind.
	if len(got.UnsupportedMedia) != 2 || got.Identity() != legacy.Identity() {
		t.Fatal("placeholders must stay and identity must not depend on media")
	}
	text := message()
	text.SenderAvatarMediaID = uuid.NewString()
	if text.Validate() != nil {
		t.Fatal("a text message may carry an avatar")
	}
}

func TestMessageReceivedRejectsInvalidMedia(t *testing.T) {
	id := uuid.NewString()
	cases := map[string]func(*MessageReceived){
		"media on text": func(e *MessageReceived) { e.Media = []MediaItem{{MediaID: id, Kind: "image"}} },
		"more than kinds": func(e *MessageReceived) {
			e.Media = []MediaItem{{MediaID: id, Kind: "image"}, {MediaID: uuid.NewString(), Kind: "file"}}
		},
		"bad id":           func(e *MessageReceived) { e.Media = []MediaItem{{MediaID: "x", Kind: "image"}} },
		"placeholder kind": func(e *MessageReceived) { e.Media = []MediaItem{{MediaID: id, Kind: "sticker"}} },
		"avatar kind":      func(e *MessageReceived) { e.Media = []MediaItem{{MediaID: id, Kind: "avatar"}} },
		"bad avatar":       func(e *MessageReceived) { e.SenderAvatarMediaID = "avatar" },
	}
	for name, mutate := range cases {
		e := message()
		if name != "media on text" {
			e.Text, e.UnsupportedMedia = "", []string{"image"}
		}
		mutate(&e)
		if e.Validate() == nil {
			t.Error(name)
		}
	}
	dup := message()
	dup.Text, dup.UnsupportedMedia = "", []string{"image", "image"}
	dup.Media = []MediaItem{{MediaID: id, Kind: "image"}, {MediaID: id, Kind: "image"}}
	if dup.Validate() == nil {
		t.Error("duplicate media id")
	}
}
