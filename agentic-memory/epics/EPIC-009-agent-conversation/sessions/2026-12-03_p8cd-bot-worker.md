---
epic: EPIC-009
session: 2026-12-03_p8cd-bot-worker
status: in-review
completed: false
date: 2026-12-03
---

# P8c/P8d: bot worker (shadow and per-tenant act mode)

## Scope

Slices P8c (bot-worker in shadow mode with a comparison report) and P8d (per-tenant cutover flag, act mode) of the
[plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md) §P8, under the owner's goal to finish the
remaining phases (2026-12-03).

## Starting evidence

Branch `claude/p8c-bot-worker` from `main` at `814aa82` (P0–P8b merged). Production still on `sha-33a2bd9`.

## Outcome and decisions

IMPLEMENTED in the branch (not merged):

- Schema `20261203150420_bot_runtime.sql`: `tenants.bot_runtime` (`v1` default | `v2`) and `bot_runtime_decisions` (one row per
  handled customer message event; `event_id` unique for dedupe; act-mode rows are the AI run / bot send request).
- `InboxRouting.BotRuntime` (joined from tenants); `enqueueBotRouting` creates no router job for customer messages of
  a v2 tenant. Decision: staff `ask-bot` / regenerate still use the router for v2 tenants until P9.
- `BotRuntimeService` (`cmd/bot-worker`, consumer group `hexta-bot-worker-v1` on `hexta.agent.events.v1`): for a
  customer message on a conversation its inbox's bot holds —
  - v1 tenant → **shadow**: media → handoff, matching script → script, else `ai`; no AI call (no duplicate paid
    runs), no action;
  - v2 tenant → **act**: reuses the router's `decide` (scripts, `StartRun`/`GetRun`, sanitization) with the
    decision ID as run ID; waits in `bot_runtime_decisions` (claimed with a short row-lock transaction and a lease,
    network work outside transactions); sends through the bot action endpoint as the bot agent at the event's turn
    version (`infrastructure/botaction`, bot token); stale → dropped, refused → final, transient → retried, then a
    bot handoff. The P8b callback wakes these runs too (`Wake` → `WakeBotDecision`).
- `cmd/bot-runtime`: `report` (shadow vs router by trigger message: script version / handoff / ai classes, match rate,
  ID-only samples) and `switch -tenant -runtime v1|v2` (cutover and rollback).
- Image builds `bot-worker` and `bot-runtime`; prod compose gains a `bot-worker` service behind the `bot-worker`
  profile (opt-in until `MESSAGING_BOT_TOKEN_SECRET` is provisioned) and passes the secret to messaging-command.

## Verification and evidence

- PASS: gofmt, `go vet`, `go test -race -count=1 ./services/api/... ./packages/shared/...` on a disposable pgvector
  pg17 (characterization suite unchanged), incl. `TestBotRuntimeShadowMatchesRouter` and
  `TestBotRuntimeActsForV2Tenant` (no router job for v2, script auto-sent, AI answer waits → callback wake → drafted,
  stale/refused/transient outcomes). `atlas migrate validate` / `diff`: no drift. `docker compose config` with and
  without the profile.
- NOT_RUN: a live Kafka/bot-worker run; the shadow match rate on production data; the cutover itself.

## Remaining work and handoff

- Operator steps (owner): provision `MESSAGING_BOT_TOKEN_SECRET`, start the `bot-worker` profile, read
  `bot-runtime report` until the agreed match rate, then `bot-runtime switch` demo → internal → all tenants. P8 exit:
  all tenants on v2 for a release cycle with handoff/latency no worse than the P0 baseline.
