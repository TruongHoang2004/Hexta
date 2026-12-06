package testplatform

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

func TestNormalizeURL(t *testing.T) {
	strict, dev := Guard{}, Guard{AllowLoopback: true}
	for _, tc := range []struct {
		raw, want string
		g         Guard
	}{
		{"https://quiet-lake-1234.trycloudflare.com", "https://quiet-lake-1234.trycloudflare.com", strict},
		{"  HTTPS://Quiet-Lake.trycloudflare.com/ ", "https://quiet-lake.trycloudflare.com", strict},
		{"https://example.org:443", "https://example.org", strict},
		{"https://93.184.216.34", "https://93.184.216.34", strict},
		{"http://localhost:8090", "http://localhost:8090", dev},
		{"http://127.0.0.1:8090/", "http://127.0.0.1:8090", dev},
		{"https://[::1]:8443", "https://[::1]:8443", dev},
	} {
		got, err := tc.g.Normalize(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		raw string
		g   Guard
	}{
		{"", strict},
		{"http://example.org", strict},                  // https only
		{"ftp://example.org", strict},                   // https only
		{"https://example.org:8443", strict},            // default port only
		{"https://user:pw@example.org", strict},         // user info
		{"https://example.org/path", strict},            // origin only
		{"https://example.org/?q=1", strict},            // query
		{"https://example.org/#f", strict},              // fragment
		{"https://example.org.", strict},                // trailing dot
		{"https://localhost", strict},                   // loopback without the dev flag
		{"http://127.0.0.1:8090", strict},               // loopback without the dev flag
		{"https://[::1]", strict},                       // loopback without the dev flag
		{"https://10.0.0.5", strict},                    // private
		{"https://169.254.169.254", strict},             // metadata
		{"https://100.64.0.1", strict},                  // CGNAT
		{"https://[::ffff:10.0.0.1]", strict},           // IPv4-mapped private
		{"https://[fd00:ec2::254]", strict},             // AWS IPv6 metadata (ULA)
		{"http://10.0.0.5:8090", dev},                   // dev flag allows loopback only
		{"https://" + strings.Repeat("a", 600), strict}, // too long
		{"javascript:alert(1)", strict},                 // opaque
		{"https:///no-host", strict},                    // no host
	} {
		if got, err := tc.g.Normalize(tc.raw); err == nil {
			t.Errorf("Normalize(%q) = %q; want refused", tc.raw, got)
		}
	}
}

func TestBlockedAddresses(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "100.100.100.200", "0.0.0.0", "255.255.255.255", "224.0.0.1", "168.63.129.16", "::1", "::", "fe80::1", "fc00::1", "fd00:ec2::254", "64:ff9b::a00:1", "2002:a00:1::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1"} {
		if !Blocked(netip.MustParseAddr(s)) {
			t.Errorf("%s must be blocked", s)
		}
	}
	for _, s := range []string{"93.184.216.34", "104.16.0.1", "2606:4700::1", "8.8.8.8"} {
		if Blocked(netip.MustParseAddr(s)) {
			t.Errorf("%s must be allowed", s)
		}
	}
}

type fakeResolver map[string][]netip.Addr

func (f fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if addrs, ok := f[host]; ok {
		return addrs, nil
	}
	return nil, errors.New("no such host")
}

func TestCheckResolvesAndRefusesPrivateAnswers(t *testing.T) {
	g := Guard{Resolver: fakeResolver{
		"public.example":    {netip.MustParseAddr("93.184.216.34")},
		"internal.example":  {netip.MustParseAddr("10.0.0.7")},
		"mixed.example":     {netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("169.254.169.254")},
		"loopback.example":  {netip.MustParseAddr("127.0.0.1")},
		"mapped.example":    {netip.MustParseAddr("::ffff:192.168.0.1")},
		"cgnat.example":     {netip.MustParseAddr("100.64.1.1")},
		"metadata.example":  {netip.MustParseAddr("169.254.169.254")},
		"nat64.example":     {netip.MustParseAddr("64:ff9b::7f00:1")},
		"documentation.org": {netip.MustParseAddr("2001:db8::1")},
	}}
	if origin, err := g.Check(context.Background(), "https://public.example"); err != nil || origin != "https://public.example" {
		t.Fatal("public host refused", err)
	}
	for _, host := range []string{"internal.example", "mixed.example", "loopback.example", "mapped.example", "cgnat.example", "metadata.example", "nat64.example", "documentation.org", "unknown.example"} {
		if _, err := g.Check(context.Background(), "https://"+host); !errors.Is(err, ErrURLRefused) {
			t.Errorf("%s must be refused, got %v", host, err)
		}
	}
}

