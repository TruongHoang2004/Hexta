package publishing

import (
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/google/uuid"
)

func TestPublishCompleted(t *testing.T) {
	id := uuid.NewString()
	base := PublishCompleted{Meta: events.NewMeta(id, id, time.Now()), PostID: id, AttemptID: id, ChannelID: id}
	for _, c := range []struct {
		name   string
		change func(*PublishCompleted)
		ok     bool
	}{
		{"processing", func(e *PublishCompleted) { e.Status = StatusProcessing }, true},
		{"published", func(e *PublishCompleted) { e.Status, e.ExternalPostID = StatusPublished, "1_2" }, true},
		{"retryable failure", func(e *PublishCompleted) {
			e.Status, e.ErrorCategory, e.Retryable, e.RetryAfterSeconds = StatusFailed, ErrorRateLimit, true, 60
		}, true},
		{"unknown", func(e *PublishCompleted) { e.Status, e.ErrorCategory = StatusUnknown, ErrorTransport }, true},
		{"published without id", func(e *PublishCompleted) { e.Status = StatusPublished }, false},
		{"unknown must not be retryable", func(e *PublishCompleted) {
			e.Status, e.ErrorCategory, e.Retryable = StatusUnknown, ErrorTransport, true
		}, false},
		{"failure without category", func(e *PublishCompleted) { e.Status = StatusFailed }, false},
		{"status", func(e *PublishCompleted) { e.Status = "sent" }, false},
	} {
		e := base
		c.change(&e)
		if (e.Validate() == nil) != c.ok {
			t.Error(c.name, e.Validate())
		}
	}
}

func TestPhotoRequests(t *testing.T) {
	now := time.Now()
	a, b := uuid.NewString(), uuid.NewString()
	base := PublishRequested{Meta: events.NewMeta(uuid.NewString(), uuid.NewString(), now), PostID: uuid.NewString(), AttemptID: uuid.NewString(),
		ChannelID: uuid.NewString(), Platform: "facebook", AccountID: "page", ExpiresAt: now.Add(time.Hour)}
	for _, c := range []struct {
		format, link string
		media        []string
		valid        bool
	}{
		{FormatPhoto, "", []string{a}, true},
		{FormatAlbum, "", []string{a, b}, true},
		{FormatPhoto, "", []string{a, b}, false},
		{FormatAlbum, "", []string{a}, false},
		{FormatAlbum, "", []string{a, a}, false},
		{FormatPhoto, "https://example.com", []string{a}, false},
		{FormatPhoto, "", []string{"https://example.com/a.jpg"}, false},
		{FormatText, "", []string{a}, false},
	} {
		e := base
		e.Format, e.LinkURL, e.MediaIDs, e.Text = c.format, c.link, c.media, "t"
		if (e.Validate() == nil) != c.valid {
			t.Error(c)
		}
	}
}
