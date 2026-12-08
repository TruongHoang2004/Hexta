package transport

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/service"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Channels is the machine-only control plane used by the API after it has authorized the tenant owner.
type Channels interface {
	Exchange(ctx context.Context, platform, code, redirectURI string) (service.OAuthSession, error)
	Upsert(ctx context.Context, c service.Connection) (service.UpsertResult, error)
	VerifyBot(ctx context.Context, platform, token string) (plugin.BotIdentity, error)
	VerifyURLBot(ctx context.Context, platform, baseURL, botID string) (service.TestPlatformSession, error)
	WebhookSecret(ctx context.Context, id string) (service.Connection, []byte, error)
}
type Handler struct {
	Inbound         *service.InboundService
	Platforms       *plugin.Registry
	ManagementToken string
	Channels        Channels
}

// Routes mounts each enabled platform's authorization and webhook endpoints; a disabled platform has none (404).
func (h *Handler) Routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("/internal/connections", h.Manage)
	m.HandleFunc("/internal/platforms", h.ListPlatforms)
	for _, d := range h.Platforms.Platforms() {
		name := d.Platform
		switch d.Auth {
		case plugin.AuthOAuthCode:
			m.HandleFunc("/internal/"+name+"/oauth/exchange", h.exchange(name))
		case plugin.AuthStaticToken:
			m.HandleFunc("/internal/"+name+"/bots/verify", h.verifyBot(name))
		case plugin.AuthURLToken:
			m.HandleFunc("/internal/"+name+"/verify", h.verifyURLBot(name))
		}
		switch d.Webhook {
		case plugin.WebhookPerApp:
			m.HandleFunc("/webhooks/"+name, h.appWebhook(name))
		case plugin.WebhookPerChannel:
			m.HandleFunc("/webhooks/"+name+"/{connectionID}", h.channelWebhook(name))
		}
	}
	return m
}

// ListPlatforms returns the enabled platforms and what each can do; it carries no credentials.
func (h *Handler) ListPlatforms(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, h.Platforms.Platforms())
}

// appWebhook serves a platform's single app-wide callback.
func (h *Handler) appWebhook(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := h.Platforms.Webhook(platform)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		app := h.Platforms.Application(platform)
		if r.Method == http.MethodGet {
			challenge, err := p.Challenge(r.URL.Query(), app.VerifyToken)
			if err != nil {
				http.Error(w, "verification failed", 403)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, challenge)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "body limit", 413)
			return
		}
		if p.Verify(body, r.Header.Get(p.SignatureHeader()), app.Secret) != nil {
			http.Error(w, "verification failed", 403)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if h.Inbound.Receive(ctx, app.ID, platform, body) != nil {
			http.Error(w, "acceptance unavailable", 503)
			return
		}
		w.WriteHeader(200)
	}
}
func (h *Handler) authorized(w http.ResponseWriter, r *http.Request, method string) bool {
	if h.ManagementToken == "" || !hmac.Equal([]byte(r.Header.Get("Authorization")), []byte("Bearer "+h.ManagementToken)) {
		http.Error(w, "unauthorized", 401)
		return false
	}
	if r.Method != method {
		w.WriteHeader(405)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

// channelError maps service failures to stable, non-sensitive statuses.
func channelError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrSessionNotFound), errors.Is(err, service.ErrCredential):
		http.Error(w, "credential unavailable", 422)
	case errors.Is(err, service.ErrProvider):
		http.Error(w, "provider unavailable", 502)
	case errors.Is(err, service.ErrConflict):
		http.Error(w, "configuration conflict", 409)
	case errors.Is(err, service.ErrUnavailable):
		http.Error(w, "platform not configured", 503)
	default:
		http.Error(w, "connector unavailable", 503)
	}
}

