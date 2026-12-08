// Package publishing holds post publication events between the API and the connector.
package publishing

import (
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
)

// PublishRequestedTopic carries PublishRequested. Producer: API publishing dispatcher (outbox). Consumer: connector
// publisher.
const PublishRequestedTopic = "hexta.publishing.intent.v1"

// PublishRequestedEventType names PublishRequested rows in the API outbox.
const PublishRequestedEventType = "publishing.intent"

// Post formats. Media formats are added with media support.
const (
	FormatText = "text"
	FormatLink = "link"
)

const (
	MaxTextRunes = 63206
	MaxLinkBytes = 2048
)

// PublishRequested permits one publication of an immutable content snapshot to one channel. CorrelationID is required.
// It carries no credential and no media URL: the connector resolves both when it publishes.
type PublishRequested struct {
	events.Meta
	PostID    string `json:"post_id"`
	AttemptID string `json:"attempt_id"`
	ChannelID string `json:"channel_id"`
	Platform  string `json:"platform"`
	AccountID string `json:"account_id"`
	Format    string `json:"format"`
	Text      string `json:"text,omitempty"`
	LinkURL   string `json:"link_url,omitempty"`
	// ExpiresAt is the latest moment publication may still start.
	ExpiresAt time.Time `json:"expires_at"`
}

// Key keeps one channel's publications in order.
func (e PublishRequested) Key() string { return e.ChannelID }

func (e PublishRequested) Validate() error {
	invalid := errors.New("invalid publish request")
	if err := e.Meta.Validate(); err != nil {
		return err
	}
	if !events.ValidUUID(e.CorrelationID, e.TenantID, e.PostID, e.AttemptID, e.ChannelID) {
		return invalid
	}
	if !events.Platforms[e.Platform] || e.AccountID == "" || len(e.AccountID) > 64 || e.ExpiresAt.IsZero() {
		return invalid
	}
	if !utf8.ValidString(e.Text) || utf8.RuneCountInString(e.Text) > MaxTextRunes || len(e.LinkURL) > MaxLinkBytes {
		return invalid
	}
	switch e.Format {
	case FormatText:
		if strings.TrimSpace(e.Text) == "" || e.LinkURL != "" {
			return invalid
		}
	case FormatLink:
		u, err := url.Parse(e.LinkURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return invalid
		}
	default:
		return invalid
	}
	return nil
}
