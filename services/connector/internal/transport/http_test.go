package transport

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/facebook"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/telegram"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/testplatform"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/service"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type unavailable struct{}

func (unavailable) Accept(context.Context, string, string, string, []plugin.Item, time.Time) error {
	return errors.New("private storage failure must not leak")
}
func TestNoACKOnStorageFailure(t *testing.T) {
	registry := platforms(t, facebook.FacebookPlugin{App: plugin.App{ID: "app", Secret: []byte("fixture")}})
	h := &Handler{Platforms: registry, Inbound: &service.InboundService{Registry: registry, Store: unavailable{}}}
	body := `{"object":"page","entry":[{"id":"p","messaging":[{}]}]}`
	mac := hmac.New(sha256.New, []byte("fixture"))
	mac.Write([]byte(body))
	r := httptest.NewRequest("POST", "/webhooks/facebook", strings.NewReader(body))
	r.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	w := httptest.NewRecorder()
	h.Routes().ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "private") {
		t.Fatal("false ACK or leaked error", w.Code)
	}
	w = httptest.NewRecorder()
	h.Routes().ServeHTTP(w, httptest.NewRequest("POST", "/webhooks/facebook", strings.NewReader(body)))
	if w.Code != 403 {
		t.Fatal("signature")
	}
}

type channelsStub struct {
	err error
	// platform is the platform of the connection WebhookSecret returns (default telegram).
	platform string
}

func (c channelsStub) Exchange(context.Context, string, string, string) (service.OAuthSession, error) {
	return service.OAuthSession{OAuthSessionID: "s", Pages: []service.ExchangedPage{{PageID: "p", PageName: "Shop"}}}, c.err
}
func (c channelsStub) Upsert(_ context.Context, conn service.Connection) (service.UpsertResult, error) {
	return service.UpsertResult{ID: conn.ID, Version: conn.Version, Enabled: conn.Enabled, Subscribed: true}, c.err
}

func (c channelsStub) VerifyBot(context.Context, string, string) (plugin.BotIdentity, error) {
	return plugin.BotIdentity{ID: "123456", DisplayName: "Shop Bot", Username: "shop_bot"}, c.err
}
func (c channelsStub) VerifyURLBot(_ context.Context, _, baseURL, botID string) (service.TestPlatformSession, error) {
	if botID == "" {
		botID = "1234567890"
	}
	return service.TestPlatformSession{OAuthSessionID: "6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c22", BotID: botID, DisplayName: "Mock Bot", Username: "mock_bot"}, c.err
}
func (c channelsStub) WebhookSecret(_ context.Context, id string) (service.Connection, []byte, error) {
	if c.err != nil {
		return service.Connection{}, nil, c.err
	}
	platform := c.platform
	if platform == "" {
		platform = "telegram"
	}
	return service.Connection{ID: id, Version: 1, TenantID: "t", Platform: platform, AccountID: "123456", AppID: platform, Enabled: true}, []byte("webhook-secret"), nil
}

type recordingStore struct {
	items []plugin.Item
	err   error
}

func (s *recordingStore) Accept(_ context.Context, _, _, _ string, items []plugin.Item, _ time.Time) error {
	s.items = append(s.items, items...)
	return s.err
}

