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

// Post formats. A photo has one image, an album 2 to MaxAlbumMedia images, a video or reel one video; none of them
// carries a link.
const (
	FormatVideo = "video"
	FormatReel  = "reel"
	FormatText  = "text"
	FormatLink  = "link"
	FormatPhoto = "photo"
	FormatAlbum = "album"
)

const (
	MaxTextRunes = 63206
	MaxLinkBytes = 2048
	// MaxAlbumMedia is the most photos one post carries.
	MaxAlbumMedia = 10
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
	// MediaIDs are media service objects of the tenant, in the order they are shown.
	MediaIDs []string `json:"media_ids,omitempty"`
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
	media := map[string]bool{}
	for _, id := range e.MediaIDs {
		if !events.ValidUUID(id) || media[id] {
			return invalid
		}
		media[id] = true
	}
	switch e.Format {
	case FormatPhoto, FormatVideo, FormatReel:
		if len(media) != 1 || e.LinkURL != "" {
			return invalid
		}
		return nil
	case FormatAlbum:
		if len(media) < 2 || len(media) > MaxAlbumMedia || e.LinkURL != "" {
			return invalid
		}
		return nil
	}
	if len(media) > 0 {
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
