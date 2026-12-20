package types

import (
	"testing"
	"time"
)

// A session has one handler from open to close (design invariant 4): the bot acts only on its own open bot session,
// a member only on the open session they handle, and nobody on a closed one.
func TestSessionHandlerChecks(t *testing.T) {
	closedAt := time.Now()
	cases := []struct {
		name                       string
		turn                       MessagingTurn
		open, bot, sale, emptyName bool
	}{
		{"open bot session", MessagingTurn{Lifecycle: TurnOpen, HandlerKind: HandlerBot}, true, true, false, false},
		{"open member session", MessagingTurn{Lifecycle: TurnOpen, HandlerKind: HandlerMember, HandlerMemberID: "sale"}, true, false, true, false},
		{"another member's session", MessagingTurn{Lifecycle: TurnOpen, HandlerKind: HandlerMember, HandlerMemberID: "peer"}, true, false, false, false},
		{"closed bot session", MessagingTurn{Lifecycle: TurnClosed, HandlerKind: HandlerBot, ClosedAt: &closedAt}, false, false, false, false},
		{"closed member session", MessagingTurn{Lifecycle: TurnClosed, HandlerKind: HandlerMember, HandlerMemberID: "sale", ClosedAt: &closedAt}, false, false, false, false},
		{"member session without a member", MessagingTurn{Lifecycle: TurnOpen, HandlerKind: HandlerMember}, true, false, false, false},
	}
	for _, tc := range cases {
		if tc.turn.Open() != tc.open || tc.turn.BotSession() != tc.bot || tc.turn.HandledBy("sale") != tc.sale || tc.turn.HandledBy("") != tc.emptyName {
			t.Errorf("%s: open %v, bot %v, handled by sale %v", tc.name, tc.turn.Open(), tc.turn.BotSession(), tc.turn.HandledBy("sale"))
		}
	}
}

// Only a thread that is not idle is the customer's engaged thread (design section 4.1).
func TestThreadEngaged(t *testing.T) {
	for state, want := range map[string]bool{ThreadIdle: false, "": false, ThreadBot: true, ThreadWaiting: true, ThreadMember: true} {
		if got := (MessagingThread{State: state}).Engaged(); got != want {
			t.Errorf("state %q: engaged %v, want %v", state, got, want)
		}
	}
}

// Only a handover (the bot's or a member's release) leaves the thread waiting; every other close ends the
// conversation or is followed by the next handler's session.
func TestClosureLeavesWaiting(t *testing.T) {
	for cause, want := range map[string]bool{
		TurnCloseHandedOff: true, TurnCloseReleased: true,
		TurnCloseExpired: false, TurnCloseManual: false, TurnCloseTakenOver: false, TurnCloseReassigned: false,
		TurnCloseReturnedToBot: false, TurnCloseRerouted: false,
	} {
		if got := (TurnClosure{Cause: cause}).LeavesWaiting(); got != want {
			t.Errorf("%s: leaves waiting %v, want %v", cause, got, want)
		}
	}
}

