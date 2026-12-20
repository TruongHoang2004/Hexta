---
epic: EPIC-013
session: 2026-12-20_design-and-plan
status: in-review
completed: false
date: 2026-12-20
---

# Thread, agent and session redesign: design and plan

## Scope

Record the owner's decisions of the 2026-12-20 design session and write the target design and the phased plan for
[EPIC-013](../README.md). Documents only; no application code, schema or deployment change. Affected epics:
[EPIC-009](../../EPIC-009-agent-conversation/README.md), [EPIC-011](../../EPIC-011-ddd-separation/README.md),
[EPIC-012](../../EPIC-012-tenant-statistics/README.md).

## Starting evidence

- Branch `docs/thread-agent-session-redesign` from `main` 0072defe (after the publishing removal, PR #223). No open
  pull request on the repository at the time of writing.
- The session started from a UI request (compact desk layout, branch `feat/inbox-compact-layout`, one local commit
  based on a818cfda, unmerged) and moved to the entity model when the owner asked for "connection" and "bot" tabs.
- Whiteboard used with the owner: https://claude.ai/artifact/JSofkR57NNxP8Dm78ap4Sz (private).

## Outcome and decisions

- DECIDED by the owner in this session: D1–D14 ([design](../../../designs/2026-12-20_thread-agent-session_design.md),
  section 2).
- Written, PROPOSAL: the [design](../../../designs/2026-12-20_thread-agent-session_design.md) and the
  [migration plan R0–R8](../../../plans/2026-12-20_thread-agent-session-migration_plan.md).
- PROPOSED by the engineer, not approved: E1–E12 (design, section 10).
- Findings about the current code that shaped the plan:
  - `inboxes.fallback_team_id` is stored but never used; every non-bot turn and every team transfer goes to the
    default team.
  - Nothing disables a member's human agent or removes its team rows when the member leaves.
  - `test/e2e/seed_test.go` (`claimThread`, `sendOn`) still calls `/turns/:id/claim`, `/handoff` and `/messages`,
    which were removed in EPIC-009 P9, and ignores the response status.
  - `ConversationViewRepository.Rebuild` has no caller outside tests.
  - The conversation tables are defined in `api.sql` (live) and again in `conversation.sql` and `bot.sql` (future
    split, applied nowhere); `services/conversation` is not deployed.

## Verification and evidence

- Read directly: `core/types/messaging.go`, `core/types/agent.go`, `ingress_service.go`, `reply_turn_helpers.go`,
  `messaging_turn_actions.go`, `messaging_bot_actions.go`, `repository/turn_assignment.go`,
  `router/messaging_command_routes.go`, the messaging and agent parts of `migrations/schema/api.sql`,
  `scripts/migrate.sh`, `test/e2e/seed_test.go`.
- Mapped by three read-only search agents on the worktree at a818cfda (before the publishing removal) and
  spot-checked on 0072defe: the conversation write and read paths, the agent/bot/inbox code and DDD state, and the
  consumers outside `services/api` (web, SDK, connector, AI, tests, docs, infra). File and line references in the
  plan come from those maps; lines may have moved.
- NOT_RUN: no test, build, migration or Atlas command was run; nothing was applied to any database.

## Remaining work and handoff

- The owner reviews the design and plan and approves or amends E1–E12 and the open questions; amendments go into
  the design first.
- Then R0 (plan section 4). The documents were delivered in
  [PR #224](https://github.com/TruongHoang2004/Hexta/pull/224); the design and plan stay PROPOSAL until the owner
  approves E1–E12.
- Separate from this epic: `feat/inbox-compact-layout` needs a rebase on `main` (publishing was removed after its
  base) and its own session record when it is opened as a pull request.

## Follow-up (2026-12-20, same day)

- [PR #224](https://github.com/TruongHoang2004/Hexta/pull/224) was merged into `main` (merge commit `330225c1`,
  `[skip ci]`; no workflow ran for it).
- DECIDED: the owner approved E1–E12 as written ("Duyệt E1–E12", chat, after the merge). The design status, the plan
  (R0 first item, section 10) and the epic README were updated to say so in a follow-up pull request. The open
  questions of design section 11 stay open.
- Handoff: R0's remaining items (E2E helpers, test fate table, dump procedure), then R1 and R2.

## Follow-up 2 (2026-12-20, after R3 was merged as PR #232)

- DECIDED (owner, chat): the remaining work may be one large refactor that ignores existing data; there is no
  production and the database may be reset.
- The plan was revised: the former R4–R7 became one phase R4 ("Target model in one refactor", work packages W1–W7,
  conversation data deleted, no conversion, no compatibility window, no pre-cutover dump); the former R8 became R5.
  The former sections stay in the plan as R4's checklist. The design's data-model and contract notes that assumed a
  conversion or a transition were updated.
- Not decided: squashing the Atlas history (MIG-006 stands); R4 adds append-only migrations.

