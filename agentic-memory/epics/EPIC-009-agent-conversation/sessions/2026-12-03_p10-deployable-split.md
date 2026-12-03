---
epic: EPIC-009
session: 2026-12-03_p10-deployable-split
status: in-review
completed: false
date: 2026-12-03
---

# P10: deployable split

## Scope

Phase P10 of the [plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md): every production
container HTTP/gRPC-only or worker-only. Owner goal 2026-12-03: finish the remaining phases.

## Starting evidence

Branch `claude/p10-deployable-split` from `main` at `6679da0` (P0–P8d merged). Mixed containers before: messaging-command
(HTTP + reply router + callback gRPC), connector (webhooks + relays + consumer), ai (gRPC/HTTP + run workers).

## Outcome and decisions

IMPLEMENTED in the branch (not merged):

- **messaging-command**: serves HTTP and the internal run callback gRPC only (`BuildRunCallback`); the reply router loop
  (runtime v1 tenants) moved to the **ingress** worker (`buildIngressReplyRouter`, sparse polling when the callback is
  configured). The callback marks the job due in the database; the router loop picks it up within 1 s.
- **connector**: `CONNECTOR_ROLE` = `http` (webhooks, `/internal/*`) | `worker` (inbound relay, outbound result relay,
  intent consumer) | `all` (default, unchanged). Decision: one binary with a role flag instead of two `cmd/` commands
  (same image, same configuration, smaller change).
- **ai**: `AI_ROLE` = `api` (gRPC/HTTP, no run workers; readiness no longer requires workers) | `worker` (new
  `python -m hexta_ai.worker`, run workers only, callback included) | `all` (default). `create_app` now builds the
  runtime through `build_runtime()`, shared with the worker.
- **Compose prod**: `connector` (role http) + new `connector-worker`; `ai` (role api, 512 MB) + new `ai-worker`
  (768 MB); ingress gets the callback switch and 320 MB; the external-infra overlay attaches the new services (and
  `bot-worker`) to the shared data network. The demo stack keeps the `all` roles and gains the callback switch on ingress.
- Decision: container and command names are kept (`messaging-command`, `api`, `ingress`) instead of the plan's
  renames (`conversation-http`, `gateway-http`, `conversation-worker`): renaming deployed services changes health
  dependencies, overlays and runbooks for no behavior gain; recorded as an optional cleanup.

## Verification and evidence

- PASS: gofmt, `go vet`, `go test -race -count=1 ./services/api/... ./services/connector/... ./packages/shared/...` on
  a disposable pgvector pg17 (bootstrap graph tests for messaging-command and ingress); connector `TestRoleFromEnv`;
  AI `uv run pytest -q` (457 passed, 13 skipped) incl. `tests/test_ai_role.py`; `docker compose config` for prod with
  the shared-edge and external-infra overlays (services: ai, ai-worker, connector, connector-worker, ingress, …).
- NOT_RUN: a production deploy and the VPS memory measurement before/after (+2 containers; ai limit lowered 1 GB →
  512 MB, ai-worker 768 MB).

## Remaining work and handoff

- After release: measure memory on the VPS; confirm the reply router runs from ingress (logs "Routed customer messages").
