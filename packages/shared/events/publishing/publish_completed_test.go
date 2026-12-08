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
