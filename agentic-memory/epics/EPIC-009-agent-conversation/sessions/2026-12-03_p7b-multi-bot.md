---
epic: EPIC-009
session: 2026-12-03_p7b-multi-bot
status: in-review
completed: false
date: 2026-12-03
---

# P7b: multiple bots and per-inbox settings

## Scope

Phase P7b of the [migration plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md), added by the
owner decisions of 2026-12-03: Q4 many bots per tenant, each inbox names the bot that replies on its channels; Q5 no
bot means straight to the team queue; Q7 the turn inactivity window is per inbox. This session is the backend; the web
settings screen is the next step. Contract: [HTTP API module](../../../designs/system/04-http-api.md) ("Bots and inbox
settings").

## Starting evidence

Branch `claude/p7b-multi-bot` stacked on the decisions PR #152 (`main` at `33a2bd9` + docs). P0–P7 merged; production
on `sha-33a2bd9`.

## Outcome and decisions

IMPLEMENTED in the branch (not merged):

- Schema `20261203101847_multi_bot_inbox_settings.sql` (additive): `bots.name` (default `Bot`), `inboxes.turn_inactivity_minutes`
  (default 1440, 60–10080).
- Assignment mapping: a bot-handled turn belongs to its thread inbox's bot agent (first agent of type bot, enabled or
  not), else the default bot agent — in the dual write (`threadBotAgentSQL`), the checker and `RealignTurns`. With one
  bot on the default inbox this is the P3 mapping.
- Owner API on `ReplySettingsService` (settings row lock): create/update bots, create/update inboxes (P4 body replaced;
  no consumer), move a connection between inboxes. Changing an inbox's bot or moving a connection realigns the
  dual-written `assignee_agent_id`/`inbox_id` of affected turns with a direct update (no version bump, no control
  change) and queues `conversation.transferred` for bot-handled open turns whose bot changed. Decision: no thread locks
  in these writes (settings lock → turn rows, same order as the router), to avoid deadlocks with the router.
- Reply-mode facade = the default inbox: a change that alters what the default inbox does keeps the mirror, version
  and `auto_send_answers` in step (`syncReplyMirror`); reply mode `off` now clears whichever bot is on the default inbox.
  The P2 consistency invariant changed accordingly (mirror = default inbox routing; connections in some inbox; every bot
  has one agent; first agents are bot agents).
- Per-inbox window: expiry candidates compare each turn with its inbox's window; ingress places a customer message with
  the thread inbox's window. `ExpiryDue`/`InboundPlacement` keep the 24 h default for the characterization tests.
- Scripts and knowledge stay tenant-wide (bot scoping waits for P8).

### Web, branch `claude/p7b-web` stacked on the backend

- Settings › Bots & inboxes (`/tenants/:id/settings/inboxes`, `BotsInboxesScreen` in `modules/conversations`): inboxes
  with who answers them (bot, bot off → team, or no bot → team), fallback team, window in hours (1–168 ↔ 60–10080
  minutes), their channels with a "move to" select; bots with on/off, review and the inboxes they answer; owner forms
  for new/edited bots and inboxes. Members read only. The reply-mode screen is unchanged (default inbox facade).
- Pure form rules in `services/bot-inbox-forms.ts` with `node --test`; data in `useBotsInboxes`, writes in
  `useBotsInboxesEditor`. vi/en strings.
- Checks: `pnpm --filter web lint`, `pnpm --filter web run build`, web `node --test` (25/25) PASS. NOT_RUN: manual
  browser check against a running stack.

## Verification and evidence

- PASS locally: gofmt, `go vet ./services/api/... ./packages/shared/...`, `go test -race -count=1 ./services/api/...
  ./packages/shared/...` on a disposable pgvector pg17 (all `TestCharacterization*` unchanged), including
  `TestMultipleBotsAnswerPerInbox`, `TestDefaultInboxBotDrivesReplyMode`, `TestInboxInactivityWindowExpiry`,
  `TestInboxAndBotHTTPContract`, `TestInactivityWindowPerInbox`.
- PASS: `atlas migrate validate` and `atlas migrate diff --env api` (no drift); Swagger regenerated (swag v1.16.6).
- NOT_RUN: web (no web change yet); production data checks.

## Remaining work and handoff

- Web screen implemented in `claude/p7b-web` (above); merge after the backend.
- Known gap (pre-existing since P3): a disconnected connection's threads fall back to the default inbox but their turns'
  stored `inbox_id` is not realigned; `RealignTurns` could be called on disconnect.
