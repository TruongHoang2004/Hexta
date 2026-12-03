# Agent-based conversation handling (AI as an agent)

Status: IMPLEMENTED (2026-12-03). The owner decided Q1–Q7 on 2026-12-03 (section 8); phases P0–P10 are implemented and
merged per the [EPIC-009 index](../epics/EPIC-009-agent-conversation/README.md) (evidence and deviations in each
phase session: drafts keep a proposal decision record, deployable names kept, legacy turn columns kept on purpose). The
"Problem" section below describes the pre-migration state.
Supersedes the direction of [the AI async callback plan](../plans/2026-12-03_ai-run-async-callback_plan.md).

## 1. Design summary

### Problem

- AI is wired into the conversation core. The reply router (`services/api/internal/core/service/reply_router_service.go`)
  reads and writes turns, messages and proposals directly, owns handoff, cancels bot sends and polls the AI service.
- The bot is not the entry point. `newTurnHandling` decides from the tenant reply mode whether the bot sees a turn at
  all; with `off` the bot is bypassed.
- Humans and the bot use different commands, states and authorization paths (`Control=system/sales`, `NeedsHuman`,
  proposals vs replies), so every bot feature needs conversation-core changes.
- Every Go process mixes HTTP endpoints and background workers, and the AI path relies on DB polling
  (router 1 s, `GetRun` 2 s).

### Vision (owner direction 2026-12-03)

The AI replies exactly as a person would; only the actor changes. The conversation system knows **agents**, not AI.
A human agent and a bot agent are assigned conversations, receive the same events, call the same actions and pass the
same authorization and freshness checks. A bot is a program that connects through the agent interface. Removing every
bot leaves a fully working human inbox; adding a new kind of bot requires no conversation-core change.

### Design decisions (proposed)

| ID | Decision |
| --- | --- |
| A1 | `Agent` (`human` or `bot`) is the only actor type that handles conversations. |
| A2 | Every inbound message is routed through an `Inbox` routing rule to an agent or a team queue. A bot-first inbox gives every new turn to its bot first. |
| A3 | One action set for all agents: `send_message`, `transfer`, `resolve`, `add_note`, `set_tag`. |
| A4 | "Bot only suggests" becomes a per-agent `review_policy`; the outcome is a draft awaiting approval. The same mechanism serves trainee humans. |
| A5 | Every write action carries `expected_turn_version`; Conversation rejects stale actions for all agents (generalises `control_generation`). |
| A6 | Bots run in a separate Bot Runtime worker that consumes agent events from Kafka and calls agent actions. Conversation never calls AI. |
| A7 | AI (Python) stays an untrusted generator called only by the Bot Runtime's AI brain. |
| A8 | Each deployable is either HTTP-only or worker-only. |

## 2. Domain model

| Concept | Definition | Replaces |
| --- | --- | --- |
| Agent | Tenant-scoped actor: `type human\|bot`, `status active\|disabled`, `availability`, `review_policy none\|required`, team memberships. Human agents link to a tenant member; bot agents link to a bot definition. | sale member as handler, "system" control |
| Team | Named group of agents with a queue. | implicit staff queue |
| Inbox | One or more channel connections plus a routing rule: `first_agent_id` (optional bot) and `fallback_team_id`. | tenant-wide reply mode |
| Assignment | Turn field `assignee_agent_id` (nullable = in team queue) and `team_id`. | `Control`, `AssigneeID`, `NeedsHuman`, `BOT_ACTIVE`/`WAITING_STAFF`/`STAFF_ACTIVE` |
| Agent action | Command an agent issues against its assigned turn. | sale commands + bot-specific writes |
| Draft | A message from an agent with `review_policy=required`, waiting for approve/reject by an agent holding the review permission. | proposal `pending` / sent / discarded |
| Agent event | Notification to the current assignee (and watchers). | routing job rows |
| Bot definition | Bot agent configuration: `brain` (`script`, `ai`, later `webhook`), script set, knowledge set, AI settings. | reply settings + global scripts/knowledge |

Handling state reported to clients is derived: `QUEUED` (no assignee), `ASSIGNED_BOT`, `ASSIGNED_HUMAN`, `CLOSED`.

## 3. Architecture and data flow

### Components

