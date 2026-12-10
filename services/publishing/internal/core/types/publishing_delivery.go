package types

import "time"

const (
	// PostMissedAfter is how late a post may still be sent.
	PostMissedAfter = 6 * time.Hour
	// PostResultGrace is how long after that deadline an attempt without a result becomes unknown; it outlasts the
	// connector's processing limit.
	PostResultGrace = 2 * time.Hour
)

// postRetryDelays are the automatic retries after a failure that certainly created nothing.
var postRetryDelays = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}

// Attempt statuses. sent means no result has arrived.
const (
	AttemptSent       = "sent"
	AttemptProcessing = "processing"
	AttemptPublished  = "published"
	AttemptFailed     = "failed"
	AttemptUnknown    = "unknown"
)

// PostAttempt is one publication request.
type PostAttempt struct {
	ID, TenantID, PostID, Status, ErrorCategory, ErrorCode, ExternalPostID string
	ExpiresAt, CreatedAt                                                   time.Time
	CompletedAt                                                            *time.Time
}

// PublishTarget is the current state of a post's channel. Connection is empty when none is connected.
type PublishTarget struct {
	TenantActive                    bool
	Platform, AccountID, Connection string
	Scopes                          []string
}

// PublishOutcome is what the connector reported for the current attempt.
type PublishOutcome struct {
	Status, ExternalPostID, ErrorCategory, ErrorCode string
	Retryable                                        bool
	RetryAfter                                       time.Duration
}

// DueAt is when the dispatcher should send a scheduled post.
func (p Post) DueAt() time.Time {
	if p.RetryAt != nil {
		return *p.RetryAt
	}
	if p.ScheduledAt != nil {
		return *p.ScheduledAt
	}
	return time.Time{}
}

func (p *Post) clearFailure() {
	p.RetryCount, p.RetryAt, p.ErrorCategory, p.ErrorCode = 0, nil, "", ""
}

// Dispatch marks the post as handed to the connector under a new attempt.
func (p *Post) Dispatch(attempt string) {
	p.Status, p.AttemptID, p.RetryAt = PostPublishing, attempt, nil
	p.ErrorCategory, p.ErrorCode, p.ExternalPostID = "", "", ""
	p.Version++
}

// Block fails a due post that must not be sent.
func (p *Post) Block(category, code string) {
	p.Status, p.RetryAt, p.ErrorCategory, p.ErrorCode = PostFailed, nil, category, code
	p.Version++
}

// Hold returns a due post to approval: whoever scheduled it may no longer publish it unapproved.
func (p *Post) Hold() {
	p.clearFailure()
	p.Status, p.ApprovedRevision = PostPendingApproval, 0
	p.Version++
}

// Apply records an outcome of the current attempt and reports whether the post changed. A final status is never
// overwritten, except that a late answer settles an unknown post.
func (p *Post) Apply(o PublishOutcome, now time.Time) bool {
	switch p.Status {
	case PostPublishing:
	case PostProcessing:
		if o.Status == AttemptProcessing {
			return false
		}
	case PostUnknown:
		if o.Status != AttemptPublished && o.Status != AttemptFailed {
			return false
		}
	default:
		return false
	}
	p.ErrorCategory, p.ErrorCode = o.ErrorCategory, o.ErrorCode
	if o.ExternalPostID != "" {
		p.ExternalPostID = o.ExternalPostID
	}
	switch o.Status {
	case AttemptProcessing:
		p.Status = PostProcessing
	case AttemptPublished:
		p.Status = PostPublished
	case AttemptUnknown:
		p.Status = PostUnknown
	case AttemptFailed:
		p.Status = PostFailed
		if o.Retryable && p.RetryCount < len(postRetryDelays) {
			at := now.Add(max(postRetryDelays[p.RetryCount], o.RetryAfter))
			p.Status, p.RetryAt = PostScheduled, &at
			p.RetryCount++
		}
	default:
		return false
	}
	p.Version++
	return true
}

// PublishNow makes a post due. An approval of the current content stays; without one the usual rules apply.
func (p *Post) PublishNow(access ChannelAccess, actor string, now time.Time) error {
	if !access.CanCreate() {
		return ErrPostForbidden
	}
	switch p.Status {
	case PostDraft, PostRejected, PostScheduled, PostFailed:
	default:
		return ErrPostTransition
	}
	p.ScheduledAt = &now
	p.Version++
	if p.ApprovedRevision == p.ContentRevision {
		p.clearFailure()
		p.Status, p.ScheduledBy = PostScheduled, actor
		return nil
	}
	return p.release(access, actor, now)
}

// Resolve settles an unknown post after a person checked the platform. Saying it does not exist allows publishing it
// again, so it needs the right to publish directly.
func (p *Post) Resolve(published bool, externalID string, access ChannelAccess) error {
	if !access.CanPublishDirectly() {
		return ErrPostForbidden
	}
	if p.Status != PostUnknown {
		return ErrPostTransition
	}
	p.Version++
	p.ErrorCategory, p.ErrorCode = "", ""
	if !published {
		p.Status, p.ErrorCode = PostFailed, "confirmed_not_published"
		return nil
	}
	p.Status = PostPublished
	if externalID != "" {
		p.ExternalPostID = externalID
	}
	return nil
}
