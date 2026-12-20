package repository

import (
	"sort"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/stretchr/testify/require"
)

// conversationsInEveryState writes, through the repository's write paths, threads in every state and every kind of
// session close: idle without a session, a bot session with a draft, a bot handover that left the thread waiting with
// a message stored while it waited, a team agent's waiting thread taken by a member, an expired bot session followed
// by a waiting thread of another agent for the same customer, and a takeover followed by a manual close. It returns
// the number of threads per state.
func conversationsInEveryState(t *testing.T, f *conversationFixture) map[string]int64 {
	t.Helper()
	f.thread(t, f.botAgent, "")

	replying := f.thread(t, f.botAgent, "")
	f.open(t, replying, types.HandlerBot, "")
	f.inbound(t, replying)
	f.message(t, replying, "outbound", types.BotActorID, "simulated")
	f.message(t, replying, "outbound", types.BotActorID, types.MessageStatusDraft)

	handedOver := f.thread(t, f.botAgent, "")
	f.open(t, handedOver, types.HandlerBot, "")
	f.inbound(t, handedOver)
	f.close(t, handedOver, types.TurnClosure{Cause: types.TurnCloseHandedOff, HandoffReason: "ai_error"})
	f.inbound(t, handedOver)

	claimed := f.thread(t, f.teamAgent, "")
	f.wait(t, claimed, types.WaitingNewConversation)
	f.inbound(t, claimed)
	f.open(t, claimed, types.HandlerMember, f.sale)
	f.message(t, claimed, "outbound", f.sale, "simulated")

	key := "sim:returning-customer"
	expired := f.thread(t, f.botAgent, key)
	f.open(t, expired, types.HandlerBot, "")
	f.inbound(t, expired)
	f.close(t, expired, types.TurnClosure{Cause: types.TurnCloseExpired})
	moved := f.thread(t, f.teamAgent, key)
	f.wait(t, moved, types.WaitingNewConversation)
	f.inbound(t, moved)

	closed := f.thread(t, f.botAgent, "")
	f.open(t, closed, types.HandlerBot, "")
	f.inbound(t, closed)
	f.close(t, closed, types.TurnClosure{Cause: types.TurnCloseTakenOver, ClosedBy: f.sale})
	f.open(t, closed, types.HandlerMember, f.sale)
	f.message(t, closed, "outbound", f.sale, "simulated")
	f.close(t, closed, types.TurnClosure{Cause: types.TurnCloseManual, ClosedBy: f.sale, Outcome: "other"})
	f.inbound(t, closed)

	return map[string]int64{types.ThreadIdle: 3, types.ThreadBot: 1, types.ThreadWaiting: 2, types.ThreadMember: 1}
}

// Conversations written through the repository's own write paths keep every invariant the checker reads.
func TestThreadStateCheckPassesAConsistentDatabase(t *testing.T) {
	db := testutil.Database(t)
	f := newConversationFixture(t, db)
	states := conversationsInEveryState(t, f)
	other := newConversationFixture(t, db)
	busy := other.thread(t, other.botAgent, "")
	other.open(t, busy, types.HandlerBot, "")
	other.inbound(t, busy)

	report := threadStateReport(t, db, f.tenant)
	require.Zero(t, report.Findings, "%+v", report.Checks)
	require.Equal(t, f.tenant, report.Tenant)
	require.Equal(t, states, report.ThreadsByState)
	require.EqualValues(t, 7, report.Threads)
	require.EqualValues(t, 6, report.Sessions)
	require.EqualValues(t, 2, report.OpenSessions)
	require.EqualValues(t, 11, report.Messages, "conversation messages only, not the draft")
	require.Len(t, report.Checks, len(ThreadStateChecks))
	for _, check := range ThreadStateChecks {
		require.Zero(t, report.Checks[check].Findings, check)
		require.NotNil(t, report.Checks[check].Samples, check)
	}
	all := threadStateReport(t, db, "")
	require.EqualValues(t, 8, all.Threads, "every tenant")
	require.Zero(t, all.Findings)
	requireConsistentConversations(t, db)
}

