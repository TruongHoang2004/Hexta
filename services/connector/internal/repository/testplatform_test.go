package repository

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/testplatform"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/secret"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/service"
	"github.com/google/uuid"
)

// botPlatform is a minimal Bot API at a URL, like the mock platform: any well-formed token is its own bot.
type botPlatform struct {
	mu       sync.Mutex
	webhooks map[string][2]string // bot id -> url, secret
	tokens   map[string]bool
	sends    int
}

func (p *botPlatform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, method, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
	id, _, _ := strings.Cut(token, ":")
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tokens[token] = true
	w.Header().Set("Content-Type", "application/json")
	switch method {
	case "getMe":
		io.WriteString(w, `{"ok":true,"result":{"id":`+id+`,"is_bot":true,"first_name":"Mock Bot `+id+`","username":"mock_`+id+`_bot"}}`)
	case "setWebhook":
		p.webhooks[id] = [2]string{in["url"].(string), in["secret_token"].(string)}
		io.WriteString(w, `{"ok":true,"result":true}`)
	case "deleteWebhook":
		delete(p.webhooks, id)
		io.WriteString(w, `{"ok":true,"result":true}`)
	case "sendMessage":
		p.sends++
		io.WriteString(w, `{"ok":true,"result":{"message_id":11}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"ok":false,"description":"Not Found"}`)
	}
}

func (p *botPlatform) webhook(id string) (string, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.webhooks[id][0], p.webhooks[id][1]
}

