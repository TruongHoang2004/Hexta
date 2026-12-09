package types

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Post statuses. publishing, processing, published and unknown are reached only through dispatch and delivery.
const (
	PostDraft           = "draft"
	PostPendingApproval = "pending_approval"
	PostRejected        = "rejected"
	PostScheduled       = "scheduled"
	PostPublishing      = "publishing"
	PostProcessing      = "processing"
	PostPublished       = "published"
	PostFailed          = "failed"
	PostUnknown         = "unknown"
	PostCancelled       = "cancelled"
)

// What an author asks for when creating a post.
const (
	PostIntentDraft    = "draft"
	PostIntentSchedule = "schedule"
	PostIntentSubmit   = "submit"
)

const (
	PostMaxText     = 63206
	PostMaxLink     = 2048
	PostMaxChannels = 50
	PostMaxMedia    = 10
	PostMaxNote     = 1000
	// PostMaxAhead bounds how far in the future a post may be scheduled.
	PostMaxAhead = 365 * 24 * time.Hour
	PostMaxList  = 500
)

var (
	ErrPostTransition = errors.New("the post cannot do this in its current state")
	ErrPostForbidden  = errors.New("your role on this channel does not allow this")
)

// Post is one piece of content for one channel. Version guards every change; ContentRevision counts content changes
// and ApprovedRevision names the revision an approver accepted (0: none).
type Post struct {
	ID, TenantID, ChannelID, BatchID, ClientRequestID string
	Content, LinkURL, Status                          string
	// MediaIDs are the post's images in order, or its one video. MediaKind is "image", "video" or empty; Reel posts the
	// video as a Reel.
	MediaIDs                                       []string
	MediaKind                                      string
	Reel                                           bool
	ScheduledAt                                    *time.Time
	Version, ContentRevision, ApprovedRevision     int64
	CreatedBy, ScheduledBy, ReviewedBy, ReviewNote string
	ReviewedAt                                     *time.Time
	CreatedAt, UpdatedAt                           time.Time
	// AttemptID is the latest publication attempt; only its results change the post. RetryAt delays an automatic retry
	// past ScheduledAt.
	AttemptID, ExternalPostID, ErrorCategory, ErrorCode string
	RetryCount                                          int
	RetryAt                                             *time.Time
	LibraryItemID                                       string
	ArchiveItem                                         bool
	BulkIndex                                           int
}

// PostReview is one recorded approval decision.
type PostReview struct {
	ID, TenantID, PostID, ReviewerID, Decision, Note string
	Revision                                         int64
	CreatedAt                                        time.Time
}

// ValidPostContent checks what a post says: text, a web link, or both; or photos with optional text and no link.
func ValidPostContent(content, link string, media []string) bool {
	if !utf8.ValidString(content) || utf8.RuneCountInString(content) > PostMaxText || len(link) > PostMaxLink || len(media) > PostMaxMedia {
		return false
	}
	if len(media) > 0 {
		return link == ""
	}
	if link == "" {
		return strings.TrimSpace(content) != ""
	}
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

// editable posts have nothing in flight.
func (p Post) editable() bool {
	switch p.Status {
	case PostDraft, PostPendingApproval, PostRejected, PostScheduled, PostFailed:
		return true
	}
	return false
}

// release moves a post towards publication: scheduled when the actor may publish directly, otherwise waiting for
// approval. A due time in the past means now.
func (p *Post) release(access ChannelAccess, actor string, now time.Time) error {
	if p.ScheduledAt == nil {
		return ErrPostTransition
	}
	if p.ScheduledAt.Before(now) {
		p.ScheduledAt = &now
	}
	p.ScheduledBy = actor
	p.clearFailure()
	p.ReviewedBy, p.ReviewNote, p.ReviewedAt, p.ApprovedRevision = "", "", nil, 0
	if !access.CanPublishDirectly() {
		p.Status = PostPendingApproval
		return nil
	}
	p.Status = PostScheduled
	if access.CanApprove() {
		p.ApprovedRevision = p.ContentRevision
	}
	return nil
}

// Start applies the author's intent to a new post.
func (p *Post) Start(intent string, access ChannelAccess, actor string, now time.Time) error {
	if !access.CanCreate() {
		return ErrPostForbidden
	}
	p.Status, p.Version, p.ContentRevision = PostDraft, 1, 1
	switch intent {
	case PostIntentDraft:
		return nil
	case PostIntentSchedule:
		return p.release(access, actor, now)
	case PostIntentSubmit:
		if p.ScheduledAt == nil {
			return ErrPostTransition
		}
		p.Status, p.ScheduledBy = PostPendingApproval, actor
		return nil
	}
	return ErrPostTransition
}

// Edit changes content or time. Changed content loses its approval: a scheduled post then waits again unless the
// editor may publish directly. Changing only the time keeps the status.
func (p *Post) Edit(content, link string, media []string, kind string, reel bool, at *time.Time, access ChannelAccess, actor string, now time.Time) error {
	if !access.CanCreate() {
		return ErrPostForbidden
	}
	if !p.editable() || (at == nil && (p.Status == PostScheduled || p.Status == PostPendingApproval)) {
		return ErrPostTransition
	}
	changed := content != p.Content || link != p.LinkURL || !slices.Equal(media, p.MediaIDs) || reel != p.Reel
	p.Content, p.LinkURL, p.MediaIDs, p.MediaKind, p.Reel, p.ScheduledAt = content, link, media, kind, reel, at
	p.Version++
	if p.Status == PostScheduled {
		p.clearFailure()
	}
	if changed {
		p.ContentRevision++
	}
	switch p.Status {
	case PostScheduled:
		if changed {
			return p.release(access, actor, now)
		}
	case PostFailed:
		// A new time is a new attempt; new content alone stays failed.
		if at != nil && at.After(now) {
			return p.release(access, actor, now)
		}
	}
	return nil
}

// Submit sends a draft or rejected post on its way.
func (p *Post) Submit(access ChannelAccess, actor string, now time.Time) error {
	if !access.CanCreate() {
		return ErrPostForbidden
	}
	if p.Status != PostDraft && p.Status != PostRejected {
		return ErrPostTransition
	}
	p.Version++
	return p.release(access, actor, now)
}

// Review approves or rejects a waiting post.
func (p *Post) Review(approve bool, note string, access ChannelAccess, reviewer string, now time.Time) error {
	if !access.CanApprove() {
		return ErrPostForbidden
	}
	if p.Status != PostPendingApproval || p.ScheduledAt == nil {
		return ErrPostTransition
	}
	p.Version++
	p.ReviewedBy, p.ReviewNote, p.ReviewedAt = reviewer, note, &now
	if !approve {
		p.Status = PostRejected
		return nil
	}
	p.Status, p.ApprovedRevision = PostScheduled, p.ContentRevision
	if p.ScheduledAt.Before(now) {
		p.ScheduledAt = &now
	}
	return nil
}

// Cancel withdraws a post that has nothing in flight.
func (p *Post) Cancel(access ChannelAccess) error {
	if !access.CanCreate() {
		return ErrPostForbidden
	}
	if !p.editable() {
		return ErrPostTransition
	}
	p.Status = PostCancelled
	p.Version++
	return nil
}
