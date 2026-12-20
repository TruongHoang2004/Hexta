package messaging

import (
	"errors"
	"time"
)

// ConversationChangedTopic carries ConversationChanged inside events.Envelope. Producer: API messaging command side
// (outbox). Consumer: API conversation read model.
const ConversationChangedTopic = "hexta.messaging.conversations.v1"

// ConversationChangedEventType is the envelope event_type and the API outbox row type.
const ConversationChangedEventType = "messaging.conversation.changed"

// Thread states and session handlers carried by the snapshot (EPIC-013 R4, design section 4.1).
const (
	ThreadIdle    = "idle"
	ThreadBot     = "bot"
	ThreadWaiting = "waiting"
	ThreadMember  = "member"

	HandlerBot    = "bot"
	HandlerMember = "member"
)

// ConversationChanged is the full thread after a committed change, with its state and its latest session, so
// consumers can upsert idempotently. It carries no message bodies or customer contact data. The snapshot is per
// thread: a thread that only waits (it never had a session) still has one, without Session.
type ConversationChanged struct {
	ThreadID        string    `json:"thread_id"`
	ExternalKey     string    `json:"external_key"`
	DisplayName     string    `json:"display_name"`
	ConnectionID    string    `json:"connection_id,omitempty"`
	RecipientID     string    `json:"recipient_id,omitempty"`
	ThreadCreatedAt time.Time `json:"thread_created_at"`
	ThreadUpdatedAt time.Time `json:"thread_updated_at"`
	// AvatarMediaID is the customer's avatar object in the media service (absent when none).
	AvatarMediaID string `json:"avatar_media_id,omitempty"`
	// AgentID is the thread's agent; it never changes. State is idle, bot, waiting or member. ThreadVersion advances
	// on every state change; with the session's version it orders snapshots of one thread.
	AgentID       string `json:"agent_id"`
	State         string `json:"state"`
	ThreadVersion int64  `json:"thread_version"`
	// WaitingSince and WaitingReason are set exactly while State is waiting.
	WaitingSince  *time.Time `json:"waiting_since,omitempty"`
	WaitingReason string     `json:"waiting_reason,omitempty"`
	// LastSeq is the thread's last message number.
	LastSeq int64 `json:"last_seq"`
	// Session is the thread's latest session: the open one, else the most recently closed; absent for a thread that
	// never had one.
	Session *ConversationSession `json:"session,omitempty"`
}

// ConversationSession is a session (stored as a turn) inside a ConversationChanged snapshot.
type ConversationSession struct {
	TurnID    string `json:"turn_id"`
	Lifecycle string `json:"lifecycle"`
	// HandlerKind is bot or member; HandlerMemberID is the member's user ID of a member session.
	HandlerKind     string    `json:"handler_kind"`
	HandlerMemberID string    `json:"handler_member_id,omitempty"`
	ContextRevision int64     `json:"context_revision"`
	TurnVersion     int64     `json:"turn_version"`
	LastActivityAt  time.Time `json:"last_activity_at"`
	// ReviewPending is true while a bot session's proposal waits for staff review.
	ReviewPending bool `json:"review_pending,omitempty"`
	// ClosedAt and CloseCause are set on a closed session; Outcome once a session outcome is recorded.
	ClosedAt   *time.Time `json:"closed_at,omitempty"`
	CloseCause string     `json:"close_cause,omitempty"`
	Outcome    string     `json:"outcome,omitempty"`
	// HandoffReason is why the session was handed over (close cause handed_off or released).
	HandoffReason string `json:"handoff_reason,omitempty"`
	// OpenedAt, FirstSeq and LastSeq are the session's open time and its range of thread message numbers; LastSeq is
	// absent while the session is open. Snapshots written before these fields existed carry none of them.
	OpenedAt *time.Time `json:"opened_at,omitempty"`
	FirstSeq int64      `json:"first_seq,omitempty"`
	LastSeq  *int64     `json:"last_seq,omitempty"`
}

// Key orders changes per thread.
func (e ConversationChanged) Key() string { return e.ThreadID }

// LegacyShape reports whether the payload is a snapshot written before EPIC-013 R4 (it names no agent and no state).
// Such events can stay in Kafka after the release; they describe threads that no longer exist and consumers ignore
// them.
func (e ConversationChanged) LegacyShape() bool { return e.AgentID == "" && e.State == "" }

func (e ConversationChanged) Validate() error {
	if e.ThreadID == "" || e.AgentID == "" || e.ThreadVersion < 1 {
		return errors.New("invalid conversation change")
	}
	switch e.State {
	case ThreadIdle, ThreadBot, ThreadWaiting, ThreadMember:
	default:
		return errors.New("invalid conversation state")
	}
	if (e.State == ThreadWaiting) != (e.WaitingSince != nil) || (e.State == ThreadWaiting) != (e.WaitingReason != "") {
		return errors.New("invalid conversation waiting fields")
	}
	if s := e.Session; s != nil {
		if s.TurnID == "" || s.TurnVersion < 1 || (s.Lifecycle != "open" && s.Lifecycle != "closed") {
			return errors.New("invalid conversation session")
		}
		if (s.HandlerKind != HandlerBot && s.HandlerKind != HandlerMember) || (s.HandlerKind == HandlerMember) != (s.HandlerMemberID != "") {
			return errors.New("invalid conversation session handler")
		}
	}
	open := e.Session != nil && e.Session.Lifecycle == "open"
	if open != (e.State == ThreadBot || e.State == ThreadMember) {
		return errors.New("conversation state does not match its session")
	}
	return nil
}
