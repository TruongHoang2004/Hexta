package mockplatform

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

const stateToken = "5550123:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// A restarted mock keeps the bots and webhooks Hexta registered, so customer messages still reach the connector and
// never reuse a message ID.
func TestStateFileKeepsBotsAndWebhooks(t *testing.T) {
	stub := &connectorStub{status: http.StatusOK}
	connector := httptest.NewServer(stub)
	defer connector.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	start := func() *httptest.Server {
		s, err := NewWithState(Config{AppID: "mock-app", AppSecret: testSecret, ConnectorURL: connector.URL, StateFile: path})
		if err != nil {
			t.Fatal(err)
		}
		mock := httptest.NewServer(s.Handler())
		t.Cleanup(mock.Close)
		return mock
	}
	first := start()
	webhook := connector.URL + "/webhooks/testplatform/6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11"
	if status := call(t, "POST", first.URL+"/bot"+stateToken+"/setWebhook", "", map[string]any{"url": webhook, "secret_token": "fixture-secret"}, nil); status != 200 {
		t.Fatalf("setWebhook: %d", status)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("state file must exist with mode 0600", err)
	}
	var sent struct {
		UpdateID string `json:"update_id"`
	}
	in := map[string]any{"account_id": "5550123", "customer": "42", "text": "before restart"}
	if status := call(t, "POST", first.URL+"/mock/customers/telegram", "", in, &sent); status != 200 {
		t.Fatalf("customer before restart: %d", status)
	}
	before, _ := strconv.ParseInt(sent.UpdateID, 10, 64)
	first.Close()

	second := start()
	var hook struct {
		URL    string `json:"url"`
		Secret string `json:"secret_token"`
	}
	if status := call(t, "GET", second.URL+"/mock/telegram/webhook?bot=5550123", "", nil, &hook); status != 200 || hook.URL != webhook || hook.Secret != "fixture-secret" {
		t.Fatal("webhook not restored", status, hook)
	}
	in["text"] = "after restart"
	if status := call(t, "POST", second.URL+"/mock/customers/telegram", "", in, &sent); status != 200 {
		t.Fatalf("customer after restart: %d", status)
	}
	after, _ := strconv.ParseInt(sent.UpdateID, 10, 64)
	if after <= before {
		t.Fatal("update and message IDs must keep increasing across restarts", before, after)
	}
	got := stub.deliveries()
	if len(got) != 2 || got[1].path != "/webhooks/testplatform/6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c11" || got[1].headers.Get(TelegramSecretHeader) != "fixture-secret" {
		t.Fatal("restored webhook must receive customer messages", len(got))
	}

	// A deleted webhook stays deleted after a restart.
	if status := call(t, "POST", second.URL+"/bot"+stateToken+"/deleteWebhook", "", map[string]any{}, nil); status != 200 {
		t.Fatalf("deleteWebhook: %d", status)
	}
	second.Close()
	third := start()
	if status := call(t, "GET", third.URL+"/mock/telegram/webhook?bot=5550123", "", nil, nil); status != http.StatusNotFound {
		t.Fatal("deleted webhook restored", status)
	}
}

func TestStateFileRejectsCorruptState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewWithState(Config{AppSecret: testSecret, StateFile: path}); err == nil {
		t.Fatal("corrupt state accepted")
	}
}

// Through a tunnel only the Bot API answers; the console, webhook secrets and bulk sends stay local.
func TestTunnelBotAPIOnly(t *testing.T) {
	mock := httptest.NewServer(New(Config{AppID: "mock-app", AppSecret: testSecret, TunnelBotAPIOnly: true}).Handler())
	defer mock.Close()
	do := func(method, path string, tunneled bool) int {
		req, _ := http.NewRequest(method, mock.URL+path, nil)
		if tunneled {
			req.Header.Set("Cf-Connecting-Ip", "203.0.113.9")
			req.Header.Set("X-Forwarded-For", "203.0.113.9")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for _, path := range []string{"/", "/mock/state", "/mock/telegram/webhook?bot=1", "/mock/messages", "/mock/bulk"} {
		if status := do("GET", path, true); status != http.StatusNotFound {
			t.Errorf("tunneled GET %s: %d", path, status)
		}
	}
	if status := do("POST", "/mock/customers/telegram", true); status != http.StatusNotFound {
		t.Error("tunneled customer send allowed", status)
	}
	if status := do("POST", "/bot"+stateToken+"/getMe", true); status != http.StatusOK {
		t.Error("tunneled Bot API refused", status)
	}
	if status := do("GET", "/healthz", true); status != http.StatusNoContent {
		t.Error("tunneled health check refused", status)
	}
	if status := do("GET", "/mock/state", false); status != http.StatusOK {
		t.Error("local console refused", status)
	}
	// Without the option the mock behaves as before.
	open := httptest.NewServer(New(Config{AppID: "mock-app", AppSecret: testSecret}).Handler())
	defer open.Close()
	req, _ := http.NewRequest("GET", open.URL+"/mock/state", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatal("proxied console must work without the option", err)
	}
	res.Body.Close()
}
