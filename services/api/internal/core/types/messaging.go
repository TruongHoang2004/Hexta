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
	// AgentID is the thread's agent: a bot agent or a team agent. It never changes (D11); connection, customer and
	// agent are the thread's key.
	AgentID string
	// State says who has the customer now (design section 4.1): ThreadIdle, ThreadBot, ThreadWaiting or ThreadMember.
	// The repository writes it together with every session open and close; services never set it.
	State string
	// Version advances on every state change, never on a message; thread actions are fenced by it.
	Version int64
	// WaitingSince and WaitingReason are set exactly while the thread waits for a member of its agent's team.
	WaitingSince  *time.Time
	WaitingReason string
}

// Thread states (design section 4.1). A thread has an open session exactly in ThreadBot and ThreadMember.
const (
	// ThreadIdle: nothing in progress.
	ThreadIdle = "idle"
	// ThreadBot: the agent's bot handles the customer in the open session.
	ThreadBot = "bot"
	// ThreadWaiting: the customer needs a person and no session is open; it never expires.
	ThreadWaiting = "waiting"
	// ThreadMember: a member of the agent's team handles the customer in the open session.
	ThreadMember = "member"
)

// Engaged reports whether the thread is the customer's engaged thread (not idle); a customer has at most one.
func (t MessagingThread) Engaged() bool { return t.State != ThreadIdle && t.State != "" }

// Reasons a thread waits (waiting_reason). The handover reasons (handoffReasons, aiHandoffReasons, HandoffReasonBotOff)
// are also a session's handoff_reason.
const (
	// WaitingNewConversation: a customer wrote to a team agent's thread.
	WaitingNewConversation = "new_conversation"
	// WaitingStaffHandoff: a member released the conversation to the team without another reason.
	WaitingStaffHandoff = "staff_handoff"
)

// Session handlers (handler_kind).
const (
	HandlerBot    = "bot"
	HandlerMember = "member"
)

