package connector

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

func TestVerifyTestPlatform(t *testing.T) {
	status := http.StatusOK
	var got map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/testplatform/verify" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer management-token-123456" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"oauth_session_id":"6f1c2b52-8c86-4a39-9a51-1b7f6f8e1c22","expires_at":"2026-12-06T00:10:00Z","bot_id":"1234567890","display_name":"Mock Bot","username":"mock_bot"}`))
	}))
	defer server.Close()
	cfg := &config.Config{}
	cfg.Connector.URL, cfg.Connector.ManagementToken = server.URL, "management-token-123456"
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bot, err := client.VerifyTestPlatform(context.Background(), "https://x.trycloudflare.com", "")
	if err != nil || bot.ID != "1234567890" || bot.SessionID == "" || bot.DisplayName != "Mock Bot" || got["base_url"] != "https://x.trycloudflare.com" {
		t.Fatal("verify", bot, err, got)
	}
	if _, present := got["bot_id"]; present {
		t.Fatal("a new bot sends no bot_id")
	}
	if _, err := client.VerifyTestPlatform(context.Background(), "https://y.trycloudflare.com", "1234567890"); err != nil || got["bot_id"] != "1234567890" {
		t.Fatal("URL change keeps the bot", err, got)
	}
	for code, want := range map[int]error{http.StatusUnprocessableEntity: types.ErrConnectorCredential, http.StatusBadGateway: types.ErrConnectorProvider, http.StatusServiceUnavailable: types.ErrConnectorUnavailable} {
		status = code
		if _, err := client.VerifyTestPlatform(context.Background(), "https://x.trycloudflare.com", ""); !errors.Is(err, want) {
			t.Fatal("status mapping", code, err)
		}
	}
}
