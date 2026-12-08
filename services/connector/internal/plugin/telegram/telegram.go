// Package telegram is the Telegram Bot API adapter: per-connection webhook verification, private-chat update
// normalization and Bot API calls. Bot Tokens and webhook secrets never appear in returned errors or events.
package telegram

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// AppID is the connector app identity shared by all Telegram connections; each bot has its own credential.
const AppID = "telegram"

// SecretHeader carries the per-connection secret_token registered through setWebhook.
const SecretHeader = "X-Telegram-Bot-Api-Secret-Token"

// TelegramPlugin is the Telegram bot platform: webhook parsing here, Bot API calls through the embedded client. The
// zero value parses webhooks only.
type TelegramPlugin struct{ *BotAPI }

func (TelegramPlugin) Describe() plugin.Descriptor {
	return plugin.Descriptor{Platform: "telegram", ChannelKinds: []string{"bot"}, Auth: plugin.AuthStaticToken, Webhook: plugin.WebhookPerChannel,
		Messaging: &plugin.MessagingSpec{MediaKinds: []string{"image", "video", "file"}}}
}

// ValidConnection: a Bot Token is accepted only to enable a connection whose account is that token's bot.
func (TelegramPlugin) ValidConnection(c plugin.ConnectionConfig) bool {
	if c.AppID != AppID || c.OAuthSessionID != "" || c.CredentialRef != "" || !ValidBotID(c.AccountID) {
		return false
	}
	return c.BotToken == "" || (c.Enabled && ValidToken(c.BotToken) && TokenBotID(c.BotToken) == c.AccountID)
}

func (TelegramPlugin) ValidToken(token string) bool { return ValidToken(token) }

func (TelegramPlugin) SignatureHeader() string { return SecretHeader }

// Verify compares the secret header with the connection's webhook secret in constant time.
func (TelegramPlugin) Verify(_ []byte, header string, secret []byte) error {
	if len(secret) == 0 || subtle.ConstantTimeCompare([]byte(header), secret) != 1 {
		return errors.New("invalid secret token")
	}
	return nil
}

func (TelegramPlugin) Challenge(url.Values, string) (string, error) { return "", plugin.ErrUnsupported }

// mediaKinds maps Telegram message fields to placeholder kinds, in placeholder order. The connector never downloads
// media itself; the media service fetches registered files.
var mediaKinds = []struct {
	field, kind string
}{{"photo", "image"}, {"video", "video"}, {"animation", "video"}, {"video_note", "video"}, {"audio", "audio"}, {"voice", "audio"}, {"document", "file"}, {"sticker", "sticker"}}

