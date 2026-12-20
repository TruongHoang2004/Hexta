---
epic: EPIC-012
title: Tenant statistics
status: in-progress
completed: false
updated: 2026-12-20
---

# Tenant statistics

## Scope

A statistics page for every member of a workspace: messages, conversations and customers, and AI/bots, over today, 7 or
30 days or a custom range, narrowed by channel connection and bot. Figures come from an hourly rollup of the conversation
tables, never from live scans, so the page stays cheap under message load (thesis RQ2). Tenants see only their own
numbers (RQ1). AI token use is stored from the AI service; money is never stored (a price changes, a count does not).

Owner decisions (2026-12-20): audience is the tenant (not a platform admin); display is a web dashboard over rollup
tables; token use is stored from the AI service; charts use Recharts; the work is built on `main` after EPIC-011 merged (PR #220), on branch `feat/tenant-statistics`.

## Acceptance checklist

A phase is checked once its PR is merged into `main`.

- [x] Rollup tables, worker and backfill: `stats_hourly`, `stats_active_customers`, `stats_rollup_state`, `stats-worker` (merged in PR #221, `95e3eb8`)
- [x] AI token use stored on reply proposals (proto `Run.cached_input_tokens`, proposal columns; merged in PR #221)
- [x] `GET /api/v1/tenants/:tenantID/statistics` for every member (merged in PR #221)
- [x] Web page `modules/statistics` with Recharts charts (merged in PR #221; headless-Chrome acceptance done locally; not yet opened on the test cluster with a real login)
- [x] Test-cluster wiring: Hexta-infra Deployment `stats-worker` (Hexta-infra `29da34a`); it runs as `hexta_api`, the owner of the tables the migration creates, so no extra grants were needed

## Open problems

- Guardrail verdicts are not persisted by the AI service, so `ai_held` is an approximation from proposal reasons.
- Cost in money is not shown; a price table is a later decision.
- Customers are conversation threads (a thread is not linked to the `customers` table), so "active customers" counts threads.
- After DDD phase 5 moves the conversation tables to `hexta_conversation`, the worker and the read query must run against it; the tables and migration already exist in both schemas.

## Sessions

- [2026-12-20 rollup, token use, API and web page](sessions/2026-12-20_statistics-rollup-api-web.md)
