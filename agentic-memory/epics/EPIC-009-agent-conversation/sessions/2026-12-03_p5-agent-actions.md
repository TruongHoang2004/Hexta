---
epic: EPIC-009
session: 2026-12-03_p5-agent-actions
status: merged
completed: true
date: 2026-12-03
---

# P5: unified agent actions (human agents)

## Scope

Phase P5 of the [agent-based conversation migration plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md)
(design: [agent-based conversation](../../../designs/2026-12-03_agent-based-conversation_design.md) §5). Human agents
only; proposals stay as they are until P6. Contract summary: [HTTP API module](../../../designs/system/04-http-api.md)
("Agent actions").

## Starting evidence

Branch `claude/p5-agent-actions-4a14ee` from `main` at `e9d20bc` (P0–P4 and P7 merged). The production release
(#145) merged into `main` during the work and was merged into the branch. Owner questions Q1–Q7 still open; Q2 default
(the bot will use the same action contract) shaped the API but no bot credential exists yet.

## Outcome and decisions

IMPLEMENTED and merged (PR #146, merge commit `199826a` on `main`, verified 2026-12-03):

- Endpoints on messaging-command (also proxied by the API gateway): `POST /turns/:id/actions/send`, `/transfer`,
  `/resolve`, each with `expected_turn_version`; send adds `client_message_id` (same request hash as `/messages`, so a
  retry replays across both routes).
- A version that is not current returns 409 code `TURN_VERSION_CONFLICT` with `data` = the current turn DTO. The
  code is upper-case like the other shared error codes (decision). Shared `ErrorResponse` gained an optional `data`
  field (additive, `omitempty`). Closed turns and other business conflicts stay plain 409 `CONFLICT`.
- No `/note`: there is no internal note concept (only the closed-session outcome note), so it was left out.
- One authorization point `authorizeTurnAction` and one transition `applyTurnAction`
  (`services/api/internal/core/service/messaging_turn_actions.go`), same transaction and thread lock order; all
  writes through `SaveTurn`, so the P3 dual write and P7 events follow; `control_generation` still fences bot work.
  - The caller's member must have an active human agent. Send/resolve also require the stored `assignee_agent_id` to
    be the caller's agent (a drifted dual-write row fails closed on the action routes only).
  - Transfer: own agent = claim (owner takes over a held turn); another human agent = owner or the current assignee
    (new: the assignee may hand over; legacy `/assign` stays owner-only); the inbox bot agent = assignee or owner from
    staff control with the bot on; the default team only (other teams cannot hold turns while the legacy fields drive
    the dual write).
- Legacy `/claim`, `/assign`, `/handoff`, `/return-to-bot`, `/resolve`, `/messages` are thin wrappers over the same
  transitions. Decision: they keep validating the client's `expected_version` (and `context_revision`) and their
  legacy errors and audit names instead of re-reading the version, so old clients behave exactly as before (a
  re-read would accept stale clicks). `close`, `outcome`, simulator and proposal routes unchanged.
- `MessagingTurn` exposes read-only `assignee_agent_id` / `team_id`.
- Web desk (commands, reply box, resend) uses only the action endpoints; agents/default team from `GET /agents` and
  `/teams`; on `TURN_VERSION_CONFLICT` the thread refreshes with a vi/en toast and the draft is kept. "Assign → Queue"
  is a team transfer keeping a staff reason. Rollback: `NEXT_PUBLIC_CONVERSATION_ACTIONS=legacy` at build time
  (`apps/web/Dockerfile` does not pass it yet, so production rollback is a revert of the web part).

## Verification and evidence

- PASS: CI on #146 (backend Go test/lint, frontend lint/build, Docker image builds).
- PASS locally: `gofmt`, `go vet ./...` (API, shared), `go test -race -count=1 ./...` (API) against a disposable
  pgvector pg17 with Atlas-migrated throwaway databases, including all `TestCharacterization*` unchanged,
  `TestAgentEventsOnEveryWritePath`, `TestTurnAssignmentDualWriteOnEveryWritePath` and the new
  `TestTurnActionTransferAuthorityAndConflicts`, `TestTurnActionSendAndResolve`,
  `TestTurnActionLegacyWrapperEquivalence`, `TestTurnActionHTTPContract`; shared `pkg/errors` tests; Swagger
  regenerated with swag v1.16.6 (additive only); `pnpm --filter web lint` / `build`, SDK lint/test, web `node --test`
  (incl. `turn-actions.test.mjs` for the 409 path).
- NOT_RUN: manual browser check of the desk; `make swagger` with the local swag v1.16.4 binary (fails on the Go 1.27
  standard library; the module-pinned v1.16.6 was used).

## Remaining work and handoff

- P5 exit: confirm in production logs that the legacy turn routes are unused by the web for a release cycle, then
  they may be retired with P9.
- Pass `NEXT_PUBLIC_CONVERSATION_ACTIONS` through `apps/web/Dockerfile` if a flag rollback (rather than a revert) is
  wanted in production.
- P6: proposal send/discard still authorize inline; move them onto `authorizeTurnAction` when drafts replace them.
