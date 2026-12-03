---
epic: EPIC-009
session: 2026-12-03_p3-assignment-dual-write
status: merged
completed: true
date: 2026-12-03
---

# P3: turn assignment dual write

## Scope

Phase P3 of the [agent-based conversation migration plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md)
(design: [agent-based conversation](../../../designs/2026-12-03_agent-based-conversation_design.md)). Additive: three
nullable turn columns, an Atlas backfill, one write helper used by every turn write and a read-only checker. Reads and
decisions keep using `control`, `assignee_id`, `needs_human`; the P0 characterization tests are unchanged.

## Starting evidence

Branch `claude/p3-assignment-dual-write-f92945` from `main` at `829beea` (P0 #137, P1 part 1 #135, P2 #136 merged).
Owner questions still open; assumed defaults: Q4 one bot agent per tenant, Q5 an inbox without a bot routes to its
team queue.

## Outcome and decisions

IMPLEMENTED and merged (PR #139, merge commit `8d66ea1` on `main`, verified 2026-12-03):

- Schema (`migrations/schema/api.sql`, `migrations/api/20261203062802_turn_assignment.sql`): `messaging_turns`
  gains nullable `assignee_agent_id`, `team_id`, `inbox_id` with tenant-scoped composite FKs to `agents`, `teams`,
  `inboxes` (named like `orders_messaging_turn_fkey`, added after the agent tables) and partial indexes for open turns
  by agent and for the unassigned team queue.
- Mapping (`types.TurnAssignmentFor`, pure, table-tested): open BOT_ACTIVE → default bot agent, no team; open `sales`
  + assignee → that member's human agent + Sales team; every other open turn (WAITING_STAFF, UNKNOWN combinations
  such as `system` + `needs_human`) → no agent, Sales team (decision: fail closed to the queue); closed → agent of
  the last handler (assignee, else `last_handler_id`), no team (decision). `inbox_id` = inbox holding the thread's
  connection, else the default inbox (simulator threads, disconnected connections).
- Single write (`repository/turn_assignment.go` `turnAssignmentColumns`): returns the legacy assignment columns plus
  the derived ones as tenant-scoped subqueries; merged into the one INSERT/UPDATE of `SaveTurn` (create and update)
  and `CloseTurn`. Every turn-control write in the code base goes through these two methods, so all callers are
  covered: ingress new/append turn, simulator inbound, claim, assign, owner unassignment (assign with no assignee),
  handoff, return-to-bot, resolve, staff simulated reply, channel send, `botHandoff`/`botIntake`, reply router
  apply (two `SaveTurn` calls), proposal send/discard, manual close and turn expiry. `RecordSendActivity` (activity
  only) and `SaveSessionOutcome` (outcome/note on closed turns) do not touch assignment. A reference that does not
  resolve is written as NULL rather than failing the write (decision: no behavior change); the checker reports it.
- Backfill (`20261203062805_backfill_turn_assignment.sql`, `atlas migrate new`): same mapping in SQL for every turn.
- Checker: `repository.TurnAssignmentRepository.TurnAssignmentCheck` (read-only REPEATABLE READ) and operator command
  `services/api/cmd/turn-assignment-check` (JSON `hexta.turn_assignment_check.v1`, exit 2 on mismatch/unresolved),
  documented next to `cmd/reply-baseline`.

## Verification and evidence

- PASS: CI on #139 (10 checks green). Local: gofmt, `go vet ./...` (services/api), `go test -race -count=1` for `internal/core/types`,
  `internal/repository/...`, `internal/core/service`, `internal/present/...`, `cmd/...` against a disposable
  pgvector pg17 server (`API_TEST_DATABASE_URL`, Atlas-migrated throwaway databases); includes
  `TestTurnAssignmentDualWriteOnEveryWritePath` (checker clean after each write path),
  `TestTurnAssignmentCheckerReportsDriftAndUnresolved`, `TestTurnAssignmentBackfillMapsExistingTurns` (pre-P2 data
  upgraded through P2 and P3) and all `TestCharacterization*` unchanged. `atlas migrate validate` and
  `atlas migrate diff --env api` (no drift). Command smoke run on a fresh migrated database.
- NOT_RUN: `make migrate-diff` via the docker migrator (host `atlas` used, same env); checker on demo/prod snapshots
  (owner decision where to run it; P3 exit needs zero mismatches on prod for a release cycle).

Rollback: stop writing the new fields (drop them from `turnAssignmentColumns`); nothing reads them.

## Remaining work and handoff

- Run `turn-assignment-check` on demo and prod after deploy; P3 exits after a release cycle with zero mismatches.
- Moving a connection between inboxes leaves its open turns' `inbox_id` stale until their next write (reported as a
  mismatch); P4 inbox routing should rewrite affected open turns when it adds inbox management.
- P4 can switch reads to the new fields once the checker stays clean.
