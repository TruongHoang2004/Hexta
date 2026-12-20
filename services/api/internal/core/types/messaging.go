package types

import (
	"strconv"
	"strings"
	"time"
)

type MessagingScope struct{ Active, Member, Owner bool }
type MessagingThread struct {
	ID, TenantID, ExternalKey, DisplayName string
	CreatedAt, UpdatedAt                   time.Time
	// ConnectionID/RecipientID bind a real-channel thread for outbound delivery; empty for simulator threads.
	ConnectionID, RecipientID string
	// AvatarMediaID is the customer's avatar object in the media service; AvatarURL is its presigned URL, resolved
	// at read time only.
	AvatarMediaID, AvatarURL string
	// LastSeq is the last per-thread message number given out (EPIC-013 R1, design section 4.4).
	LastSeq int64
}
type MessagingTurn struct {
	ID, TenantID, ThreadID, Lifecycle, Control string
	AssigneeID                                 *string
	NeedsHuman                                 bool
	// NeedsHumanReason is the handoff reason that raised NeedsHuman; empty when it was raised without one.
	NeedsHumanReason                            string
	ContextRevision, ControlGeneration, Version int64
	LastActivityAt                              time.Time
	// ClosedAt is set once the turn closes; a closed turn is never reopened.
	ClosedAt *time.Time
	// CloseCause is TurnCloseExpired or TurnCloseManual on a closed turn; ClosedBy names the manual closer.
	CloseCause, ClosedBy string
	// Outcome (one of SessionOutcomes) and Note describe the session; both are empty until recorded.
	Outcome, Note string
	// LastHandlerID is the last staff member assigned to the turn; it survives return-to-bot and unassignment.
	LastHandlerID *string
	// ReviewPending marks a BOT_ACTIVE turn whose live bot proposal waits for staff review (owner decision D3,
	// 2026-11-26): the turn counts as waiting for staff and does not expire. It is cleared when the proposal is sent,
	// discarded or superseded and on every control change, so it is only ever set on a BOT_ACTIVE open turn.
	ReviewPending bool
	// AssigneeAgentID and TeamID are the agent-model assignment as stored by the turn assignment dual write (agent
	// conversation migration P3). They are read-only here: every turn write derives them from the legacy fields above.
	// Nil when the turn is unassigned (or a reference did not resolve).
	AssigneeAgentID, TeamID *string
	// CustomerIntent is the bot's latest reading of what the customer wants (one of CustomerIntents), empty until a
	// bot run reported one. A label only: written by the bot's send action without changing the turn version.
	CustomerIntent string
	// FirstSeq and LastSeq are the session's range of the thread's message numbers (EPIC-013 R1): FirstSeq is the
	// thread's last_seq + 1 when the turn opened, LastSeq the thread's last_seq when it closed (nil while open). An
	// empty closed session has LastSeq = FirstSeq - 1. Both are stored by the repository, never set by services.
	FirstSeq int64
	LastSeq  *int64
	// OpenedAt is when the turn opened.
	OpenedAt time.Time
}

// MessageCount is the number of conversation messages in the turn's range; an open turn's range ends at the thread's
// last number.
func (t MessagingTurn) MessageCount(threadLastSeq int64) int64 {
	last := threadLastSeq
	if t.LastSeq != nil {
		last = *t.LastSeq
	}
	if t.FirstSeq < 1 || last < t.FirstSeq {
		return 0
	}
	return last - t.FirstSeq + 1
}

// Customer intents a bot may report (owner decision B1, 2026-12-06) and the turn's customer_intent check.
const (
	CustomerIntentPurchase    = "purchase"
	CustomerIntentAfterSales  = "after_sales"
	CustomerIntentInformation = "information"
)

// CustomerIntents lists the valid customer intents.
var CustomerIntents = []string{CustomerIntentPurchase, CustomerIntentAfterSales, CustomerIntentInformation}

// ValidCustomerIntent keeps a known intent and turns anything else into "" (unknown).
func ValidCustomerIntent(value string) string {
	for _, intent := range CustomerIntents {
		if value == intent {
			return value
		}
	}
	return ""
}

// A conversation session is a turn: it ends by the fixed 24-hour inactivity expiry or a manual close.
const (
	TurnCloseExpired = "expired"
	TurnCloseManual  = "closed_manually"
	// MaxSessionNoteRunes bounds a session note.
	MaxSessionNoteRunes = 1000
)