// TestDialRefusesBlockedAddresses covers DNS rebinding: whatever a name resolved to when it was checked, the guarded
// client refuses to connect to a blocked address at dial time.
func TestDialRefusesBlockedAddresses(t *testing.T) {
	var hits int
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
	}))
	defer server.Close()
	port := server.URL[strings.LastIndex(server.URL, ":"):]
	for _, target := range []string{server.URL, "http://localhost" + port} {
		res, err := (Guard{}).HTTPClient().Get(target)
		if err == nil {
			res.Body.Close()
			t.Fatalf("dial to %s must be refused", target)
		}
		if !errors.Is(err, ErrURLRefused) {
			t.Fatalf("dial refusal must be the guard's, got %v", err)
		}
	}
	if hits != 0 {
		t.Fatal("a refused dial reached the server")
	}
	res, err := (Guard{AllowLoopback: true}).HTTPClient().Get(server.URL)
	if err != nil {
		t.Fatal("dev guard must allow loopback", err)
	}
	res.Body.Close()
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	var followed bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			followed = true
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer server.Close()
	res, err := (Guard{AllowLoopback: true}).HTTPClient().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if followed || res.StatusCode != http.StatusFound {
		t.Fatal("redirect followed")
	}
}

// fakePlatform is a minimal Bot API: it accepts any well-formed token, as the mock platform does.
type fakePlatform struct {
	mu       sync.Mutex
	calls    []string
	webhook  string
	secret   string
	sent     map[string]string
	slow     time.Duration
	hugeBody bool
}

func (f *fakePlatform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/bot")
	token, method, _ := strings.Cut(path, "/")
	id, _, _ := strings.Cut(token, ":")
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	f.mu.Lock()
	f.calls = append(f.calls, method)
	f.mu.Unlock()
	if f.slow > 0 {
		time.Sleep(f.slow)
	}
	w.Header().Set("Content-Type", "application/json")
	switch method {
	case "getMe":
		if f.hugeBody {
			io.WriteString(w, `{"ok":true,"result":{"id":`+id+`,"is_bot":true,"first_name":"`+strings.Repeat("x", 2<<20)+`"}}`)
			return
		}
		io.WriteString(w, `{"ok":true,"result":{"id":`+id+`,"is_bot":true,"first_name":"Mock Bot","username":"mock_bot"}}`)
	case "setWebhook":
		f.mu.Lock()
		f.webhook, f.secret = in["url"].(string), in["secret_token"].(string)
		f.mu.Unlock()
		io.WriteString(w, `{"ok":true,"result":true}`)
	case "deleteWebhook":
		f.mu.Lock()
		f.webhook, f.secret = "", ""
		f.mu.Unlock()
		io.WriteString(w, `{"ok":true,"result":true}`)
	case "sendMessage":
		f.mu.Lock()
		if f.sent == nil {
			f.sent = map[string]string{}
		}
		f.sent[in["chat_id"].(string)] = in["text"].(string)
		f.mu.Unlock()
		io.WriteString(w, `{"ok":true,"result":{"message_id":9}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"ok":false,"description":"Not Found"}`)
	}
}

