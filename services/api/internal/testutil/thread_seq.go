package testutil

import (
	"testing"

	"gorm.io/gorm"
)

// ThreadSeqCheckSQL is the read-only R1 numbering check of EPIC-013 (plan section R1, exit): every conversation message
// is numbered and no draft is; per thread, the message count and the highest number both equal last_seq; per thread,
// session ranges in turn order are increasing and disjoint (each starts after the previous one ended; a previous turn
// that is still open is a finding) and stay within the numbers given out. Each row is one finding; no rows means the
// database passes. It is also the query the session record gives for running against a disposable copy.
const ThreadSeqCheckSQL = `
SELECT 'message_unnumbered' AS finding, m.tenant_id, m.thread_id, m.id::text AS subject
FROM messaging_messages m WHERE m.draft_state = 'none' AND m.thread_seq IS NULL
UNION ALL
SELECT 'draft_numbered', m.tenant_id, m.thread_id, m.id::text
FROM messaging_messages m WHERE m.draft_state <> 'none' AND m.thread_seq IS NOT NULL
UNION ALL
SELECT 'thread_numbering', t.tenant_id, t.id, t.last_seq::text
FROM messaging_threads t
LEFT JOIN (SELECT tenant_id, thread_id, count(*) AS total, max(thread_seq) AS top FROM messaging_messages
  WHERE draft_state = 'none' GROUP BY tenant_id, thread_id) x ON x.tenant_id = t.tenant_id AND x.thread_id = t.id
WHERE COALESCE(x.total, 0) <> t.last_seq OR COALESCE(x.top, 0) <> t.last_seq
UNION ALL
SELECT 'session_range', r.tenant_id, r.thread_id, r.id::text
FROM (
  SELECT t.tenant_id, t.thread_id, t.id, t.first_seq, t.last_seq, h.last_seq AS thread_last,
    lag(t.id) OVER w AS prev_id, lag(t.last_seq) OVER w AS prev_last
  FROM messaging_turns t JOIN messaging_threads h ON h.tenant_id = t.tenant_id AND h.id = t.thread_id
  WINDOW w AS (PARTITION BY t.tenant_id, t.thread_id ORDER BY t.id)
) r
WHERE (r.prev_id IS NOT NULL AND (r.prev_last IS NULL OR r.first_seq <= r.prev_last))
  OR r.first_seq > r.thread_last + 1 OR r.last_seq > r.thread_last`

// ThreadSeqFinding is one row of ThreadSeqCheckSQL.
type ThreadSeqFinding struct {
	Finding, TenantID, ThreadID, Subject string
}

// ThreadSeqFindings runs ThreadSeqCheckSQL; an empty result means the numbering holds.
func ThreadSeqFindings(t *testing.T, db *gorm.DB) []ThreadSeqFinding {
	t.Helper()
	findings := []ThreadSeqFinding{}
	if err := db.Raw(ThreadSeqCheckSQL).Scan(&findings).Error; err != nil {
		t.Fatalf("thread sequence check: %v", err)
	}
	return findings
}
