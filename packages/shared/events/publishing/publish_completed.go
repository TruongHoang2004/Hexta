package publishing

import (
	"errors"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
)

// PublishCompletedTopic carries PublishCompleted. Producer: connector (outbox). Consumer: API publishing status.
const PublishCompletedTopic = "hexta.publishing.result.v1"

// Publication outcomes. Processing is an interim report. Unknown means the post may exist: it is never retried
// automatically.
const (
	StatusProcessing = "processing"
	StatusPublished  = "published"
	StatusFailed     = "failed"
	StatusUnknown    = "unknown"
)

// Error categories. Consumers must treat an unrecognized category as a generic failure. Only auth_expired concerns the
// whole connection; permission_missing affects publishing alone.
const (
	ErrorAuthExpired       = "auth_expired"
	ErrorPermissionMissing = "permission_missing"
	ErrorRateLimit         = "rate_limit"
	ErrorInvalidContent    = "invalid_content"
	ErrorChannelInactive   = "channel_inactive"
	ErrorExpired           = "expired"
	ErrorTransport         = "transport"
)

// PublishCompleted reports on one PublishRequested attempt.
type PublishCompleted struct {
	events.Meta
	PostID         string `json:"post_id"`
	AttemptID      string `json:"attempt_id"`
	ChannelID      string `json:"channel_id"`
	Status         string `json:"status"`
	ExternalPostID string `json:"external_post_id,omitempty"`
	ErrorCategory  string `json:"error_category,omitempty"`
	ErrorCode      string `json:"error_code,omitempty"`
	// Retryable: the provider certainly created nothing, so another attempt cannot duplicate the post.
	Retryable         bool `json:"retryable,omitempty"`
	RetryAfterSeconds int  `json:"retry_after_seconds,omitempty"`
}

// Key orders reports per post.
func (e PublishCompleted) Key() string { return e.PostID }

func (e PublishCompleted) Validate() error {
	invalid := errors.New("invalid publish outcome")
	if err := e.Meta.Validate(); err != nil {
		return err
	}
	if !events.ValidUUID(e.TenantID, e.PostID, e.AttemptID, e.ChannelID) {
		return invalid
	}
	if len(e.ExternalPostID) > 255 || len(e.ErrorCode) > 64 || e.RetryAfterSeconds < 0 || e.RetryAfterSeconds > 24*60*60 {
		return invalid
	}
	// Only a definite failure may be retried.
	if (e.Retryable || e.RetryAfterSeconds != 0) && e.Status != StatusFailed {
		return invalid
	}
	switch e.Status {
	case StatusProcessing:
		if e.ErrorCategory != "" {
			return invalid
		}
	case StatusPublished:
		if e.ErrorCategory != "" || e.ExternalPostID == "" {
			return invalid
		}
	case StatusFailed, StatusUnknown:
		if e.ErrorCategory == "" {
			return invalid
		}
	default:
		return invalid
	}
	return nil
}
