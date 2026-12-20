package facebook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

func TestBatchAndAuthentication(t *testing.T) {
	p := FacebookPlugin{}
	body := []byte(`{"object":"page","entry":[{"id":"p1","messaging":[{"sender":{"id":"u"},"recipient":{"id":"p1"},"timestamp":1700000000000,"message":{"mid":"m1","text":"hello","reply_to":{"mid":"old"}}},{"sender":7},{"sender":{"id":"p1"},"recipient":{"id":"u"},"timestamp":1700000000000,"message":{"mid":"m2","text":"echo","is_echo":true}}]},{"id":"p2","messaging":[{"sender":{"id":"v"},"recipient":{"id":"p2"},"timestamp":1700000000000,"message":{"mid":"m3","text":"other"}}]}]}`)
	secret := []byte("fixture-secret")
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if p.Verify(body, sig, secret) != nil {
		t.Fatal("valid signature")
	}
	if p.Verify(append(body, ' '), sig, secret) == nil || p.Verify(body, "", secret) == nil {
		t.Fatal("forged signature")
	}
	q := url.Values{"hub.mode": {"subscribe"}, "hub.verify_token": {"fixture"}, "hub.challenge": {"123"}}
	if got, err := p.Challenge(q, "fixture"); err != nil || got != "123" {
		t.Fatal("challenge")
	}
	if _, err := p.Challenge(q, "wrong"); err == nil {
		t.Fatal("token")
	}
	items, err := p.Parse(body, time.Now())
	if err != nil || len(items) != 4 {
		t.Fatal(err, len(items))
	}
	if items[0].Event.MessageID != "m1" || items[0].Event.ReplyTo != "old" || items[1].Reason != "malformed_item" || items[2].Event.Direction != messaging.DirectionOutbound || items[3].AccountID != "p2" {
		t.Fatal("batch mapping")
	}
}

func TestMediaBecomesPlaceholderWithoutBinaryReferences(t *testing.T) {
	body := []byte(`{"object":"page","entry":[{"id":"p1","messaging":[
{"sender":{"id":"u"},"recipient":{"id":"p1"},"timestamp":1700000000000,"message":{"mid":"m1","attachments":[{"type":"image","payload":{"url":"https://cdn.example/private.jpg"}}]}},
{"sender":{"id":"u"},"recipient":{"id":"p1"},"timestamp":1700000000000,"message":{"mid":"m2","sticker_id":369239263222822,"attachments":[{"type":"image","payload":{"url":"https://cdn.example/s.png","sticker_id":369239263222822}}]}},
{"sender":{"id":"u"},"recipient":{"id":"p1"},"timestamp":1700000000000,"message":{"mid":"m3","attachments":[{"type":"audio"},{"type":"file"}]}},
{"sender":{"id":"u"},"recipient":{"id":"p1"},"timestamp":1700000000000,"message":{"mid":"m4","attachments":[{"type":"template"}]}}]}]}`)
	items, err := FacebookPlugin{}.Parse(body, time.Now())
	if err != nil || len(items) != 4 {
		t.Fatal(err, len(items))
	}
	for i, want := range [][]string{{"image"}, {"sticker"}, {"audio", "file"}} {
		e := items[i].Event
		if items[i].Reason != "" || e.Direction != messaging.DirectionInbound || e.Text != "" || len(e.UnsupportedMedia) != len(want) {
			t.Fatal("media mapping", i, items[i].Reason, e.Direction)
		}
		for j, kind := range want {
			if e.UnsupportedMedia[j] != kind {
				t.Fatal("attachment kind", i, e.UnsupportedMedia[j])
			}
		}
	}
	if items[3].Reason != "unsupported_attachment" {
		t.Fatal("unknown attachment kind must stay quarantined")
	}
}

func TestParseCapturesRemoteMediaAlignedWithPlaceholders(t *testing.T) {
	msg := func(mid, attachments string) string {
		return `{"sender":{"id":"u"},"recipient":{"id":"p1"},"timestamp":1700000000000,"message":{"mid":"` + mid + `","attachments":` + attachments + `}}`
	}
	cases := []struct {
		name, attachments string
		kinds             []string
		media             []plugin.RemoteMedia
	}{
		{"image", `[{"type":"image","payload":{"url":"https://scontent.fbcdn.net/a.jpg"}}]`, []string{"image"},
			[]plugin.RemoteMedia{{Index: 0, Kind: "image", URL: "https://scontent.fbcdn.net/a.jpg"}}},
		{"sticker is an image", `[{"type":"image","payload":{"url":"https://scontent.fbcdn.net/s.png","sticker_id":1}}]`, []string{"sticker"},
			[]plugin.RemoteMedia{{Index: 0, Kind: "image", URL: "https://scontent.fbcdn.net/s.png"}}},
		{"audio is a file and order is kept", `[{"type":"video","payload":{"url":"https://video.fbcdn.net/v.mp4"}},{"type":"audio","payload":{"url":"https://cdn.fbsbx.com/a.mp4"}},{"type":"file","payload":{"url":"https://cdn.fbsbx.com/f.pdf"}}]`, []string{"video", "audio", "file"},
			[]plugin.RemoteMedia{{Index: 0, Kind: "video", URL: "https://video.fbcdn.net/v.mp4"}, {Index: 1, Kind: "file", URL: "https://cdn.fbsbx.com/a.mp4"}, {Index: 2, Kind: "file", URL: "https://cdn.fbsbx.com/f.pdf"}}},
		{"missing or non-https url keeps the placeholder only", `[{"type":"image"},{"type":"image","payload":{"url":"http://scontent.fbcdn.net/b.jpg"}},{"type":"file","payload":{"url":"https://cdn.fbsbx.com/f.pdf"}}]`, []string{"image", "image", "file"},
			[]plugin.RemoteMedia{{Index: 2, Kind: "file", URL: "https://cdn.fbsbx.com/f.pdf"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := []byte(`{"object":"page","entry":[{"id":"p1","messaging":[` + msg("m1", c.attachments) + `]}]}`)
			items, err := FacebookPlugin{}.Parse(body, time.Now())
			if err != nil || len(items) != 1 || items[0].Reason != "" {
				t.Fatal(err, items)
			}
			if !reflect.DeepEqual(items[0].Event.UnsupportedMedia, c.kinds) || !reflect.DeepEqual(items[0].Media, c.media) {
				t.Fatalf("kinds %v media %+v", items[0].Event.UnsupportedMedia, items[0].Media)
			}
		})
	}
	// Unsupported attachment types (template, fallback, location) are never registered.
	body := []byte(`{"object":"page","entry":[{"id":"p1","messaging":[` + msg("m2", `[{"type":"fallback","payload":{"url":"https://example.com/x"}}]`) + `]}]}`)
	items, err := FacebookPlugin{}.Parse(body, time.Now())
	if err != nil || len(items) != 1 || len(items[0].Media) != 0 {
		t.Fatal("unsupported attachment registered", err)
	}
}
