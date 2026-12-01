package dto

import (
	"strings"
	"time"
)

type MessagingQuery struct {
	Cursor string `form:"cursor" validate:"omitempty,uuid"`
	Filter string `form:"filter" validate:"omitempty,oneof=all mine unassigned needs_human waiting bot"`
	Limit  int    `form:"limit" validate:"min=1,max=100"`
}
type MessagingInboundRequest struct {
	ExternalKey string `json:"external_key" validate:"required,max=120"`
	DisplayName string `json:"display_name" validate:"required,max=120"`
	Body        string `json:"body" validate:"required,max=4000"`
	RequestKey  string `json:"request_key" validate:"required,uuid"`
}
type MessagingCommandRequest struct {
	ExpectedVersion int64   `json:"expected_version" validate:"min=1"`
	AssigneeID      *string `json:"assignee_id" validate:"omitempty,min=1,max=255"`
}
type MessagingHandoffRequest struct {
	ExpectedVersion int64  `json:"expected_version" validate:"min=1"`
	Reason          string `json:"reason" validate:"required,oneof=customer_requested_staff insufficient_information ai_error business_review staff_handoff"`
}
type MessagingSendRequest struct {
	ExpectedVersion int64  `json:"expected_version" validate:"min=1"`
	ContextRevision int64  `json:"context_revision" validate:"min=1"`
	Body            string `json:"body" validate:"required,max=4000"`
	RequestKey      string `json:"request_key" validate:"required,uuid"`
}
type MessagingThread struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	ExternalKey string `json:"external_key"`
	// ConnectionID names the bound channel connection of a real conversation; empty for simulator threads.
	ConnectionID string `json:"connection_id,omitempty"`
	// AvatarURL is a presigned URL (about 10 minutes) of the customer's avatar; omitted when there is none.
	AvatarURL string    `json:"avatar_url,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
type MessagingTurn struct {
	ID        string `json:"id"`
	ThreadID  string `json:"thread_id"`
	Lifecycle string `json:"lifecycle"`
	Control   string `json:"control"`
	// HandlingState is who handles an open turn; CLOSED once the turn (session) is closed.
	HandlingState string  `json:"handling_state" enums:"BOT_ACTIVE,WAITING_STAFF,STAFF_ACTIVE,UNKNOWN,CLOSED"`
	AssigneeID    *string `json:"assignee_id"`
	NeedsHuman    bool    `json:"needs_human"`
	// NeedsHumanReason is the handoff reason code behind needs_human; omitted when none was given.
	NeedsHumanReason  string    `json:"needs_human_reason,omitempty"`
	ContextRevision   int64     `json:"context_revision"`
	ControlGeneration int64     `json:"control_generation"`
	Version           int64     `json:"version"`
	LastActivityAt    time.Time `json:"last_activity_at"`
	// ClosedAt is set on a closed turn (24-hour inactivity expiry or manual close); a new customer message opens a new turn.
	ClosedAt *time.Time `json:"closed_at,omitempty"`
	// CloseCause is expired or closed_manually on a closed turn.
	CloseCause string `json:"close_cause,omitempty" enums:"expired,closed_manually"`
	// ClosedBy is the member who closed the session manually.
	ClosedBy string `json:"closed_by,omitempty"`
	// Outcome and Note describe the session; expired sessions have no outcome until one is recorded.
	Outcome string `json:"outcome,omitempty" enums:"order_placed,consulted,price_inquiry,complaint,no_response,other"`
	Note    string `json:"note,omitempty"`
	// LastHandlerID is the last staff member assigned to the session (kept after return to the bot).
	LastHandlerID *string `json:"last_handler_id,omitempty"`
	// ReviewPending is true while the bot handles the turn and its proposal waits for staff review: the
	// conversation counts as waiting for staff and does not expire until the proposal is sent, discarded or
	// superseded.
	ReviewPending bool `json:"review_pending"`
}

// MessagingSessionRequest closes a session manually or edits a closed session's outcome and note.
type MessagingSessionRequest struct {
	ExpectedVersion int64  `json:"expected_version" validate:"min=1"`
	Outcome         string `json:"outcome" validate:"required,oneof=order_placed consulted price_inquiry complaint no_response other" enums:"order_placed,consulted,price_inquiry,complaint,no_response,other"`
	Note            string `json:"note" validate:"max=1000"`
}

// Normalize trims the note before validation, matching the service, so its length bound applies to the stored text.
func (r *MessagingSessionRequest) Normalize() {
	r.Note = strings.TrimSpace(r.Note)
}

// MessagingSessionQuery pages a conversation's sessions.
type MessagingSessionQuery struct {
	Cursor string `form:"cursor" validate:"omitempty,uuid"`
	Limit  int    `form:"limit" validate:"min=1,max=100"`
}

// MessagingSessionOrder is an order created from Desk during the session.
type MessagingSessionOrder struct {
	ID          string `json:"id"`
	OrderNumber string `json:"order_number"`
	Status      string `json:"status"`
}

// MessagingSession is one conversation session (turn).
type MessagingSession struct {
	Turn MessagingTurn `json:"turn"`
	// OpenedAt is the time of the session's earliest message.
	OpenedAt     time.Time `json:"opened_at"`
	MessageCount int64     `json:"message_count"`
	// FirstMessageID lets the thread jump to where the session starts.
	FirstMessageID string                  `json:"first_message_id"`
	Orders         []MessagingSessionOrder `json:"orders"`
}

// MessagingSessionPage lists a conversation's sessions newest first.
type MessagingSessionPage struct {
	Items      []MessagingSession `json:"items"`
	NextCursor string             `json:"next_cursor"`
}

// MessagingSummary is the tenant-wide Desk notification state.
type MessagingSummary struct {
	// WaitingStaffCount is the number of open conversations waiting for staff: unassigned under staff control, or
	// under bot handling with a proposal waiting for review (review_pending).
	WaitingStaffCount int64 `json:"waiting_staff_count"`
}

// SendMessageRequest sends a real-channel reply. Version/context guard against replying to stale context.
// Text is required unless attachments are given; each attachment (a ready upload of the caller on this turn) is
// sent as its own message before the text.
type SendMessageRequest struct {
	ClientMessageID string   `json:"client_message_id" validate:"required,uuid"`
	Text            string   `json:"text" validate:"omitempty,max=2000"`
	Attachments     []string `json:"attachments" validate:"omitempty,max=10,dive,uuid"`
	ExpectedVersion int64    `json:"expected_version" validate:"min=1"`
	ContextRevision int64    `json:"context_revision" validate:"min=1"`
}

// PlaceholderMetaDTO lists every attachment kind the customer sent (unsupported_media and media messages).
type PlaceholderMetaDTO struct {
	MediaKinds []string `json:"media_kinds"`
}

// MessageAttachment is one stored attachment of a media message. URLs are presigned GET links (about 10 minutes),
// present only when status is ready: image url (full) and thumb_url, video url (original) and poster_url, file url
// (downloaded as an attachment). unavailable means the media service could not be read.
type MessageAttachment struct {
	MediaID      string     `json:"media_id"`
	Kind         string     `json:"kind" enums:"image,video,file"`
	Status       string     `json:"status" enums:"pending,processing,ready,failed,deleted,unavailable"`
	ContentType  string     `json:"content_type,omitempty"`
	SizeBytes    int64      `json:"size_bytes,omitempty"`
	Width        int32      `json:"width,omitempty"`
	Height       int32      `json:"height,omitempty"`
	DurationMs   int32      `json:"duration_ms,omitempty"`
	Filename     string     `json:"filename,omitempty"`
	URL          string     `json:"url,omitempty"`
	ThumbURL     string     `json:"thumb_url,omitempty"`
	PosterURL    string     `json:"poster_url,omitempty"`
	URLsExpireAt *time.Time `json:"urls_expire_at,omitempty"`
}

// CreateAttachmentRequest declares one file the assigned sale will upload for this turn. The kind follows
// content_type: image/jpeg|png|webp|gif is an image (≤10 MB), video/* a video (≤100 MB), anything else a file (≤100 MB).
type CreateAttachmentRequest struct {
	Filename       string `json:"filename" validate:"required,max=255"`
	ContentType    string `json:"content_type" validate:"required,max=100"`
	SizeBytes      int64  `json:"size_bytes" validate:"required,min=1"`
	ClientUploadID string `json:"client_upload_id" validate:"required,uuid"`
}

// AttachmentUpload is a presigned upload: PUT the bytes to put_url with exactly put_headers before expires_at
// (the browser sets Content-Length), then call complete.
type AttachmentUpload struct {
	MediaID    string            `json:"media_id"`
	Kind       string            `json:"kind" enums:"image,video,file"`
	PutURL     string            `json:"put_url"`
	PutHeaders map[string]string `json:"put_headers"`
	ExpiresAt  time.Time         `json:"expires_at"`
}

type MessagingMessage struct {
	ID              string              `json:"id"`
	ThreadID        string              `json:"thread_id"`
	TurnID          string              `json:"turn_id"`
	Direction       string              `json:"direction"`
	ActorID         string              `json:"actor_id"`
	Body            string              `json:"body"`
	Status          string              `json:"status"`
	CreatedAt       time.Time           `json:"created_at"`
	ContentType     string              `json:"content_type" enums:"text,unsupported_media,media"`
	PlaceholderMeta *PlaceholderMetaDTO `json:"placeholder_meta"`
	// Attachments are the stored attachments of a media message in the order sent; empty for other messages and
	// possibly fewer than placeholder_meta.media_kinds.
	Attachments         []MessageAttachment `json:"attachments"`
	DeliveryStatus      string              `json:"delivery_status"`
	DeliveryErrorReason string              `json:"delivery_error_reason"`
}

type MessagingConversation struct {
	Thread MessagingThread `json:"thread"`
	Turn   *MessagingTurn  `json:"turn"`
	Source string          `json:"source"`
}
type MessagingPage struct {
	Items      []MessagingConversation `json:"items"`
	NextCursor string                  `json:"next_cursor"`
}
type MessagingDetail struct {
	Conversation MessagingConversation `json:"conversation"`
	Messages     []MessagingMessage    `json:"messages"`
	NextCursor   string                `json:"next_cursor"`
	// Proposals are the latest turn's live bot reply proposals (at most one routing or pending proposal).
	Proposals []ReplyProposal `json:"proposals"`
}