func TestClientConnectSendAndRefuse(t *testing.T) {
	platform := &fakePlatform{}
	server := httptest.NewServer(platform)
	defer server.Close()
	ctx := context.Background()
	client := NewClient(Guard{AllowLoopback: true})

	credential, botID, err := client.NewCredential(ctx, server.URL+"/", "")
	if err != nil || len(botID) < 10 {
		t.Fatal("credential", err)
	}
	bot, err := client.GetMe(ctx, credential)
	if err != nil || bot.ID != botID || bot.Username != "mock_bot" {
		t.Fatal("getMe", bot, err)
	}
	// The same bot keeps its ID on a URL change.
	again, sameID, err := client.NewCredential(ctx, server.URL, botID)
	if err != nil || sameID != botID || again == credential {
		t.Fatal("credential for an existing bot", err)
	}
	if err := client.SetWebhook(ctx, credential, "https://app.example/webhooks/testplatform/x", "s3cret-s3cret-s3cret"); err != nil || platform.webhook == "" {
		t.Fatal("setWebhook", err)
	}
	if id, err := client.SendText(ctx, botID, credential, "42", "hello"); err != nil || id != "9" || platform.sent["42"] != "hello" {
		t.Fatal("sendMessage", id, err)
	}
	if err := client.DeleteWebhook(ctx, credential); err != nil || platform.webhook != "" {
		t.Fatal("deleteWebhook", err)
	}

	// The same credential is refused, without a request, by a guard that does not allow loopback.
	calls := len(platform.calls)
	strict := NewClient(Guard{})
	_, err = strict.SendText(ctx, botID, credential, "42", "hello")
	var pe *plugin.ProviderError
	if !errors.As(err, &pe) || pe.Category != delivery.ErrorAuthExpired || pe.Unknown || pe.Code != "url_refused" {
		t.Fatal("refused credential must fail definitively", err)
	}
	if _, err := strict.GetMe(ctx, credential); !errors.Is(err, plugin.ErrInvalidCredential) {
		t.Fatal("refused credential must not verify", err)
	}
	if _, _, err := strict.NewCredential(ctx, server.URL, ""); !errors.Is(err, plugin.ErrInvalidCredential) || strings.Contains(err.Error(), server.URL) {
		t.Fatal("loopback URL must be refused without the dev flag, without echoing it", err)
	}
	if len(platform.calls) != calls {
		t.Fatal("a refused credential reached the platform")
	}
	for _, value := range []string{"", "{}", `{"base_url":"https://example.org","token":"not-a-token"}`} {
		if _, err := client.SendText(ctx, botID, value, "42", "x"); !errors.As(err, &pe) || pe.Code != "url_refused" {
			t.Fatal("malformed credential", value, err)
		}
	}
	if _, _, err := client.NewCredential(ctx, server.URL, "not-numeric"); !errors.Is(err, plugin.ErrInvalidCredential) {
		t.Fatal("invalid bot id accepted")
	}
}

func TestClientBoundsResponses(t *testing.T) {
	platform := &fakePlatform{hugeBody: true}
	server := httptest.NewServer(platform)
	defer server.Close()
	client := NewClient(Guard{AllowLoopback: true})
	credential, _, err := client.NewCredential(context.Background(), server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	// The Bot API client reads at most 1 MiB, so an oversized answer cannot be decoded into an identity.
	if _, err := client.GetMe(context.Background(), credential); err == nil {
		t.Fatal("oversized response accepted")
	}
	client.HTTP.Timeout = 50 * time.Millisecond
	platform.hugeBody, platform.slow = false, 200*time.Millisecond
	start := time.Now()
	_, err = client.SendText(context.Background(), "1", credential, "42", "x")
	var pe *plugin.ProviderError
	if !errors.As(err, &pe) || !pe.Unknown || time.Since(start) > time.Second {
		t.Fatal("timeout must bound the call and report an unknown outcome", err)
	}
}

func TestParseMarksTestPlatformAndDropsMedia(t *testing.T) {
	p := Plugin{}
	text := []byte(`{"update_id":1,"message":{"message_id":3,"date":1700000000,"from":{"id":42,"first_name":"Mock customer"},"chat":{"id":42,"type":"private"},"text":"hi"}}`)
	items, err := p.Parse(text, time.Now())
	if err != nil || len(items) != 1 || items[0].Event.Platform != AppID || items[0].Event.Text != "hi" || items[0].Event.SenderName != "Mock customer" || items[0].Reason != "" {
		t.Fatal("text update", items, err)
	}
	photo := []byte(`{"update_id":2,"message":{"message_id":4,"date":1700000000,"chat":{"id":42,"type":"private"},"photo":[{"file_id":"f","width":1,"height":1}]}}`)
	items, err = p.Parse(photo, time.Now())
	if err != nil || len(items) != 1 || items[0].Media != nil || len(items[0].Event.UnsupportedMedia) != 1 {
		t.Fatal("media stays a placeholder", items, err)
	}
	if items, err := p.Parse([]byte(`{"update_id":3,"message":{"message_id":5,"date":1,"chat":{"id":-5,"type":"group"},"text":"x"}}`), time.Now()); err != nil || len(items) != 0 {
		t.Fatal("group updates are dropped", items, err)
	}
	if _, err := p.Parse([]byte(`not json`), time.Now()); err == nil {
		t.Fatal("malformed update accepted")
	}
	if p.Verify(nil, "secret", []byte("secret")) != nil || p.Verify(nil, "wrong", []byte("secret")) == nil || p.Verify(nil, "", nil) == nil {
		t.Fatal("secret check")
	}
}
