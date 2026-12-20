---
epic: EPIC-012
session: 2026-12-20_statistics-rollup-api-web
status: in-progress
completed: false
date: 2026-12-20
---

# Tenant statistics: rollup, AI token use, API and web page

## Scope

First delivery of [EPIC-012](../README.md) on `feat/tenant-statistics`, branched from `main` after EPIC-011 merged (PR #220): everything from the AI token report to the
dashboard. The messaging write boundary is untouched: the worker only reads conversation tables.

## Starting evidence

The work was developed on `feat/ddd-separation` at `0755e4a` (clean tree). PR #220 merged that branch into `main` (`c588324`) the same day; `main` then differed only by an audit-report commit, so the changes moved onto `feat/tenant-statistics` from `origin/main` unchanged. The conversation tables still live in `hexta_api` (phase 5
moved only the schema, not the service); `hexta_conversation` exists but nothing reads it.

## Outcome and decisions

- IMPLEMENTED: migration `20261220100000_tenant_statistics` in both `migrations/api` and `migrations/conversation` (same SQL, desired schema in `api.sql` and `conversation.sql`): three `stats_*` tables, three token columns on `messaging_reply_proposals` (+ check that cached ≤ input), BRIN indexes on `created_at` of messages, threads and proposals, and a partial index on `messaging_turns.closed_at`. The tables are assigned to the conversation context in `boundedContextTables`.
- IMPLEMENTED: `Run.cached_input_tokens` (proto field 30, additive; Python and Go bindings regenerated with the documented pins). The token report travels AI run → `types.AIRun.Usage` → `ReplyCandidate.Usage` → `ReplyProposal.Usage`, and from the bot worker through the bot send action (`input_tokens`, `output_tokens`, `cached_input_tokens`, all optional). Reports are untrusted: `TokenUsage.Bounded` clamps them to [0, 100,000,000] and cached ≤ input before storing; nothing reads them for a decision.
- IMPLEMENTED: `StatsRollupService` + `StatsRepository.Rollup`. One transaction per chunk (≤ 7 days) deletes and rebuilds whole UTC hours from the conversation tables under a transaction advisory lock, so several workers are safe, a crash is repeated, and a reader never sees a half-built hour. Each run recomputes 72 hours behind its last position (a proposal counts in the hour it was created but changes status later); the first run works through all history. Process `cmd/stats-worker` (every 5 minutes, also at start), added to `build-binaries.sh`, the Dockerfile and `compose.demo.yml`.
- IMPLEMENTED: `GET /api/v1/tenants/:tenantID/statistics` (`from`, `to`, `connection_id`, `bot_id`, `granularity`, `tz`): current and previous interval totals, a zero-filled series by hour or local day, live open conversations and `computed_through`. Any tenant member reads it; every query filters by `tenant_id`; an unknown connection or bot gives zeros. Interval ≤ 93 days (hourly ≤ 7 days), widened to whole UTC hours.
- IMPLEMENTED: `apps/web/modules/statistics` (page `/tenants/:tenantId/statistics`, sidebar group, vi/en copy) and `recharts` in `apps/web`.
- DECIDED measure definitions: messages by creation hour (drafts are not messages); new conversations = threads created; closed = turns closed; active customers = distinct threads that wrote; first response = first non-draft reply minus the session's first customer message, attributed to the reply's hour and author; AI and handoff counts by proposal creation hour with the proposal's current status.
- DECIDED limits: filtering by bot counts only what a bot made (its replies, decisions, tokens, response times); customer messages, conversation counts and customers belong to no bot and read 0 (`bot_scoped` tells clients). `ai_held` approximates guardrail holds from the reasons Go records. Hour buckets are UTC hours, so a zone with a half-hour offset gets day buckets cut at the nearest rollup hour.
- DECIDED naming: the filter says `connection_id` because the app's Channels page lists connections (`GET /connections`), not channel registry rows.
- Not needed: SDK changes (the module calls the API through `sdk.client`, like `overview`).

## Verification and evidence

- Isolated PostgreSQL 17.7 (disposable container): `gofmt -l`, `go vet ./...` and `go test ./... -count=1` in `services/api` pass (23 packages) after the last change. New tests: rollup of every measure, channel and bot scopes, tenant isolation, idempotent rebuild and stale-row removal, hour and local-day series, lock contention, proposal token round trip, token flow from a fake AI run and from the bot send action (with bounding), HTTP contract, composition.
- Atlas: both histories applied to fresh databases; `atlas schema diff` against `api.sql` and `conversation.sql` reports no drift; `atlas migrate hash` refreshed both sums.
- Python: `uv run pytest` in `services/ai` passes (512 passed, 14 skipped), including the new token and cached-token mapping and old-caller default test.
- Web: `pnpm --filter web lint`, `pnpm --filter web build` and `node --test modules/statistics/utils.test.mjs` (10 tests) pass; `pnpm install --frozen-lockfile` accepts the updated lockfile.
- End to end on a disposable database: real API process + `stats-worker` binary, a user registered through the auth API, seeded conversations: the worker rolled up 4 hours; the endpoint returned the expected figures, the connection and bot filters narrowed them, a non-member got 403, no token 401, a bad `tz` and an hourly 2-month range 400.
- Browser acceptance (headless Chrome for Testing driven over the DevTools protocol, `next dev` against the real API and the seeded database, owner session through the `auth_token` cookie): the page renders its three sections and charts in light and dark; presets (today, 7 and 30 days), a custom range, the connection and bot pickers and the bot-scoped note work; no console errors (one unrelated Next image LCP warning). It found two defects, both fixed and re-checked: figures of an earlier range stayed visible under an invalid custom range, and a request cancelled by an incomplete range left the page loading for good; the message chart also moved from smoothed curves to straight lines with points so sparse counts are not read as a ramp. Not covered: other browsers, mobile widths, keyboard and screen-reader passes.
- NOT_RUN: `TestRestrictedRoleCannotWriteConversationTables` (skipped without the restricted role in the test server); `stats-worker` in a running compose or Kubernetes stack (the demo compose file only passes `config -q`).

## Delivery

- Merged as PR #221 (merge commit `95e3eb8`); CI on the PR and on `main` passed. The release dispatch moved Hexta-infra to `sha-95e3eb8` (`f0e8b3d`); the `migrate-api` hook applied the migration.
- Hexta-infra `29da34a` adds the `statsWorker` component to the api chart (Deployment `stats-worker`, command `./stats-worker`, one replica; deployment list, workload list, values schema, `release.sh` pinning, docs). It was pushed only after the image with `./stats-worker` existed, so the pod never crash-looped. `helm lint` and `helm template` pass.
- On the test cluster (not production; the owner confirmed 2026-12-20): every Deployment runs `sha-95e3eb8`, `stats-worker` is 1/1 Running, and its first run rolled up 528 hours of history in about a second (one SQL-slow-log line for the first-reply statement during that catch-up, no warnings or errors). Argo applications are Synced and Healthy.
- NOT checked on the cluster: the page itself with a real login (no credentials were used) and the statistics rows for a real tenant.

## Remaining work and handoff

- Open `/tenants/:tenantId/statistics` on the test app with a real workspace and compare a day with the Inbox.
- The single-host Compose rollback layout in Hexta-infra has no `stats-worker` service (the cluster layout does).
- Phase 5 follow-up: point the worker and the read query at `hexta_conversation` once a service reads it.
- Optional: price table for token cost; persisted guardrail verdicts; link threads to `customers`; silence the GORM slow-SQL log in the worker.