// SessionOutcomes is the proposed outcome set for a conversation session (owner decision pending on the exact set).
var SessionOutcomes = map[string]bool{
	"order_placed": true, "consulted": true, "price_inquiry": true, "complaint": true, "no_response": true, "other": true,
}

// TurnClosure describes how a turn closes. Expiry and manual close share one closing write (CloseTurn).
type TurnClosure struct {
	Cause, ClosedBy, Outcome, Note string
}

// SessionInput closes a session manually or edits a closed session's outcome and note at the expected version.
type SessionInput struct {
	ExpectedVersion int64
	Outcome, Note   string
}

// SessionOrder is an order created from Desk during a session.
type SessionOrder struct {
	ID, OrderNumber, Status string
}

// MessagingSession is one turn of a thread with its message count (from its range), first message and linked orders.
type MessagingSession struct {
	Turn           MessagingTurn
	MessageCount   int64
	FirstMessageID string
	Orders         []SessionOrder
}

// MessagingSessionPage lists a thread's sessions newest first.
type MessagingSessionPage struct {
	Items      []MessagingSession
	NextCursor string
}

const (
	TurnOpen   = "open"
	TurnClosed = "closed"
	// TurnInactivityWindow is the single MVP inactivity period after which an open turn closes.
	TurnInactivityWindow = 24 * time.Hour
)

// ExpiryDue reports whether an open turn has been inactive for the whole window. needs_human and a bot proposal
// waiting for review always block expiry.
func (t MessagingTurn) ExpiryDue(now time.Time) bool {
	return t.ExpiryDueWithin(now, TurnInactivityWindow)
}

// ExpiryDueWithin is ExpiryDue for the turn's inbox window (P7b, owner decision Q7).
func (t MessagingTurn) ExpiryDueWithin(now time.Time, window time.Duration) bool {
	return t.Lifecycle == TurnOpen && !t.NeedsHuman && !t.ReviewPending && !t.LastActivityAt.After(now.Add(-window))
}

// Inbound placements decide where a customer message lands relative to the thread's latest turn.
const (
	InboundAppend  = "append"  // continue the open turn
	InboundNewTurn = "new"     // open a new unassigned turn
	InboundHistory = "history" // record on the closed turn only; neither reopens nor extends it
)

// InboundPlacement places a customer message by its source event time. A message that is not newer than the
// closed turn's recorded activity, or that is already older than a whole inactivity window, is delayed or
// replayed history: it must not manufacture a new turn.
func InboundPlacement(latest *MessagingTurn, sourceAt, now time.Time) string {
	return InboundPlacementWithin(latest, sourceAt, now, TurnInactivityWindow)
}

// InboundPlacementWithin is InboundPlacement for the thread inbox's inactivity window (P7b).
func InboundPlacementWithin(latest *MessagingTurn, sourceAt, now time.Time, window time.Duration) string {
	switch {
	case latest == nil:
		return InboundNewTurn
	case latest.Lifecycle == TurnOpen:
		return InboundAppend
	case !sourceAt.After(latest.LastActivityAt) || !sourceAt.After(now.Add(-window)):
		return InboundHistory
	default:
		return InboundNewTurn
	}
}

// MessagingSummary is the tenant-wide Desk notification state.
type MessagingSummary struct {
	WaitingStaff int64
}

// TurnRef names one turn for background processing.
type TurnRef struct {
	TenantID, ThreadID, TurnID string
	// Window is the inactivity window of the turn's inbox (expiry candidates only).
	Window time.Duration
}
type MessagingMessage struct {
	ID, TenantID, ThreadID, TurnID, Direction, ActorID, Body, RequestKey, RequestHash, Status string
	CreatedAt                                                                                 time.Time
	ContentType, DeliveryStatus, DeliveryErrorReason                                          string
	// MediaKinds lists every attachment kind the customer sent (unsupported_media and media messages).
	MediaKinds []string
	// Attachments are the stored attachments of a media message, in the order sent; possibly fewer than MediaKinds.
	Attachments []MessageAttachment
	// DraftState is DraftNone for every conversation message; a draft (Status MessageStatusDraft) is a reply waiting
	// for review and is never part of the conversation history (agent conversation migration P6).
	DraftState string
	// AuthorAgentID is the agent that wrote an outbound message, as stored (resolved by the repository on insert).
	AuthorAgentID string
	// CitedSourceIDs are the knowledge sources of a bot draft.
	CitedSourceIDs []string
	// ThreadSeq is the message's per-thread number (EPIC-013 R1), given out by the repository on insert; 0 for a draft.
	ThreadSeq int64
}

