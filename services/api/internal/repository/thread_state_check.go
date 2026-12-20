package repository

import (
	"context"
	"database/sql"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"gorm.io/gorm"
)

// Thread state check (EPIC-013 R4, design sections 4 and 8; cmd/thread-state-check). It verifies, read-only, the
// invariants the conversation write paths keep together under the thread lock: the thread state against its open
// session, session ranges, one engaged thread per customer, the per-thread message numbering and the waiting fields.
// Several of them are also database constraints today (the waiting check, the engaged and open-session unique
// indexes, the numbering unique index); the check still reads them, so a dropped constraint or a manual repair cannot
// hide a broken invariant.

// Thread state check names, the keys of ThreadStateReport.Checks.
const (
	// ThreadStateCheckSession: a thread in state bot or member has exactly one open session, of that handler kind; a
	// thread in state idle or waiting (or an unknown state) has none.
	ThreadStateCheckSession = "thread_session_state"
	// ThreadStateCheckRanges: per thread, session ranges in open order are increasing and disjoint (each starts after
	// the previous one ended; a previous session that is still open is a finding) and stay within the numbers given out.
	ThreadStateCheckRanges = "session_range"
	// ThreadStateCheckEngaged: at most one thread per (tenant, external_key) is not idle.
	ThreadStateCheckEngaged = "engaged_threads"
	// ThreadStateCheckNumbering: per thread, the conversation messages are numbered 1..last_seq without a gap or a
	// repeat (count = distinct count = max = last_seq).
	ThreadStateCheckNumbering = "thread_numbering"
	// ThreadStateCheckUnnumbered: a conversation message (not a draft) without a number.
	ThreadStateCheckUnnumbered = "message_unnumbered"
	// ThreadStateCheckDraftNumbered: a draft with a number.
	ThreadStateCheckDraftNumbered = "draft_numbered"
	// ThreadStateCheckWaiting: waiting_since and waiting_reason are set exactly while the thread is waiting.
	ThreadStateCheckWaiting = "waiting_fields"
)

// ThreadStateChecks lists every check in report order.
var ThreadStateChecks = []string{ThreadStateCheckSession, ThreadStateCheckRanges, ThreadStateCheckEngaged, ThreadStateCheckNumbering,
	ThreadStateCheckUnnumbered, ThreadStateCheckDraftNumbered, ThreadStateCheckWaiting}

// ThreadStateReport is the result of one check run. It holds counts and row IDs only: no message text, external key,
// customer, member or display name.
type ThreadStateReport struct {
	Tenant         string           `json:"tenant,omitempty"`
	Threads        int64            `json:"threads"`
	ThreadsByState map[string]int64 `json:"threads_by_state"`
	Sessions       int64            `json:"sessions"`
	OpenSessions   int64            `json:"open_sessions"`
	Messages       int64            `json:"messages"`
	// Findings is the total over every check.
	Findings int64                       `json:"findings"`
	Checks   map[string]ThreadStateCheck `json:"checks"`
}

// ThreadStateCheck counts the findings of one check and names at most the requested number of them.
type ThreadStateCheck struct {
	Findings int64               `json:"findings"`
	Samples  []ThreadStateSample `json:"samples"`
}

// ThreadStateSample names one finding by IDs: the thread, and the session or message concerned when there is one.
type ThreadStateSample struct {
	TenantID  string `json:"tenant_id"`
	ThreadID  string `json:"thread_id"`
	SubjectID string `json:"subject_id,omitempty"`
}

// ThreadStateRepository runs the check for operator tooling and tests. It only reads, inside one read-only REPEATABLE
// READ transaction, so every check sees the same snapshot.
type ThreadStateRepository struct{ db *gorm.DB }

func NewThreadStateRepository(db *gorm.DB) *ThreadStateRepository {
	return &ThreadStateRepository{db: db}
}