func TestTestPlatformConnectionLifecycle(t *testing.T) {
	s, _ := fixtureStore(t)
	ctx := context.Background()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	sealer, err := secret.NewSealer(hex.EncodeToString(key), 1)
	if err != nil {
		t.Fatal(err)
	}
	platform := &botPlatform{webhooks: map[string][2]string{}, tokens: map[string]bool{}}
	server := httptest.NewServer(platform)
	defer server.Close()
	// httptest listens on loopback, which only the development guard may call.
	client := testplatform.NewClient(testplatform.Guard{AllowLoopback: true})
	channels := &service.ChannelService{Store: s, Platforms: testPlatforms(t, testplatform.Plugin{Client: client}), Sealer: sealer, KeyVer: 1, WebhookBase: "https://hooks.example"}

	// Verification generates the bot and stages URL and token sealed; only identities come back.
	session, err := channels.VerifyURLBot(ctx, testplatform.AppID, server.URL, "")
	if err != nil || session.BotID == "" || session.DisplayName != "Mock Bot "+session.BotID || session.Username == "" {
		t.Fatal("verify", err)
	}
	var staged []byte
	if s.Pool.QueryRow(ctx, "SELECT payload_ciphertext FROM connector.oauth_sessions WHERE id=$1 AND app_id=$2", session.OAuthSessionID, testplatform.AppID).Scan(&staged) != nil || bytes.Contains(staged, []byte(server.URL)) || bytes.Contains(staged, []byte(session.BotID+":")) {
		t.Fatal("staged credential must be sealed")
	}

	c := service.Connection{ID: uuid.NewString(), TenantID: uuid.NewString(), Version: 1, Platform: testplatform.AppID, AccountID: session.BotID, AppID: testplatform.AppID, Enabled: true, OAuthSessionID: session.OAuthSessionID}
	if r, err := channels.Upsert(ctx, c); err != nil || !r.Subscribed {
		t.Fatal("connect", err)
	}
	callback, registered := platform.webhook(c.AccountID)
	if callback != "https://hooks.example/webhooks/testplatform/"+c.ID {
		t.Fatal("webhook must point at the test platform path", callback)
	}
	conn, webhookSecret, err := channels.WebhookSecret(ctx, c.ID)
	if err != nil || string(webhookSecret) != registered || len(webhookSecret) < 32 || conn.Platform != testplatform.AppID {
		t.Fatal("registered secret must be the stored secret", err)
	}
	var stored []byte
	if s.Pool.QueryRow(ctx, "SELECT credential_ciphertext FROM connector.connections WHERE id=$1", c.ID).Scan(&stored) != nil || bytes.Contains(stored, []byte(server.URL)) {
		t.Fatal("platform URL and token must be sealed at rest")
	}

	// A session for another bot cannot be bound to this connection.
	other, err := channels.VerifyURLBot(ctx, testplatform.AppID, server.URL, "")
	if err != nil || other.BotID == c.AccountID {
		t.Fatal("second bot", err)
	}
	c.Version, c.OAuthSessionID = 2, other.OAuthSessionID
	if _, err := channels.Upsert(ctx, c); !errors.Is(err, service.ErrConflict) {
		t.Fatal("bot mismatch must conflict", err)
	}

	// Inbound updates are accepted once as test platform events.
	registry, _ := plugin.NewRegistry(testplatform.Plugin{})
	inbound := &service.InboundService{Registry: registry, Store: s}
	private := []byte(`{"update_id":1,"message":{"message_id":3,"date":1700000000,"from":{"id":42,"first_name":"Mock customer"},"chat":{"id":42,"type":"private"},"text":"hi"}}`)
	for i := 0; i < 2; i++ {
		if err := inbound.ReceiveConnection(ctx, conn, private); err != nil {
			t.Fatal("accept", err)
		}
	}
	var pending int
	s.Pool.QueryRow(ctx, `SELECT count(*) FROM connector.events WHERE app_id=$1 AND state='pending' AND convert_from(payload,'UTF8') LIKE '%"platform":"testplatform"%' AND convert_from(payload,'UTF8') LIKE '%'||$2||'%'`, testplatform.AppID, c.ID).Scan(&pending)
	if pending != 1 {
		t.Fatal("update must be stored exactly once as a test platform event", pending)
	}

	// Outbound text reaches the platform once per attempt through the real client.
	sender := &service.OutboundService{Store: s, Senders: map[string]plugin.TextSender{testplatform.AppID: client}, Sealer: sealer}
	intent := intentFor(c)
	intent.ConnectionVersion, intent.Platform, intent.RecipientID = 1, testplatform.AppID, "42"
	payload, _ := json.Marshal(intent)
	for i := 0; i < 2; i++ {
		if err := sender.Handle(ctx, payload); err != nil {
			t.Fatal(err)
		}
	}
	if got := results(t, s, intent.IntentID); len(got) != 1 || got[0].Status != delivery.StatusSent || got[0].ProviderMessageID != "11" || platform.sends != 1 {
		t.Fatal("test platform send", got, platform.sends)
	}

	// With the flag off the connector sends nothing and refuses management.
	off := &service.OutboundService{Store: s, Senders: map[string]plugin.TextSender{}, Sealer: sealer}
	intent = intentFor(c)
	intent.ConnectionVersion, intent.Platform, intent.RecipientID = 1, testplatform.AppID, "42"
	payload, _ = json.Marshal(intent)
	if err := off.Handle(ctx, payload); err != nil {
		t.Fatal(err)
	}
	if got := results(t, s, intent.IntentID); len(got) != 1 || got[0].ErrorCode != "platform_unavailable" || platform.sends != 1 {
		t.Fatal("disabled platform must fail without a call", got)
	}
	disabled := &service.ChannelService{Store: s, Platforms: testPlatforms(t, testplatform.Plugin{Disabled: true}), Sealer: sealer, KeyVer: 1, WebhookBase: "https://hooks.example"}
	if _, err := disabled.VerifyURLBot(ctx, testplatform.AppID, server.URL, ""); !errors.Is(err, service.ErrUnavailable) {
		t.Fatal("disabled verify", err)
	}
	c.Version, c.OAuthSessionID = 3, ""
	if _, err := disabled.Upsert(ctx, c); !errors.Is(err, service.ErrUnavailable) {
		t.Fatal("disabled resume/upsert", err)
	}
	held, err := channels.VerifyURLBot(ctx, testplatform.AppID, server.URL, c.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	c.OAuthSessionID = held.OAuthSessionID
	if _, err := disabled.Upsert(ctx, c); !errors.Is(err, service.ErrUnavailable) {
		t.Fatal("disabled URL change", err)
	}
	c.OAuthSessionID = ""

	// A URL refused by the current guard is never called, however it was stored.
	strict := &service.ChannelService{Store: s, Platforms: testPlatforms(t, testplatform.Plugin{Client: testplatform.NewClient(testplatform.Guard{})}), Sealer: sealer, KeyVer: 1, WebhookBase: "https://hooks.example"}
	if _, err := strict.VerifyURLBot(ctx, testplatform.AppID, server.URL, ""); !errors.Is(err, service.ErrCredential) {
		t.Fatal("loopback URL must be refused in production", err)
	}
	if _, err := strict.VerifyURLBot(ctx, testplatform.AppID, "https://169.254.169.254", ""); !errors.Is(err, service.ErrCredential) {
		t.Fatal("metadata URL must be refused", err)
	}

	// Changing the URL keeps the bot and re-registers the webhook with a new secret.
	moved, err := channels.VerifyURLBot(ctx, testplatform.AppID, strings.Replace(server.URL, "127.0.0.1", "localhost", 1), c.AccountID)
	if err != nil || moved.BotID != c.AccountID {
		t.Fatal("verify for the same bot", err)
	}
	c.Version, c.OAuthSessionID = 4, moved.OAuthSessionID
	if _, err := channels.Upsert(ctx, c); err != nil {
		t.Fatal("URL change", err)
	}
	_, movedSecret, _ := channels.WebhookSecret(ctx, c.ID)
	if _, now := platform.webhook(c.AccountID); bytes.Equal(movedSecret, webhookSecret) || now != string(movedSecret) {
		t.Fatal("URL change must register a new secret")
	}

	// Pause deletes the webhook, resume re-registers it, disconnect wipes URL, token and secret.
	c.Version, c.Enabled, c.OAuthSessionID = 5, false, ""
	if r, err := channels.Upsert(ctx, c); err != nil || r.Subscribed {
		t.Fatal("pause", err)
	}
	if callback, _ := platform.webhook(c.AccountID); callback != "" {
		t.Fatal("pause must delete the webhook")
	}
	c.Version, c.Enabled = 6, true
	if r, err := channels.Upsert(ctx, c); err != nil || !r.Subscribed {
		t.Fatal("resume", err)
	}
	c.Version, c.Enabled, c.UnsubscribeOnDisable = 7, false, true
	if _, err := channels.Upsert(ctx, c); err != nil {
		t.Fatal("disconnect", err)
	}
	if callback, _ := platform.webhook(c.AccountID); callback != "" {
		t.Fatal("disconnect must delete the webhook")
	}
	if _, sealed, _ := s.ConnectionCredential(ctx, c.ID); sealed != nil {
		t.Fatal("credential must be wiped")
	}
	if _, _, err := channels.WebhookSecret(ctx, c.ID); !errors.Is(err, service.ErrCredential) {
		t.Fatal("secret must be wiped", err)
	}

	// With the test platform disabled, an owner can still pause and disconnect; disconnect wipes the credential.
	second, err := channels.VerifyURLBot(ctx, testplatform.AppID, server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	d := service.Connection{ID: uuid.NewString(), TenantID: uuid.NewString(), Version: 1, Platform: testplatform.AppID, AccountID: second.BotID, AppID: testplatform.AppID, Enabled: true, OAuthSessionID: second.OAuthSessionID}
	if _, err := channels.Upsert(ctx, d); err != nil {
		t.Fatal("connect second bot", err)
	}
	d.Version, d.Enabled, d.OAuthSessionID = 2, false, ""
	if r, err := disabled.Upsert(ctx, d); err != nil || r.Enabled || r.Subscribed {
		t.Fatal("pause while disabled", err)
	}
	if _, sealed, _ := s.ConnectionCredential(ctx, d.ID); sealed == nil {
		t.Fatal("pause keeps the credential")
	}
	d.Version, d.UnsubscribeOnDisable = 3, true
	if _, err := disabled.Upsert(ctx, d); err != nil {
		t.Fatal("disconnect while disabled", err)
	}
	if _, sealed, _ := s.ConnectionCredential(ctx, d.ID); sealed != nil {
		t.Fatal("disconnect while disabled must wipe the credential")
	}
}

func testPlatforms(t *testing.T, p testplatform.Plugin) *plugin.Registry {
	t.Helper()
	r, err := plugin.NewRegistry(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
