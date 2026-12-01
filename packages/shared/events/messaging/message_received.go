// Package messaging holds conversation events.
package messaging

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
)

// MessageReceivedTopic carries MessageReceived. Producer: connector. Consumer: API ingress (inbox).
const MessageReceivedTopic = "hexta.ingress.received.v1"

// Directions. Outbound marks a provider echo of a message the account itself sent; it never opens a turn.
const (
	DirectionInbound  = "inbound"
	DirectionOutbound = "outbound"
)

const (
	MaxTextRunes        = 4000
	MaxUnsupportedMedia = 10
	// MaxSenderNameRunes bounds SenderName; it fits the API thread display_name column (varchar(120)).
	MaxSenderNameRunes = 100
)

// MediaKinds are the attachment kinds a message may report as placeholders (UnsupportedMedia).
var MediaKinds = map[string]bool{"image": true, "video": true, "audio": true, "file": true, "sticker": true}

// StoredMediaKinds are the kinds of a MediaItem: objects the media service stores (audio is stored as a file).
var StoredMediaKinds = map[string]bool{"image": true, "video": true, "file": true}

// MediaItem references one attachment registered with the media service. The media service owns the bytes and
// their processing status; the event carries only the id and kind.
type MediaItem struct {
	MediaID string `json:"media_id"`
	Kind    string `json:"kind"`
}

// MessageReceived is one provider message observed on one connection. Messages are text; a media-only message
// carries no text and lists its media kinds so the inbox can show a placeholder.
type MessageReceived struct {
	events.Meta
	Platform          string `json:"platform"`
	ConnectionID      string `json:"connection_id"`
	ConnectionVersion int64  `json:"connection_version"`
	AccountID         string `json:"external_account_id"`
	ConversationKey   string `json:"external_conversation_key"`
	MessageID         string `json:"external_message_id,omitempty"`
	SourceIdentity    string `json:"source_identity"`
	SourceRevision    string `json:"source_revision,omitempty"`
	Sender            string `json:"sender"`
	Recipient         string `json:"recipient"`
	Direction         string `json:"direction"`
	Text              string `json:"text,omitempty"`
	ReplyTo           string `json:"reply_to,omitempty"`
	// UnsupportedMedia lists media kinds of a message without text; empty for a text message. It stays set when
	// Media is present, so a consumer that does not read Media still renders the placeholder.
	UnsupportedMedia []string `json:"unsupported_media_kinds,omitempty"`
	// Media lists the attachments registered with the media service, in attachment order (additive and optional).
	// Attachments that could not be registered are absent; UnsupportedMedia still lists every kind.
	Media       []MediaItem `json:"media,omitempty"`
	SourceAt    time.Time   `json:"source_timestamp"`
	Acquisition string      `json:"acquisition"`
	Purpose     string      `json:"purpose"`
	// SenderName is the customer's provider display name (additive and optional, so older events stay valid).
	// Producers pass it through SanitizeSenderName; it is absent when the provider gave none or a lookup failed.
	// It is customer data: never log it.
	SenderName string `json:"sender_name,omitempty"`
	// SenderAvatarMediaID is the customer's avatar registered with the media service (additive and optional).
	SenderAvatarMediaID string `json:"sender_avatar_media_id,omitempty"`
}

// SanitizeSenderName trims a provider display name, drops control, format and invalid UTF-8 characters, collapses
// inner whitespace runs to one space and truncates to MaxSenderNameRunes. The result always passes Validate.
func SanitizeSenderName(name string) string {
	var b strings.Builder
	runes, space := 0, false
	for _, r := range strings.ToValidUTF8(name, "") {
		if unicode.IsSpace(r) {
			space = runes > 0
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		need := 1
		if space {
			need = 2
		}
		if runes+need > MaxSenderNameRunes {
			break
		}
		if space {
			b.WriteByte(' ')
			runes++
			space = false
		}
		b.WriteRune(r)
		runes++
	}
	return b.String()
}

// validSenderName accepts an empty name or one SanitizeSenderName would leave unchanged in kind: valid UTF-8, at most
// MaxSenderNameRunes, no surrounding whitespace and no control or format characters.
func validSenderName(name string) bool {
	if name == "" {
		return true
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxSenderNameRunes || strings.TrimSpace(name) != name {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

// validMediaItems accepts at most one item per reported placeholder kind, each with a distinct UUID and a stored kind.
func validMediaItems(items []MediaItem, placeholders int) bool {
	if len(items) > placeholders {
		return false
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if !StoredMediaKinds[item.Kind] || !events.ValidUUID(item.MediaID) || seen[item.MediaID] {
			return false
		}
		seen[item.MediaID] = true
	}
	return true
}

// Key orders messages per conversation of one connection.
func (e MessageReceived) Key() string {
	return events.Hash(e.TenantID, e.ConnectionID, e.ConversationKey)
}

// Identity is the idempotency key of the provider message revision.
func (e MessageReceived) Identity() string {
	return events.Hash(e.ConnectionID, e.SourceIdentity, e.SourceRevision)
}

func (e MessageReceived) Validate() error {
	if err := e.Meta.Validate(); err != nil {
		return err
	}
	if !events.ValidUUID(e.ConnectionID) || e.ConnectionVersion < 1 || !events.Platforms[e.Platform] {
		return errors.New("invalid message connection")
	}
	if e.AccountID == "" || e.ConversationKey == "" || e.SourceIdentity == "" || e.Sender == "" || e.Recipient == "" || e.SourceAt.IsZero() {
		return errors.New("invalid message source")
	}
	if e.Direction != DirectionInbound && e.Direction != DirectionOutbound {
		return errors.New("invalid message direction")
	}
	if e.Acquisition != "webhook" && e.Acquisition != "poll" {
		return errors.New("invalid message acquisition")
	}
	if e.Purpose != "live" && e.Purpose != "history" && e.Purpose != "reconciliation" {
		return errors.New("invalid message purpose")
	}
	if !validSenderName(e.SenderName) {
		return errors.New("invalid sender name")
	}
	if e.SenderAvatarMediaID != "" && !events.ValidUUID(e.SenderAvatarMediaID) {
		return errors.New("invalid sender avatar")
	}
	if !validMediaItems(e.Media, len(e.UnsupportedMedia)) {
		return errors.New("invalid message media")
	}
	if len(e.UnsupportedMedia) > 0 {
		if e.Text != "" || len(e.UnsupportedMedia) > MaxUnsupportedMedia {
			return errors.New("invalid message media")
		}
		for _, kind := range e.UnsupportedMedia {
			if !MediaKinds[kind] {
				return errors.New("invalid message media")
			}
		}
		return nil
	}
	if e.Text == "" || !utf8.ValidString(e.Text) || utf8.RuneCountInString(e.Text) > MaxTextRunes {
		return errors.New("invalid message text")
	}
	return nil
}
