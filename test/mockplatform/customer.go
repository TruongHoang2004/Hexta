package mockplatform

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type customerInput struct {
	AccountID string `json:"account_id"`
	Customer  string `json:"customer"`
	Text      string `json:"text"`
	Media     string `json:"media"`
}

func (in customerInput) valid() bool {
	text := strings.TrimSpace(in.Text)
	_, media := mediaFixtures[in.Media]
	return in.AccountID != "" && in.Customer != "" && len(in.Customer) <= 64 && (media || (text != "" && len([]rune(in.Text)) <= 4000)) && (in.Media == "" || media)
}

func (in customerInput) shown() string {
	if in.Media != "" {
		return "[" + in.Media + "]"
	}
	return in.Text
}

// customerError is a rejected customer message with the HTTP status the handler answers with.
type customerError struct {
	code int
	msg  string
}

// deliverCustomer sends one simulated customer message to the connector and records it in the message log. It
// returns the connector's webhook status (0 when unreachable) and the provider message or update ID.
func (s *Server) deliverCustomer(platform string, in customerInput) (int, string, *customerError) {
	if !in.valid() {
		return 0, "", &customerError{http.StatusBadRequest, "account_id, customer and text or media=image|video|file are required"}
	}
	if platform == "telegram" {
		chat, err := strconv.ParseInt(in.Customer, 10, 64)
		if err != nil || chat <= 0 {
			return 0, "", &customerError{http.StatusBadRequest, "customer must be a positive numeric chat ID"}
		}
		s.mu.Lock()
		b := s.bots[in.AccountID]
		var target, secret string
		if b != nil {
			target, secret = b.webhookURL, b.secret
		}
		s.updateID++
		update := s.updateID
		s.mu.Unlock()
		if target == "" {
			return 0, "", &customerError{http.StatusConflict, "bot is unknown or has no webhook; connect it in Hexta first"}
		}
		status := s.post(target, TelegramUpdate(update, chat, update, in.Text, in.Media, time.Now()), map[string]string{TelegramSecretHeader: secret}, "telegram.customer")
		s.record(Message{Platform: "telegram", AccountID: in.AccountID, Customer: in.Customer, Direction: "inbound", Text: in.shown(), Status: status, At: time.Now()})
		return status, strconv.FormatInt(update, 10), nil
	}
	s.mu.Lock()
	known, subscribed := false, false
	for _, p := range s.pages {
		if p.ID == in.AccountID {
			known, subscribed = true, p.Subscribed
		}
	}
	s.mu.Unlock()
	// A Page this mock does not simulate (a real connection) is allowed only when it is an enabled Facebook
	// connection in the connector database: the webhook is then signed with the shared app secret.
	if !(known && subscribed) && !(!known && s.directFacebook(in.AccountID)) {
		return 0, "", &customerError{http.StatusConflict, "page is unknown or not subscribed; connect it in Hexta first"}
	}
	mid := "m_customer_" + randomHex(12)
	status := s.deliverFacebook(FacebookMessage(in.AccountID, in.Customer, mid, in.Text, in.Media, s.facebookMediaURL(mediaFixtures[in.Media], mid), time.Now()), "facebook.customer")
	s.record(Message{Platform: "facebook", AccountID: in.AccountID, Customer: in.Customer, Direction: "inbound", Text: in.shown(), Status: status, At: time.Now()})
	return status, mid, nil
}

func (s *Server) customerHandler(platform string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in customerInput
		if !decodeJSON(r, &in) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
			return
		}
		status, id, cerr := s.deliverCustomer(platform, in)
		if cerr != nil {
			writeJSON(w, cerr.code, map[string]string{"error": cerr.msg})
			return
		}
		if platform == "telegram" {
			writeJSON(w, http.StatusOK, map[string]any{"webhook_status": status, "update_id": id})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"webhook_status": status, "message_id": id})
	}
}

func (s *Server) deliverFacebook(body []byte, counter string) int {
	return s.post(s.cfg.ConnectorURL+"/webhooks/facebook", body, map[string]string{"X-Hub-Signature-256": SignFacebook(s.cfg.AppSecret, body)}, counter)
}

// post delivers one webhook and returns the HTTP status, or 0 when the connector was unreachable.
func (s *Server) post(target string, body []byte, headers map[string]string, counter string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		s.count(counter + ".error")
		return 0
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := s.client.Do(req)
	if err != nil {
		s.count(counter + ".error")
		return 0
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	s.count(counter + "." + strconv.Itoa(res.StatusCode))
	return res.StatusCode
}