func TestTelegramWebhookSecretDropAndAcknowledge(t *testing.T) {
	registry := platforms(t, telegram.TelegramPlugin{})
	store := &recordingStore{}
	h := &Handler{Platforms: registry, Channels: channelsStub{}, Inbound: &service.InboundService{Registry: registry, Store: store}}
	id := "6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11"
	private := `{"update_id":1,"message":{"message_id":3,"date":1700000000,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"hi"}}`
	group := `{"update_id":2,"message":{"message_id":4,"date":1700000000,"from":{"id":42},"chat":{"id":-5,"type":"group"},"text":"hi"}}`
	call := func(path, body, secret string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		if secret != "" {
			r.Header.Set(telegram.SecretHeader, secret)
		}
		w := httptest.NewRecorder()
		h.Routes().ServeHTTP(w, r)
		return w.Code
	}
	if call("/webhooks/telegram/"+id, private, "") != 403 || call("/webhooks/telegram/"+id, private, "wrong") != 403 || len(store.items) != 0 {
		t.Fatal("secret verification")
	}
	if call("/webhooks/telegram/not-a-uuid", private, "webhook-secret") != 404 {
		t.Fatal("connection path")
	}
	if call("/webhooks/telegram/"+id, group, "webhook-secret") != 200 || len(store.items) != 0 {
		t.Fatal("group updates must be acknowledged and dropped before the outbox")
	}
	if call("/webhooks/telegram/"+id, `nope`, "webhook-secret") != 400 {
		t.Fatal("malformed update")
	}
	if call("/webhooks/telegram/"+id, private, "webhook-secret") != 200 || len(store.items) != 1 {
		t.Fatal("private update must be accepted")
	}
	e := store.items[0].Event
	if store.items[0].AccountID != "123456" || e.AccountID != "123456" || e.Recipient != "123456" || e.ConversationKey != "42" {
		t.Fatal("bot binding", store.items[0])
	}
	store.err = errors.New("private storage failure")
	if call("/webhooks/telegram/"+id, private, "webhook-secret") != 503 {
		t.Fatal("no ACK before commit")
	}
	h.Channels = channelsStub{err: service.ErrConnectionMissing}
	if call("/webhooks/telegram/"+id, private, "webhook-secret") != 403 {
		t.Fatal("unknown connection must not be distinguishable")
	}
}

func TestTelegramManagementValidation(t *testing.T) {
	h := &Handler{Platforms: standard(t, true), ManagementToken: "management-token-123456", Channels: channelsStub{}}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+h.ManagementToken)
		w := httptest.NewRecorder()
		h.Routes().ServeHTTP(w, r)
		return w
	}
	token := "123456:AAFixtureSecretPart_abcdefghijklmnopq"
	if w := call("POST", "/internal/telegram/bots/verify", `{"bot_token":"`+token+`"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"bot_id":"123456"`) || strings.Contains(w.Body.String(), token) {
		t.Fatal("verify response", w.Code, w.Body.String())
	}
	if call("POST", "/internal/telegram/bots/verify", `{"bot_token":"nope"}`).Code != 400 {
		t.Fatal("malformed token")
	}
	h.Channels = channelsStub{err: service.ErrCredential}
	if call("POST", "/internal/telegram/bots/verify", `{"bot_token":"`+token+`"}`).Code != 422 {
		t.Fatal("rejected token status")
	}
	h.Channels = channelsStub{err: service.ErrUnavailable}
	if call("POST", "/internal/telegram/bots/verify", `{"bot_token":"`+token+`"}`).Code != 503 {
		t.Fatal("unconfigured status")
	}
	h.Channels = channelsStub{}
	base := `"id":"6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11","version":2,"tenant_id":"t","platform":"telegram","app_id":"telegram"`
	for body, want := range map[string]int{
		`{` + base + `,"account_id":"123456","enabled":true,"bot_token":"` + token + `"}`:    200,
		`{` + base + `,"account_id":"123456","enabled":false,"unsubscribe_on_disable":true}`: 200,
		`{` + base + `,"account_id":"999999","enabled":true,"bot_token":"` + token + `"}`:    400,
		`{` + base + `,"account_id":"123456","enabled":false,"bot_token":"` + token + `"}`:   400,
		`{` + base + `,"account_id":"bot","enabled":true}`:                                   400,
		`{` + base + `,"account_id":"123456","enabled":true,"oauth_session_id":"s"}`:         400,
	} {
		if w := call("PUT", "/internal/connections", body); w.Code != want {
			t.Fatal("telegram upsert validation", body, w.Code)
		}
	}
	fb := `{"id":"6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11","version":2,"tenant_id":"t","platform":"facebook","account_id":"p","app_id":"app","enabled":true,"bot_token":"` + token + `"}`
	if call("PUT", "/internal/connections", fb).Code != 400 {
		t.Fatal("facebook connection must not carry a bot token")
	}
}

