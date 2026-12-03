# turn-assignment-check

Read-only operator command that checks the turn assignment dual write of the agent-based conversation migration
([EPIC-009](../../../../agentic-memory/epics/EPIC-009-agent-conversation/README.md), plan phase P3). It prints JSON
(`kind: hexta.turn_assignment_check.v1`) and exits `2` when any turn is mismatched or unresolved (`1` on errors).

## What it checks

Every turn write stores the legacy fields (`control`, `assignee_id`, `needs_human`) and, in the same statement, the
agent-model fields derived from them (repository `turnAssignmentColumns`, `types.TurnAssignmentFor`). The check
derives the expected agent-model fields again, in SQL, and compares:

| Turn | `assignee_agent_id` | `team_id` |
| --- | --- | --- |
| open, `system`, no assignee, not `needs_human` (BOT_ACTIVE) | tenant's default bot agent | NULL |
| open, `sales` + assignee (STAFF_ACTIVE) | that member's human agent | default Sales team |
| any other open turn (WAITING_STAFF, UNKNOWN) | NULL (team queue) | default Sales team |
| closed | human agent of `last_handler_id` (NULL when none) | NULL |

`inbox_id` is always the inbox holding the thread's connection, else the tenant's default inbox (simulator threads,
disconnected connections).

| Field | Meaning |
| --- | --- |
| `turns`, `mismatched`, `unresolved` | totals; `mismatched` turns store a different assignment than derived, `unresolved` turns need an agent, team or inbox that does not exist (e.g. an assignee without a human agent) |
| `by_state` | the same per handling state (`BOT_ACTIVE`, `WAITING_STAFF`, `STAFF_ACTIVE`, `UNKNOWN`, `closed`) with `assignee_agent_mismatch`, `team_mismatch`, `inbox_mismatch` |
| `samples` | at most `-samples` offending turns by tenant and turn ID, with which fields disagree |

The output holds counts and row IDs only: no message text, customer or staff identifiers. Moving a connection to
another inbox makes its open turns' stored `inbox_id` stale until their next write; that is reported as a mismatch.

## Running

Use the trusted operator environment that already holds `API_DATABASE_URL`. All queries run in one read-only
`REPEATABLE READ` transaction.

```sh
API_DATABASE_URL=... go run ./services/api/cmd/turn-assignment-check
API_DATABASE_URL=... go run ./services/api/cmd/turn-assignment-check -tenant <workspace-id> -samples 50 -out check.json
```

Flags: `-tenant` (default every tenant), `-samples` (0–500, default 20), `-out` (file instead of stdout, mode 0600).

P3 exit criterion: zero mismatches on production for a release cycle. Running it against production, and where to
keep its reports, is an owner decision. Tests cover the check on isolated Atlas databases
(`TestTurnAssignmentDualWriteOnEveryWritePath`, `TestTurnAssignmentCheckerReportsDriftAndUnresolved`,
`TestTurnAssignmentBackfillMapsExistingTurns`).

Rollback: stop writing the new fields (drop them from `turnAssignmentColumns`); nothing reads them in P3.
