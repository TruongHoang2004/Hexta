# AI run dispatch via Kafka and completion via gRPC callback

Status: SUPERSEDED 2026-12-03 by [agent-based conversation design](../designs/2026-12-03_agent-based-conversation_design.md)
(the owner chose to treat AI as an agent instead of wiring async AI into the reply router). Never implemented.

## 1. Overview and goal

AI runs take tens of seconds. Today the reply router finds work by scanning PostgreSQL every second and learns that a
run finished by calling `GetRun` every 2 seconds. Goal: no continuous scanning on the hot path.

Owner decisions (2026-12-03, this conversation):

- New routing work is signalled through Kafka topic `hexta.ai.requested.v1` (already the TARGET name in
  [06-kafka-events](../designs/system/06-kafka-events.md)).
- Completion is **not** a Kafka topic. Python calls Go back over gRPC (`NotifyRunCompleted`) when a run reaches a
  terminal state. This replaces the TARGET `hexta.ai.results.v1` row and the Python AI outbox in the design doc.
- A sparse fallback sweep remains for missed signals, retries and timeouts; it is reconciliation, not the main path.

Unchanged boundaries: Go owns business authorization and sending; Python returns untrusted candidates. The callback
carries only identifiers, and Go still reads the authenticated result with `GetRun` and rechecks context revision,
control generation, scripts and reply mode before writing a proposal or outbound intent.

## 2. Current state

| Piece | Where | Behavior |
| --- | --- | --- |
| Job creation | `services/api/internal/core/service/reply_turn_helpers.go` `enqueueBotRouting` | Inserts a `reply_proposals` row (`status=routing`, `available_at=now`) in the message transaction. |
| Router loop | `services/api/internal/bootstrap/reply_router.go` (messaging-command process) | `RouteDue` every 1 s, batch 20. |
| AI polling | `reply_router_service.go` `askAI` / `scheduleNextPoll` | `StartRun` on attempt 0, then `GetRun` every 2 s, max 40 attempts (~80 s), then `CancelRun` and staff handoff. |
| Outbox relay | `services/api/internal/bootstrap/outbox.go` | Publishes catalog events to Kafka; polls `outbox` every 1 s (shared infrastructure, out of scope). |
| Python worker | `services/ai/hexta_ai/durable.py` `work` | Claims queued runs from its own table, sleeping 0.2 s when idle; `store.finish` writes the terminal state. |
| Go gRPC server | none | The API side is only an `AIService` client today. |

## 3. Task breakdown

### 3.1 Contracts (cross-service, source first)

1. `packages/shared/events/ai/run_requested.go` (+ test): event `ai.RunRequested`, topic `hexta.ai.requested.v1`,
   flat payload + `events.Meta`, fields `proposal_id`, `turn_id`, `thread_id`; key `tenant_id:turn_id`. Register in
   `events/catalog`. No message text or history on the wire.
2. `proto/hexta/ai/v1/callback.proto`: new service `AIRunCallbackService { rpc NotifyRunCompleted(RunCompletedRequest)
   returns (RunCompletedResponse); }`, request = `tenant_id`, `run_id`, `status`. Go serves it, Python calls it.
   Regenerate Go and Python bindings with the documented generator only.

### 3.2 Go API (messaging-command)

3. `enqueueBotRouting`: insert the `RunRequested` outbox row in the same transaction as the routing job
   (`model.DomainEventAIRunRequested`).
4. Kafka consumer in messaging-command (group `hexta-api-ai-dispatch-v1`, reusing the ingress `consumeTopic` pattern):
   dedupe by `event_id`, then call the router for that single proposal. The offset commits after `StartRun` is
   accepted (or the job is decided), never after the model finishes.
5. `ReplyRouterService`: add `RouteOne(ref)`; replace the 2 s poll with a deadline. After `StartRun`, set
   `available_at = now + 90 s` (beyond Python's 65 s budget). The attempt counter becomes a deadline check;
   `CancelRun` and the `ai_timeout` handoff stay.
6. gRPC server `AIRunCallbackService` in messaging-command (`internal/present/grpc/` or a bootstrap module, per the
   layer rules): bearer-token auth with constant-time compare, ID validation, lookup of the proposal by
   `(tenant_id, run_id)` (run ID = proposal ID), then route that one job. Unknown or already-decided runs return OK
   with no effect. The handler never trusts `status` for decisions.
7. Fallback loop: `RouteDue` interval from 1 s to 30 s (config). This covers lost events/callbacks, Kafka-disabled
   environments and deadlines.
8. Config: `messaging.callback_grpc_addr` (listen address) and `ai.callback_token` (≥ 24 chars, separate from
   `ai.internal_token` so each direction has its own secret). Validate at startup; empty address = callback off.

### 3.3 Python AI service

9. After `store.finish` in `DurableAIService.process` (and the cancel path), call `NotifyRunCompleted` best-effort:
   short timeout, 3 retries with backoff, failures logged without payloads. No outbox; Go's sweep reconciles.
   Config: `AI_CALLBACK_ADDRESS`, `AI_CALLBACK_TOKEN`; unset = no callback.
10. Optional, same change: wake the claim loop on `StartRun` through an `asyncio.Event` and raise the idle sleep
    from 0.2 s to 5 s, removing Python's own tight polling (single-replica is fine; other replicas fall back to the
    5 s poll).

### 3.4 Infrastructure and docs

11. Compose (local, demo, prod): expose the messaging-command gRPC port only on the internal network; pass both
    tokens and addresses; add the topic to Kafka provisioning if topics are pre-created.
12. Update `06-kafka-events.md`: mark `hexta.ai.requested.v1` IMPLEMENTED, replace the `hexta.ai.results.v1` row and
    the "Python needs its own outbox" line with the callback decision. Record a session in EPIC-002.

## 4. Risks and edge cases

- **Callback lost** (Go down, network): job waits until the 30 s sweep or the 90 s deadline. Accepted latency.
- **Duplicate callback / duplicate Kafka event**: routing is already idempotent through the proposal status and
  version check; `StartRun` is idempotent on run ID.
- **Callback before Go committed `available_at`**: the handler routes by proposal ID regardless of `available_at`;
  `GetRun` returns the stored terminal run.
- **Forged callback**: needs the callback token, and even then it only triggers a `GetRun` read; it cannot inject a
  candidate.
- **Mixed versions**: old Python sends no callback, so Go falls back to the sweep (slower, still correct); new Python
  with old Go gets `UNIMPLEMENTED`, logged and ignored. Either deploy order is safe.
- **Kafka disabled** (`kafka.brokers` empty): no events, so the sweep alone routes. Correct but slower; document it.
- **Consumer holds a partition**: avoided because the consumer only waits for `StartRun` acceptance.

## 5. Definition of done

- Go unit tests: `RouteOne`, deadline/timeout handoff, callback handler (auth failure, bad IDs, unknown run,
  duplicate, stale basis), consumer dedupe.
- Integration test with Kafka + fake AI: message → event → `StartRun` → callback → proposal, with no `GetRun` polling
  before the callback.
- Python tests: callback sent on success, failure and cancel; failure to call back does not fail the run.
- Proto bindings regenerated and in parity; `make` lint/test targets for API, shared and AI pass.
- Fallback verified: with the callback disabled, jobs still finish via the sweep.
