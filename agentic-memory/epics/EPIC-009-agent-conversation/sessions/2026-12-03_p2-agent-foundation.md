---
epic: EPIC-009
session: 2026-12-03_p2-agent-foundation
status: in-review
completed: false
date: 2026-12-03
---

# P2: agent, team and inbox foundation (additive schema)

## Scope

Phase P2 of the [agent-based conversation migration plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md)
(design: [agent-based conversation](../../../designs/2026-12-03_agent-based-conversation_design.md), sections 2 and 4).
Additive only: new tables, an Atlas backfill, same-transaction sync in the existing write paths and read-only HTTP.
No conversation behavior reads the new tables. Ran in parallel with P0 (safety net) and P1 (health topic, worker split).

## Starting evidence

Branch `claude/p2-agent-foundation-a1f191` from `main` at `0d698f5` (PR #134 merged the design and plan). Owner
questions still open; assumed defaults: Q4 one bot per tenant, Q5 an inbox with no bot routes straight to its team.

## Outcome and decisions

IMPLEMENTED (in review):

- Schema (`migrations/schema/api.sql`, `migrations/api/20261203060251_agent_foundation.sql`): `bots`, `agents`,
  `teams`, `team_agents`, `inboxes`, `inbox_connections`. Tenant-scoped composite keys, CHECKs, partial unique
  `is_default` indexes for the per-tenant default bot, team and inbox; `inbox_connections` is keyed by
  `connection_id` (one connection in at most one inbox). `agents.member_id` is the member's user ID without a foreign
  key, so a future member removal can keep the agent (disabled) for assignment history.
- Backfill (`20261203060257_backfill_agent_foundation.sql`, created with `atlas migrate new`): per tenant one ai bot and
  bot agent (off/unset → disabled + review required; suggest → active + required; auto_send → active + none), one
  active human agent per member, a default "Sales" team with them, a default inbox (first agent = bot agent when the
  mode is not off, fallback = Sales) holding every non-disconnected connection. `auto_send_answers` stays a reply
  setting.
- Sync (`internal/repository/agent_sync.go`, caller's transaction): tenant creation (`TenantRepository.CreateTenant`,
  `TenantOnboardingRepository.Provision`), member join (`TenantRepository.AddTenantMember` now transactional,
  `TenantOnboardingRepository.AddMember` on invitation accept), connection insert/save
  (`ChannelRepository.InsertConnection`, `SaveConnection`: disconnected leaves the inbox) and reply-mode change
  (`ReplySettingsService.Update` → `SyncBotAgent` with `types.BotAgentStateFor`). `ensureDefaults` repairs a tenant
  without a foundation. No member removal or role-change path exists in the API today; agents carry no role.
- Read-only HTTP for active members: `GET /api/v1/tenants/{tenantID}/agents|teams|inboxes` (controller, service,
  repository, DTOs, aggregate mappers, Swagger). No SDK/web types: web read services live in per-feature modules
  created with their screens; P4 adds the inbox settings screen.
- Test support: `testutil.DatabaseBefore` (migrate to just before a version, then apply the rest) and
  `testutil.RequireAgentFoundation` (the consistency check, reusable for P3).

## Verification and evidence

PR: https://github.com/TruongHoang2004/Hexta/pull/136 (open; merge not yet verified).

- PASS: `sh scripts/check-gofmt.sh`; `go vet ./services/api/... ./services/media/... ./packages/shared/...`;
  `go test -race -count=1 ./services/api/... ./packages/shared/...` against a disposable Postgres 17.7 server
  (`API_TEST_DATABASE_URL`, Atlas-migrated throwaway databases) — includes the backfill and sync-path consistency
  tests; `make migrate-validate`; `atlas migrate diff --env api` reports no drift.
- Swagger regenerated with the documented `swag init` arguments using swag v1.16.6 (go.mod) via `go run`; the local
  swag v1.16.4 behind `make swagger` fails on the Go 1.27 standard library.
- NOT_RUN: `make migrate-diff` through the docker migrator (host `atlas migrate diff --env api` used instead, same
  env as CI); media DB tests (no `MEDIA_TEST_DATABASE_URL` locally, code untouched); upgrade on demo/prod snapshots.

Rollback: the tables are unused by behavior; leave them (a later
migration may drop them if the agent model is abandoned).

## Remaining work and handoff

- P3 (assignment dual-write) builds on `agents`/`teams`/`inboxes` and the consistency checker.
- When a member removal or role change path is added, call the agent sync (disable the agent, leave the team).
- Owner answers to Q4/Q5 may change the one-bot/one-inbox defaults.
