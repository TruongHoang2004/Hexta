# thread-state-check

Read-only operator command that checks the conversation data against the invariants of the thread, agent and session
model ([EPIC-013](../../../../agentic-memory/epics/EPIC-013-thread-agent-session/README.md), plan phase R4; design
[sections 4 and 8](../../../../agentic-memory/designs/2026-12-20_thread-agent-session_design.md)). It prints JSON
(`kind: hexta.thread_state_check.v1`) and exits `2` when any check has a finding (`1` on errors). It replaces
`cmd/turn-assignment-check`, whose dual write R4 removed.

## What it checks

| Check | Finding |
| --- | --- |
| `thread_session_state` | a thread in state `bot` or `member` without exactly one open session, of that handler kind; a thread in state `idle` or `waiting` (or an unknown state) with an open session |
| `session_range` | a session whose range does not start after the previous session of its thread ended (in open order, by session ID), whose previous session is still open, or whose range leaves the numbers the thread gave out |
| `engaged_threads` | a thread that is not `idle` while another thread of the same customer (`tenant_id`, `external_key`) is not `idle` either; every such thread is listed |
| `thread_numbering` | a thread whose conversation messages are not numbered exactly `1..last_seq` (count, distinct count and highest number all equal `last_seq`) |
| `message_unnumbered` | a conversation message (not a draft) without `thread_seq` |
| `draft_numbered` | a draft with `thread_seq` |
| `waiting_fields` | `waiting_since` or `waiting_reason` set while the thread is not `waiting`, or missing while it is |

Several of these are also database constraints (the waiting check, the engaged-thread and open-session unique
indexes, the unique message number). The command reads them anyway, so a dropped constraint or a manual repair cannot
hide a broken invariant. The numbering and range checks follow `testutil.ThreadSeqCheckSQL`, the R1 check.

## Output

| Field | Meaning |
| --- | --- |
| `threads`, `threads_by_state`, `sessions`, `open_sessions`, `messages` | totals of the checked scope (`messages` counts conversation messages, not drafts) |
| `findings` | total findings over every check |
| `checks.<name>.findings` | findings of one check |
| `checks.<name>.samples` | at most `-samples` findings of that check, ordered by tenant, thread and subject: `tenant_id`, `thread_id` and, for a session or message finding, `subject_id` (the session or message ID) |

The output holds counts and row IDs only: no message text, external key, customer, member or display name.

## Running

Use the trusted operator environment that already holds `API_DATABASE_URL`. All queries run in one read-only
`REPEATABLE READ` transaction, so every check reads the same snapshot.

```sh
API_DATABASE_URL=... go run ./services/api/cmd/thread-state-check
API_DATABASE_URL=... go run ./services/api/cmd/thread-state-check -tenant <workspace-id> -samples 50 -out check.json
```

The API image ships the binary, so in the cluster it runs in the ingress pod, which holds `API_DATABASE_URL`:

```sh
kubectl -n hexta exec deploy/ingress -- ./thread-state-check -samples 20
```

Flags: `-tenant` (default every tenant), `-samples` (0–500 per check, default 20), `-out` (file instead of stdout,
mode 0600).

Running it against the test cluster or production, and where to keep its reports, is an owner decision. The R4 plan
runs it on the E2E data. Tests cover it on isolated Atlas databases: the checks in
`internal/repository/thread_state_check_db_test.go` (`TestThreadStateCheckPassesAConsistentDatabase`,
`TestThreadStateCheckReportsEveryBrokenInvariant`), the flags, exit codes and `-out` in `main_test.go`.
