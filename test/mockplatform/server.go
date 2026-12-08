// Package mockplatform simulates the Meta Graph API and the Telegram Bot API for local end-to-end runs and load
// tests. It speaks the provider wire formats the connector uses, records sends, delivers simulated customer messages
// to the connector's webhooks and injects latency or provider errors. State is in memory, except Telegram bots and
// their webhooks, which Config.StateFile keeps across restarts. Tokens, secrets and message text are never logged.
package mockplatform

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config holds the identity the connector is configured with. AppSecret must equal the connector's Meta app secret
// so simulated webhooks verify.
type Config struct {
	AppID        string
	AppSecret    []byte
	ConnectorURL string
	Pages        int
	// Echo delivers a message_echoes webhook after each successful Facebook send, as Meta does for subscribed Pages.
	Echo bool
	// MediaURL is the https base (the mock's TLS listener) that Facebook attachment and profile picture URLs point
	// to, standing in for Meta's CDN. Empty keeps unreachable placeholder URLs.
	MediaURL string
	// ConnectorDB and APIDB are optional read-only PostgreSQL URLs of the connector and API databases. With them the
	// console lists real tenants and their enabled connections, and may message a Facebook Page this mock does not
	// simulate. Without them it only knows the Pages and bots connected through this mock.
	ConnectorDB, APIDB string
	// StateFile, when set, keeps Telegram bots and their webhook registrations across restarts (mode 0600: it holds
	// webhook secrets). Use it when Hexta reaches this mock as a "Test platform" through a tunnel.
	StateFile string
	// TunnelBotAPIOnly serves only the Bot API (POST /bot<token>/<method>) and /healthz to requests that arrive
	// through a proxy or tunnel (they carry Cf-Connecting-Ip, X-Forwarded-For, Forwarded or X-Real-Ip), so the console,
	// webhook secrets and bulk sends stay reachable only from this machine. It also limits tunnelled requests to
	// maxTunnelBots bots and fetches attachment URLs only from public addresses, without redirects, so a stranger
	// with the tunnel URL cannot make this machine fetch from its own network.
	TunnelBotAPIOnly bool
}

// Page is a simulated Facebook Page returned by me/accounts.
type Page struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Subscribed bool   `json:"subscribed"`
	token      string
}

// Bot is a simulated Telegram bot, created on the first call with its token.
type Bot struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	WebhookSet bool   `json:"webhook_set"`
	webhookURL string
	secret     string
}

// Message is one simulated customer message or one provider send received from the connector.
type Message struct {
	Seq       int64  `json:"seq"`
	Platform  string `json:"platform"`
	AccountID string `json:"account_id"`
	Customer  string `json:"customer"`
	Direction string `json:"direction"`
	Text      string `json:"text"`
	// Attachment is set for an outbound media send and describes what the mock downloaded from the sent URL.
	Attachment *Attachment `json:"attachment,omitempty"`
	Status     int         `json:"status"`
	At         time.Time   `json:"at"`
}

// maxMessages bounds the in-memory message log; older entries are dropped.
const maxMessages = 20000

type Server struct {
	cfg    Config
	client *http.Client
	// fetch downloads outbound attachment URLs: the plain client, or a public-only one in tunnel mode.
	fetch *http.Client

	mu        sync.Mutex
	saveMu    sync.Mutex
	pages     []*Page
	bots      map[string]*Bot
	codes     map[string]string // OAuth code → redirect_uri, single use
	scopes    []string          // asked for by the last consent dialog
	userToks  map[string]bool   // issued short- and long-lived user tokens
	messages  []Message
	seq       int64
	updateID  int64
	faults    Faults
	counters  map[string]int64
	startedAt time.Time

	tenantCache tenantSnapshot
	jobs        []*bulkJob
	videos      map[string]*mockVideo
}

// New returns a mock. With cfg.StateFile set it restores the saved bots; use NewWithState to see a load error.
func New(cfg Config) *Server {
	s, err := NewWithState(cfg)
	if err != nil {
		log.Printf("mock state not loaded: %v", err)
	}
	return s
}

// NewWithState returns a mock and the error of loading cfg.StateFile, if any (the mock then starts empty).
func NewWithState(cfg Config) (*Server, error) {
	if cfg.Pages <= 0 {
		cfg.Pages = 3
	}
	cfg.ConnectorURL = strings.TrimRight(cfg.ConnectorURL, "/")
	cfg.MediaURL = strings.TrimRight(cfg.MediaURL, "/")
	s := &Server{cfg: cfg, client: &http.Client{Timeout: 15 * time.Second}, bots: map[string]*Bot{}, codes: map[string]string{}, userToks: map[string]bool{}, counters: map[string]int64{}, startedAt: time.Now(), videos: map[string]*mockVideo{}}
	s.fetch = s.client
	if cfg.TunnelBotAPIOnly {
		s.fetch = publicOnlyClient()
	}
	for i := 1; i <= cfg.Pages; i++ {
		id := PageID(i)
		// Deterministic Page tokens keep connector-stored credentials valid across mock restarts.
		s.pages = append(s.pages, &Page{ID: id, Name: "Mock Shop " + strconv.Itoa(i), token: s.derive("page:" + id)})
	}
	var err error
	if cfg.StateFile != "" {
		err = s.loadState()
	}
	return s, err
}