| Component | Deployables | Owns | Knows about AI |
| --- | --- | --- | --- |
| Conversation (Go) | `conversation-http`, `conversation-worker` | threads, turns, messages, agents, teams, inboxes, assignment, drafts, outbound intents, 24 h expiry | No |
| Bot Runtime (Go) | `bot-worker` | bot definitions, scripts, knowledge sync, bot run state | Through its AI brain only |
| AI Runtime (Python) | `ai` (gRPC), `ai-worker` | runs, embeddings, graph | — |
| Channel (connector) | `channel-http`, `channel-worker` | connections, provider tokens, webhooks, provider sends | No |
| Identity, Commerce, Work Management | stay in the API gateway (`gateway-http`) for now | unchanged | No |

Topology whiteboard (private claude.ai artifact, 2026-12-03):
https://claude.ai/artifact/791jK79RgnYRa74v9vHqGq

### Flow

```mermaid
sequenceDiagram
    participant P as Facebook/Telegram
    participant CH as Channel
    participant K as Kafka
    participant CV as Conversation
    participant UI as Human agent UI
    participant BR as Bot Runtime
    participant AI as AI Runtime

    P->>CH: webhook
    CH->>K: hexta.ingress.received.v1
    K->>CV: consume: store message, apply inbox routing
    CV->>K: hexta.agent.events.v1 (message.created / conversation.assigned)
    alt assignee is a bot
        K->>BR: consume events for bot agents
        BR->>BR: script brain match
        BR->>AI: generate (only if the AI brain is needed)
        AI-->>BR: untrusted candidate
        BR->>CV: send_message / transfer (expected_turn_version)
    else assignee is a human
        K->>UI: realtime push
        UI->>CV: send_message / transfer (expected_turn_version)
    end
    CV->>CV: same checks: assignee, version, permission, review_policy
    CV->>K: hexta.outbound.intent.v1 (or draft created)
    K->>CH: send to provider
    CH->>K: hexta.outbound.result.v1
    K->>CV: update delivery state
```

Sync vs async:

- Async (Kafka, via outbox): ingress, agent events, outbound intents/results.
- Sync: UI → Conversation HTTP; Bot Runtime → Conversation agent actions (transport is open question Q2);
  Bot Runtime → AI gRPC.
- No component polls another for progress. Each worker keeps only a sparse sweep for its own due work
  (24 h expiry, bot run deadline).

## 4. Data model (TARGET draft, `migrations/schema/api.sql`, Atlas only)

Exact columns and indexes are settled in the implementation design of each phase.

| Table | Change |
| --- | --- |
| `agents` | new: `id`, `tenant_id`, `type`, `member_id` (human), `bot_id` (bot), `status`, `review_policy`, timestamps; unique `(tenant_id, member_id)` and `(tenant_id, bot_id)` |
| `teams`, `team_agents` | new |
| `inboxes`, `inbox_connections` | new: routing rule `first_agent_id`, `fallback_team_id` |
| `messaging_turns` | add `assignee_agent_id`, `team_id`, `inbox_id`; `version` becomes the freshness token; later drop `control`, `needs_human`, `assignee_id`, `control_generation` |
| `messaging_messages` | add `author_agent_id`, `draft_state` (`none\|pending\|approved\|rejected`) |
| `bots` | new: `id`, `tenant_id`, `brain`, settings; scripts and knowledge gain an optional `bot_id` scope |
| `reply_settings`, `reply_proposals` | migrated to inbox rules and drafts, then removed |
| `agent_events` consumer dedup | in the Bot Runtime schema |

## 5. Contracts (TARGET draft)

### Agent actions (Conversation)

One contract for UI and bots, authorized by the calling agent:

| Action | Input | Rule |
| --- | --- | --- |
| `send_message` | `turn_id`, `expected_turn_version`, `text`, `client_message_id`, optional `cited_source_ids` | caller is assignee; turn open; channel active; draft when `review_policy=required` |
| `transfer` | `turn_id`, `expected_turn_version`, `to_agent_id` or `to_team_id`, `note` | caller is assignee, or holds the assign permission |
| `resolve` | `turn_id`, `expected_turn_version`, `outcome` | caller is assignee |
| `approve_draft` / `reject_draft` | `message_id`, `expected_turn_version`, optional edited text | review permission |
| `add_note`, `set_tag` | `turn_id`, payload | caller is assignee or watcher |

