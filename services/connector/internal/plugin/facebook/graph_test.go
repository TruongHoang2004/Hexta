package facebook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		status, code, sub int
		category          string
		unknown           bool
	}{
		{400, 10, 2018278, delivery.ErrorWindow24h, false},
		{400, 2022, 0, delivery.ErrorWindow24h, false},
		{400, 190, 460, delivery.ErrorAuthExpired, false},
		{403, 200, 0, delivery.ErrorAuthExpired, false},
		{400, 613, 0, delivery.ErrorRateLimit, false},
		{400, 100, 2018001, delivery.ErrorInvalidRecipient, false},
		{500, 2, 0, delivery.ErrorTransport, true},
		{400, 100, 0, delivery.ErrorTransport, false},
	} {
		got := Classify(c.status, c.code, c.sub)
		if got.Category != c.category || got.Unknown != c.unknown {
			t.Fatal("classification", c, got)
		}
	}
}

func TestGraphKeepsSecretsOutOfErrorsAndURLs(t *testing.T) {
	var sawToken bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/oauth/access_token"):
			json.NewEncoder(w).Encode(map[string]string{"access_token": "user-token-" + r.URL.Query().Get("grant_type")})
		case strings.HasSuffix(r.URL.Path, "/me/accounts"):
			sawToken = r.Header.Get("Authorization") == "Bearer user-token-fb_exchange_token"
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "p1", "name": "Shop", "access_token": "page-token"}, {"id": "p2", "name": "No token"}}})
		case strings.HasSuffix(r.URL.Path, "/p1/messages"):
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(r.URL.RawQuery, "page-token") || !strings.Contains(string(body), `"id":"psid"`) {
				w.WriteHeader(400)
				return
			}
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"outside window page-token","code":10,"error_subcode":2018278}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	g := NewGraph(srv.URL, "v21.0", "app", []byte("app-secret-value"))
	pages, err := g.ExchangeCode(context.Background(), "code", "https://app.example/cb")
	if err != nil || !sawToken || len(pages) != 1 || pages[0].Token != "page-token" {
		t.Fatal("exchange", err, pages)
	}
	_, err = g.SendText(context.Background(), "p1", "page-token", "psid", "hi")
	if ge, ok := err.(*plugin.ProviderError); !ok || ge.Category != delivery.ErrorWindow24h || strings.Contains(err.Error(), "page-token") {
		t.Fatal("send classification", err)
	}
	g.BaseURL = "http://127.0.0.1:1"
	_, err = g.SendText(context.Background(), "p1", "page-token", "psid", "hi")
	if ge, ok := err.(*plugin.ProviderError); !ok || !ge.Unknown || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatal("network failure must be unknown and sanitized", err)
	}
}

func TestGraphSenderProfile(t *testing.T) {
	var path, query, auth string
	// Realistic Graph output for a Vietnamese profile: first_name is the given name, last_name the family name, and
	// name keeps the user's own order. Building "first last" would give "A Nguyễn".
	reply := `{"first_name":"A","last_name":"Nguyễn","name":" Nguyễn  Văn\u0000 A","profile_pic":"https://platform-lookaside.fbsbx.com/p?x=1","id":"psid-1"}`
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query, auth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	defer srv.Close()
	g := NewGraph(srv.URL, "v21.0", "app", []byte("app-secret-value"))
	p, err := g.SenderProfile(context.Background(), "page-token", "psid-1")
	if err != nil || p.Name != "Nguyễn Văn A" || p.PictureURL != "https://platform-lookaside.fbsbx.com/p?x=1" {
		t.Fatalf("profile %+v %v", p, err)
	}
	if path != "/v21.0/psid-1" || query != "fields=first_name,last_name,name,profile_pic" || auth != "Bearer page-token" {
		t.Fatal("request shape", path, query)
	}
	reply = `{"first_name":"Jane","last_name":"Doe","profile_pic":"http://insecure.example/p","id":"psid-1"}`
	if p, err = g.SenderProfile(context.Background(), "page-token", "psid-1"); err != nil || p.Name != "Jane Doe" || p.PictureURL != "" {
		t.Fatal("first/last fallback when name is absent; non-https picture dropped", p, err)
	}
	reply = `{"id":"psid-1"}`
	if p, err = g.SenderProfile(context.Background(), "page-token", "psid-1"); err != nil || p != (plugin.Profile{}) {
		t.Fatal("no profile", p, err)
	}
	status, reply = http.StatusBadRequest, `{"error":{"message":"bad page-token","code":100}}`
	_, err = g.SenderProfile(context.Background(), "page-token", "psid-1")
	if pe, ok := err.(*plugin.ProviderError); !ok || pe.Status != http.StatusBadRequest || strings.Contains(err.Error(), "page-token") {
		t.Fatal("error must be sanitized and carry the HTTP status", err)
	}
	if _, err = g.SenderProfile(context.Background(), "", "psid-1"); err == nil {
		t.Fatal("missing token accepted")
	}
}