// PageID returns the ID of the i-th simulated Page (1-based).
func PageID(i int) string { return strconv.Itoa(1000000000000000 + i) }

func (s *Server) derive(label string) string {
	mac := hmac.New(sha256.New, s.cfg.AppSecret)
	mac.Write([]byte(label))
	return "mock-" + hex.EncodeToString(mac.Sum(nil))[:40]
}

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", s.ui)
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	m.HandleFunc("GET /mock/state", s.state)
	m.HandleFunc("GET /mock/messages", s.listMessages)
	m.HandleFunc("GET /mock/stats", s.stats)
	m.HandleFunc("GET /mock/faults", s.getFaults)
	m.HandleFunc("PUT /mock/faults", s.putFaults)
	m.HandleFunc("POST /mock/customers/facebook", s.customerHandler("facebook"))
	m.HandleFunc("POST /mock/customers/telegram", s.customerHandler("telegram"))
	m.HandleFunc("GET /mock/telegram/webhook", s.telegramWebhook)
	m.HandleFunc("GET /mock/tenants", s.listTenants)
	m.HandleFunc("POST /mock/bulk", s.startBulk)
	m.HandleFunc("GET /mock/bulk", s.listBulk)
	m.HandleFunc("POST /mock/bulk/{id}/cancel", s.cancelBulk)
	m.HandleFunc("GET /{version}/dialog/oauth", s.dialog)
	m.HandleFunc("GET /{version}/oauth/access_token", s.accessToken)
	m.HandleFunc("GET /{version}/me/accounts", s.accounts)
	m.HandleFunc("POST /{version}/{page}/subscribed_apps", s.subscribe)
	m.HandleFunc("DELETE /{version}/{page}/subscribed_apps", s.unsubscribe)
	m.HandleFunc("POST /{version}/{page}/messages", s.sendFacebook)
	m.HandleFunc("POST /{version}/{page}/{edge}", s.publishing)
	m.HandleFunc("GET /{version}/{psid}", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fields") == "status" {
			s.videoStatus(w, r)
			return
		}
		if r.PathValue("psid") == "debug_token" {
			s.debugToken(w, r)
			return
		}
		s.facebookProfile(w, r)
	})
	m.HandleFunc("GET /media/{name}", s.mediaFile)
	m.HandleFunc("POST /{bot}/{method}", s.botAPI)
	// Bot API file downloads (/file/bot<token>/<path>) overlap the Graph patterns, so they are routed first.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.TunnelBotAPIOnly && viaProxy(r) && !botAPIRequest(r) {
			http.NotFound(w, r)
			return
		}
		if rest, ok := strings.CutPrefix(r.URL.Path, "/file/"); ok && r.Method == http.MethodGet {
			bot, path, _ := strings.Cut(rest, "/")
			s.telegramFile(w, r, bot, path)
			return
		}
		m.ServeHTTP(w, r)
	})
}

// viaProxy reports whether a request arrived through a proxy or tunnel (cloudflared adds Cf-Connecting-Ip and
// X-Forwarded-For); local browser and curl requests carry none of these headers.
func viaProxy(r *http.Request) bool {
	for _, h := range []string{"Cf-Connecting-Ip", "Cf-Ray", "X-Forwarded-For", "Forwarded", "X-Real-Ip"} {
		if r.Header.Get(h) != "" {
			return true
		}
	}
	return false
}

// botAPIRequest reports whether a request is a Bot API method call or the health check.
func botAPIRequest(r *http.Request) bool {
	if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
		return true
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	return r.Method == http.MethodPost && len(parts) == 2 && botToken.MatchString(parts[0]) && parts[1] != ""
}

func (s *Server) record(m Message) Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	m.Seq = s.seq
	s.messages = append(s.messages, m)
	if len(s.messages) > maxMessages {
		s.messages = append([]Message(nil), s.messages[len(s.messages)-maxMessages:]...)
	}
	return m
}

func (s *Server) count(key string) {
	s.mu.Lock()
	s.counters[key]++
	s.mu.Unlock()
}

func (s *Server) state(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pages := make([]Page, 0, len(s.pages))
	for _, p := range s.pages {
		pages = append(pages, *p)
	}
	bots := make([]Bot, 0, len(s.bots))
	for _, b := range s.bots {
		bots = append(bots, *b)
	}
	writeJSON(w, http.StatusOK, map[string]any{"app_id": s.cfg.AppID, "pages": pages, "bots": bots})
}

// listMessages returns messages with seq greater than ?after, optionally filtered by ?platform, ?account and ?customer.
func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit <= 0 || limit > maxMessages {
		limit = 500
	}
	s.mu.Lock()
	out := []Message{}
	for _, m := range s.messages {
		if m.Seq <= after || (q.Get("platform") != "" && m.Platform != q.Get("platform")) || (q.Get("account") != "" && m.AccountID != q.Get("account")) || (q.Get("customer") != "" && m.Customer != q.Get("customer")) {
			continue
		}
		out = append(out, m)
		if len(out) == limit {
			break
		}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}

func (s *Server) stats(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	counters := make(map[string]int64, len(s.counters))
	for k, v := range s.counters {
		counters[k] = v
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"uptime_seconds": int64(time.Since(s.startedAt).Seconds()), "counters": counters})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(r *http.Request, v any) bool {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v) == nil
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}