func TestManagementEndpointsRequireTokenAndHideTokens(t *testing.T) {
	h := &Handler{Platforms: standard(t, true), ManagementToken: "management-token-123456", Channels: channelsStub{}}
	call := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.Routes().ServeHTTP(w, r)
		return w
	}
	exchange := `{"code":"c","redirect_uri":"https://app.example/channels/facebook/callback"}`
	if call("POST", "/internal/facebook/oauth/exchange", exchange, "").Code != 401 || call("POST", "/internal/facebook/oauth/exchange", exchange, "wrong").Code != 401 {
		t.Fatal("exchange without management token")
	}
	w := call("POST", "/internal/facebook/oauth/exchange", exchange, h.ManagementToken)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"page_id":"p"`) || strings.Contains(w.Body.String(), "access_token") {
		t.Fatal("exchange response", w.Code, w.Body.String())
	}
	if call("POST", "/internal/facebook/oauth/exchange", `{"code":"c","redirect_uri":"javascript:x"}`, h.ManagementToken).Code != 400 {
		t.Fatal("redirect validation")
	}
	conn := `{"id":"6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11","version":2,"tenant_id":"t","platform":"facebook","account_id":"p","app_id":"app","enabled":true,"oauth_session_id":"s"}`
	if w := call("PUT", "/internal/connections", conn, h.ManagementToken); w.Code != 200 || !strings.Contains(w.Body.String(), `"subscribed":true`) {
		t.Fatal("upsert response", w.Code)
	}
	h.Channels = channelsStub{err: service.ErrProvider}
	if w := call("PUT", "/internal/connections", conn, h.ManagementToken); w.Code != 502 {
		t.Fatal("provider failure status", w.Code)
	}
	h.Channels = channelsStub{err: service.ErrSessionNotFound}
	if w := call("PUT", "/internal/connections", conn, h.ManagementToken); w.Code != 422 {
		t.Fatal("expired session status", w.Code)
	}
}

func TestTestPlatformRoutesHiddenWhenDisabled(t *testing.T) {
	h := &Handler{Platforms: standard(t, true), ManagementToken: "management-token-123456", Channels: channelsStub{platform: testplatform.AppID}}
	for _, path := range []string{"/internal/testplatform/verify", "/webhooks/testplatform/6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11"} {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"base_url":"https://x.trycloudflare.com"}`))
		r.Header.Set("Authorization", "Bearer "+h.ManagementToken)
		w := httptest.NewRecorder()
		h.Routes().ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Fatal("disabled test platform route must not exist", path, w.Code)
		}
	}
}

