---
epic: EPIC-013
title: Thread, agent and session redesign
status: in-progress
completed: false
updated: 2026-12-21
---

# Thread, agent and session redesign

## Scope

Replace the inbox model of [EPIC-009](../EPIC-009-agent-conversation/README.md) (connection → inbox → first agent →
bot, one turn that changes hands in place, messages bound to a turn) with: connection → agent; an agent is a bot or a
team; a thread is keyed by connection, customer and agent; a session has exactly one handler (the bot or one team
member); messages are numbered per thread. Inboxes, script, team and person bots and human agent rows are removed.

- Target design: [thread, agent and session redesign](../../designs/2026-12-20_thread-agent-session_design.md) — DECIDED, partly implemented (R1–R3).
- Phased plan: [migration plan](../../plans/2026-12-20_thread-agent-session-migration_plan.md) — R0–R3 merged; the rest re-planned as R4 (one refactor, data reset; implemented, pull request in review) and R5 (documentation and thesis, not started).
- Whiteboard of the design session (private claude.ai artifact): https://claude.ai/artifact/JSofkR57NNxP8Dm78ap4Sz
- Related epics: [EPIC-009](../EPIC-009-agent-conversation/README.md) (the model being replaced),
  [EPIC-011](../EPIC-011-ddd-separation/README.md) (three schema files must change together),
  [EPIC-012](../EPIC-012-tenant-statistics/README.md) (per-session measures).

## Decisions and context

- DECIDED (owner, 2026-12-20): D1–D14 in the design, section 2. In short: a connection has exactly one agent;
  agents are bots or teams and a team is not an agent; a team is created first and one agent links to one team; a
  person may be in several teams; a bot keeps a fallback team; bot → person closes the bot's session and opens the
  person's; script and team bots go; messages belong to the thread with a per-thread sequence; a thread's agent
  never changes and connection, customer and agent are its key; after a person's session the next one is the bot's;
  changing a connection's agent starts new threads; changing a team agent's team moves its threads to that team.