// MessagingTurn is a session: a stretch of a thread handled by exactly one handler from open to close (D1, D8). The
// stored name stays turn (E12).
type MessagingTurn struct {
	ID, TenantID, ThreadID, Lifecycle string
	// HandlerKind is HandlerBot (the thread agent's bot) or HandlerMember; HandlerMemberID is the member's user ID,
	// set exactly for a member session. A session never changes handler.
	HandlerKind, HandlerMemberID string
	ContextRevision, Version     int64
	LastActivityAt               time.Time
	// ClosedAt is set once the session closes; a closed session is never reopened.
	ClosedAt *time.Time
	// CloseCause is one of the TurnClose causes on a closed session; ClosedBy names the member who closed it (manual
	// close, takeover, assignment, release, return to the bot), empty when the system or the bot did.
	CloseCause, ClosedBy string
	// Outcome (one of SessionOutcomes) and Note describe the session; both are empty until recorded.
	Outcome, Note string
	// HandoffReason is why the session was handed over (TurnCloseHandedOff, TurnCloseReleased).
	HandoffReason string
	// ReviewPending marks an open bot session whose live bot proposal waits for staff review (owner decision D3,
	// 2026-11-26): it does not expire (E6). It is cleared when the proposal is sent, discarded or superseded and when
	// the session closes.
	ReviewPending bool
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

// Open reports whether the session is open.
func (t MessagingTurn) Open() bool { return t.Lifecycle == TurnOpen }

// BotSession reports whether the session is an open session of the thread agent's bot.
func (t MessagingTurn) BotSession() bool { return t.Open() && t.HandlerKind == HandlerBot }

// HandledBy reports whether the member handles the open session.
func (t MessagingTurn) HandledBy(member string) bool {
	return t.Open() && t.HandlerKind == HandlerMember && member != "" && t.HandlerMemberID == member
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

// How a session closes (close_cause, design section 4.2).
const (
	// TurnCloseExpired and TurnCloseManual end the conversation: the thread goes idle.
	TurnCloseExpired = "expired"
	TurnCloseManual  = "closed_manually"
	// TurnCloseHandedOff (the bot gave up) and TurnCloseReleased (the member gave it back to the team) leave the
	// thread waiting.
	TurnCloseHandedOff = "handed_off"
	TurnCloseReleased  = "released"
	// TurnCloseTakenOver, TurnCloseReassigned and TurnCloseReturnedToBot are followed at once by the next handler's
	// session.
	TurnCloseTakenOver     = "taken_over"
	TurnCloseReassigned    = "reassigned"
	TurnCloseReturnedToBot = "returned_to_bot"
	// TurnCloseRerouted closes a bot session whose connection now points to another agent (design section 4.3).
	TurnCloseRerouted = "rerouted"
	// MaxSessionNoteRunes bounds a session note.
	MaxSessionNoteRunes = 1000
)

// SessionOutcomes is the proposed outcome set for a conversation session (owner decision pending on the exact set).
var SessionOutcomes = map[string]bool{
	"order_placed": true, "consulted": true, "price_inquiry": true, "complaint": true, "no_response": true, "other": true,
}

// TurnClosure describes how a session closes. Every close goes through one closing write (CloseTurn), which also
// moves the thread: waiting (with HandoffReason) after TurnCloseHandedOff and TurnCloseReleased, idle otherwise.
type TurnClosure struct {
	Cause, ClosedBy, Outcome, Note string
	// HandoffReason is the reason of a handover (TurnCloseHandedOff, TurnCloseReleased) and the thread's waiting reason.
	HandoffReason string
}

// LeavesWaiting reports whether the close leaves the thread waiting for a member.
func (c TurnClosure) LeavesWaiting() bool {
	return c.Cause == TurnCloseHandedOff || c.Cause == TurnCloseReleased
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

// ExpiryDue reports whether an open session has been inactive for the whole window of its thread's agent (E5). A
// bot session whose draft waits for review never expires, and neither does a member session in which the member has
// not replied yet (E6): replied says whether the session's range holds a reply.
func (t MessagingTurn) ExpiryDue(now time.Time, window time.Duration, replied bool) bool {
	if !t.Open() || t.ReviewPending || (t.HandlerKind == HandlerMember && !replied) {
		return false
	}
	return !t.LastActivityAt.After(now.Add(-window))
}

// Inbound placements decide what a customer message does to its thread (design section 4.2).
const (
	// InboundAppend: the thread has an open session; the message continues it.
	InboundAppend = "append"
	// InboundStart: the thread is idle and the message is live; it starts a bot session or leaves the thread waiting.
	InboundStart = "start"
	// InboundWaiting: the thread already waits for a member; the message is stored and nothing else changes.
	InboundWaiting = "waiting"
	// InboundHistory: a delayed or replayed message on an idle thread; it is stored and changes neither the state
	// nor any session.
	InboundHistory = "history"
)

// InboundPlacement places a customer message on its thread by the thread's state and, on an idle thread, by the
// message's source event time against the latest (closed) session: a message from before the second in which that
// session's recorded activity happened, or that is already older than a whole inactivity window, is delayed history
// and must not start a conversation. The comparison is by whole seconds because platform times have no finer
// resolution (Telegram): a customer who writes in the same second a member closes the session is live, not history.
// Replays of a stored message never get here (ingress deduplicates by source identity).
func InboundPlacement(thread MessagingThread, latest *MessagingTurn, sourceAt, now time.Time, window time.Duration) string {
	switch {
	case thread.State == ThreadBot || thread.State == ThreadMember:
		return InboundAppend
	case thread.State == ThreadWaiting:
		return InboundWaiting
	case latest != nil && (sourceAt.Before(latest.LastActivityAt.Truncate(time.Second)) || !sourceAt.After(now.Add(-window))):
		return InboundHistory
	default:
		return InboundStart
	}
}

// MessagingSummary is the tenant-wide Desk notification state: the conversations that need a person. WaitingStaff
// counts threads waiting for a member of their agent's team; ReviewPending counts bot sessions whose draft waits for
// staff review.
type MessagingSummary struct {
	WaitingStaff, ReviewPending int64
}

// TurnRef names one session for background processing.
type TurnRef struct {
	TenantID, ThreadID, TurnID string
	// Window is the inactivity window of the thread's agent (expiry candidates only).
	Window time.Duration
}
type MessagingMessage struct {
	// A message belongs to its thread (D10), not to a session: the session whose range holds ThreadSeq covers it, and
	// a message stored while the thread waited or was idle belongs to none.
	ID, TenantID, ThreadID, Direction, ActorID, Body, RequestKey, RequestHash, Status string
	CreatedAt                                                                         time.Time
	ContentType, DeliveryStatus, DeliveryErrorReason                                  string
	// MediaKinds lists every attachment kind the customer sent (unsupported_media and media messages).
	MediaKinds []string
	// Attachments are the stored attachments of a media message, in the order sent; possibly fewer than MediaKinds.
	Attachments []MessageAttachment
	// DraftState is DraftNone for every conversation message; a draft (Status MessageStatusDraft) is a reply waiting
	// for review and is never part of the conversation history (agent conversation migration P6).
	DraftState string
	// AuthorAgentID is the bot agent that wrote an outbound message (the thread's agent), as stored by the repository
	// on insert; empty for a customer's and a member's message.
	AuthorAgentID string
	// CitedSourceIDs are the knowledge sources of a bot draft.
	CitedSourceIDs []string
	// ThreadSeq is the message's per-thread number (EPIC-013 R1), given out by the repository on insert; 0 for a draft.
	ThreadSeq int64
}

// Drafts (agent conversation migration P6). A draft is an outbound message row waiting for review. Approving it sends
// the reply as a new conversation message and marks the draft approved; rejecting (discard, or superseded by a newer
// customer message or a regenerate) marks it rejected. Every bot draft belongs to one proposal
// (ReplyProposal.DraftMessageID), which names its session; a draft of a closed session is stale.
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

// MessagingConversation is a thread with its latest session: the open one, else the most recently closed; nil for a
// thread that never had a session (it has only waited).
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
	// AgentID limits the conversation list to one agent's threads; empty lists every agent's.
	AgentID string
	Limit   int
}

// Conversation list filters (design section 6.1). Every filter except all lists engaged threads only.
const (
	// FilterWaiting: threads waiting for a member.
	FilterWaiting = "waiting"
	// FilterReview: bot sessions whose draft waits for staff review.
	FilterReview = "review"
	// FilterBot: threads the bot handles.
	FilterBot = "bot"
	// FilterMine: threads whose open session the caller handles.
	FilterMine = "mine"
	FilterAll  = "all"
)

// Conversation priority ranks (sort=priority), most urgent first: a bot answer waiting for staff review, a thread
// waiting for a member, the caller's own, the bot's, another member's, idle ones.
const (
	ConversationRankReview = iota
	ConversationRankWaiting
	ConversationRankMine
	ConversationRankBot
	ConversationRankOpen
	ConversationRankIdle
)

// RankCursor is the sort=priority keyset cursor: the last item's rank and thread ID.
func RankCursor(rank int, thread string) string { return strconv.Itoa(rank) + "_" + thread }

// ParseRankCursor reads a RankCursor; ok is false when it is malformed.
func ParseRankCursor(value string) (int, string, bool) {
	head, thread, found := strings.Cut(value, "_")
	rank, err := strconv.Atoi(head)
	if !found || err != nil || rank < ConversationRankReview || rank > ConversationRankIdle || len(head) != 1 {
		return 0, "", false
	}
	return rank, thread, true
}

type MessagingInbound struct{ ExternalKey, DisplayName, Body, RequestKey string }

// MessagingCommand is a simulated staff reply at the session version and context the sender saw.
type MessagingCommand struct {
	ExpectedVersion, ContextRevision int64
	Body, RequestKey                 string
}
