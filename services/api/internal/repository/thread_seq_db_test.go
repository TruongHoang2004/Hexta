package repository

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// threadSeqColumnsMigration adds the per-thread sequence columns (EPIC-013 R1); its backfill follows it.
const threadSeqColumnsMigration = "20261220110638"

func v7(t *testing.T) string {
	t.Helper()
	id, err := uuid.NewV7()
	require.NoError(t, err)
	return id.String()
}

// seqThread stores a thread as it was written before R1.
func seqThread(t *testing.T, db *gorm.DB, tenant string) string {
	t.Helper()
	id := v7(t)
	require.NoError(t, db.Exec(`INSERT INTO messaging_threads (id, tenant_id, external_key, display_name, created_at, updated_at)
		VALUES (?, ?, ?, 'Customer', now(), now())`, id, tenant, "key-"+id).Error)
	return id
}

// seqTurn stores a turn as it was written before R1 (no range, no opened_at).
func seqTurn(t *testing.T, db *gorm.DB, tenant, thread, lifecycle string, activity time.Time) string {
	t.Helper()
	id := v7(t)
	var closedAt, cause any
	if lifecycle == types.TurnClosed {
		closedAt, cause = activity, types.TurnCloseExpired
	}
	require.NoError(t, db.Exec(`INSERT INTO messaging_turns (id, tenant_id, thread_id, lifecycle, control, context_revision, control_generation, version,
		last_activity_at, closed_at, close_cause) VALUES (?, ?, ?, ?, 'system', 1, 1, 1, ?, ?, ?)`,
		id, tenant, thread, lifecycle, activity, closedAt, cause).Error)
	return id
}

// seqMessage stores a message as it was written before R1 (no thread_seq); a draft when draft is true.
func seqMessage(t *testing.T, db *gorm.DB, turn string, at time.Time, draft bool) string {
	t.Helper()
	id := v7(t)
	status, state, direction := "simulated", "none", "inbound"
	if draft {
		status, state, direction = "draft", "pending", "outbound"
	}
	require.NoError(t, db.Exec(`INSERT INTO messaging_messages (id, tenant_id, thread_id, turn_id, direction, actor_id, body, request_key, request_hash, status, created_at, draft_state)
		SELECT ?, tenant_id, thread_id, id, ?, 'customer', 'hello', ?, 'h', ?, ?, ? FROM messaging_turns WHERE id = ?`,
		id, direction, uuid.NewString(), status, at, state, turn).Error)
	return id
}

func storedSeq(t *testing.T, db *gorm.DB, message string) *int64 {
	t.Helper()
	var row struct{ ThreadSeq *int64 }
	require.NoError(t, db.Raw(`SELECT thread_seq FROM messaging_messages WHERE id = ?`, message).Scan(&row).Error)
	return row.ThreadSeq
}

type storedRange struct {
	FirstSeq int64
	LastSeq  *int64
	OpenedAt time.Time
}

func storedTurnRange(t *testing.T, db *gorm.DB, turn string) storedRange {
	t.Helper()
	var row storedRange
	require.NoError(t, db.Raw(`SELECT first_seq, last_seq, opened_at FROM messaging_turns WHERE id = ?`, turn).Scan(&row).Error)
	return row
}

func storedLastSeq(t *testing.T, db *gorm.DB, thread string) int64 {
	t.Helper()
	var last int64
	require.NoError(t, db.Raw(`SELECT last_seq FROM messaging_threads WHERE id = ?`, thread).Scan(&last).Error)
	return last
}

func seqPtr(value int64) *int64 { return &value }

