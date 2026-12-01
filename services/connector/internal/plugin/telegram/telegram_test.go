package telegram

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

func TestParsePrivateTextAndMedia(t *testing.T) {
	now := time.Now().UTC()
	items, err := TelegramPlugin{}.Parse([]byte(`{"update_id":10,"message":{"message_id":7,"date":1700000000,"from":{"id":42,"is_bot":false},"chat":{"id":42,"type":"private"},"text":"Xin chào","reply_to_message":{"message_id":5}}}`), now)
	if err != nil || len(items) != 1 || items[0].Reason != "" {
		t.Fatal("private text", err, items)
	}
	e := items[0].Event
	if e.Platform != "telegram" || len(e.UnsupportedMedia) != 0 || e.Text != "Xin chào" || e.ConversationKey != "42" || e.Sender != "42" || e.MessageID != "7" || e.SourceIdentity != "message:42:7" || e.ReplyTo != "5" || e.Direction != "inbound" || !e.SourceAt.Equal(time.Unix(1700000000, 0)) {
		t.Fatal("text mapping", e)
	}
	for body, kind := range map[string]string{
		`"photo":[{"file_id":"f"}],"caption":"look"`: "image",
		`"voice":{"file_id":"f"}`:                    "audio",
		`"audio":{"file_id":"f"}`:                    "audio",
		`"video":{"file_id":"f"}`:                    "video",
		`"document":{"file_id":"f"}`:                 "file",
		`"sticker":{"file_id":"f"}`:                  "sticker",
	} {
		items, err := TelegramPlugin{}.Parse([]byte(`{"update_id":11,"message":{"message_id":8,"date":1700000000,"from":{"id":42},"chat":{"id":42,"type":"private"},`+body+`}}`), now)
		if err != nil || len(items) != 1 || items[0].Reason != "" {
			t.Fatal("media", body, err, items)
		}
		e := items[0].Event
		if e.Text != "" || len(e.UnsupportedMedia) != 1 || e.UnsupportedMedia[0] != kind || !messaging.MediaKinds[kind] {
			t.Fatal("media mapping", body, e)
		}
	}
	items, _ = TelegramPlugin{}.Parse([]byte(`{"update_id":12,"message":{"message_id":9,"date":1700000000,"from":{"id":42},"chat":{"id":42,"type":"private"},"location":{"latitude":1,"longitude":2}}}`), now)
	if len(items) != 1 || items[0].Reason != "unsupported_event" {
		t.Fatal("unsupported private content must be quarantined", items)
	}
}

func TestParseSenderName(t *testing.T) {
	for from, want := range map[string]string{
		`{"id":42,"first_name":"Nguyễn","last_name":"Văn A","username":"vana"}`: "Nguyễn Văn A",
		`{"id":42,"first_name":" An\u0000 ","username":"an"}`:                   "An",
		`{"id":42,"last_name":"Trần"}`:                                          "Trần",
		`{"id":42,"username":"vana"}`:                                           "@vana",
		`{"id":42}`:                                                             "",
	} {
		items, err := TelegramPlugin{}.Parse([]byte(`{"update_id":10,"message":{"message_id":7,"date":1700000000,"from":`+from+`,"chat":{"id":42,"type":"private"},"text":"hi"}}`), time.Now())
		if err != nil || len(items) != 1 || items[0].Reason != "" || items[0].Event.SenderName != want {
			t.Fatalf("%s: got %+v", from, items)
		}
	}
	long := `{"id":42,"first_name":"` + strings.Repeat("ắ", 80) + `","last_name":"` + strings.Repeat("b", 80) + `"}`
	items, _ := TelegramPlugin{}.Parse([]byte(`{"update_id":10,"message":{"message_id":7,"date":1700000000,"from":`+long+`,"chat":{"id":42,"type":"private"},"text":"hi"}}`), time.Now())
	if len([]rune(items[0].Event.SenderName)) > messaging.MaxSenderNameRunes {
		t.Fatal("name not truncated")
	}
}

func TestParseDropsGroupsChannelsAndNonMessages(t *testing.T) {
	for _, body := range []string{
		`{"update_id":1,"message":{"message_id":1,"date":1700000000,"from":{"id":1},"chat":{"id":-100,"type":"group"},"text":"hi"}}`,
		`{"update_id":2,"message":{"message_id":1,"date":1700000000,"from":{"id":1},"chat":{"id":-100,"type":"supergroup"},"text":"hi"}}`,
		`{"update_id":3,"message":{"message_id":1,"date":1700000000,"chat":{"id":-100,"type":"channel"},"text":"hi"}}`,
		`{"update_id":4,"channel_post":{"message_id":1,"date":1700000000,"chat":{"id":-100,"type":"channel"},"text":"hi"}}`,
		`{"update_id":5,"edited_message":{"message_id":1,"date":1700000000,"chat":{"id":1,"type":"private"},"text":"hi"}}`,
	} {
		items, err := TelegramPlugin{}.Parse([]byte(body), time.Now())
		if err != nil || len(items) != 0 {
			t.Fatal("must drop before outbox", body, items)
		}
	}
	for _, body := range []string{`not json`, `{"message":{}}`} {
		if _, err := (TelegramPlugin{}).Parse([]byte(body), time.Now()); err == nil {
			t.Fatal("accepted invalid update", body)
		}
	}
}

