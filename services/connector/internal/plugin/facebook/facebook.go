package facebook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"net/url"
	"strings"
	"time"
)

// FacebookPlugin is the Facebook Page platform: webhook parsing here, provider calls through the embedded Graph
// client. The zero value parses webhooks only.
type FacebookPlugin struct {
	*Graph
	App plugin.App
}

func (FacebookPlugin) Describe() plugin.Descriptor {
	return plugin.Descriptor{Platform: "facebook", ChannelKinds: []string{"page"}, Auth: plugin.AuthOAuthCode, Webhook: plugin.WebhookPerApp,
		Messaging:  &plugin.MessagingSpec{Scopes: []string{"pages_show_list", "pages_messaging", "pages_manage_metadata"}, ReplyWindowSeconds: 24 * 60 * 60, MediaKinds: []string{"image", "video", "file"}},
		Publishing: publishingSpec()}
}

func (p FacebookPlugin) Application() plugin.App { return p.App }

// ValidConnection: the Page belongs to this app, carries no bot token, and a consent session cannot also unsubscribe.
func (p FacebookPlugin) ValidConnection(c plugin.ConnectionConfig) bool {
	return c.AppID == p.App.ID && c.BotToken == "" && !(c.OAuthSessionID != "" && c.UnsubscribeOnDisable)
}

func (FacebookPlugin) SignatureHeader() string { return "X-Hub-Signature-256" }
func (FacebookPlugin) Verify(body []byte, signature string, secret []byte) error {
	if len(secret) == 0 || !strings.HasPrefix(signature, "sha256=") {
		return errors.New("invalid signature")
	}
	got, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil {
		return errors.New("invalid signature")
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return errors.New("invalid signature")
	}
	return nil
}
func (FacebookPlugin) Challenge(q url.Values, token string) (string, error) {
	if token == "" || q.Get("hub.mode") != "subscribe" || !hmac.Equal([]byte(q.Get("hub.verify_token")), []byte(token)) || q.Get("hub.challenge") == "" {
		return "", errors.New("invalid challenge")
	}
	return q.Get("hub.challenge"), nil
}
func (FacebookPlugin) Parse(body []byte, received time.Time) ([]plugin.Item, error) {
	var batch webhookBatch
	if json.Unmarshal(body, &batch) != nil || batch.Object != "page" || len(batch.Entry) == 0 {
		return nil, errors.New("invalid batch")
	}
	result := []plugin.Item{}
	for _, entry := range batch.Entry {
		if len(result) >= 1000 {
			return nil, errors.New("batch limit")
		}
		if len(entry.Messaging) == 0 {
			result = append(result, plugin.Item{AccountID: entry.ID, Reason: "unsupported_entry"})
		}
		for _, raw := range entry.Messaging {
			if len(result) >= 1000 {
				return nil, errors.New("batch limit")
			}
			var m messagingEvent
			item := plugin.Item{AccountID: entry.ID}
			if json.Unmarshal(raw, &m) != nil {
				item.Reason = "malformed_item"
				result = append(result, item)
				continue
			}
			e := messaging.MessageReceived{Platform: "facebook", AccountID: entry.ID, Sender: m.Sender.ID, Recipient: m.Recipient.ID, ConversationKey: m.Sender.ID, Direction: messaging.DirectionInbound, SourceAt: time.UnixMilli(m.Timestamp), Meta: events.Meta{OccurredAt: received}, Acquisition: "webhook", Purpose: "live"}
			if m.Message == nil {
				switch {
				case len(m.Reaction) > 0:
					item.Reason = "unsupported_reaction"
				case len(m.Read) > 0:
					item.Reason = "unsupported_read"
				case len(m.Delivery) > 0:
					item.Reason = "unsupported_delivery"
				default:
					item.Reason = "unsupported_event"
				}
			} else {
				e.MessageID = m.Message.MID
				e.SourceIdentity = "message:" + m.Message.MID
				e.Text = m.Message.Text
				e.ReplyTo = m.Message.Reply.MID
				if m.Message.Echo {
					e.Direction = messaging.DirectionOutbound
					e.ConversationKey = m.Recipient.ID
				}
				// Every attachment is a placeholder kind; its CDN URL is kept as a remote reference that the inbound
				// service seals before storage and the relay registers with the media service.
				for i, a := range m.Message.Attachments {
					kind := a.Type
					if kind == "image" && (len(a.Payload.StickerID) > 0 || len(m.Message.StickerID) > 0) {
						kind = "sticker"
					}
					if !messaging.MediaKinds[kind] {
						item.Reason = "unsupported_attachment"
					}
					e.UnsupportedMedia = append(e.UnsupportedMedia, kind)
					if stored := storedKinds[kind]; stored != "" && validRemoteURL(a.Payload.URL) {
						item.Media = append(item.Media, plugin.RemoteMedia{Index: i, Kind: stored, URL: a.Payload.URL})
					}
				}
				if len(e.UnsupportedMedia) > 0 {
					e.Text = ""
				}
				if len(e.UnsupportedMedia) > messaging.MaxUnsupportedMedia {
					item.Reason = "unsupported_attachment"
				}
				if e.MessageID == "" || (e.Text == "" && len(e.UnsupportedMedia) == 0) || len([]rune(e.Text)) > messaging.MaxTextRunes || m.Timestamp <= 0 || e.Sender == "" || len(e.Sender) > 255 || e.Recipient == "" || len(e.Recipient) > 255 || entry.ID == "" || (!m.Message.Echo && e.Recipient != entry.ID) || (m.Message.Echo && e.Sender != entry.ID) {
					item.Reason = "invalid_message"
				}
			}
			item.Event = e
			result = append(result, item)
		}
	}
	return result, nil
}

// storedKinds maps placeholder kinds to the media service kind: audio is stored as a file, a sticker as an image.
var storedKinds = map[string]string{"image": "image", "video": "video", "file": "file", "audio": "file", "sticker": "image"}

// validRemoteURL accepts a bounded absolute https URL; the media service enforces its host allowlist.
func validRemoteURL(raw string) bool {
	if raw == "" || len(raw) > 4096 {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

var _ plugin.Plugin = FacebookPlugin{}
var _ plugin.Webhook = FacebookPlugin{}
