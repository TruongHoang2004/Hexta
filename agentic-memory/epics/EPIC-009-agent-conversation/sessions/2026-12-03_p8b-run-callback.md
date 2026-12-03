---
epic: EPIC-009
session: 2026-12-03_p8b-run-callback
status: in-review
completed: false
date: 2026-12-03
---

# P8b: AI run completion callback

## Scope

Second slice of P8 ([plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md) §P8; owner decision
Q6: durable runs with `StartRun` + completion callback). Owner decision 2026-12-03: host the callback in
messaging-command for the current reply router first; move it to the bot-worker in P8c.

## Starting evidence

Branch `claude/p8b-run-callback` from `main` at `01777ef` (P0–P8a merged; production on `sha-33a2bd9`). Before: the
router polled `GetRun` at 0.25/0.5/1 s then every 2 s, up to 43 attempts (~80 s).

## Outcome and decisions

IMPLEMENTED in the branch (not merged):

- Contract `proto/hexta/ai/v1/callback.proto`: `AIRunCallbackService.NotifyRunCompleted(tenant_id, run_id, status)`,
  identifiers only; Go and Python bindings generated with the documented pins (protoc 34.1, protoc-gen-go 1.36.11,
  protoc-gen-go-grpc 1.6.1, locked grpcio-tools).
- Python: `hexta_ai/callback.py` `RunCallback` (bearer `AI_INTERNAL_TOKEN`, 2 s timeout, fire-and-forget, failures
  logged without identifiers); `DurableAIService.finish` notifies only when this worker stored the terminal state (a
  lost lease does not notify). `AI_RUN_CALLBACK_ADDRESS` empty disables it.
- Go: `present/grpc.RunCallbackServer` (constant-time bearer check against `ai.internal_token`, UUID validation) served
  by messaging-command on `messaging.run_callback_address` (`MESSAGING_RUN_CALLBACK_ADDRESS`); it calls
  `ReplyRouterService.Wake`, which makes the job (run ID = job ID) due now if it is still routing and signals the
  router loop. The status in the callback is never trusted: the router reads the run with `GetRun`.
- With the callback enabled the router's poll becomes a fallback: every 15 s, at most 7 attempts (90 s, beyond the
  65 s run budget); the timeout/cancel handoff is unchanged. Without the address the old polling stays.
- Compose prod and demo enable it (`MESSAGING_RUN_CALLBACK_ADDRESS=":50061"` on messaging-command,
  `AI_RUN_CALLBACK_ADDRESS=messaging-command:50061` on ai); internal network only.
- Known window: a callback that arrives between `StartRun` and the router storing its next poll time finds the job not
  yet waiting and is ignored; that job is then decided by the 15 s fallback poll.

## Verification and evidence

- PASS: Python `uv run pytest -q` (455 passed, 13 skipped) incl. `tests/test_run_callback.py` (notify once, lost lease,
  failure status, real gRPC round trip with bearer, unreachable server).
- PASS: gofmt, `go vet`, `go test -race -count=1 ./services/api/... ./packages/shared/...` on a disposable pgvector
  pg17, incl. `TestReplyRouterRunCallback`, `TestReplyRouterRunCallbackTimeout`, `TestRunCallbackAuthAndValidation`.
- PASS: `docker compose config` for prod and demo with dummy variables.
- NOT_RUN: end-to-end with a real ai container and production latency measurement.

## Remaining work and handoff

- P8c: bot-worker (shadow) consumes `hexta.agent.events.v1`; move the callback server there when it takes over runs.
- P8d: per-tenant cutover flag.