### Kafka

| Topic | Producer → consumer | Key | Payload (IDs and revisions only) |
| --- | --- | --- | --- |
| `hexta.agent.events.v1` (new) | Conversation outbox → Bot Runtime, realtime gateway | `tenant_id:turn_id` | `event_type` (`message.created`, `conversation.assigned`, `conversation.transferred`, `draft.rejected`), `turn_id`, `turn_version`, `assignee_agent_id`, `message_id` |
| `hexta.ingress.received.v1`, `hexta.outbound.intent.v1`, `hexta.outbound.result.v1`, `hexta.messaging.conversations.v1` | unchanged | | |
| `hexta.connector.health.v1` | proposed removal: `auth_expired` derived from `hexta.outbound.result.v1` (needs `connection_version`) | | |
| `hexta.ai.requested.v1` (TARGET in 06-kafka-events) | dropped: replaced by agent events | | |

The Bot Runtime reads message text and history through a Conversation read for the assigned turn; events never carry
text.

### gRPC

- `AIService` (`proto/hexta/ai/v1`): unchanged at first; only the Bot Runtime calls it.
- Conversation agent-action gRPC service: only if Q2 chooses gRPC.

## 6. Security and consistency

- A bot agent authenticates with its own service credential, scoped to one tenant and one agent; it has no permission
  a human agent with the same role would not have.
- Conversation is the single authority for sending: every action rechecks assignee, `expected_turn_version`,
  channel state and permission in one transaction. This is the current "Go owns business authorization and
  sending" rule restated for agents; `AGENTS.md` wording needs an owner decision (Q3).
- AI output stays untrusted: the AI brain can only propose text to its own bot; the bot's `review_policy` and
  Conversation's checks decide what reaches the customer. AI-written answers keep `review_policy=required` until the
  owner changes that policy.
- Stale work is harmless: a bot finishing after a human took over gets a version conflict and drops its result.
- Tenant isolation: agent events and actions carry `tenant_id`; credentials are tenant-scoped.
- Idempotency: `client_message_id` on `send_message`; consumer dedup by `event_id`.

## 7. Migration phases (proposal)

Detailed plan: [agent-based conversation migration](../plans/2026-12-03_agent-based-conversation-migration_plan.md)
(P0–P10). The summary below is kept for orientation.

1. **Agents and inboxes, humans only:** add agents, teams and inboxes; map current members and the tenant reply mode;
   derive handling state from assignment. No behavior change for users.
2. **Unified agent actions:** route sale replies, assign, handoff and resolve through the action contract with
   `expected_turn_version`.
3. **Bot Runtime:** a bot agent per tenant with the `script` and `ai` brains; consume `hexta.agent.events.v1`; drafts
   replace proposals. Remove the reply router, `reply_proposals` and `GetRun` polling.
4. **Split deployables:** separate the HTTP and worker processes per component.
5. **Cleanup:** drop legacy turn columns, the `hexta.connector.health.v1` topic and the `hexta.ai.requested.v1` /
   `hexta.ai.results.v1` TARGET rows in 06-kafka-events.

## 8. Owner decisions (2026-12-03, answers to the former open questions)

| ID | Question | DECIDED |
| --- | --- | --- |
| Q1 | Deliver in phases or as one change? | Phases (section 7, migration plan P0–P10). |
| Q2 | Bot Runtime → Conversation transport | The same HTTP action contract the UI uses, with a bot credential scoped to one tenant and bot (also allows external webhook bots later). No internal gRPC write path. |
| Q3 | Restate the authorization boundary | Yes: "Conversation authorizes every agent action; bots have no special authority" (`AGENTS.md`, `rules/api-service/authorization.md` SEC-007, 06-kafka-events). |
| Q4 | Bot cardinality | Many bots per tenant. The owner chooses which bot replies on which channel: each inbox (a set of channel connections) names its bot as `first_agent_id`. The tenant "default bot" becomes only the bot of the default inbox and of migrated data. |
| Q5 | Inbox without a bot | Messages go straight to the inbox's fallback team queue; no bot in the path. |
| Q6 | AI calls from the Bot Runtime | Keep Python durable runs: `StartRun` plus a completion callback (no `GetRun` polling). |
| Q7 | Turn inactivity window | A per-inbox setting (default 24 h), no longer a single Conversation constant. |