// Every broken invariant is reported under its check with the offending IDs, scoped by tenant and bounded by the
// sample limit. The constraints that would refuse the broken rows are dropped first: the checker must not rely on
// them. The numbering findings include every finding of the R1 numbering check.
func TestThreadStateCheckReportsEveryBrokenInvariant(t *testing.T) {
	db := testutil.Database(t)
	for _, statement := range []string{
		`ALTER TABLE messaging_threads DROP CONSTRAINT messaging_threads_waiting_check`,
		`DROP INDEX idx_messaging_threads_engaged`,
		`DROP INDEX idx_messaging_messages_thread_seq`,
		`ALTER TABLE messaging_messages DROP CONSTRAINT messaging_messages_thread_seq_draft_check`,
	} {
		require.NoError(t, db.Exec(statement).Error)
	}
	f := newConversationFixture(t, db)
	exec := func(query string, args ...any) {
		t.Helper()
		require.NoError(t, db.Exec(query, args...).Error)
	}
	botThread := func() (string, types.MessagingTurn) {
		thread := f.thread(t, f.botAgent, "")
		session := f.open(t, thread, types.HandlerBot, "")
		f.inbound(t, thread)
		return thread, session
	}

	// thread_session_state: a bot session under a member state, a bot state without a session, an idle thread with an
	// open session.
	wrongKind, _ := botThread()
	exec(`UPDATE messaging_threads SET state = 'member' WHERE id = ?`, wrongKind)
	noSession := f.thread(t, f.botAgent, "")
	exec(`UPDATE messaging_threads SET state = 'bot' WHERE id = ?`, noSession)
	idleOpen, _ := botThread()
	exec(`UPDATE messaging_threads SET state = 'idle' WHERE id = ?`, idleOpen)

	// session_range: a session that starts inside the previous one, and one that starts past the numbers given out.
	overlap := f.thread(t, f.botAgent, "")
	f.open(t, overlap, types.HandlerBot, "")
	f.inbound(t, overlap)
	f.close(t, overlap, types.TurnClosure{Cause: types.TurnCloseExpired})
	second := f.open(t, overlap, types.HandlerBot, "")
	f.inbound(t, overlap)
	exec(`UPDATE messaging_turns SET first_seq = 1 WHERE id = ?`, second.ID)
	ahead, aheadSession := botThread()
	exec(`UPDATE messaging_turns SET first_seq = 10 WHERE id = ?`, aheadSession.ID)

	// engaged_threads: two engaged threads of one customer (two agents).
	key := "sim:twice-engaged"
	engagedBot := f.thread(t, f.botAgent, key)
	f.open(t, engagedBot, types.HandlerBot, "")
	engagedTeam := f.thread(t, f.teamAgent, key)
	f.wait(t, engagedTeam, types.WaitingNewConversation)

	// thread_numbering: last_seq beyond the messages, a repeated number that balances a gap (count = max = last_seq),
	// and (with message_unnumbered) a message without a number.
	short := f.thread(t, f.botAgent, "")
	f.inbound(t, short)
	exec(`UPDATE messaging_threads SET last_seq = 3 WHERE id = ?`, short)
	repeated := f.thread(t, f.botAgent, "")
	f.inbound(t, repeated)
	middle := f.inbound(t, repeated)
	f.inbound(t, repeated)
	exec(`UPDATE messaging_messages SET thread_seq = 3 WHERE id = ?`, middle.ID)
	unnumberedThread := f.thread(t, f.botAgent, "")
	unnumbered := f.inbound(t, unnumberedThread)
	exec(`UPDATE messaging_messages SET thread_seq = NULL WHERE id = ?`, unnumbered.ID)

	// draft_numbered.
	drafted := f.thread(t, f.botAgent, "")
	draft := f.message(t, drafted, "outbound", types.BotActorID, types.MessageStatusDraft)
	exec(`UPDATE messaging_messages SET thread_seq = 99 WHERE id = ?`, draft.ID)

	// waiting_fields: a waiting thread without its start, an idle thread with a reason.
	waiting := f.thread(t, f.teamAgent, "")
	f.wait(t, waiting, types.WaitingNewConversation)
	exec(`UPDATE messaging_threads SET waiting_since = NULL WHERE id = ?`, waiting)
	idleReason := f.thread(t, f.botAgent, "")
	exec(`UPDATE messaging_threads SET waiting_reason = 'bot_off' WHERE id = ?`, idleReason)

	// Another tenant with one broken thread of its own.
	other := newConversationFixture(t, db)
	otherThread := other.thread(t, other.botAgent, "")
	exec(`UPDATE messaging_threads SET waiting_since = now() WHERE id = ?`, otherThread)

	want := map[string]int64{ThreadStateCheckSession: 3, ThreadStateCheckRanges: 2, ThreadStateCheckEngaged: 2, ThreadStateCheckNumbering: 3,
		ThreadStateCheckUnnumbered: 1, ThreadStateCheckDraftNumbered: 1, ThreadStateCheckWaiting: 2}
	findings := func(report ThreadStateReport) map[string]int64 {
		got := map[string]int64{}
		for check, result := range report.Checks {
			got[check] = result.Findings
			require.LessOrEqual(t, int64(len(result.Samples)), result.Findings, check)
		}
		return got
	}
	mine := threadStateReport(t, db, f.tenant)
	require.Equal(t, want, findings(mine))
	require.EqualValues(t, 14, mine.Findings)

	samples := func(check string) (threads, subjects []string) {
		for _, sample := range mine.Checks[check].Samples {
			require.Equal(t, f.tenant, sample.TenantID)
			threads, subjects = append(threads, sample.ThreadID), append(subjects, sample.SubjectID)
		}
		return threads, subjects
	}
	sorted := func(ids ...string) []string {
		sort.Strings(ids)
		return ids
	}
	threads, _ := samples(ThreadStateCheckSession)
	require.Equal(t, sorted(wrongKind, noSession, idleOpen), threads)
	threads, subjects := samples(ThreadStateCheckRanges)
	require.ElementsMatch(t, []string{overlap, ahead}, threads)
	require.ElementsMatch(t, []string{second.ID, aheadSession.ID}, subjects)
	threads, _ = samples(ThreadStateCheckEngaged)
	require.Equal(t, sorted(engagedBot, engagedTeam), threads)
	threads, _ = samples(ThreadStateCheckNumbering)
	require.Equal(t, sorted(short, repeated, unnumberedThread), threads)
	threads, subjects = samples(ThreadStateCheckUnnumbered)
	require.Equal(t, []string{unnumberedThread}, threads)
	require.Equal(t, []string{unnumbered.ID}, subjects)
	threads, subjects = samples(ThreadStateCheckDraftNumbered)
	require.Equal(t, []string{drafted}, threads)
	require.Equal(t, []string{draft.ID}, subjects)
	threads, _ = samples(ThreadStateCheckWaiting)
	require.Equal(t, sorted(waiting, idleReason), threads)

	// The R1 numbering check is a subset: every one of its findings is one of the checker's.
	byCheck := map[string]string{"message_unnumbered": ThreadStateCheckUnnumbered, "draft_numbered": ThreadStateCheckDraftNumbered,
		"thread_numbering": ThreadStateCheckNumbering, "session_range": ThreadStateCheckRanges}
	r1 := testutil.ThreadSeqFindings(t, db)
	require.NotEmpty(t, r1)
	for _, finding := range r1 {
		found := false
		for _, sample := range mine.Checks[byCheck[finding.Finding]].Samples {
			if sample.ThreadID == finding.ThreadID {
				found = true
			}
		}
		require.True(t, found, "%+v", finding)
	}

	// Every tenant, one tenant, the sample limit.
	all := threadStateReport(t, db, "")
	want[ThreadStateCheckWaiting] = 3
	require.Equal(t, want, findings(all))
	require.EqualValues(t, 15, all.Findings)
	theirs := threadStateReport(t, db, other.tenant)
	require.EqualValues(t, 1, theirs.Findings)
	require.Equal(t, []ThreadStateSample{{TenantID: other.tenant, ThreadID: otherThread}}, theirs.Checks[ThreadStateCheckWaiting].Samples)
	one, err := NewThreadStateRepository(db).ThreadStateCheck(t.Context(), f.tenant, 1)
	require.Nil(t, err)
	require.Equal(t, want[ThreadStateCheckEngaged], one.Checks[ThreadStateCheckEngaged].Findings)
	for check, result := range one.Checks {
		require.LessOrEqual(t, len(result.Samples), 1, check)
	}
	none, err := NewThreadStateRepository(db).ThreadStateCheck(t.Context(), f.tenant, 0)
	require.Nil(t, err)
	require.EqualValues(t, 14, none.Findings)
	for check, result := range none.Checks {
		require.Empty(t, result.Samples, check)
	}
}