// The R1 backfill numbers existing history in (turn_id, id) order, so a message replayed onto a closed turn after a
// later turn opened stays inside its own session's block; drafts take no number; ranges, last_seq and opened_at follow.
// Afterwards the history pages by number (not by message ID) and the session list counts by range; the repository's
// write paths then keep numbering where the backfill stopped.
func TestThreadSeqBackfillAndNumbering(t *testing.T) {
	ctx := context.Background()
	db, applyRest := testutil.DatabaseBefore(t, threadSeqColumnsMigration)
	tenant := seedTenant(t, db, model.TenantStatusActive, "owner")
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	thread := seqThread(t, db, tenant)
	first := seqTurn(t, db, tenant, thread, types.TurnClosed, base.Add(5*time.Minute))
	m1 := seqMessage(t, db, first, base, false)
	m2 := seqMessage(t, db, first, base.Add(time.Minute), false)
	draft := seqMessage(t, db, first, base.Add(2*time.Minute), true)
	second := seqTurn(t, db, tenant, thread, types.TurnClosed, base.Add(2*time.Hour))
	m3 := seqMessage(t, db, second, base.Add(time.Hour), false)
	// Replayed history: stored after m3 (a later ID) but on the first, closed turn.
	replayed := seqMessage(t, db, first, base.Add(3*time.Minute), false)
	empty := seqTurn(t, db, tenant, thread, types.TurnClosed, base.Add(3*time.Hour))
	open := seqTurn(t, db, tenant, thread, types.TurnOpen, base.Add(4*time.Hour))
	m4 := seqMessage(t, db, open, base.Add(4*time.Hour), false)

	silent := seqThread(t, db, tenant)
	silentTurn := seqTurn(t, db, tenant, silent, types.TurnOpen, base.Add(time.Hour))

	applyRest()

	require.Empty(t, testutil.ThreadSeqFindings(t, db))
	for message, want := range map[string]int64{m1: 1, m2: 2, replayed: 3, m3: 4, m4: 5} {
		require.Equal(t, seqPtr(want), storedSeq(t, db, message), message)
	}
	require.Nil(t, storedSeq(t, db, draft), "a draft takes no number")
	require.EqualValues(t, 5, storedLastSeq(t, db, thread))
	require.EqualValues(t, 0, storedLastSeq(t, db, silent))

	check := func(turn string, first int64, last *int64, opened time.Time) {
		t.Helper()
		got := storedTurnRange(t, db, turn)
		require.Equal(t, first, got.FirstSeq, turn)
		require.Equal(t, last, got.LastSeq, turn)
		require.True(t, opened.Equal(got.OpenedAt), "opened_at of %s: %v", turn, got.OpenedAt)
	}
	check(first, 1, seqPtr(3), base)
	check(second, 4, seqPtr(4), base.Add(time.Hour))
	check(empty, 5, seqPtr(4), base.Add(3*time.Hour)) // empty: right after the previous turn, opened at its activity
	check(open, 5, nil, base.Add(4*time.Hour))
	check(silentTurn, 1, nil, base.Add(time.Hour))

	// History pages by number: message ID order would put the replayed message right after m4.
	repo := NewMessagingRepository(db)
	page, next, err := repo.Messages(ctx, tenant, thread, types.MessagingQuery{Limit: 2})
	require.Nil(t, err)
	require.Equal(t, []string{m4, m3}, messageIDs(page))
	require.Equal(t, m3, next)
	page, next, err = repo.Messages(ctx, tenant, thread, types.MessagingQuery{Limit: 2, Cursor: next})
	require.Nil(t, err)
	require.Equal(t, []string{replayed, m2}, messageIDs(page))
	require.Equal(t, []int64{3, 2}, []int64{page[0].ThreadSeq, page[1].ThreadSeq})
	page, next, err = repo.Messages(ctx, tenant, thread, types.MessagingQuery{Limit: 2, Cursor: next})
	require.Nil(t, err)
	require.Equal(t, []string{m1}, messageIDs(page))
	require.Empty(t, next)
	page, _, err = repo.Messages(ctx, tenant, silent, types.MessagingQuery{Limit: 2, Cursor: m3})
	require.Nil(t, err)
	require.Empty(t, page, "a cursor from another thread pages nothing")

	// The session list counts each session's range and starts it at the message numbered first_seq.
	sessions, err := repo.Sessions(ctx, tenant, thread, types.MessagingQuery{Limit: 10})
	require.Nil(t, err)
	require.Len(t, sessions.Items, 4)
	type summary struct {
		Turn, FirstMessage string
		Count              int64
	}
	got := []summary{}
	for _, item := range sessions.Items {
		got = append(got, summary{item.Turn.ID, item.FirstMessageID, item.MessageCount})
	}
	require.Equal(t, []summary{{open, m4, 1}, {empty, "", 0}, {second, m3, 1}, {first, m1, 3}}, got)
	require.Equal(t, seqPtr(3), sessions.Items[3].Turn.LastSeq)
	require.True(t, base.Equal(sessions.Items[3].Turn.OpenedAt))

	// New writes continue the numbering: a message on the open turn, its close, a replayed message on the closed
	// turn (numbered, outside every range), a new turn after it, and a draft that takes no number.
	sent := types.MessagingMessage{ID: v7(t), TenantID: tenant, ThreadID: thread, TurnID: open, Direction: "outbound", ActorID: "owner", Body: "hi",
		RequestKey: uuid.NewString(), RequestHash: "h", Status: "simulated", CreatedAt: base.Add(5 * time.Hour)}
	require.Nil(t, repo.Within(ctx, func(r MessagingStore) *apperrors.Error {
		if _, err := r.Thread(ctx, tenant, thread, true); err != nil {
			return err
		}
		return r.InsertMessage(ctx, &sent)
	}))
	require.EqualValues(t, 6, sent.ThreadSeq, "the inserted message learns its number")
	openTurn, err := repo.Turn(ctx, tenant, open)
	require.Nil(t, err)
	require.Nil(t, repo.Within(ctx, func(r MessagingStore) *apperrors.Error {
		if _, err := r.Thread(ctx, tenant, thread, true); err != nil {
			return err
		}
		ok, err := r.CloseTurn(ctx, *openTurn, types.TurnClosure{Cause: types.TurnCloseManual, ClosedBy: "owner", Outcome: "other"}, base.Add(6*time.Hour))
		require.True(t, ok)
		return err
	}))
	check(open, 5, seqPtr(6), base.Add(4*time.Hour))
	late := sent
	late.ID, late.RequestKey, late.Direction, late.ActorID, late.Status = v7(t), uuid.NewString(), "inbound", "customer", "received"
	next5 := v7(t)
	draftReply := types.MessagingMessage{ID: v7(t), TenantID: tenant, ThreadID: thread, TurnID: next5, Direction: "outbound", ActorID: types.BotActorID, Body: "draft",
		RequestKey: uuid.NewString(), RequestHash: "h", Status: types.MessageStatusDraft, DraftState: types.DraftPending, CreatedAt: base.Add(7 * time.Hour)}
	require.Nil(t, repo.Within(ctx, func(r MessagingStore) *apperrors.Error {
		if _, err := r.Thread(ctx, tenant, thread, true); err != nil {
			return err
		}
		if err := r.InsertMessage(ctx, &late); err != nil {
			return err
		}
		turn := types.MessagingTurn{ID: next5, TenantID: tenant, ThreadID: thread, Lifecycle: types.TurnOpen, Control: "system", ContextRevision: 1, ControlGeneration: 1,
			Version: 1, LastActivityAt: base.Add(7 * time.Hour)}
		if err := r.SaveTurn(ctx, turn, true); err != nil {
			return err
		}
		return r.InsertMessage(ctx, &draftReply)
	}))
	require.EqualValues(t, 7, late.ThreadSeq)
	require.Zero(t, draftReply.ThreadSeq)
	require.Nil(t, storedSeq(t, db, draftReply.ID))
	check(next5, 8, nil, base.Add(7*time.Hour)) // opened_at falls back to the first activity
	require.EqualValues(t, 7, storedLastSeq(t, db, thread))
	require.Empty(t, testutil.ThreadSeqFindings(t, db))

	// The schema refuses what the numbering forbids.
	require.Error(t, db.Exec(`INSERT INTO messaging_messages (id, tenant_id, thread_id, turn_id, direction, actor_id, body, request_key, request_hash, status, created_at)
		VALUES (?, ?, ?, ?, 'inbound', 'customer', 'x', ?, 'h', 'simulated', now())`, v7(t), tenant, thread, next5, uuid.NewString()).Error, "a conversation message needs a number")
	require.Error(t, db.Exec(`UPDATE messaging_messages SET thread_seq = 1 WHERE id = ?`, sent.ID).Error, "numbers are unique per thread")
	require.Error(t, db.Exec(`UPDATE messaging_turns SET lifecycle = 'closed', closed_at = now(), close_cause = 'expired' WHERE id = ?`, next5).Error,
		"a closed session needs its last number")
}

func messageIDs(messages []types.MessagingMessage) []string {
	ids := make([]string, len(messages))
	for i, message := range messages {
		ids[i] = message.ID
	}
	return ids
}