func TestVerifySecretHeader(t *testing.T) {
	p := TelegramPlugin{}
	if p.Verify(nil, "secret-value", []byte("secret-value")) != nil {
		t.Fatal("rejected matching secret")
	}
	for _, header := range []string{"", "secret-valuX", "secret-value-longer"} {
		if p.Verify(nil, header, []byte("secret-value")) == nil {
			t.Fatal("accepted wrong secret", header)
		}
	}
	if p.Verify(nil, "", nil) == nil {
		t.Fatal("accepted missing stored secret")
	}
}

func TestParseCapturesRemoteMedia(t *testing.T) {
	big := strconv.Itoa(plugin.MaxTelegramFileBytes + 1)
	cases := []struct {
		name, fields string
		kinds        []string
		media        []plugin.RemoteMedia
	}{
		{"largest photo size", `"photo":[{"file_id":"s","width":90,"height":90,"file_size":1000},{"file_id":"l","width":1280,"height":960,"file_size":90000},{"file_id":"m","width":320,"height":240,"file_size":9000}],"caption":"look"`,
			[]string{"image"}, []plugin.RemoteMedia{{Index: 0, Kind: "image", FileID: "l", FileSize: 90000}}},
		{"video", `"video":{"file_id":"v","file_size":5000,"file_name":"clip.mp4"}`,
			[]string{"video"}, []plugin.RemoteMedia{{Index: 0, Kind: "video", FileID: "v", FileSize: 5000, Filename: "clip.mp4"}}},
		{"video note", `"video_note":{"file_id":"n"}`, []string{"video"}, []plugin.RemoteMedia{{Index: 0, Kind: "video", FileID: "n"}}},
		{"voice is a file", `"voice":{"file_id":"o","file_size":10}`, []string{"audio"}, []plugin.RemoteMedia{{Index: 0, Kind: "file", FileID: "o", FileSize: 10}}},
		{"audio is a file", `"audio":{"file_id":"a","file_name":"song.mp3"}`, []string{"audio"}, []plugin.RemoteMedia{{Index: 0, Kind: "file", FileID: "a", Filename: "song.mp3"}}},
		{"document keeps its name", `"document":{"file_id":"d","file_size":77,"file_name":"  invoice.pdf "}`,
			[]string{"file"}, []plugin.RemoteMedia{{Index: 0, Kind: "file", FileID: "d", FileSize: 77, Filename: "invoice.pdf"}}},
		// Telegram sends the same file as animation and document; only the animation is registered, at its index.
		{"animation and its duplicate document", `"animation":{"file_id":"g"},"document":{"file_id":"g"}`,
			[]string{"video", "file"}, []plugin.RemoteMedia{{Index: 0, Kind: "video", FileID: "g"}}},
		{"sticker is never registered", `"sticker":{"file_id":"st"}`, []string{"sticker"}, nil},
		{"file over the getFile limit", `"document":{"file_id":"d","file_size":` + big + `}`, []string{"file"}, nil},
		{"photo next to document keeps order", `"photo":[{"file_id":"p","width":10,"height":10}],"document":{"file_id":"d"}`,
			[]string{"image", "file"}, []plugin.RemoteMedia{{Index: 0, Kind: "image", FileID: "p"}, {Index: 1, Kind: "file", FileID: "d"}}},
		{"oversized photo then document keeps index", `"photo":[{"file_id":"p","width":10,"height":10,"file_size":` + big + `}],"document":{"file_id":"d"}`,
			[]string{"image", "file"}, []plugin.RemoteMedia{{Index: 1, Kind: "file", FileID: "d"}}},
		{"malformed field", `"video":"oops"`, []string{"video"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			items, err := TelegramPlugin{}.Parse([]byte(`{"update_id":11,"message":{"message_id":8,"date":1700000000,"from":{"id":42},"chat":{"id":42,"type":"private"},`+c.fields+`}}`), time.Now())
			if err != nil || len(items) != 1 || items[0].Reason != "" {
				t.Fatal(err, items)
			}
			if !reflect.DeepEqual(items[0].Event.UnsupportedMedia, c.kinds) || !reflect.DeepEqual(items[0].Media, c.media) || items[0].Event.Text != "" {
				t.Fatalf("kinds %v media %+v", items[0].Event.UnsupportedMedia, items[0].Media)
			}
		})
	}
}

func TestFilenameHintBoundsBytes(t *testing.T) {
	name := filenameHint(strings.Repeat("ắ", 200))
	if len(name) > 255 || !strings.HasPrefix(strings.Repeat("ắ", 200), name) {
		t.Fatal("filename not bounded on a rune boundary", len(name))
	}
}
