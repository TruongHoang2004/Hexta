package messagingmodel

import "time"

type Thread struct {
	ID            string
	TenantID      string
	ExternalKey   string
	DisplayName   string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	ConnectionID  *string
	RecipientID   *string
	AvatarMediaID *string
	// LastSeq is the last per-thread message number given out; written only by InsertMessage.
	LastSeq int64 `gorm:"->"`
	// AgentID is set when the thread is created and never changes.
	AgentID string
	// State, Version and the waiting fields are read here and written only by the repository's thread state write
	// (messaging_sessions.go): a new thread starts idle at version 1 by the column defaults.
	State         string     `gorm:"->"`
	Version       int64      `gorm:"->"`
	WaitingSince  *time.Time `gorm:"->"`
	WaitingReason *string    `gorm:"->"`
}

func (Thread) TableName() string { return "messaging_threads" }

// Turn is a session row. It is inserted by OpenSession and closed by CloseTurn; SaveTurn updates the fields a session
// changes while it is open.
type Turn struct {
	ID              string
	TenantID        string
	ThreadID        string
	Lifecycle       string
	HandlerKind     string
	HandlerMemberID *string
	ContextRevision int64
	Version         int64
	LastActivityAt  time.Time
	ClosedAt        *time.Time
	ReviewPending   bool
	CloseCause      *string
	ClosedBy        *string
	Outcome         *string
	Note            *string
	HandoffReason   *string
	// Read here, written only by SetTurnCustomerIntent.
	CustomerIntent *string
	// Session range and open time: FirstSeq and OpenedAt are set when the session opens, LastSeq when it closes, both
	// from the thread's last_seq.
	FirstSeq int64
	LastSeq  *int64
	OpenedAt time.Time
}

func (Turn) TableName() string { return "messaging_turns" }

type Message struct {
	ID          string
	TenantID    string
	ThreadID    string
	Direction   string
	ActorID     string
	Body        string
	RequestKey  string
	RequestHash string
	Status      string
	CreatedAt   time.Time
	ContentType string
	// PlaceholderMeta is jsonb {"media_kinds":[...]} for unsupported_media rows.
	PlaceholderMeta     *string `gorm:"type:jsonb"`
	DeliveryStatus      string
	DeliveryErrorReason *string
	// AuthorAgentID is written by the repository for a bot-written message (never from the struct): see InsertMessage.
	AuthorAgentID *string `gorm:"->"`
	DraftState    string
	// CitedSourceIDs is a JSON string array (jsonb).
	CitedSourceIDs string `gorm:"column:cited_source_ids"`
	// ThreadSeq is the per-thread message number given out by InsertMessage; nil for drafts.
	ThreadSeq *int64
}

func (Message) TableName() string { return "messaging_messages" }

// Attachment is one stored attachment of a media message; MediaID names an object in the media service.
type Attachment struct {
	TenantID  string
	MessageID string
	Position  int16
	MediaID   string
	Kind      string
	CreatedAt time.Time
}

func (Attachment) TableName() string { return "messaging_message_attachments" }

// Upload binds a staff upload to its uploader and turn.
type Upload struct {
	TenantID  string
	MediaID   string
	TurnID    string
	ActorID   string
	Kind      string
	CreatedAt time.Time
}

func (Upload) TableName() string { return "messaging_uploads" }

type Connection struct {
	ID               string
	TenantID         string
	Version          int64
	Platform         string
	AccountID        string
	Enabled          bool
	AccountName      string
	AccountUsername  string
	Status           string
	LastErrorCode    *string
	LastErrorMessage *string
	UpdatedAt        time.Time
	ChannelID        *string
}

func (Connection) TableName() string { return "messaging_connections" }

type OAuthState struct {
	ID                    string
	TenantID              string
	ActorID               string
	Platform              string
	StateHash             string
	RedirectURI           string
	ExpiresAt             time.Time
	ConsumedAt            *time.Time
	OAuthSessionID        *string    `gorm:"column:oauth_session_id"`
	OAuthSessionExpiresAt *time.Time `gorm:"column:oauth_session_expires_at"`
	Pages                 *string    `gorm:"type:jsonb"`
	CreatedAt             time.Time
}

func (OAuthState) TableName() string { return "channel_oauth_states" }

type OutboundIntent struct {
	ID              string
	TenantID        string
	ConnectionID    string
	MessageID       string
	ClientMessageID string
	RequestHash     string
	RecipientID     string
	Status          string
	ErrorCategory   *string
	ErrorCode       *string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (OutboundIntent) TableName() string { return "outbound_intents" }

type OutboundAttempt struct {
	ID                string
	TenantID          string
	IntentID          string
	ConnectionVersion int64
	Status            string
	ProviderMessageID *string
	CreatedAt         time.Time
	CompletedAt       *time.Time
}

func (OutboundAttempt) TableName() string { return "outbound_attempts" }

// ConversationView is the read model row of one thread: the thread with its state, and its latest session (the open
// one, else the most recently closed). The session fields are nil for a thread that never had one.
type ConversationView struct {
	TenantID        string
	ThreadID        string
	ExternalKey     string
	DisplayName     string
	ThreadCreatedAt time.Time
	ThreadUpdatedAt time.Time
	ConnectionID    *string
	RecipientID     *string
	AvatarMediaID   *string
	AgentID         string
	State           string
	ThreadVersion   int64
	WaitingSince    *time.Time
	WaitingReason   *string
	LastSeq         int64
	TurnID          *string
	Lifecycle       *string
	HandlerKind     *string
	HandlerMemberID *string
	ContextRevision *int64
	TurnVersion     *int64
	LastActivityAt  *time.Time
	ReviewPending   bool
	ClosedAt        *time.Time
	CloseCause      *string
	Outcome         *string
	HandoffReason   *string
	// OpenedAt, FirstSeq and TurnLastSeq are the latest session's open time and message number range.
	OpenedAt    *time.Time
	FirstSeq    *int64
	TurnLastSeq *int64
}

func (ConversationView) TableName() string { return "messaging_conversation_views" }

// SessionStats is one turn's first message, read for the session list; the message count comes from the range.
type SessionStats struct {
	TurnID         string
	FirstMessageID string
}

// SessionOrder is an order linked to a turn, read for the session list.
type SessionOrder struct {
	ID              string
	OrderNumber     string
	Status          string
	MessagingTurnID string
}