// E5 and E6: an open session expires after its agent's window without activity, except a bot session whose draft
// waits for review and a member session in which the member has not replied yet. A closed session never expires.
func TestMessagingTurnExpiryEligibility(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	window := TurnInactivityWindow
	due := now.Add(-window)
	bot := func(activity time.Time) MessagingTurn {
		return MessagingTurn{Lifecycle: TurnOpen, HandlerKind: HandlerBot, LastActivityAt: activity}
	}
	member := func(activity time.Time) MessagingTurn {
		return MessagingTurn{Lifecycle: TurnOpen, HandlerKind: HandlerMember, HandlerMemberID: "sale", LastActivityAt: activity}
	}
	review := bot(due.Add(-48 * time.Hour))
	review.ReviewPending = true
	closed := bot(due.Add(-time.Hour))
	closed.Lifecycle = TurnClosed
	cases := []struct {
		name    string
		turn    MessagingTurn
		replied bool
		want    bool
	}{
		{"bot session exactly one window inactive", bot(due), false, true},
		{"bot session older than the window", bot(due.Add(-time.Hour)), false, true},
		{"bot session with recent activity", bot(due.Add(time.Second)), false, false},
		{"bot draft waiting for review never expires", review, false, false},
		{"member session without a reply never expires", member(due.Add(-48 * time.Hour)), false, false},
		{"member session after a reply expires", member(due.Add(-time.Hour)), true, true},
		{"member session after a reply with recent activity", member(due.Add(time.Minute)), true, false},
		{"closed session", closed, true, false},
	}
	for _, c := range cases {
		if got := c.turn.ExpiryDue(now, window, c.replied); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	// The window is the agent's (E5).
	if turn := bot(now.Add(-2 * time.Hour)); !turn.ExpiryDue(now, InactivityWindow(60), false) || turn.ExpiryDue(now, InactivityWindow(0), false) {
		t.Fatal("expiry must follow the agent's window (0 is the 24 h default)")
	}
}

// A customer message lands by the thread's state (design section 4.2): an open session appends, a waiting thread only
// stores it, and on an idle thread a delayed or replayed message is history that changes neither the state nor any
// session, while a genuinely new one starts the conversation again (D12).
func TestMessagingInboundPlacementIgnoresReplayedHistory(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	window := TurnInactivityWindow
	lastActivity := now.Add(-30 * time.Hour)
	closed := &MessagingTurn{Lifecycle: TurnClosed, LastActivityAt: lastActivity}
	idle := MessagingThread{State: ThreadIdle}
	cases := []struct {
		name     string
		thread   MessagingThread
		latest   *MessagingTurn
		sourceAt time.Time
		want     string
	}{
		{"first message", idle, nil, now, InboundStart},
		{"bot session continues", MessagingThread{State: ThreadBot}, nil, now, InboundAppend},
		{"member session continues", MessagingThread{State: ThreadMember}, nil, now, InboundAppend},
		{"old message on an open session still appends", MessagingThread{State: ThreadBot}, nil, lastActivity.Add(-time.Hour), InboundAppend},
		{"waiting thread only stores", MessagingThread{State: ThreadWaiting}, nil, now, InboundWaiting},
		{"genuinely new after a close", idle, closed, now.Add(-time.Minute), InboundStart},
		{"delayed message from before the last activity", idle, closed, lastActivity.Add(-time.Minute), InboundHistory},
		{"delayed message from the second before the last activity", idle, closed, lastActivity.Add(-time.Second), InboundHistory},
		// Platform times have whole seconds: the session closed at 12:00:00.4 and the customer wrote at 12:00:00.
		{"same second as the close is live", idle, &MessagingTurn{Lifecycle: TurnClosed, LastActivityAt: now.Add(-time.Minute + 400*time.Millisecond)}, now.Add(-time.Minute), InboundStart},
		{"delayed beyond a whole window", idle, closed, lastActivity.Add(time.Hour), InboundHistory},
	}
	for _, c := range cases {
		if got := InboundPlacement(c.thread, c.latest, c.sourceAt, now, window); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	// The history bound is the agent's window (E5).
	source := now.Add(-2 * time.Hour)
	recent := &MessagingTurn{Lifecycle: TurnClosed, LastActivityAt: now.Add(-3 * time.Hour)}
	if InboundPlacement(idle, recent, source, now, InactivityWindow(0)) != InboundStart || InboundPlacement(idle, recent, source, now, time.Hour) != InboundHistory {
		t.Fatal("a message older than the agent window is history")
	}
}

// A session's message count is its range of thread numbers (EPIC-013 R1): an open session runs to the thread's last
// number, a closed one to its own last number, and an empty or unnumbered range counts nothing.
func TestTurnMessageCountFromRange(t *testing.T) {
	last := func(value int64) *int64 { return &value }
	cases := []struct {
		name string
		turn MessagingTurn
		top  int64
		want int64
	}{
		{"open runs to the thread's last number", MessagingTurn{FirstSeq: 3}, 7, 5},
		{"open without messages yet", MessagingTurn{FirstSeq: 8}, 7, 0},
		{"closed keeps its own end", MessagingTurn{FirstSeq: 3, LastSeq: last(4)}, 9, 2},
		{"closed empty", MessagingTurn{FirstSeq: 5, LastSeq: last(4)}, 9, 0},
		{"no range", MessagingTurn{}, 9, 0},
	}
	for _, c := range cases {
		if got := c.turn.MessageCount(c.top); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

// A proposal is stale once its session is not the open session given (design section 4.5): it closed, or another
// session followed it.
func TestProposalStaleBySession(t *testing.T) {
	p := ReplyProposal{TurnID: "s1"}
	if p.Stale(MessagingTurn{ID: "s1", Lifecycle: TurnOpen}) {
		t.Fatal("a proposal of the open session is current")
	}
	if !p.Stale(MessagingTurn{ID: "s1", Lifecycle: TurnClosed}) || !p.Stale(MessagingTurn{ID: "s2", Lifecycle: TurnOpen}) {
		t.Fatal("a proposal of a closed or another session is stale")
	}
}
