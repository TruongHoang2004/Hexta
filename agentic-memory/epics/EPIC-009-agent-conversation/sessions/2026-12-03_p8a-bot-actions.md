---
epic: EPIC-009
session: 2026-12-03_p8a-bot-actions
status: in-review
completed: false
date: 2026-12-03
---

# P8a: bot credential and bot agent actions

## Scope

First slice of P8 ([plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md) §P8, split P8a–P8d by the
owner on 2026-12-03). Owner decisions applied: Q2 bots call the HTTP action contract; Q3 bots have no special
authority; bot runtime authentication = internal short-lived signed token (owner choice 2026-12-03). Contract: [HTTP
API module](../../../designs/system/04-http-api.md) ("Bot agent actions").

## Starting evidence

Branch `claude/p8a-bot-actions` stacked on the P7b web branch (#154 → #153 → #152). Nothing consumes the endpoints yet
(the bot-worker is P8c).

## Outcome and decisions

IMPLEMENTED in the branch (not merged):

- `internal/infrastructure/bottoken`: HS256 tokens (`aud` hexta-bot-actions, `tid`, `aid`, lifetime ≤ 5 min, required
  expiry, HS256 only). Config `messaging.bot_token_secret` / `MESSAGING_BOT_TOKEN_SECRET` (local and prod api.yaml);
  empty, short or equal to a user JWT key disables the endpoints (503).
- `BotAuthMiddleware` on `/api/v1/bot/tenants/:tenantID/...` in messaging-command only (the gateway does not forward
  it). Decision: a separate mount point rather than accepting bot tokens on the user routes, so a bot token can never
  reach member-only endpoints and the user auth path is unchanged; the action semantics and checks are shared.
- Router refactor: the decision body of `ReplyRouterService.apply` is now `decideJob` (with `autoSend` and
  `autoAnswerAllowed` as package functions); the router calls it unchanged.
- `MessagingCommandService.BotSend`: locks the turn, replays by `request_id` (= proposal ID), checks the version,
  authorizes the bot (`authorizeBotAction`: BOT_ACTIVE, stored assignee = caller agent, caller = inbox's active bot),
  sanitizes the candidate like `aiCandidate` (known routes, bounded text, citations, reasons; script text read from the
  active version — new `ScriptVersionAnswer`; model-written answers always marked for review), inserts a routing job
  (superseding a live legacy one) and runs `decideJob`. `BotHandoff`: AI handoff reasons only, then `botHandoff`.
  Both require an active tenant; audits `messaging.bot_action_send` / the existing `messaging.handoff`.

## Verification and evidence

- PASS locally: gofmt, `go vet`, `go test -race -count=1 ./services/api/... ./packages/shared/...` on a disposable
  pgvector pg17 (characterization suite unchanged; the router refactor is covered by the existing router tests), plus
  `TestMintAndVerify`, `TestBotSendAuthorityVersionAndReview`, `TestBotSendAutoSendGatesAndHandoff`,
  `TestBotHandoffAction`, `TestBotActionHTTPContract`, and the deployed-config check. Swagger regenerated.
- NOT_RUN: a real bot runtime (P8c); production secret provisioning.

## Remaining work and handoff

- Provision `MESSAGING_BOT_TOKEN_SECRET` privately for messaging-command (and the bot-worker) before P8c runs.
- P8b: `NotifyRunCompleted` callback (proto + Python + Go server). P8c: bot-worker shadow mode. P8d: cutover flag.