func TestGraphSendMedia(t *testing.T) {
	const presigned = "https://r2.example/t/x/original.mp4?X-Amz-Signature=secret-signature"
	var path, auth string
	var body map[string]any
	status, reply := http.StatusOK, `{"recipient_id":"psid","message_id":"m_1"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		body = nil
		json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	defer srv.Close()
	g := NewGraph(srv.URL, "v21.0", "app", []byte("app-secret-value"))
	for _, kind := range []string{"image", "video", "file"} {
		id, err := g.SendMedia(context.Background(), "p1", "page-token", "psid", plugin.OutboundMedia{Kind: kind, URL: presigned, Filename: "a.mp4"})
		if err != nil || id != "m_1" || path != "/v21.0/p1/messages" || auth != "Bearer page-token" {
			t.Fatal("send media", kind, id, err, path)
		}
		want := map[string]any{"recipient": map[string]any{"id": "psid"}, "messaging_type": "RESPONSE", "message": map[string]any{"attachment": map[string]any{"type": kind, "payload": map[string]any{"url": presigned, "is_reusable": false}}}}
		got, _ := json.Marshal(body)
		exp, _ := json.Marshal(want)
		if string(got) != string(exp) {
			t.Fatalf("request body %s", got)
		}
	}
	status, reply = http.StatusBadRequest, `{"error":{"message":"outside window","code":10,"error_subcode":2018278}}`
	_, err := g.SendMedia(context.Background(), "p1", "page-token", "psid", plugin.OutboundMedia{Kind: "image", URL: presigned})
	if pe, ok := err.(*plugin.ProviderError); !ok || pe.Category != delivery.ErrorWindow24h || pe.Unknown || strings.Contains(err.Error(), "secret-signature") {
		t.Fatal("media send uses the Send API classification", err)
	}
	for _, sub := range []string{"2018047", "2018294"} {
		status, reply = http.StatusBadRequest, `{"error":{"message":"(#100) Upload attachment failure.","code":100,"error_subcode":`+sub+`}}`
		_, err = g.SendMedia(context.Background(), "p1", "page-token", "psid", plugin.OutboundMedia{Kind: "video", URL: presigned})
		if pe, ok := err.(*plugin.ProviderError); !ok || pe.Category != plugin.ErrorMediaRejected || pe.Unknown || pe.Status != http.StatusBadRequest || strings.Contains(err.Error(), "secret-signature") {
			t.Fatal("an attachment Meta could not fetch is media_rejected", sub, err)
		}
	}
	status, reply = http.StatusBadRequest, `{"error":{"message":"invalid parameter","code":100}}`
	if _, err = g.SendText(context.Background(), "p1", "page-token", "psid", "hi"); err.(*plugin.ProviderError).Category == plugin.ErrorMediaRejected {
		t.Fatal("text sends never classify as media_rejected", err)
	}
	status, reply = http.StatusInternalServerError, `{}`
	if _, err = g.SendMedia(context.Background(), "p1", "page-token", "psid", plugin.OutboundMedia{Kind: "file", URL: presigned}); err.(*plugin.ProviderError).Unknown != true {
		t.Fatal("5xx must be unknown", err)
	}
	path = ""
	_, err = g.SendMedia(context.Background(), "p1", "page-token", "psid", plugin.OutboundMedia{Kind: "audio", URL: presigned})
	if pe, ok := err.(*plugin.ProviderError); !ok || pe.Unknown || pe.Category != plugin.ErrorMediaUnavailable || path != "" {
		t.Fatal("an unsupported kind fails definitively without a request", err)
	}
	g.BaseURL = "http://127.0.0.1:1"
	_, err = g.SendMedia(context.Background(), "p1", "page-token", "psid", plugin.OutboundMedia{Kind: "image", URL: presigned})
	if pe, ok := err.(*plugin.ProviderError); !ok || !pe.Unknown || strings.Contains(err.Error(), "secret-signature") || strings.Contains(err.Error(), "page-token") {
		t.Fatal("network failure must be unknown and sanitized", err)
	}
}
