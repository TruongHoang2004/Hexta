package dto

import (
	"strings"
	"time"
)

type MessagingQuery struct {
	// Cursor is the next_cursor of the previous page (a UUID, or rank_UUID when sort=priority).
	Cursor string `form:"cursor" validate:"omitempty,max=40"`
	// Filter lists engaged conversations only, except all: waiting (waiting for a member of the agent's team), review
	// (a bot answer waits for staff review), bot (the bot handles it), mine (the caller handles it).
	Filter string `form:"filter" validate:"omitempty,oneof=all mine waiting bot review"`
	// AgentID limits the list to one agent's conversations.
	AgentID string `form:"agent_id" validate:"omitempty,uuid"`
	// Sort orders conversations newest first (default) or by priority (conversation list only).
	Sort  string `form:"sort" validate:"omitempty,oneof=newest priority"`
	Limit int    `form:"limit" validate:"min=1,max=100"`
}
type MessagingInboundRequest struct {
	ExternalKey string `json:"external_key" validate:"required,max=120"`
	DisplayName string `json:"display_name" validate:"required,max=120"`
	Body        string `json:"body" validate:"required,max=4000"`
	RequestKey  string `json:"request_key" validate:"required,uuid"`
}
type MessagingSendRequest struct {
	ExpectedVersion int64  `json:"expected_version" validate:"min=1"`
	ContextRevision int64  `json:"context_revision" validate:"min=1"`
	Body            string `json:"body" validate:"required,max=4000"`
	RequestKey      string `json:"request_key" validate:"required,uuid"`
}