// Parse normalizes one webhook Update. Updates name the chat but not the bot, so AccountID and Recipient stay empty
// and the inbound service binds them from the per-connection webhook URL. Non-message updates and non-private chats
// return no items: they are dropped before the outbox and acknowledged so Telegram does not retry them.
func (TelegramPlugin) Parse(body []byte, received time.Time) ([]plugin.Item, error) {
	var update struct {
		UpdateID *int64          `json:"update_id"`
		Message  json.RawMessage `json:"message"`
	}
	if json.Unmarshal(body, &update) != nil || update.UpdateID == nil {
		return nil, errors.New("invalid update")
	}
	if len(update.Message) == 0 || string(update.Message) == "null" {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	var m struct {
		MessageID int64 `json:"message_id"`
		Date      int64 `json:"date"`
		From      *struct {
			ID        int64  `json:"id"`
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
			Username  string `json:"username"`
		} `json:"from"`
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
		Text  *string `json:"text"`
		Reply *struct {
			MessageID int64 `json:"message_id"`
		} `json:"reply_to_message"`
	}
	if json.Unmarshal(update.Message, &fields) != nil || json.Unmarshal(update.Message, &m) != nil {
		return []plugin.Item{{Reason: "malformed_item"}}, nil
	}
	if m.Chat.Type != "private" {
		return nil, nil
	}
	chat := strconv.FormatInt(m.Chat.ID, 10)
	sender := chat
	if m.From != nil && m.From.ID != 0 {
		sender = strconv.FormatInt(m.From.ID, 10)
	}
	e := messaging.MessageReceived{Platform: "telegram", Sender: sender, ConversationKey: chat, Direction: messaging.DirectionInbound, SourceAt: time.Unix(m.Date, 0).UTC(), Meta: events.Meta{OccurredAt: received}, Acquisition: "webhook", Purpose: "live"}
	if m.From != nil {
		e.SenderName = senderName(m.From.FirstName, m.From.LastName, m.From.Username)
	}
	item := plugin.Item{}
	if m.MessageID > 0 {
		e.MessageID = strconv.FormatInt(m.MessageID, 10)
		// message_id is unique only within a chat.
		e.SourceIdentity = "message:" + chat + ":" + e.MessageID
	}
	if m.Reply != nil && m.Reply.MessageID > 0 {
		e.ReplyTo = strconv.FormatInt(m.Reply.MessageID, 10)
	}
	for _, media := range mediaKinds {
		raw, ok := fields[media.field]
		if !ok {
			continue
		}
		if ref, ok := remoteMedia(media.field, raw, fields); ok {
			ref.Index = len(e.UnsupportedMedia)
			item.Media = append(item.Media, ref)
		}
		e.UnsupportedMedia = append(e.UnsupportedMedia, media.kind)
	}
	switch {
	case len(e.UnsupportedMedia) > 0:
		// Captions are dropped with the media; only the placeholder kinds are kept.
	case m.Text != nil:
		e.Text = *m.Text
		if len([]rune(e.Text)) > messaging.MaxTextRunes {
			item.Reason = "text_too_long"
		}
	default:
		item.Reason = "unsupported_event"
	}
	if e.MessageID == "" || m.Date <= 0 || m.Chat.ID == 0 || (len(e.UnsupportedMedia) == 0 && e.Text == "" && item.Reason == "") {
		item.Reason = "invalid_message"
	}
	item.Event = e
	return []plugin.Item{item}, nil
}

// storedKinds maps Telegram media fields to the media service kind. Stickers are not registered.
var storedKinds = map[string]string{"photo": "image", "video": "video", "animation": "video", "video_note": "video", "audio": "file", "voice": "file", "document": "file"}

// telegramFile is the common shape of Telegram's Video, Animation, VideoNote, Audio, Voice, Document and PhotoSize.
type telegramFile struct {
	FileID   string `json:"file_id"`
	FileSize int64  `json:"file_size"`
	FileName string `json:"file_name"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// remoteMedia returns the file reference of one media field. A photo uses its largest size. Files over the Bot API
// getFile limit, malformed fields and the document Telegram duplicates next to an animation are skipped; they stay
// placeholders.
func remoteMedia(field string, raw json.RawMessage, fields map[string]json.RawMessage) (plugin.RemoteMedia, bool) {
	kind := storedKinds[field]
	if kind == "" {
		return plugin.RemoteMedia{}, false
	}
	if _, animation := fields["animation"]; field == "document" && animation {
		return plugin.RemoteMedia{}, false
	}
	var f telegramFile
	if field == "photo" {
		var sizes []telegramFile
		if json.Unmarshal(raw, &sizes) != nil {
			return plugin.RemoteMedia{}, false
		}
		for _, s := range sizes {
			if s.FileID != "" && (f.FileID == "" || s.Width*s.Height > f.Width*f.Height || (s.Width*s.Height == f.Width*f.Height && s.FileSize > f.FileSize)) {
				f = s
			}
		}
		f.FileName = ""
	} else if json.Unmarshal(raw, &f) != nil {
		return plugin.RemoteMedia{}, false
	}
	if f.FileID == "" || len(f.FileID) > 512 || f.FileSize < 0 || f.FileSize > plugin.MaxTelegramFileBytes {
		return plugin.RemoteMedia{}, false
	}
	return plugin.RemoteMedia{Kind: kind, FileID: f.FileID, FileSize: f.FileSize, Filename: filenameHint(f.FileName)}, true
}

// filenameHint bounds a provider file name to 255 bytes of valid UTF-8; the media service sanitizes it further.
func filenameHint(name string) string {
	name = strings.ToValidUTF8(strings.TrimSpace(name), "")
	for len(name) > 255 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// senderName is the sender's "first last" name, falling back to @username; empty when Telegram sent neither.
func senderName(first, last, username string) string {
	if name := messaging.SanitizeSenderName(first + " " + last); name != "" {
		return name
	}
	if username = messaging.SanitizeSenderName(username); username != "" {
		return messaging.SanitizeSenderName("@" + username)
	}
	return ""
}

var _ plugin.Plugin = TelegramPlugin{}
var _ plugin.Webhook = TelegramPlugin{}