- DECIDED (owner, 2026-12-20): the engineer proposals E1–E12 in the design, section 10, approved as written. The
  ones that change behavior the owner sees: E2 (a conversation a person is involved in finishes on the old agent),
  E6 (no `resolve`; a claimed session does not expire until the member replied), E8 (only the agent's team may claim).
- OPEN: design section 11 (dismissing a waiting thread, preferring the last handler, thesis timing).
- DECIDED (owner, 2026-12-20, during R1): the test environment's Hexta data may be reset, so a phase does not have to
  keep the previous image working during rollout or rollback. R1 ships its constraints without a compatibility shim;
  the plan's R1 rollback line is amended.
- DECIDED (owner, 2026-12-20, after R3): the rest of the epic may be one large refactor that ignores existing data,
  because there is no production yet and the database may be reset ("bạn có thể thay đổi plan thành một refactor lớn
  và không cần quan tâm đến dữ liệu cũng được … Chúng ta có thể reset db"). The plan's former R4–R7 became one phase,
  R4, which deletes the conversation data instead of converting it; the former R8 became R5.
- Safety invariants that must never regress: design section 8.

## Acceptance checklist

A phase is checked once its PR is merged into `main`.

- [x] R0 — Approvals (E1–E12 approved 2026-12-20) and safety net (E2E helpers, test fate table, dump procedure,
  race tests and E2E green on a stack built from `main`; merged in
  [PR #228](https://github.com/TruongHoang2004/Hexta/pull/228))
- [x] R1 — Per-thread message sequence (merged in [PR #230](https://github.com/TruongHoang2004/Hexta/pull/230),
  released to the test cluster as `sha-72c6932`)
- [x] R2 — Teams of members (merged in [PR #231](https://github.com/TruongHoang2004/Hexta/pull/231), released as
  `sha-322c173`)
- [x] R3 — Agents and connection routing (merged in [PR #232](https://github.com/TruongHoang2004/Hexta/pull/232))
- [ ] R4 — Target model in one refactor: thread keyed by agent, single-handler sessions, messages without a session,
  contraction; conversation data reset (replaces the former R4–R7)
- [ ] R5 — Documentation and thesis (the former R8)

## Evidence and verification boundary

The design and plan were written from `main` 0072defe and checked against the code they name; the session record lists
what was read and what was not verified. R1 is the first phase that changes application code.

R0 (2026-12-20, on `8436f62b` plus the test helper repair; `main` at `2a7d5e53` has the same Go sources): `gofmt`, `go vet` and `go test -race` over the Go
workspace pass with disposable PostgreSQL, Kafka and Redis (667 tests; the two secured-broker live tests are
NOT_RUN). The E2E suite passes against a temporary local stack built from the branch (sources equal to `main`
`2a7d5e53`; fake AI, mock providers, local media): 5 tests, and the opt-in evidence seed that uses the repaired
helpers. The dump procedure has been rehearsed only on a disposable database. Details:
[R0 session](sessions/2026-12-20_r0-safety-net.md).

R1 (2026-12-20, branch `feat/epic-013-r1-thread-seq`): `gofmt`, `go vet`, `go test -race` (64 packages) on disposable
PostgreSQL, Kafka and Redis, `make migrate-validate`, the Atlas drift check, web lint and build, and the E2E suite on a
temporary stack built from the branch pass; the R1 checker finds nothing on the E2E data. Not run: the two
secured-broker live tests, a browser pass, the checker on the cluster database. Merged and running on the test
cluster. Details: [R1 session](sessions/2026-12-20_r1-thread-seq.md).

R2 (2026-12-20): merged and released; checks in the [R2 session](sessions/2026-12-20_r2-team-members.md).

R3 (2026-12-20, branch `feat/epic-013-r3-agents`): see the [R3 session](sessions/2026-12-20_r3-agents-routing.md) for
the checks run.

## Sessions

- [2026-12-20 design and plan](sessions/2026-12-20_design-and-plan.md) — in-review: owner decisions recorded,
  design and plan written ([PR #224](https://github.com/TruongHoang2004/Hexta/pull/224), merged); E1–E12 approved
  by the owner the same day (follow-up in the session record).
- [2026-12-20 R0 safety net](sessions/2026-12-20_r0-safety-net.md) — in-review: E2E helpers moved off removed
  routes, test fate table, dump and restore procedure (plan section 6.1), checks recorded
  ([PR #228](https://github.com/TruongHoang2004/Hexta/pull/228), merged).
- [2026-12-20 R1 per-thread message sequence](sessions/2026-12-20_r1-thread-seq.md) — done: `thread_seq`,
  thread `last_seq`, session ranges and `opened_at` with backfill and constraints; history pages by number; plan R1
  rollback corrected (owner: data may be reset) ([PR #230](https://github.com/TruongHoang2004/Hexta/pull/230), merged
  and released).
- [2026-12-20 R2 teams of members](sessions/2026-12-20_r2-team-members.md) — done: `team_members` with backfill
  from `team_agents`, both written by team create and update and by member join; `member_ids` on the team API and web
  form ([PR #231](https://github.com/TruongHoang2004/Hexta/pull/231), merged and released).
- [2026-12-20 R3 agents and connection routing](sessions/2026-12-20_r3-agents-routing.md) — in-review: bot and team
  agents, `connection_agents`, the inbox conversion, agent routing, Settings › Agents and Teams, the channel agent
  field; inboxes and the reply mode are gone from the API and web ([PR #232](https://github.com/TruongHoang2004/Hexta/pull/232), merged).

- [2026-12-20 R4 target model](sessions/2026-12-20_r4-target-model.md) — in-review: threads keyed by agent with a
  state, single-handler sessions, messages without a session, contraction, the conversation data reset, desk and
  settings on the new model, every test on the target model with the design invariants as tests (pull request open,
  not merged).

## Next work

Review and merge the R4 pull request (merging deletes all conversation data on the test cluster); tick R4 only after
the merge and the release are verified. Then R5 (documentation and thesis). The local branches
`claude/remove-auto-send-gates` and `feat/tenant-model-choice` still touch code R4 rewrote: rebase or drop them.