// MessagingThread is a conversation: one customer on one connection with one agent. The agent never changes; a
// customer whose connection changed agent has one conversation per agent.
type MessagingThread struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	ExternalKey string `json:"external_key"`
	// ConnectionID names the bound channel connection of a real conversation; empty for simulator threads.
	ConnectionID string `json:"connection_id,omitempty"`
	// AvatarURL is a presigned URL (about 10 minutes) of the customer's avatar; omitted when there is none.
	AvatarURL string `json:"avatar_url,omitempty"`
	// AgentID is the conversation's agent (a bot agent or a team agent).
	AgentID string `json:"agent_id"`
	// State says who has the customer now: idle (nothing in progress), bot (the agent's bot handles the open session),
	// waiting (no open session: a member of the agent's team has to take the conversation), member (a team member
	// handles the open session).
	State string `json:"state" enums:"idle,bot,waiting,member"`
	// Version advances on every state change, never on a message; send it as expected_thread_version with the thread
	// actions (claim, assign, return-to-bot).
	Version int64 `json:"version"`
	// WaitingSince and WaitingReason are set exactly while state is waiting.
	WaitingSince  *time.Time `json:"waiting_since,omitempty"`
	WaitingReason string     `json:"waiting_reason,omitempty" enums:"new_conversation,bot_off,customer_requested_staff,insufficient_information,ai_error,business_review,staff_handoff"`
	// LastSeq is the number of the conversation's last message.
	LastSeq   int64     `json:"last_seq"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MessagingTurn is a session: a stretch of a conversation handled by exactly one handler, the agent's bot or one team
// member. It never changes handler and is never reopened; a handover closes it and the next handler opens a new one.
type MessagingTurn struct {
	ID        string `json:"id"`
	ThreadID  string `json:"thread_id"`
	Lifecycle string `json:"lifecycle" enums:"open,closed"`
	// HandlerKind is bot or member; HandlerMemberID is the member's user ID of a member session, null for the bot's.
	HandlerKind     string  `json:"handler_kind" enums:"bot,member"`
	HandlerMemberID *string `json:"handler_member_id"`
	// CustomerIntent is the bot's latest reading of what the customer wants; omitted until a bot run reported one.
	CustomerIntent  string `json:"customer_intent,omitempty" enums:"purchase,after_sales,information"`
	ContextRevision int64  `json:"context_revision"`
	// Version advances with every change of the session; send it as expected_turn_version with the session actions.
	Version int64 `json:"version"`
	// OpenedAt is when the session opened. FirstSeq and LastSeq are its range of the conversation's message numbers
	// (thread_seq); last_seq is null while the session is open, and an empty closed session has last_seq =
	// first_seq - 1. The conversation carries them so a client can place the latest session without the session list.
	OpenedAt       time.Time `json:"opened_at"`
	FirstSeq       int64     `json:"first_seq"`
	LastSeq        *int64    `json:"last_seq"`
	LastActivityAt time.Time `json:"last_activity_at"`
	// ClosedAt is set on a closed session.
	ClosedAt *time.Time `json:"closed_at,omitempty"`
	// CloseCause says how the session closed. expired and closed_manually ended the conversation; handed_off (the bot
	// gave up) and released (the member gave it back to the team) left it waiting; taken_over, reassigned and
	// returned_to_bot were followed by the next handler's session; rerouted closed a bot session whose channel now
	// points to another agent.
	CloseCause string `json:"close_cause,omitempty" enums:"expired,closed_manually,handed_off,taken_over,reassigned,released,returned_to_bot,rerouted"`
	// ClosedBy is the member who closed the session (manual close, takeover, assignment, release, return to the bot).
	ClosedBy string `json:"closed_by,omitempty"`
	// Outcome and Note describe the session; a session that was not closed by a person has no outcome until one is
	// recorded.
	Outcome string `json:"outcome,omitempty" enums:"order_placed,consulted,price_inquiry,complaint,no_response,other"`
	Note    string `json:"note,omitempty"`
	// HandoffReason is why the session was handed over (close_cause handed_off or released).
	HandoffReason string `json:"handoff_reason,omitempty" enums:"customer_requested_staff,insufficient_information,ai_error,business_review,staff_handoff,bot_off"`
	// ReviewPending is true while the bot's session has a proposal waiting for staff review: the session does not
	// expire until the proposal is sent, discarded or superseded.
	ReviewPending bool `json:"review_pending"`
}

// TurnSendActionRequest sends a real channel reply as the session's handler (session action send).
type TurnSendActionRequest struct {
	// ExpectedTurnVersion is the session version the caller last saw; a different current version is a 409
	// TURN_VERSION_CONFLICT whose data is the current session.
	ExpectedTurnVersion int64 `json:"expected_turn_version" validate:"min=1"`
	// ClientMessageID makes the send idempotent: a retry with the same ID and input returns the original message.
	ClientMessageID string   `json:"client_message_id" validate:"required,uuid"`
	Text            string   `json:"text" validate:"omitempty,max=2000"`
	Attachments     []string `json:"attachments" validate:"omitempty,max=10,dive,uuid"`
}

// TurnTransferActionRequest ends a member's session by handing the conversation on (session action transfer).
type TurnTransferActionRequest struct {
	ExpectedTurnVersion int64 `json:"expected_turn_version" validate:"min=1"`
	// To is team (release the conversation to the agent's team: it waits for a member) or bot (return it to the
	// agent's bot).
	To string `json:"to" validate:"required,oneof=team bot" enums:"team,bot"`
	// Reason is the handover reason of a release to the team (default staff_handoff); not allowed with to bot.
	Reason string `json:"reason" validate:"omitempty,oneof=customer_requested_staff insufficient_information ai_error business_review staff_handoff" enums:"customer_requested_staff,insufficient_information,ai_error,business_review,staff_handoff"`
}

// TurnActionRequest carries only the session version (draft reject, ask-bot).
type TurnActionRequest struct {
	ExpectedTurnVersion int64 `json:"expected_turn_version" validate:"min=1"`
}

// ThreadActionRequest carries only the conversation version (thread actions claim and return-to-bot).
type ThreadActionRequest struct {
	// ExpectedThreadVersion is thread.version as the caller last saw it; a different current version is a 409
	// THREAD_VERSION_CONFLICT whose data is the current conversation.
	ExpectedThreadVersion int64 `json:"expected_thread_version" validate:"min=1"`
}

// ThreadAssignRequest gives a conversation to a member of its agent's team (thread action assign, owner only).
type ThreadAssignRequest struct {
	ExpectedThreadVersion int64  `json:"expected_thread_version" validate:"min=1"`
	MemberID              string `json:"member_id" validate:"required,min=1,max=255"`
}

// TurnVersionConflict is the error body of a 409 TURN_VERSION_CONFLICT: data is the session as it is now.
type TurnVersionConflict struct {
	Code       string        `json:"code" example:"TURN_VERSION_CONFLICT"`
	Message    string        `json:"message"`
	TraceID    string        `json:"trace_id,omitempty"`
	Detail     string        `json:"detail,omitempty"`
	Source     string        `json:"source"`
	HTTPStatus int           `json:"http_status"`
	Data       MessagingTurn `json:"data"`
}

// ThreadVersionConflict is the error body of a 409 THREAD_VERSION_CONFLICT: data is the conversation as it is now.
type ThreadVersionConflict struct {
	Code       string                `json:"code" example:"THREAD_VERSION_CONFLICT"`
	Message    string                `json:"message"`
	TraceID    string                `json:"trace_id,omitempty"`
	Detail     string                `json:"detail,omitempty"`
	Source     string                `json:"source"`
	HTTPStatus int                   `json:"http_status"`
	Data       MessagingConversation `json:"data"`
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

// MessagingSession is one session of a conversation with its handler (turn.handler_kind, turn.handler_member_id).
type MessagingSession struct {
	Turn MessagingTurn `json:"turn"`
	// OpenedAt is when the session opened.
	OpenedAt time.Time `json:"opened_at"`
	// FirstSeq and LastSeq are the session's range of the conversation's message numbers (thread_seq); last_seq is
	// null while the session is open, and an empty closed session has last_seq = first_seq - 1. A message belongs to
	// the session whose range holds its number; a message numbered between two sessions arrived while the conversation
	// waited for a member.
	FirstSeq int64  `json:"first_seq"`
	LastSeq  *int64 `json:"last_seq"`
	// MessageCount is the number of messages in the session's range.
	MessageCount int64 `json:"message_count"`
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
	// WaitingStaffCount is the number of conversations waiting for a member of their agent's team (state waiting).
	WaitingStaffCount int64 `json:"waiting_staff_count"`
	// ReviewPendingCount is the number of conversations the bot handles whose answer waits for staff review.
	ReviewPendingCount int64 `json:"review_pending_count"`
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

// CreateAttachmentRequest declares one file the session's handler will upload for this session. The kind follows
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

// MessagingMessage is one message of a conversation. It belongs to the conversation, not to a session: the session
// whose range (first_seq to last_seq) holds thread_seq covers it.
type MessagingMessage struct {
	ID       string `json:"id"`
	ThreadID string `json:"thread_id"`
	// ThreadSeq is the message's number in its conversation: dense from 1, in the order messages were stored.
	ThreadSeq       int64               `json:"thread_seq"`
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

// MessagingConversation is a conversation with its latest session: the open one, else the most recently closed; null
// for a conversation that never had a session (it has only waited for a member).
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
	// Proposals are the latest session's live bot reply proposals (at most one routing or pending proposal).
	Proposals []ReplyProposal `json:"proposals"`
	// Agent is the conversation's own agent with its current settings.
	Agent ConversationAgent `json:"agent"`
}

// ConversationAgent is the conversation's agent as it is configured now. bot_agent_id is set while the agent is an
// enabled bot agent (returning the conversation to the bot reaches it; null: a team agent, or the bot is off).
// review_required reports that the bot's replies wait for staff review. team_id is the team whose members may take the
// conversation.
type ConversationAgent struct {
	ID             string  `json:"id"`
	Kind           string  `json:"kind" enums:"bot,team"`
	Name           string  `json:"name"`
	TeamID         string  `json:"team_id"`
	IsDefault      bool    `json:"is_default"`
	BotAgentID     *string `json:"bot_agent_id"`
	ReviewRequired bool    `json:"review_required"`
}

// DraftApproval is the result of an approved draft: the reply that was sent and the conversation after it. Approving
// the bot's own draft takes the conversation over, so conversation.turn is then the approver's new session.
type DraftApproval struct {
	Message      MessagingMessage      `json:"message"`
	Conversation MessagingConversation `json:"conversation"`
}

// BotSendActionRequest is a bot agent's candidate for its session's newest customer message (agent conversation P8a).
// request_id identifies the decision (a retry returns the first outcome). Go applies the agent's review policy and the
// auto-send gates; route script sends the active script version's answer, never text from the request.
type BotSendActionRequest struct {
	ExpectedTurnVersion  int64    `json:"expected_turn_version" validate:"min=1"`
	RequestID            string   `json:"request_id" validate:"required,uuid"`
	Route                string   `json:"route" validate:"required,oneof=script answer clarify handoff" enums:"script,answer,clarify,handoff"`
	Source               string   `json:"source" validate:"omitempty,oneof=script ai" enums:"script,ai"`
	ScriptVersionID      string   `json:"script_version_id" validate:"omitempty,max=36"`
	AIRunID              string   `json:"ai_run_id" validate:"omitempty,max=100"`
	Text                 string   `json:"text" validate:"omitempty,max=8000"`
	Reason               string   `json:"reason" validate:"omitempty,max=64"`
	HandoffReason        string   `json:"handoff_reason" validate:"omitempty,max=64"`
	CitedSourceIDs       []string `json:"cited_source_ids" validate:"omitempty,max=20,dive,max=120"`
	RequiresReview       bool     `json:"requires_review"`
	Simulated            bool     `json:"simulated"`
	Router               string   `json:"router" validate:"omitempty,max=32"`
	RouterFallbackReason string   `json:"router_fallback_reason" validate:"omitempty,max=64"`
	RouteProbability     float64  `json:"route_probability" validate:"min=0,max=1"`
	Confidence           float64  `json:"confidence" validate:"min=0,max=1"`
	// CustomerIntent is the bot's reading of what the customer wants; it only labels the conversation.
	CustomerIntent string `json:"customer_intent" validate:"omitempty,oneof=purchase after_sales information"`
	// PlaybookHash and RuleIDs trace the playbook content and rules behind the candidate; audit only.
	PlaybookHash string   `json:"playbook_hash" validate:"omitempty,len=64,hexadecimal"`
	RuleIDs      []string `json:"rule_ids" validate:"omitempty,max=20,dive,max=32"`
	// InputTokens, OutputTokens and CachedInputTokens report what the AI run behind the candidate used. They only feed
	// tenant statistics; omitted (older bots) means zero.
	InputTokens       int64 `json:"input_tokens" validate:"min=0,max=100000000"`
	OutputTokens      int64 `json:"output_tokens" validate:"min=0,max=100000000"`
	CachedInputTokens int64 `json:"cached_input_tokens" validate:"min=0,max=100000000"`
}

// BotSendActionResponse is the outcome Go decided for a bot candidate: status pending (a draft waits for review),
// auto_sent, handed_off (the bot's session closed and the conversation waits for a member), superseded or
// no_candidate.
type BotSendActionResponse struct {
	ProposalID     string        `json:"proposal_id"`
	Status         string        `json:"status" enums:"pending,auto_sent,handed_off,superseded,no_candidate"`
	DraftMessageID string        `json:"draft_message_id,omitempty"`
	SentMessageID  string        `json:"sent_message_id,omitempty"`
	Reason         string        `json:"reason,omitempty"`
	Turn           MessagingTurn `json:"turn"`
}

// BotTransferActionRequest hands the bot's conversation to its agent's team with a bot handover reason.
type BotTransferActionRequest struct {
	ExpectedTurnVersion int64  `json:"expected_turn_version" validate:"min=1"`
	Reason              string `json:"reason" validate:"required,oneof=customer_requested_staff insufficient_information ai_error business_review bot_off" enums:"customer_requested_staff,insufficient_information,ai_error,business_review,bot_off"`
}