// Drafts (agent conversation migration P6). A draft is an outbound message row waiting for review. Approving it sends
// the reply as a new conversation message and marks the draft approved; rejecting (discard, or superseded by a newer
// customer message or a regenerate) marks it rejected. While the reply router still writes proposals, every bot draft
// belongs to one proposal (ReplyProposal.DraftMessageID), whose control generation decides staleness.
const (
	MessageStatusDraft = "draft"
	DraftNone          = "none"
	DraftPending       = "pending"
	DraftApproved      = "approved"
	DraftRejected      = "rejected"
)

// DraftStateFor is the draft state that mirrors a proposal status: pending while the proposal waits, approved once it
// was sent, rejected for every other end.
func DraftStateFor(proposalStatus string) string {
	switch proposalStatus {
	case ProposalPending:
		return DraftPending
	case ProposalSent, ProposalAutoSent:
		return DraftApproved
	default:
		return DraftRejected
	}
}

type MessagingConversation struct {
	Thread MessagingThread
	Turn   *MessagingTurn
}
type MessagingDetail struct {
	Conversation MessagingConversation
	Messages     []MessagingMessage
	NextCursor   string
	// Proposals are the latest turn's live bot reply proposals (routing or pending) with derived staleness.
	Proposals []ProposalView
	// Routing is the rule of the conversation's agent (EPIC-013 R3): who returning to the bot reaches, whether the bot
	// is on, and which team's queue a team transfer targets.
	Routing AgentRouting
}
type MessagingPage struct {
	Items      []MessagingConversation
	NextCursor string
}
type MessagingQuery struct {
	Cursor, Filter, Sort string
	Limit                int
}

// Conversation priority ranks (sort=priority), most urgent first: a bot answer waiting for staff review, a
// conversation handed to staff and unassigned, the caller's own, the bot's, other open ones, closed ones.
const (
	ConversationRankReview = iota
	ConversationRankHandoff
	ConversationRankMine
	ConversationRankBot
	ConversationRankOpen
	ConversationRankClosed
)

// RankCursor is the sort=priority keyset cursor: the last item's rank and thread ID.
func RankCursor(rank int, thread string) string { return strconv.Itoa(rank) + "_" + thread }

// ParseRankCursor reads a RankCursor; ok is false when it is malformed.
func ParseRankCursor(value string) (int, string, bool) {
	head, thread, found := strings.Cut(value, "_")
	rank, err := strconv.Atoi(head)
	if !found || err != nil || rank < ConversationRankReview || rank > ConversationRankClosed || len(head) != 1 {
		return 0, "", false
	}
	return rank, thread, true
}

type MessagingInbound struct{ ExternalKey, DisplayName, Body, RequestKey string }
type MessagingCommand struct {
	ExpectedVersion, ContextRevision int64
	AssigneeID                       *string
	Body, RequestKey, Reason         string
}

// HandlingState projects existing durable control fields without a second state store.
// needs_human is an escalation flag, not a controller: it survives a claim until the assigned sale resolves it,
// and only ever blocks the bot. Unknown combinations fail closed; consumers must not treat them as bot permission.
func (t MessagingTurn) HandlingState() string {
	if t.Control == "system" && t.AssigneeID == nil && !t.NeedsHuman {
		return "BOT_ACTIVE"
	}
	if t.Control == "sales" && t.AssigneeID == nil {
		return "WAITING_STAFF"
	}
	if t.Control == "sales" && t.AssigneeID != nil {
		return "STAFF_ACTIVE"
	}
	return "UNKNOWN"
}

// HandlingClosed is the handling state reported to clients for a closed turn.
const HandlingClosed = "CLOSED"

// ReportedHandlingState is the handling state clients see: CLOSED for a closed turn, whose control fields keep the
// values they had at close and no longer describe who handles the conversation, else HandlingState. Business checks
// keep using HandlingState together with Lifecycle.
func (t MessagingTurn) ReportedHandlingState() string {
	if t.Lifecycle == TurnClosed {
		return HandlingClosed
	}
	return t.HandlingState()
}
