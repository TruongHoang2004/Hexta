# Kafka event backbone

## Event contracts in code — 2026-11-22 (owner decision, IMPLEMENTED in PR #93)

Owner decisions: keep the existing topics and their wire formats; each topic carries exactly one event type; the work is naming and organizing the schemas in code. Contracts live in `packages/shared/events`, one Go file (plus test) per event in its domain package; `events/catalog` lists each event with its topic. Messages are text-only for now, so there is a single message event. A first revision of PR #93 renamed every topic; the owner rejected that and it was reverted.

| Topic (unchanged) | Event (file) | Wire | Producer → consumer | Key |
| --- | --- | --- | --- | --- |
| `hexta.ingress.received.v1` | `messaging.MessageReceived` (`messaging/message_received.go`) | flat + `Meta` | connector → API ingress | hash(tenant, connection, conversation) |
| `hexta.messaging.conversations.v1` | `messaging.ConversationChanged` | `events.Envelope` (`messaging.conversation.changed`) | API outbox → conversation read model | thread (aggregate) |
| `hexta.outbound.intent.v1` | `delivery.SendRequested` | flat + `Meta` | API outbox → connector | connection:recipient |
| `hexta.outbound.result.v1` | `delivery.SendCompleted` | flat + `Meta` | connector outbox → API delivery (also marks `auth_expired` connections) | intent |
| `hexta.orders.events.v1` | `order.OrderConfirmed` | `events.Envelope` (`order.confirmed`) | API outbox → (none yet) | order (aggregate) |
| `hexta.agent.events.v1` | `agent.AgentEvent` (`agent/agent_event.go`) | flat + `Meta` (outbox type `agent.event`) | API outbox (relayed by `ingress`) → `bot-worker` (group `hexta-bot-worker-v1`, EPIC-009 P8/P9b) | `tenant_id:turn_id` |