func TestTestPlatformManagementValidation(t *testing.T) {
	h := &Handler{Platforms: standard(t, false), ManagementToken: "management-token-123456", Channels: channelsStub{}}
	call := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.Routes().ServeHTTP(w, r)
		return w
	}
	url := "https://quiet-lake.trycloudflare.com"
	if call("POST", "/internal/testplatform/verify", `{"base_url":"`+url+`"}`, "").Code != 401 {
		t.Fatal("verify without management token")
	}
	w := call("POST", "/internal/testplatform/verify", `{"base_url":"`+url+`"}`, h.ManagementToken)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"bot_id":"1234567890"`) || !strings.Contains(w.Body.String(), `"oauth_session_id"`) || strings.Contains(w.Body.String(), "trycloudflare") || strings.Contains(w.Body.String(), "token") {
		t.Fatal("verify response must carry identities only", w.Code, w.Body.String())
	}
	for _, body := range []string{`{}`, `{"base_url":""}`, `{"base_url":"` + url + `","bot_id":"x1"}`, `{"base_url":"` + url + `","extra":1}`, `{"base_url":"https://` + strings.Repeat("a", 600) + `"}`} {
		if w := call("POST", "/internal/testplatform/verify", body, h.ManagementToken); w.Code != 400 {
			t.Fatal("verify validation", body, w.Code)
		}
	}
	for err, want := range map[error]int{service.ErrCredential: 422, service.ErrProvider: 502, service.ErrUnavailable: 503} {
		h.Channels = channelsStub{err: err}
		if w := call("POST", "/internal/testplatform/verify", `{"base_url":"`+url+`"}`, h.ManagementToken); w.Code != want {
			t.Fatal("verify status", err, w.Code)
		}
	}
	h.Channels = channelsStub{}
	base := `"id":"6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11","version":2,"tenant_id":"t","platform":"testplatform","app_id":"testplatform"`
	session := `"oauth_session_id":"6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c22"`
	for body, want := range map[string]int{
		`{` + base + `,"account_id":"1234567890","enabled":true,` + session + `}`:                                                                                          200,
		`{` + base + `,"account_id":"1234567890","enabled":true}`:                                                                                                          200,
		`{` + base + `,"account_id":"1234567890","enabled":false,"unsubscribe_on_disable":true}`:                                                                           200,
		`{` + base + `,"account_id":"1234567890","enabled":false,` + session + `}`:                                                                                         400,
		`{` + base + `,"account_id":"1234567890","enabled":true,"bot_token":"1234567890:AAFixtureSecretPart_abcdefghijklmnopq"}`:                                           400,
		`{` + base + `,"account_id":"bot","enabled":true}`:                                                                                                                 400,
		`{` + base + `,"account_id":"1234567890","enabled":true,"credential_ref":"x"}`:                                                                                     400,
		`{"id":"6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11","version":2,"tenant_id":"t","platform":"testplatform","app_id":"telegram","account_id":"1234567890","enabled":true}`: 400,
	} {
		if w := call("PUT", "/internal/connections", body, h.ManagementToken); w.Code != want {
			t.Fatal("test platform upsert validation", body, w.Code)
		}
	}
}

func TestTestPlatformWebhook(t *testing.T) {
	registry := standard(t, false)
	store := &recordingStore{}
	h := &Handler{Platforms: registry, Channels: channelsStub{platform: testplatform.AppID}, Inbound: &service.InboundService{Registry: registry, Store: store}}
	id := "6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11"
	private := `{"update_id":1,"message":{"message_id":3,"date":1700000000,"from":{"id":42},"chat":{"id":42,"type":"private"},"text":"hi"}}`
	call := func(path, secret string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(private))
		if secret != "" {
			r.Header.Set(testplatform.SecretHeader, secret)
		}
		w := httptest.NewRecorder()
		h.Routes().ServeHTTP(w, r)
		return w.Code
	}
	if call("/webhooks/testplatform/"+id, "") != 403 || call("/webhooks/testplatform/"+id, "wrong") != 403 || len(store.items) != 0 {
		t.Fatal("secret verification")
	}
	// A test platform connection is never reachable through the Telegram path, and the reverse.
	if call("/webhooks/telegram/"+id, "webhook-secret") != 403 || len(store.items) != 0 {
		t.Fatal("test platform connection accepted on the Telegram path")
	}
	if call("/webhooks/testplatform/"+id, "webhook-secret") != 200 || len(store.items) != 1 {
		t.Fatal("test platform update must be accepted")
	}
	e := store.items[0].Event
	if e.Platform != testplatform.AppID || e.AccountID != "123456" || e.ConversationKey != "42" || e.Text != "hi" {
		t.Fatal("test platform event", e)
	}
	h.Channels = channelsStub{}
	if call("/webhooks/testplatform/"+id, "webhook-secret") != 403 {
		t.Fatal("Telegram connection accepted on the test platform path")
	}
}

func platforms(t *testing.T, ps ...plugin.Plugin) *plugin.Registry {
	t.Helper()
	r, err := plugin.NewRegistry(ps...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// standard is the production plugin set without provider clients; the test platform is off or on.
func standard(t *testing.T, testPlatformOff bool) *plugin.Registry {
	return platforms(t, facebook.FacebookPlugin{App: plugin.App{ID: "app"}}, telegram.TelegramPlugin{}, testplatform.Plugin{Disabled: testPlatformOff})
}

func TestPlatformsListHidesDisabledAndNeedsToken(t *testing.T) {
	h := &Handler{Platforms: standard(t, true), ManagementToken: "management-token-123456"}
	r := httptest.NewRequest("GET", "/internal/platforms", nil)
	w := httptest.NewRecorder()
	h.Routes().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("platforms without management token", w.Code)
	}
	r.Header.Set("Authorization", "Bearer "+h.ManagementToken)
	w = httptest.NewRecorder()
	h.Routes().ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `"platform":"facebook"`) || !strings.Contains(body, `"platform":"telegram"`) || strings.Contains(body, "testplatform") {
		t.Fatal("platform list", w.Code, body)
	}
}