func (h *Handler) Manage(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(w, r, http.MethodPut) {
		return
	}
	var c service.Connection
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || c.Version < 1 || c.TenantID == "" || c.AccountID == "" || !h.Platforms.ValidConnection(c.Platform, plugin.ConnectionConfig{AppID: c.AppID, AccountID: c.AccountID, OAuthSessionID: c.OAuthSessionID, BotToken: c.BotToken, CredentialRef: c.CredentialRef, Enabled: c.Enabled, UnsubscribeOnDisable: c.UnsubscribeOnDisable}) {
		http.Error(w, "invalid connection", 400)
		return
	}
	if _, err := uuid.Parse(c.ID); err != nil {
		http.Error(w, "invalid connection", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	result, err := h.Channels.Upsert(ctx, c)
	if err != nil {
		channelError(w, err)
		return
	}
	writeJSON(w, result)
}

// verifyURLBot generates a bot token for a platform URL, checks it and stages it sealed; it returns the session ID
// and bot identity, never the URL or token.
func (h *Handler) verifyURLBot(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.authorized(w, r, http.MethodPost) {
			return
		}
		var input struct {
			BaseURL string `json:"base_url"`
			BotID   string `json:"bot_id"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || !h.Platforms.ValidInput(platform, input.BaseURL, input.BotID) {
			http.Error(w, "invalid test platform", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		session, err := h.Channels.VerifyURLBot(ctx, platform, input.BaseURL, input.BotID)
		if err != nil {
			channelError(w, err)
			return
		}
		writeJSON(w, session)
	}
}

// verifyBot checks a pasted bot token and returns only the bot identity.
func (h *Handler) verifyBot(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.authorized(w, r, http.MethodPost) {
			return
		}
		var input struct {
			BotToken string `json:"bot_token"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || !h.Platforms.ValidToken(platform, input.BotToken) {
			http.Error(w, "invalid bot token", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		bot, err := h.Channels.VerifyBot(ctx, platform, input.BotToken)
		if err != nil {
			channelError(w, err)
			return
		}
		writeJSON(w, map[string]string{"bot_id": bot.ID, "display_name": bot.DisplayName, "username": bot.Username})
	}
}

// channelWebhook accepts one update for one connection of a platform. The secret header is checked before parsing;
// dropped updates (group/channel chats, non-message updates) return 200 so the platform does not retry them.
// Accepted updates return 200 only after the receipt and outbox commit.
func (h *Handler) channelWebhook(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		id := r.PathValue("connectionID")
		p, unsupported := h.Platforms.Webhook(platform)
		if _, err := uuid.Parse(id); err != nil || unsupported != nil {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "body limit", 413)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		c, secret, err := h.Channels.WebhookSecret(ctx, id)
		switch {
		case errors.Is(err, service.ErrConnectionMissing), errors.Is(err, service.ErrCredential):
			http.Error(w, "verification failed", 403)
			return
		case err != nil:
			http.Error(w, "acceptance unavailable", 503)
			return
		}
		if c.Platform != platform || p.Verify(body, r.Header.Get(p.SignatureHeader()), secret) != nil {
			http.Error(w, "verification failed", 403)
			return
		}
		err = h.Inbound.ReceiveConnection(ctx, c, body)
		switch {
		case errors.Is(err, service.ErrInvalidPayload):
			http.Error(w, "invalid update", 400)
		case err != nil:
			http.Error(w, "acceptance unavailable", 503)
		default:
			w.WriteHeader(200)
		}
	}
}

// exchange trades a consent code for staged account tokens.
func (h *Handler) exchange(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.authorized(w, r, http.MethodPost) {
			return
		}
		var input struct {
			Code        string `json:"code"`
			RedirectURI string `json:"redirect_uri"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || input.Code == "" || len(input.Code) > 2048 || input.RedirectURI == "" || len(input.RedirectURI) > 2048 {
			http.Error(w, "invalid exchange", 400)
			return
		}
		if u, err := url.Parse(input.RedirectURI); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			http.Error(w, "invalid exchange", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		session, err := h.Channels.Exchange(ctx, platform, input.Code, input.RedirectURI)
		if err != nil {
			channelError(w, err)
			return
		}
		writeJSON(w, session)
	}
}
