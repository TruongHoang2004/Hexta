package mockplatform

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// botToken matches the BotFather shape <bot id>:<secret>. Any well-formed token is accepted and creates its bot.
var botToken = regexp.MustCompile(`^bot([0-9]{1,20}):[A-Za-z0-9_-]{30,80}$`)

func botError(w http.ResponseWriter, status int, description string) {
	writeJSON(w, status, map[string]any{"ok": false, "error_code": status, "description": description})
}

func botOK(w http.ResponseWriter, result any) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": result})
}

// botAPI serves POST /bot<token>/<method> for the methods the connector calls.
func (s *Server) botAPI(w http.ResponseWriter, r *http.Request) {
	match := botToken.FindStringSubmatch(r.PathValue("bot"))
	if match == nil {
		botError(w, http.StatusNotFound, "Not Found")
		return
	}
	id := match[1]
	s.mu.Lock()
	b := s.bots[id]
	created := b == nil
	if created && s.cfg.TunnelBotAPIOnly && viaProxy(r) && len(s.bots) >= maxTunnelBots {
		s.mu.Unlock()
		botError(w, http.StatusTooManyRequests, "Too Many Requests: bot limit reached")
		return
	}
	if created {
		b = &Bot{ID: id, Username: "mock_" + id + "_bot"}
		s.bots[id] = b
	}
	s.mu.Unlock()
	if created {
		s.saveState()
	}
	switch r.PathValue("method") {
	case "getMe":
		n, _ := strconv.ParseInt(id, 10, 64)
		botOK(w, map[string]any{"id": n, "is_bot": true, "first_name": "Mock Bot " + id, "username": b.Username})
	case "setWebhook":
		var in struct {
			URL    string `json:"url"`
			Secret string `json:"secret_token"`
		}
		if !decodeJSON(r, &in) || !strings.HasPrefix(in.URL, "http") {
			botError(w, http.StatusBadRequest, "Bad Request: bad webhook: invalid URL")
			return
		}
		s.mu.Lock()
		b.webhookURL, b.secret, b.WebhookSet = in.URL, in.Secret, true
		s.mu.Unlock()
		s.saveState()
		botOK(w, true)
	case "deleteWebhook":
		s.mu.Lock()
		b.webhookURL, b.secret, b.WebhookSet = "", "", false
		s.mu.Unlock()
		s.saveState()
		botOK(w, true)
	case "sendMessage":
		s.sendTelegram(w, r, id, "")
	case "sendPhoto":
		s.sendTelegram(w, r, id, MediaImage)
	case "sendVideo":
		s.sendTelegram(w, r, id, MediaVideo)
	case "sendDocument":
		s.sendTelegram(w, r, id, MediaFile)
	case "getFile":
		var in struct {
			FileID string `json:"file_id"`
		}
		f, ok := fixtureByFileID(func() string { _ = decodeJSON(r, &in); return in.FileID }())
		if !ok {
			botError(w, http.StatusBadRequest, "Bad Request: invalid file_id")
			return
		}
		botOK(w, map[string]any{"file_id": f.FileID, "file_unique_id": "u-" + f.FileID, "file_size": len(fixtureBytes(f)), "file_path": f.Path})
	case "getUserProfilePhotos":
		botOK(w, map[string]any{"total_count": 1, "photos": [][]map[string]any{{{"file_id": fixtureAvatar.FileID, "file_unique_id": "u-avatar", "width": 128, "height": 128, "file_size": len(fixtureBytes(fixtureAvatar))}}}})
	default:
		botError(w, http.StatusNotFound, "Not Found: method not found")
	}
}

// telegramWebhook returns a bot's registered webhook URL and secret so the load generator can post updates directly.
// It exposes a mock-only secret on the mock's private port; real Telegram never reveals it.
func (s *Server) telegramWebhook(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	b := s.bots[r.URL.Query().Get("bot")]
	var target, secret string
	if b != nil {
		target, secret = b.webhookURL, b.secret
	}
	s.mu.Unlock()
	if target == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "bot is unknown or has no webhook"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": target, "secret_token": secret})
}

// telegramMediaFields is the parameter that carries the URL for each send method's media kind.
var telegramMediaFields = map[string]string{MediaImage: "photo", MediaVideo: "video", MediaFile: "document"}

// sendTelegram serves sendMessage (media empty) and sendPhoto/sendVideo/sendDocument with a URL Telegram fetches.
func (s *Server) sendTelegram(w http.ResponseWriter, r *http.Request, botID, media string) {
	var in map[string]any
	if !decodeJSON(r, &in) {
		botError(w, http.StatusBadRequest, "Bad Request: invalid request body")
		return
	}
	chatID := fmt.Sprint(in["chat_id"])
	text, _ := in["text"].(string)
	source, _ := in[telegramMediaFields[media]].(string)
	if media == "" && strings.TrimSpace(text) == "" {
		botError(w, http.StatusBadRequest, "Bad Request: message text is empty")
		return
	}
	if media != "" && source == "" {
		botError(w, http.StatusBadRequest, "Bad Request: there is no "+telegramMediaFields[media]+" in the request")
		return
	}
	chat, err := strconv.ParseInt(chatID, 10, 64)
	if err != nil || chat == 0 {
		botError(w, http.StatusBadRequest, "Bad Request: chat not found")
		return
	}
	fault := s.inject(r.Context(), botID)
	if fault == FaultMediaRejected && media == "" {
		fault = "" // a provider only refuses attachments
	}
	if fault != "" {
		s.count("telegram.send." + fault)
		switch fault {
		case FaultMediaRejected:
			botError(w, http.StatusBadRequest, "Bad Request: failed to get HTTP URL content")
		case FaultRateLimit:
			botError(w, http.StatusTooManyRequests, "Too Many Requests: retry after 1")
		case FaultBlocked:
			botError(w, http.StatusForbidden, "Forbidden: bot was blocked by the user")
		case FaultAuthExpired:
			botError(w, http.StatusUnauthorized, "Unauthorized")
		case FaultChatNotFound:
			botError(w, http.StatusBadRequest, "Bad Request: chat not found")
		default:
			botError(w, http.StatusInternalServerError, "Internal Server Error")
		}
		return
	}
	var attachment *Attachment
	if media != "" {
		a := s.fetchAttachment(r.Context(), media, source)
		if !a.Fetched {
			s.record(Message{Platform: "telegram", AccountID: botID, Customer: chatID, Direction: "outbound", Attachment: &a, Status: http.StatusBadRequest, At: time.Now()})
			s.count("telegram.send.media_rejected")
			botError(w, http.StatusBadRequest, "Bad Request: failed to get HTTP URL content")
			return
		}
		attachment = &a
	}
	m := s.record(Message{Platform: "telegram", AccountID: botID, Customer: chatID, Direction: "outbound", Text: text, Attachment: attachment, Status: http.StatusOK, At: time.Now()})
	s.count("telegram.send.ok")
	result := map[string]any{"message_id": m.Seq, "date": m.At.Unix(), "chat": map[string]any{"id": chat, "type": "private"}}
	if media == "" {
		result["text"] = text
	} else {
		result[telegramMediaFields[media]] = map[string]any{"file_id": "sent-" + strconv.FormatInt(m.Seq, 10)}
	}
	botOK(w, result)
}