`hexta.connector.health.v1` (`connection.HealthChanged`) was retired on 2026-12-03 (EPIC-009 P1). It was only ever produced on the same failed send that already wrote an `auth_expired` result. `SendCompleted` gained an additive `connection_version` (the intent's connection version; omitted/0 on older events). The API delivery consumer marks the connection `auth_expired` in the result transaction, fenced by that version, whether or not the attempt was already recorded; for older events without it, it falls back to the API attempt's version when the result is first applied. The connector no longer writes health rows. Its relay finishes any leftover health row without publishing it. The topic is no longer provisioned, but an existing broker keeps it until an operator deletes it. The `connector.outbound_events` topic check constraint still allows the old name; that is harmless and can be tightened in a later migration.

## Agent events — 2026-12-03 (EPIC-009 P7, IMPLEMENTED in PR #142)

`hexta.agent.events.v1` reports what happened to a conversation turn in the [agent model](../2026-12-03_agent-based-conversation_design.md), with IDs and versions only (never message text, names, contact data or secrets): `event_type` is `message.created`, `conversation.assigned`, `conversation.transferred` or `conversation.resolved`; fields `turn_id`, `thread_id`, `turn_version`, nullable `assignee_agent_id` and `team_id` (the turn's agent-model assignment after the change), and `message_id` plus `direction` (`inbound`/`outbound`) for messages only. It is flat with `events.Meta` like the other new contracts: the envelope's key is its 36-character `aggregate_id`, which cannot hold the `tenant_id:turn_id` key, and the envelope is kept only for the two older topics.

The API messaging repository, the only writer of turns and messages, queues the events and writes them to the outbox before commit, in the transaction of the change: `InsertMessage` → `message.created` (with the turn's version and assignment as committed by that transaction); a `SaveTurn` that changes `assignee_agent_id`/`team_id` → `conversation.assigned` when the turn had neither (a new turn included), `conversation.transferred` otherwise; `CloseTurn` → `conversation.resolved` only. Writes that leave the assignment and lifecycle unchanged emit nothing. Draft approve/reject events wait for drafts (P6). The topic is producer-only: nothing consumes it yet and the web keeps polling.

The [agent-based conversation design](../2026-12-03_agent-based-conversation_design.md) replaces the `hexta.ai.requested.v1` / `hexta.ai.results.v1` TARGET rows (the Bot Runtime consumes agent events and calls AI itself), so they were removed from the use-case table below.

The API outbox relay resolves a row's event type through the catalog and publishes to that event's topic (enveloped or raw) through one multi-topic writer. Payload changes on the four flat topics: `events.Meta` (`event_id`, `correlation_id`, `tenant_id`, `occurred_at`) replaces `schema_version`/`issued_at`/`received_timestamp`; `MessageReceived` drops `event_type`/`attachments` for text plus optional `unsupported_media_kinds` (`direction=outbound` marks echoes). The envelope topics keep their exact main wire format.

`MessageReceived.sender_name` (2026-12-01, additive, optional, omitted when empty) carries the customer's provider display name for the inbox thread title: valid UTF-8, at most 100 runes, no control/format characters or surrounding whitespace; producers use `messaging.SanitizeSenderName`. Telegram fills it from `message.from` (first + last name, else `@username`); Facebook webhooks carry no name, so the connector inbound relay looks it up from Graph (`GET /{PSID}?fields=first_name,last_name,name` with the Page token, `name` preferred, live inbound only, 1.5 s timeout, in-memory per (Page, PSID) cache, global breaker after 5 consecutive slow/unavailable lookups for 2 min) just before publishing and publishes without it on any failure. API ingress names a new thread with it and renames an existing thread when a different non-empty name arrives; events without it keep the platform name. It is customer data and is never logged.

## Connector direction update — 2026-11-03

DECIDED: direct Facebook replaces Pancake; a separate machine-facing connector receives webhooks or fetches platform messages and normalizes them into Kafka, with abstraction before plugins. The owner REJECTED the first connector design. The [Omni Bridge-based redesign](../2026-11-03_connector-omni-bridge_design.md) is a discussion proposal, not approved implementation authority. Its base/plugin interfaces and direct Kafka ACK delivery choice require review; the rejected receipt/outbox architecture is not mandatory. Earlier Pancake diagrams are historical targets, not the selected integration. API retains business authority. No connector runtime is implemented or verified.

## Decision and scope

The owner requested Kafka because message/event traffic may become large. Adopt Kafka as the durable integration log and consumer fan-out backbone. PostgreSQL remains authoritative for conversations, ownership, scripts, AI runs, proposals/drafts and outbound authorization; a consumed event (including `hexta.agent.events.v1`) never authorizes anything: a bot reacting to it acts through the Conversation action contract, which authorizes every agent action (owner decision 2026-12-03). Kafka adoption is DECIDED; topic/operational details here are TARGET for implementation. The pre-connector baseline had no application producer/consumer. The 2026-11-03 local ingress slice now has both; measured production throughput remains OPEN. The current PostgreSQL run queue is a runnable foundation that can later consume Kafka-triggered work without changing the gRPC contract.

Kafka retains events for a configured window; it is not permanent business history or a substitute for database transactions. High traffic alone does not define partition count, retention or cluster size: measure ingress/sustained and burst rates, payload sizes, hot pages/tenants and acceptable processing lag first.

## Implemented ingress slice (2026-11-03)

Owner decision replaces Pancake with direct Facebook via the separate connector service. Durable acceptance is a connector PostgreSQL transaction containing receipt and normalized event outbox; Kafka ACK is never the public webhook durability boundary. Contract owner: `packages/shared/ingress/event.go`, handwritten JSON v1; producer: connector; consumer: API `cmd/ingress`; topic: `hexta.ingress.received.v1`. Partition key is SHA-256 of a JSON array `[tenant_id, connection_id, external_conversation_key]`. Provider source identity deduplicates webhook/poll overlap without invented revisions. No secrets/raw provider body/binary media are published.

Telegram (2026-11-16, [PR #71](https://github.com/TruongHoang2004/Hexta/pull/71) merged) reuses `hexta.ingress.received.v1`, `hexta.outbound.intent.v1`, `hexta.outbound.result.v1` and (until 2026-12-03) `hexta.connector.health.v1` with `platform = "telegram"` (account = bot ID, conversation/recipient = chat ID). Result categories add `bot_blocked` and `chat_not_found`; consumers treat unknown categories as generic failures. No new topics.

Relay uses RequireAll, synchronous publication, fenced leases and bounded retries. Producer idempotence is not claimed. API locks/rechecks its own binding and tenant, commits consumer dedup and received message together, then commits Kafka offset. Stale/disabled events have no business effect; malformed/untrusted events are safely quarantined. History/echo do not open active turns or schedule AI. Only text live ingress reaches the inbox today. Remaining rows/diagrams in this module are targets, including all AI/outbound topics; they are not claims of runtime integration. See [runbook](../../../services/connector/README.md) and [verification session](../../epics/EPIC-008-integrations-deployment/sessions/2026-11-03_connector-ingress.md).

## Data flow

```mermaid
flowchart LR
    P[Pancake or simulator] --> G[Go durable inbox]
    G --> O[Go DB transaction and outbox]
    O --> K[Kafka domain topics]
    K --> C[Consumer inbox and durable jobs]
    C --> R[Go AI dispatcher]
    R --> A[Python gRPC and durable runs]
    A --> AO[AI result outbox - planned]
    AO --> K
    C --> V[Go current-state acceptance gate]
    V --> S[Authorized outbound job]
    S --> PC[Pancake or send simulator]
    K --> UI[UI projections and analytics]
```

The dispatcher/consumer/outbox paths in this diagram are planned. The Python run store and local runtime are the currently implemented foundation.

## Use cases

| Use case / trigger | Proposed topic and partition key | Consumers and behavior |
| --- | --- | --- |
| Pancake webhook accepted | `hexta.ingress.received.v1`, key `tenant_id:connector_id:external_thread_id` | Ingestion normalizer deduplicates source IDs and creates/updates messages and turns. HTTP acknowledges only after a durable inbox/outbox transaction, even while Kafka is unavailable. Unsupported events go to quarantine. |
| New/edited/deleted customer or sale message | `hexta.conversation.events.v1`, key `tenant_id:thread_id` | Routing scheduler, UI notification projector, audit/analytics. Scheduler coalesces rapid customer messages by context revision; invalidates work for edits/deletes. Sale claim/ownership events use the same logical thread key, but Go DB checks remain the final arbiter. |
| Claim, assign, return-to-system, close/reopen turn, tenant mode change | conversation topic for thread changes; `hexta.configuration.events.v1` keyed by tenant for tenant config | Invalidate proposals/runs, update UI projections. Tenant configuration and thread topics have no cross-topic ordering guarantee; consumers read current DB policy. Sale takeover commits control_generation and invalidates pending dispatch in one transaction before event publication. |
| Script create/edit/activate/archive or product fact changes | `hexta.configuration.events.v1`, key `tenant_id` | Invalidate caches/eligible script versions and schedule selective reevaluation. Carry references/revisions, not entire catalogs or secrets. No event grants permission to use an archived script. |
| Proposal created/edited/approved/rejected | `hexta.proposal.events.v1`, key `tenant_id:turn_id` | UI/audit/analytics. Commands stay authenticated Go HTTP operations with expected_version. Text drafts are PostgreSQL versioned records, not Kafka-only mutable state. Coalesce typing changes; do not emit an event per keystroke. |
| Authorized outbound intent becomes dispatchable | `hexta.outbound.requested.v1`, key `tenant_id:connector_id:thread_id` | Dispatch service stores a durable attempt and checks the current DB gate immediately before dispatch. Apply per-connector/channel quotas. Sale takeover may race with event consumption; consuming a valid old intent is not sufficient authorization. |
| Outbound sent, failed or unknown; provider delivery/read receipt | `hexta.outbound.events.v1`, key `tenant_id:thread_id` | Message timeline, 24h inactivity scheduler, UI and reconciliation. Unknown timeout never means safe automatic retry. Confirmed successful send alone changes the relevant inactivity clock; replay does not reset it to processing time. |
| 24h expiry, human handoff timeout, delayed retry | Original domain topics after a DB scheduler reaches due_at | Use indexed DB due jobs or a purpose-built scheduler. Kafka is not a native per-record delayed queue. `needs_human` exemptions and revision checks apply when the job executes. |
| Order/workflow state changed (later, separate module) | `hexta.order.events.v1`, key `tenant_id:order_id` | Workflow/analytics consumers; keep separate from conversation control. A conversation closing never implicitly confirms or cancels an order. |
| Search/reporting/notifications and audit projections | Subscribe to the relevant domain topics with independent groups | Slow analytics does not block operational consumers. Rebuild projections from events plus DB snapshots; trace payloads and full transcripts remain access-controlled elsewhere. |

## End-to-end publish and consume contract

1. Webhook verifies the connector/source mechanism actually supported by Pancake, resolves tenant server-side, persists inbox + outbox in one Go DB transaction and acknowledges. Do not invent a signature scheme or trust a client-supplied tenant.
2. Outbox relay claims rows with leases and publishes with producer idempotence and `acks=all`. Record publication only after broker acknowledgement. A crash between publish and marking can duplicate the event.
3. Consumers insert `(consumer_name,event_id)` in an inbox/dedup table in the same transaction as their database mutation/job creation. Commit Kafka offsets only after that transaction. External AI/send calls are separate durable jobs outside the transaction.
4. Domain changes and their outbox event are atomic. Python needs its own outbox for AI results; Go owns the business outbox. Future CDC/Debezium can replace polling relays when measured volume justifies it.
5. A versioned envelope carries `event_id`, `event_type`, `schema_version`, `occurred_at` (UTC), `tenant_id`, `aggregate_type/id/version`, `correlation_id`, `causation_id`, trace context, source ID and a small typed payload. No API keys or model internal reasoning. Generated server IDs and schema validation are required.

Example:

```json
{
  "event_id": "uuid",
  "event_type": "conversation.message_received",
  "schema_version": 1,
  "occurred_at": "2026-10-18T12:00:00Z",
  "tenant_id": "tenant-1",
  "aggregate_type": "thread",
  "aggregate_id": "thread-42",
  "aggregate_version": 17,
  "correlation_id": "webhook-or-request-id",
  "causation_id": "source-event-id",
  "payload": {"message_id": "msg-7", "turn_id": "turn-3", "context_revision": 8, "control_generation": 2}
}
```

Use a schema registry with backward-compatible Protobuf/Avro evolution before multiple independently released consumers. Topic `.v2` only for incompatible semantic changes; reserve field numbers. The exact registry implementation is an operational choice still to measure.

## Ordering, partitioning and traffic control

Ordering exists only inside a partition, not between topics or multiple outbox publishers. Stable thread keys preserve per-thread distribution, but aggregate revisions and DB gates protect against delayed publication and concurrent producers. Detect gaps; refetch current state or reconcile rather than guessing. Timestamp ordering is insufficient. Increasing partition counts can remap keys and disrupt per-key ordering across old/new partitions; plan a drain/versioned migration.

Start with measured modest partition counts and separate consumer groups by function, not a topic per tenant. Kafka ACLs isolate services/topics; application-level tenant authorization is still mandatory. One hot thread cannot be split freely without losing its ordering; coalescing and per-tenant/provider quotas prevent a busy tenant from monopolizing AI tokens. Pause/backpressure operational consumers when downstream jobs exceed capacity. Keep payloads small with media/object references; do not put image binaries in Kafka.

Consumer rebalance must stop new assignments, finish/rollback DB work, then relinquish offsets. Set processing deadlines below polling limits. Long AI work is detached into durable jobs. Kafka exactly-once stream transactions do not make PostgreSQL, LLM billing or Pancake sends exactly once.

## Retry, quarantine and replay

Transient DB/network failures retry with bounded exponential backoff/jitter and a durable due_at job or explicit retry topics. Retry topics lose original partition ordering; use aggregate version fencing and document which consumers may tolerate this. Pause a partition or reconcile aggregates where strict causal order is required. Validation/unknown schema poison events go to restricted quarantine/DLQ with original event ID, safe error category, attempt count and operator disposition. DLQ topic per operational family is enough; do not mirror all data indefinitely.

Replay uses a separate consumer group and explicit dry-run/projection mode. Default replay cannot send customer messages, call paid models or re-enable expired proposals. For recovery of operational work, resolve current DB status/idempotency first and require an explicit bounded operation. Existing processed-event records prevent business effects on duplicate replay. Never change occurred_at to replay time.

## Storage, privacy and operations

Draft retention targets for estimation: ingress and operational domain events 7 days; quarantine 7 days; longer history from business DB/audit and controlled archives. These are proposals, not finalized privacy/retention decisions. Run/result/checkpoint/trace retention needs an explicit policy. Compact only current-state projection topics where tombstone and consumer semantics are defined; event history topics use delete retention. Kafka copies may retain PII after a DB delete until retention expires; minimize payloads and design deletion handling before live data.

Local demo can use one KRaft broker, persistent named volume and explicit `broker:9092` internal versus `localhost:...` host advertised listeners. No ZooKeeper. Do not inherit the existing compose's localhost-only advertised listener for container clients. A single VPS/broker is a failure domain, not HA. Production candidate: three brokers across failure domains, replication factor 3/min ISR 2 with authenticated encrypted transport, durable disks, ACLs, disk alerts and tested recovery. Version and capacity must be verified at implementation time; no promise this fits an unspecified VPS.

Measure ingress rates, consumer lag/age, outbox oldest unpublished age, retries/DLQ rate, duplicate/gap count, lease backlog, per-tenant AI concurrency, unknown sends, disk utilization/retention, under-replicated partitions and broker outages. Alert on age/SLO rather than lag count alone. Carry trace context Go -> Kafka -> Go dispatcher -> Python -> Go acceptance -> outbound attempt; Langfuse is tracing, not event authority.

## Implementation sequence and acceptance

1. Version envelope; add Go inbox/outbox and leased relay; add isolated local Kafka profile with dual listeners and smoke producer/consumer.
2. Ingest simulator -> normalized conversation events -> scheduler; test duplicate and out-of-order source events before live Pancake.
3. AI request consumer -> durable Go job -> current gRPC API; Python result outbox -> Go candidate acceptance. Keep database polling reconciliation.
4. Outbound intent/result consumers with takeover fence, quota and unknown-send reconciliation; no automatic live replay.
5. Add UI projections/analytics and later independent order events.

Required tests: broker outage after inbox commit; publish ack lost; consumer crash before/after DB commit; rebalance during claim; duplicate/reordered events; stale AI result after sale takeover; cancel during lease; hot-tenant throttling; poison schema; retry ordering; replay with no external effects; retention expiry followed by DB snapshot reconciliation; disk full and degraded ISR. Throughput and latency SLOs are agreed only after representative load tests.

References: [Kafka delivery semantics](https://kafka.apache.org/41/design/design/#message-delivery-semantics), [Kafka producer configuration](https://kafka.apache.org/41/configuration/producer-configs/), [Debezium outbox event router](https://debezium.io/documentation/reference/stable/transformations/outbox-event-router.html), [PostgreSQL locking](https://www.postgresql.org/docs/17/sql-select.html).

## Current consumers after the agent conversation migration — 2026-12-03 (EPIC-009 P0–P10, IMPLEMENTED)

| Topic | Producer | Consumer(s) |
| --- | --- | --- |
| `hexta.ingress.received.v1` | connector worker (inbound relay) | ingress (`hexta-api-ingress-v1`) |
| `hexta.outbound.intent.v1` | API outbox (relayed by ingress) | connector worker (`hexta-connector-outbound-v1`) |
| `hexta.outbound.result.v1` | connector worker (outbound relay; carries channel auth failures since P1) | ingress (`hexta-api-outbound-result-v1`) |
| `hexta.messaging.conversations.v1` | API outbox | ingress (`hexta-api-conversation-view-v1`) |
| `hexta.agent.events.v1` | API outbox | bot-worker (`hexta-bot-worker-v1`), the only bot runtime since P9b |
| `hexta.orders.events.v1` | API outbox | none yet |

AI run completion is not a topic: Python calls Go back over gRPC (`AIRunCallbackService.NotifyRunCompleted`, P8b), served
by messaging-command, which marks the bot worker's run due.

`hexta.bot.events.v1` (`bots.BotChanged`, bot_outbox → `services/conversation`, not deployed) since EPIC-013 R3: only AI
bots are announced; `Validate` refuses another brain or a team (both fields go in R7). The conversation projection
creates a new bot agent in the tenant's default team and retries the event while that team does not exist there.

## Thread, agent and session events — 2026-12-21 (EPIC-013 R4, IMPLEMENTED in PR, not merged)

Design section 6.2. Producers and consumers ship together; nothing stays compatible with the previous image.

- `hexta.agent.events.v1`: `conversation.assigned` now means a session opened and `conversation.resolved` that a
  session closed; `conversation.transferred` is retired (it fails validation and is skipped). `assignee_agent_id` is
  the thread's bot agent on a bot session's events, empty on a member session's; `team_id` is gone. A message that
  arrives while the thread waits belongs to no session and has no event. The bot worker drops an event whose thread,
  session or message no longer exists.
- `hexta.messaging.conversations.v1` (`messaging.ConversationChanged`): one snapshot per thread and transaction with
  `agent_id`, `state`, `thread_version`, waiting fields, `last_seq` and an optional `session` (absent for a thread that
  never had one) with its handler and, since the third R4 session, `opened_at`, `first_seq` and `last_seq`. Snapshots
  order by (thread version, session version, thread update time). A payload without `agent_id` and `state` (written
  before R4) is ignored, and a snapshot of a thread that does not exist inserts nothing.
- `hexta.bot.events.v1` (`bots.BotChanged`): `brain` and `team_id` removed; the conversation projection updates name,
  enabled and review policy of the bot's agent, never its team.
