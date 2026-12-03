---
epic: EPIC-009
session: 2026-12-03_p4-inbox-routing
status: merged
completed: true
date: 2026-12-03
---

# P4: inbox routing replaces the tenant reply mode

## Scope

Phase P4 of the [agent-based conversation migration plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md)
(design: [agent-based conversation](../../../designs/2026-12-03_agent-based-conversation_design.md)). Conversation
decisions read the routing rule of the conversation's inbox (its first agent, that bot agent's status and review
policy) instead of `tenant_reply_settings.reply_mode`. No customer-visible behavior change. Ran in parallel with P7
(agent events), so `repository/turn_assignment.go`, `packages/shared/events/**` and the outbox code are untouched.

## Starting evidence

Branch `claude/p4-inbox-routing-ee69b3` from `main` at `d19f6de` (P0 #137, P1 #135/#138, P2 #136, P3 #139 merged).
Owner questions still open; assumed defaults: Q4 one bot agent per tenant, Q5 an inbox without an active bot routes
straight to its team queue.

## Outcome and decisions

IMPLEMENTED and merged (PR #141, merge commit `3ccc660` on `main`, verified 2026-12-03):

- Resolution (`repository/inbox_routing.go` `ThreadRouting`, `DefaultInboxRouting`; `types.InboxRouting`): the
  thread's inbox is the inbox holding its connection, else the default inbox (same rule as the P3 `inbox_id` dual
  write); the bot takes the conversation only when the inbox's first agent is an **active bot** agent; `AutoSend` only
  with review policy `none` (any other policy keeps review). A tenant without an inbox resolves to no bot (fail
  closed to staff). Reads in the caller's transaction, so ingress sees a thread bound to its connection earlier in it.
- New turns: `newTurnHandling` replaced by `routeNewTurn(turn, routing)` (ingress and simulator); the result is still
  expressed in the legacy fields (`control`/`needs_human`), and the P3 writer derives agent/team/inbox columns.
- `botIntake`, the router (`route` pre-check, `apply` bot-off and both auto_send gates), return-to-bot and staff
  proposal requests read `ThreadRouting` instead of `settings.BotOn()` / `Mode == auto_send`. Same `bot_off` reason.
- `tenant_reply_settings` still decides: `auto_send_answers` (opt-in for automatic AI answers), the version, and its
  row lock, which every routing rule change takes first and `autoAnswerAllowed` takes before re-reading the routing
  rule (serializes opt-out/mode change with in-flight automatic answers and keeps the daily cap exact). The row's
  `reply_mode` is still written as a mirror for rollback but no decision reads it.
- Facade: `GET/PUT /settings/reply-mode` derive the mode from the default inbox (`InboxRouting.ReplyMode`, inverse of
  `types.BotAgentStateFor`) and write through one `applyMode` (settings row, `SyncBotAgent`, audits); response shape
  unchanged.
- New `PUT /tenants/{tenantID}/inboxes/{id}` (owner only; `bot_enabled`, `review_required`, `fallback_team_id`, all
  required): same write as the facade via `types.ReplyModeFor`, so both endpoints read/write one state (version bump,
  `auto_send_answers` cleared outside auto_send, `reply_mode_changed` audit with `source`). Decisions: only the default
  inbox can be changed (409 otherwise) while one bot serves one inbox; bot off resets review to required (as reply
  mode off does); no optimistic version (inboxes have no version column; adding one needs a migration that would
  collide with P7's) — last write wins, serialized by the settings row lock; fallback team must belong to the tenant.
  Fallback team changes are audited (`messaging.inbox_updated`). The P3 writer still puts queued turns in the default
  team; only one team can exist today, so a non-default fallback team cannot occur yet.
- Web: unchanged. The reply-mode screen needs `version`, `auto_send_answers` and AI-answer readiness, which only the
  facade returns; switching to the inbox endpoint is left to the inbox settings screen.

Behavior equivalence: P2's sync keeps, per tenant, `off ⇔ bot agent disabled and not first on the default inbox`,
`suggest ⇔ active + required + first`, `auto_send ⇔ active + none + first`, and every connection in the default inbox
(disconnected ones fall back to it). Under that invariant `routing.BotOn() ⇔ settings.BotOn()` and
`routing.AutoSend() ⇔ mode == auto_send` for every thread. `TestCharacterizationNewTurnHandlingByReplyMode` runs
unchanged through a test-only `newTurnHandling` that maps mode → `BotAgentStateFor` → `routeNewTurn`.

Rollback: switch the reads back to `ReplySettings(...).BotOn()` / `Mode` (the settings row still mirrors the mode) and
restore `newTurnHandling`; no schema change.

## Verification and evidence

- PASS: CI on #141 (Go test & lint, Docker image builds incl. web, Vercel).
- PASS (local, disposable pgvector pg17 via `API_TEST_DATABASE_URL`, Atlas-migrated throwaway DBs): `sh
  scripts/check-gofmt.sh`; `go vet ./services/api/... ./packages/shared/...`; `go test -race -count=1
  ./services/api/...` — all `TestCharacterization*` unchanged, new `TestInboxRouting*`, `TestInboxBotOffHandsBotTurnToTeam`,
  `TestInboxUpdateHTTPContract`. `offAtRead` (router race test) now overrides `ThreadRouting` instead of `ReplySettings`.
- Swagger regenerated with swag v1.16.6 (`go run`, documented `swag init` arguments).
- NOT_RUN: web type-check/tests (web unchanged; CI runs them); `turn-assignment-check` and behavior comparison on
  demo/prod.

## Remaining work and handoff

- P5 (unified agent actions) builds on `InboxRouting`; return-to-bot becomes transfer to the bot agent.
- When inboxes/teams become creatable: allow non-default inbox changes, make the P3 writer use the inbox fallback team,
  add an inbox version, and rewrite open turns' `inbox_id` when a connection moves (P3 handoff).
- A later phase can stop writing `tenant_reply_settings.reply_mode` once rollback is no longer needed.