// threadStateFindings lists every finding as (check_name, tenant_id, thread_id, subject_id). Parameter @tenant scopes
// it to one tenant ("" = every tenant). The numbering and range parts follow testutil.ThreadSeqCheckSQL (the R1 check);
// the numbering part also counts distinct numbers, so a repeated number cannot balance a gap.
const threadStateFindings = `WITH th AS (
	SELECT * FROM messaging_threads WHERE (@tenant = '' OR tenant_id = @tenant)
), findings AS (
	SELECT '` + ThreadStateCheckSession + `' AS check_name, th.tenant_id, th.id::text AS thread_id, '' AS subject_id
	FROM th
	LEFT JOIN messaging_turns u ON u.tenant_id = th.tenant_id AND u.thread_id = th.id AND u.lifecycle = 'open'
	GROUP BY th.tenant_id, th.id, th.state
	HAVING CASE
		WHEN th.state IN ('bot', 'member') THEN count(u.id) <> 1 OR count(u.id) FILTER (WHERE u.handler_kind = th.state) <> 1
		WHEN th.state IN ('idle', 'waiting') THEN count(u.id) <> 0
		ELSE true
	END
	UNION ALL
	SELECT '` + ThreadStateCheckRanges + `', r.tenant_id, r.thread_id::text, r.id::text
	FROM (
		SELECT u.tenant_id, u.thread_id, u.id, u.first_seq, u.last_seq, th.last_seq AS thread_last,
			lag(u.id) OVER w AS prev_id, lag(u.last_seq) OVER w AS prev_last
		FROM messaging_turns u JOIN th ON th.tenant_id = u.tenant_id AND th.id = u.thread_id
		WINDOW w AS (PARTITION BY u.tenant_id, u.thread_id ORDER BY u.id)
	) r
	WHERE (r.prev_id IS NOT NULL AND (r.prev_last IS NULL OR r.first_seq <= r.prev_last))
		OR r.first_seq > r.thread_last + 1 OR r.last_seq > r.thread_last OR r.last_seq < r.first_seq - 1
	UNION ALL
	SELECT '` + ThreadStateCheckEngaged + `', th.tenant_id, th.id::text, ''
	FROM th
	WHERE th.state <> 'idle' AND EXISTS (SELECT 1 FROM messaging_threads o
		WHERE o.tenant_id = th.tenant_id AND o.external_key = th.external_key AND o.id <> th.id AND o.state <> 'idle')
	UNION ALL
	SELECT '` + ThreadStateCheckNumbering + `', th.tenant_id, th.id::text, ''
	FROM th
	LEFT JOIN (SELECT tenant_id, thread_id, count(*) AS total, count(DISTINCT thread_seq) AS distinct_total, max(thread_seq) AS top
		FROM messaging_messages WHERE draft_state = 'none' AND (@tenant = '' OR tenant_id = @tenant) GROUP BY tenant_id, thread_id) x
		ON x.tenant_id = th.tenant_id AND x.thread_id = th.id
	WHERE COALESCE(x.total, 0) <> th.last_seq OR COALESCE(x.top, 0) <> th.last_seq OR COALESCE(x.distinct_total, 0) <> th.last_seq
	UNION ALL
	SELECT '` + ThreadStateCheckUnnumbered + `', m.tenant_id, m.thread_id::text, m.id::text
	FROM messaging_messages m WHERE (@tenant = '' OR m.tenant_id = @tenant) AND m.draft_state = 'none' AND m.thread_seq IS NULL
	UNION ALL
	SELECT '` + ThreadStateCheckDraftNumbered + `', m.tenant_id, m.thread_id::text, m.id::text
	FROM messaging_messages m WHERE (@tenant = '' OR m.tenant_id = @tenant) AND m.draft_state <> 'none' AND m.thread_seq IS NOT NULL
	UNION ALL
	SELECT '` + ThreadStateCheckWaiting + `', th.tenant_id, th.id::text, ''
	FROM th
	WHERE (th.state = 'waiting') <> (th.waiting_since IS NOT NULL) OR (th.state = 'waiting') <> (th.waiting_reason IS NOT NULL)
)`

// ThreadStateCheck runs every check over one tenant, or every tenant when tenant is empty. Each check lists at most
// sampleLimit findings, ordered by tenant, thread and subject.
func (r *ThreadStateRepository) ThreadStateCheck(ctx context.Context, tenant string, sampleLimit int) (ThreadStateReport, *apperrors.Error) {
	report := ThreadStateReport{Tenant: tenant, ThreadsByState: map[string]int64{}, Checks: map[string]ThreadStateCheck{}}
	for _, check := range ThreadStateChecks {
		report.Checks[check] = ThreadStateCheck{Samples: []ThreadStateSample{}}
	}
	args := map[string]any{"tenant": tenant, "limit": sampleLimit}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var states []struct {
			State   string
			Threads int64
		}
		if err := tx.Raw(`SELECT state, count(*) AS threads FROM messaging_threads WHERE (@tenant = '' OR tenant_id = @tenant) GROUP BY state`,
			args).Scan(&states).Error; err != nil {
			return err
		}
		for _, row := range states {
			report.ThreadsByState[row.State] = row.Threads
			report.Threads += row.Threads
		}
		var totals struct{ Sessions, OpenSessions, Messages int64 }
		if err := tx.Raw(`SELECT
			(SELECT count(*) FROM messaging_turns WHERE (@tenant = '' OR tenant_id = @tenant)) AS sessions,
			(SELECT count(*) FROM messaging_turns WHERE (@tenant = '' OR tenant_id = @tenant) AND lifecycle = 'open') AS open_sessions,
			(SELECT count(*) FROM messaging_messages WHERE (@tenant = '' OR tenant_id = @tenant) AND draft_state = 'none') AS messages`,
			args).Scan(&totals).Error; err != nil {
			return err
		}
		report.Sessions, report.OpenSessions, report.Messages = totals.Sessions, totals.OpenSessions, totals.Messages
		var counts []struct {
			CheckName string
			Findings  int64
		}
		if err := tx.Raw(threadStateFindings+` SELECT check_name, count(*) AS findings FROM findings GROUP BY check_name`, args).Scan(&counts).Error; err != nil {
			return err
		}
		for _, row := range counts {
			check := report.Checks[row.CheckName]
			check.Findings = row.Findings
			report.Checks[row.CheckName] = check
			report.Findings += row.Findings
		}
		if sampleLimit <= 0 || report.Findings == 0 {
			return nil
		}
		var samples []struct{ CheckName, TenantID, ThreadID, SubjectID string }
		if err := tx.Raw(threadStateFindings+` SELECT check_name, tenant_id, thread_id, subject_id FROM (
			SELECT *, row_number() OVER (PARTITION BY check_name ORDER BY tenant_id, thread_id, subject_id) AS n FROM findings) s
			WHERE n <= @limit ORDER BY check_name, n`, args).Scan(&samples).Error; err != nil {
			return err
		}
		for _, row := range samples {
			check := report.Checks[row.CheckName]
			check.Samples = append(check.Samples, ThreadStateSample{TenantID: row.TenantID, ThreadID: row.ThreadID, SubjectID: row.SubjectID})
			report.Checks[row.CheckName] = check
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return report, salesDBError(ctx, err)
	}
	return report, nil
}
