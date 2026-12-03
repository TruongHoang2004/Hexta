---
epic: EPIC-009
session: 2026-12-03_p7-agent-events
status: merged
completed: true
date: 2026-12-03
---

# P7: agent events (`hexta.agent.events.v1`)

## Scope

Phase P7 of the [agent-based conversation migration plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md)
(design: [agent-based conversation](../../../designs/2026-12-03_agent-based-conversation_design.md), Kafka table). The
change adds the contract and emits it through the API outbox. It is producer-only: nothing consumes the topic, and the
web keeps polling.

## Starting evidence

Branch `claude/p7-agent-events-03fb8a` from `main` at `d19f6de` (P0–P3 merged). P4 (#141) merged into `main` during
the work and was merged into the branch. To avoid conflicts with P4, no service file was edited.

## Outcome and decisions

IMPLEMENTED and merged (PR #142, merge commit `5eded70` on `main`, verified 2026-12-03):

- Contract `packages/shared/events/agent/agent_event.go`: `agent.AgentEvent`, outbox type `agent.event`
  (`model.DomainEventAgentEvent`), topic `hexta.agent.events.v1`, key `tenant_id:turn_id`.
  - Fields: `events.Meta`, `event_type` (`message.created`, `conversation.assigned`, `conversation.transferred`,
    `conversation.resolved`), `turn_id`, `thread_id`, `turn_version`, nullable `assignee_agent_id` / `team_id`, and
    `message_id` + `direction` on message events only.
  - IDs and versions only; no text, names or secrets.
  - Registered in the catalog; provisioned in `compose.demo.yml` and `compose.prod.yml`.
- Decision: the payload is **flat + Meta**, not enveloped. The envelope keys by `aggregate_id` (`varchar(36)`), which
  cannot hold `tenant_id:turn_id`, and it exists only for the two older topics.
- Emission (`services/api/internal/repository/agent_events.go`) is central in the messaging repository, the only writer
  of turns and messages. Events are queued in the transaction and written to `domain_events` by `flushEvents` before
  commit (`Within`, `WithinExpiry`, ingress `Apply`). Outside a transaction-scoped repository they are written at once.
  - `InsertMessage` → `message.created`. It carries the turn's version and assignment as committed by the transaction,
    because a send inserts the message before bumping the turn.
  - `SaveTurn` compares the `assignee_agent_id`/`team_id` before (`version = expected-1`) and after the write, then
    emits:
    - `conversation.assigned` when the turn had neither (new turns included);
    - `conversation.transferred` otherwise;
    - nothing when the assignment is unchanged.
  - `CloseTurn` → `conversation.resolved` only (decision: one event per close, with the post-close assignment).
- Covered paths, pinned by `TestAgentEventsOnEveryWritePath`:
  - simulator inbound: new turn and append;
  - router proposal, then discard (none);
  - staff commands: claim, assign, unassign, resolve (none), handoff and return-to-bot;
  - staff simulated reply;
  - manual close and expiry;
  - session outcome edit (none);
  - router handoff;
  - proposal send;
  - bot-off intake and a new queued turn;
  - channel ingress and channel send;
  - reply-mode change (none).

  Router `autoSend` is covered by construction (same `InsertMessage`). Draft approved/rejected events wait for P6.
- `06-kafka-events.md`: the topic row and an agent-events section were added. The `hexta.ai.requested.v1` /
  `hexta.ai.results.v1` TARGET rows were dropped because the design replaces them with agent events.

## Verification and evidence

- PASS: CI on #142.
- PASS: `gofmt`; `go vet ./...` (API, shared).
- PASS: `go test -race -count=1 ./...` (API and shared) against a disposable pgvector pg17 server with Atlas-migrated
  throwaway databases, re-run after merging P4. Includes:
  - `TestAgentEventsFollowTurnAndMessageWrites`;
  - `TestAgentEventsQueueAssignmentAndNonTransactionalWrites`;
  - `TestTurnAgentEventType`;
  - `TestAgentEventsOnEveryWritePath`;
  - `TestOutboxRelayPublishesAgentEventsFlatKeyedByTenantAndTurn`;
  - the catalog/compose provisioning tests;
  - all `TestCharacterization*` (unchanged).
- PASS: `docker compose config -q` (demo, prod, prod + external-infra) with placeholder required values.
- Flake (pre-existing, unrelated): `TestKnowledgeSyncQueueAgainstPostgres` failed in 2 of 5 full local race runs. Its
  host-clock `available_at` is compared with the DB `clock_timestamp()`.
- NOT_RUN: a live Kafka publish on demo/prod. The P7 exit (events flowing on prod plus a consumer lag metric) is open:
  there is no consumer yet.

Rollback: revert. Nothing reads the topic. Rows left unpublished retry and then fail in the outbox.

## Remaining work and handoff

- After deploy, confirm the `kafka-topics` job created `hexta.agent.events.v1` and that `agent.event` outbox rows reach
  `published`.
- Add the consumer lag metric with the first consumer (P8 Bot Runtime or a realtime gateway).
- P6 adds `draft.approved` / `draft.rejected`. `AgentEvent.Validate` rejects unknown types, so the producer may emit
  a new type only after every consumer runs the updated contract (or consumers skip unknown types).
- Follow-up: make `TestKnowledgeSyncQueueAgainstPostgres` clock-independent.
