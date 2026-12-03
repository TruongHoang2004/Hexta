# Migration plan: agent-based conversation handling

Status: PROPOSAL (2026-12-03). Target design: [agent-based conversation](../designs/2026-12-03_agent-based-conversation_design.md)
(itself a PROPOSAL). Nothing here is DECIDED or IMPLEMENTED. Topology board: https://claude.ai/artifact/791jK79RgnYRa74v9vHqGq

## 1. Goal

Move from the current model (turn `control` system/sales + `needs_human` + reply router + proposals, AI wired into the
conversation core) to the agent model (human and bot agents, inbox routing, one agent-action contract, drafts with
review policy, Bot Runtime as a separate worker, HTTP-only and worker-only deployables), **without a big-bang
cutover and without a period where customers get no reply or a wrong reply**.

Strategy: strangler pattern. Every phase is additive first, then switches reads, then removes the old path. Each
phase is releasable on its own, keeps production behavior equivalent unless the phase says otherwise, and has an
exit check and a rollback.

## 2. Current state touched by the migration

| Area | Current artifacts |
| --- | --- |
| Schema (`migrations/schema/api.sql`) | `messaging_turns` (`control`, `assignee_id`, `needs_human`, `needs_human_reason`, `control_generation`, `context_revision`, `review_pending`, `last_handler_id`), `messaging_messages` (`actor_id`, `direction`), `tenant_reply_settings`, `messaging_reply_proposals`, `scripts`, `script_versions`, `knowledge_documents`, `knowledge_sync_jobs`, `messaging_connections`, `tenant_members` |
| Go services | `ingress_service`, `messaging_command_service`, `messaging_proposal_commands`, `messaging_session_commands`, `reply_router_service`, `reply_turn_helpers` (`newTurnHandling`, `botIntake`, `botHandoff`, `enqueueBotRouting`), `reply_settings_service`, `turn_expiry_service`, `knowledge_sync_service`, `delivery_service` |
| HTTP (messaging-command) | `/turns/:id/{claim,assign,handoff,return-to-bot,resolve,messages,send-simulation,close,outcome,regenerate-proposal}`, `/turns/:id/proposals/:proposalID/{send,discard}`, `/simulator/messages`; reads `/conversations*`; `/settings/reply-mode` |
| Web (`apps/web/modules/conversations`) | inbox thread panel, `proposal-*` components, `use-proposal-actions`, `reply-mode/*`, `services/messaging.ts`, `services/reply-mode.ts` |
| Processes | `api` (HTTP + outbox relay), `messaging-command` (HTTP + expiry + reply router + knowledge sync), `ingress` (consumers), `connector` (HTTP + relays + consumer), `ai` (gRPC/HTTP + run worker) |
| Kafka | `hexta.ingress.received.v1`, `hexta.outbound.intent.v1`, `hexta.outbound.result.v1`, `hexta.messaging.conversations.v1`, `hexta.connector.health.v1`, `hexta.orders.events.v1` |

`orders.messaging_turn_id` links orders to turns; turns keep their IDs throughout, so this link is unaffected.

## 3. Phase overview

| Phase | Name | Size | Depends on | User-visible change |
| --- | --- | --- | --- | --- |
| P0 | Decisions and safety net | S | — | none |
| P1 | Quick wins: health topic, worker split | M | P0 | none |
| P2 | Agent, team, inbox foundation | M | P0 | none |
| P3 | Assignment dual-write | L | P2 | none |
| P4 | Inbox routing replaces reply mode | M | P3 | reply-mode screen becomes inbox settings (same options) |
| P5 | Unified agent actions (humans) | L | P3 | conflict message when acting on a stale turn |
| P6 | Drafts replace proposals | L | P5 | proposal card becomes draft card |
| P7 | `hexta.agent.events.v1` | M | P3 | optional realtime |
| P7b | Multiple bots and per-inbox settings | M | P4 | owner picks the bot and inactivity window per inbox |
| P8 | Bot Runtime (shadow → per-tenant cutover) | XL | P4, P5, P6, P7, P7b | none if equivalent; per-tenant switch |
| P9 | Decommission legacy path | M | P8 on all tenants | none |
| P10 | HTTP / worker deployable split | M | P1, P8 | none |

P1 can run in parallel with P2–P3. P7 can run in parallel with P5–P6.

## 4. Phases in detail

### P0 — Decisions and safety net

1. Owner answers to design Q1–Q7 (DECIDED 2026-12-03, design section 8):
   - Q1 phased;
   - Q2 bot calls the same HTTP action contract as the UI with a bot credential;
   - Q4 many bots per tenant; each inbox names the bot that replies on its channels (new phase P7b);
   - Q5 an inbox with no bot routes straight to its team queue;
   - Q6 Bot Runtime calls AI with `StartRun`, and Python calls back (no `GetRun` polling);
   - Q7 the turn inactivity window is a per-inbox setting, default 24 h (new phase P7b).
2. DECIDED 2026-12-03: "Go owns business authorization and sending" restated as "Conversation authorizes every agent
   action; bots have no special authority" in `AGENTS.md`, `rules/api-service/authorization.md` (SEC-007) and
   06-kafka-events.
3. Characterization tests that pin current behavior, to be kept green through P8:
   - new turn with mode `off` / `suggest` / `auto_send`;
   - bot handoff reasons and `control_generation` fencing of in-flight jobs;
   - auto_send gating (script answers and static clarifying questions only; AI text always reviewed);
   - claim/assign/return-to-bot races; 24 h expiry incl. `review_pending`;
   - proposal superseded by a new customer message.
4. Baseline metrics for comparison: inbound-to-proposal latency, handoff rate by reason, auto-sent count, proposal
   outcomes. Store them in JSON eval-style reports (no tracing service; see owner decision 2026-12-03).
5. Open an epic (`EPIC-0xx-agent-conversation`) with this plan linked; one session record per phase.

Exit: decisions recorded; characterization suite passes on `main`.

### P1 — Quick wins (independent of the agent model)

1. **Fold `hexta.connector.health.v1` into `hexta.outbound.result.v1`:**
   - add `connection_version` to `delivery.SendCompleted` (additive);
   - `DeliveryService.ConsumeResult` marks `auth_expired` when `error_category=auth_expired`, fenced by version;
   - deploy API first; then the connector stops publishing health; then remove the consumer, the event file, the
     catalog entry and the topic provisioning.
2. **Move workers out of HTTP processes:**
   - move the outbox relay from `api` (`BuildOutbox`) into the `ingress` process, which becomes
     `conversation-worker`;
   - move turn expiry and knowledge sync from `messaging-command` into `conversation-worker`;
   - the reply router stays in messaging-command until P8.
   Compose: rename the service, keep the image, adjust `depends_on`.

Exit: no behavior change; `api` has no background loop; health topic gone.
Rollback: re-enable the old wiring (the code paths stay until removed in a later change).

### P2 — Agent, team and inbox foundation (additive schema)

1. Atlas migration (additive only):
   - `agents` (`id`, `tenant_id`, `type`, `member_id`, `bot_id`, `status`, `review_policy`, timestamps);
   - `teams`, `team_agents`;
   - `inboxes` (`first_agent_id`, `fallback_team_id`), `inbox_connections`;
   - `bots` (`id`, `tenant_id`, `brain`, settings).
2. Backfill in the migration (data migration through Atlas, never by hand):
   - one human agent per active tenant member;
   - one "Sales" team per tenant containing those agents;
   - one bot agent per tenant (`review_policy` from the current reply mode: `suggest` → required, `auto_send` → the
     current auto-send gate, `off` → bot disabled);
   - one inbox per tenant holding all its connections, `first_agent_id` = the bot when the mode is not `off`.
3. Keep agents in sync in the write path: member join/leave/role change (`tenant_service`,
   `tenant_onboarding_service`) creates or disables the agent in the same transaction; a channel connect adds the
   connection to the tenant's default inbox.
4. Read-only HTTP: `GET /agents`, `GET /teams`, `GET /inboxes` (owner and members), DTO + Swagger + SDK.

Exit: every tenant has consistent agents/team/inbox; a DB consistency test proves it.
Rollback: tables are unused by behavior; leave them.

### P3 — Assignment dual-write

1. Add `messaging_turns.assignee_agent_id`, `team_id`, `inbox_id` (nullable, additive).
2. Centralise every write of `control`, `assignee_id`, `needs_human`: new turn, claim, assign, handoff,
   return-to-bot, bot handoff, resolve/close, expiry, owner unassignment. One helper maps the old fields to the new
   ones and writes both in the same transaction:
   - `system` + no assignee + not `needs_human` → assignee = tenant bot agent;
   - `sales` + no assignee → assignee null, team = Sales;
   - `sales` + assignee → assignee = that member's agent.
3. Backfill open turns; closed turns get `assignee_agent_id` from `last_handler_id` when present.
4. Consistency checker: a test plus an operator query that compares derived old and new states; run it on demo and
   prod snapshots.
5. Reads still use the old fields.

Exit: zero mismatches on prod for a release cycle. Rollback: stop writing new fields (they are ignored).

### P4 — Inbox routing replaces tenant reply mode

1. Replace `newTurnHandling` with inbox routing: a new turn goes to `inbox.first_agent_id` (the bot) when it is set
   and active, else to `fallback_team_id`. The dual-write helper still sets the old fields.
2. `botIntake` (bot off while handling) becomes "routing rule changed": transfer to the fallback team, reason
   `bot_off`.
3. `PUT /settings/reply-mode` becomes a facade that updates the default inbox and the bot agent's
   `status`/`review_policy`; the response shape stays the same. Add `PUT /inboxes/:id` for the new settings screen.
4. Web: `reply-mode/*` reads the inbox settings; same three options, worded per inbox.

Exit: characterization tests for the three modes still pass. Rollback: switch the facade back.

### P5 — Unified agent actions (human agents first)

1. Action endpoints on conversation-http:
   - `POST /turns/:id/actions/send`, `/transfer`, `/resolve`, `/note`;
   - every request carries `expected_turn_version` and `client_message_id` where relevant;
   - 409 `turn_version_conflict` returns the current turn summary.
2. Authorization in one place: the caller's agent must be the assignee, or hold assign/review permission for
   transfer; same transaction as the write; thread lock order unchanged.
3. Map old endpoints onto actions: claim = transfer to self; assign = transfer to agent; handoff = transfer to team;
   return-to-bot = transfer to the bot agent; resolve and close unchanged in meaning. Old routes become thin wrappers
   that read the current version themselves, so old clients keep working.
4. `turn.version` becomes the freshness token for human actions; `control_generation` keeps fencing bot work until
   P8.
5. Web and SDK: switch to the action endpoints; handle 409 with a refresh and a toast.

Exit: web uses only action endpoints; wrappers are unused in logs for a release. Rollback: web flag back to the old
endpoints.

### P6 — Drafts replace proposals

1. `messaging_messages`: add `author_agent_id`, `draft_state` (`none|pending|approved|rejected`), `cited_source_ids`;
   backfill `author_agent_id` from `actor_id`.
2. `send` action with `review_policy=required` creates a `pending` draft instead of an outbound intent. Add
   `POST /drafts/:id/approve` (optional edited text, `expected_turn_version`) and `POST /drafts/:id/reject`.
3. The current reply router writes drafts instead of `messaging_reply_proposals` rows for new work:
   - `review_pending` is derived from "turn has a pending draft";
   - superseding: a new customer message rejects the pending bot draft (reason `superseded`), as today.
4. Regenerate becomes the action `ask_bot` (`POST /turns/:id/actions/ask-bot`), which re-queues routing.
5. Web: `proposal-*` components become draft components (same UX: send as-is, edit, discard, citations, stale).
6. Migrate open pending proposals to drafts once; keep `messaging_reply_proposals` read-only for history.

Exit: no new proposal rows; all review flows on drafts. Rollback: router flag writes proposals again.

### P7 — Agent events

1. Contract `packages/shared/events/agent/` with `AgentEvent`, topic `hexta.agent.events.v1`, key `tenant_id:turn_id`,
   IDs and versions only. Register it in the catalog.
2. Conversation writes events through the outbox on: message created (inbound, outbound, draft), turn assigned,
   transferred, resolved, draft approved/rejected.
3. Optional push-gateway (SSE) for the web inbox; until then the web keeps polling.

Exit: events flow on prod; a consumer lag metric exists. Rollback: nothing consumes them yet.

### P7b — Multiple bots and per-inbox settings (owner decisions Q4, Q7)

1. Bots: drop the one-default-bot assumption from write paths. The turn assignment dual write and the reply
   router resolve the bot as the thread inbox's `first_agent_id` (today `defaultBotAgentSQL`); `bots.is_default`
   stays only to seed the default inbox and the P2/P3 backfills.
2. Owner API and Settings screen: create/rename/disable bots (brain `script` or `ai`, review policy on its agent);
   assign a bot (or none) per inbox; move channel connections between inboxes. An inbox's bot must be an active bot
   agent of the same tenant.
3. Per-inbox inactivity window: `inboxes.turn_inactivity_minutes` (default 1440, bounded); expiry candidates and the
   reopen rule read the window of the turn's inbox instead of `types.TurnInactivityWindow`.
4. Scripts and knowledge stay tenant-wide in P7b; the optional `bot_id` scope (design section 4) waits for P8.

Exit: two bots in one tenant answer on different channels in tests; expiry follows each inbox's window; the
characterization suite stays green with the default inbox at 24 h. Rollback: one bot on the default inbox behaves
exactly as before.

### P8 — Bot Runtime (shadow, then per-tenant cutover)

1. New command `bot-worker` (in `services/api` first, as `cmd/bot-worker`; a separate module later if wanted):
   - Kafka consumer of `hexta.agent.events.v1`, filtered to turns whose assignee is a bot agent;
   - dedupe by `event_id`;
   - bot credential scoped to one tenant and bot agent; it calls the HTTP action contract (Q2), never a private
     write path.
2. Brains: move `MatchScript` into the script brain; the AI brain calls `StartRun`. Python gets
   `NotifyRunCompleted` (gRPC callback to bot-worker, Q6) plus a sparse deadline sweep; no `GetRun` polling.
3. Bot actions use only the P5 contract: `send` (draft or direct per `review_policy`), `transfer` (handoff with
   reason), `note`. Stale results get 409 and are dropped.
4. Ownership moves: scripts, script permissions, knowledge documents and knowledge sync move under the Bot
   component (code package first; schema later, P9).
5. **Shadow mode:** for tenants not yet switched, bot-worker computes its decision and records it without acting.
   A comparison report (router decision vs bot-worker decision: route, handoff reason, text equality for scripts)
   must reach an agreed match rate.
6. **Cutover per tenant:** a flag (`tenants.bot_runtime = v2`). The old reply router skips v2 tenants;
   `enqueueBotRouting` stops creating jobs for them. Order: demo tenant, internal tenants, then all.

Delivery split (owner, 2026-12-03): P8a bot credential (internal short-lived signed token scoped to one tenant and
bot agent, minted by the bot runtime) and the bot send/transfer actions applying the router's decision rules; P8b
Python→Go `NotifyRunCompleted` callback; P8c `cmd/bot-worker` in shadow mode with a comparison report; P8d per-tenant
cutover flag.

Exit: all tenants on v2 for a release cycle, handoff and latency metrics no worse than the P0 baseline.
Rollback: flip the tenant flag back (the old router still exists).

### P9 — Decommission the legacy path

Each step is a separate release.

1. Remove the reply router, `enqueueBotRouting`, routing job rows and `GetRun` polling code.
2. Drop old command routes once logs show no callers; remove the reply-mode facade once the web uses inboxes.
3. Schema contraction (Atlas):
   - drop `messaging_turns.control`, `needs_human`, `needs_human_reason` (now a transfer note/reason column),
     `control_generation`, `review_pending`, `assignee_id`;
   - drop `tenant_reply_settings`;
   - archive then drop `messaging_reply_proposals`.
4. Docs: `06-kafka-events` (remove the `hexta.ai.requested.v1` / `hexta.ai.results.v1` TARGET rows, add
   `agent.events`), `03-database`, `04-http-api`, `05-grpc-ai`, `07-workflows`, the ERD, and mark the design
   IMPLEMENTED with evidence.

### P10 — Deployable split

1. `messaging-command` → `conversation-http` (no loops left after P1/P8); `api` → `gateway-http`;
   `ingress` → `conversation-worker`.
2. Connector → `channel-http` (webhooks, `/internal/*`) and `channel-worker` (relays, intent consumer): two commands
   in `services/connector/cmd`.
3. AI → `ai` (gRPC/HTTP) and `ai-worker` (run worker) with a start flag.
4. Compose, Caddy, health checks and memory limits; measure VPS memory before and after (expect +3 containers).

Exit: every container is HTTP-only or worker-only (push-gateway excepted).

## 5. Cross-cutting rules

- **Schema:** Atlas only; additive (expand) and contraction (contract) migrations are in different releases;
  backfills live in migrations; never hand-edit generated files.
- **Contracts:** new Kafka events in `packages/shared/events` with tests; proto changes regenerate Go and Python
  bindings with the documented generator; HTTP changes update DTOs, Swagger, SDK and web together.
- **Concurrency:** keep the current thread lock order (delivery consumer before turn row); every action checks
  version in the same transaction.
- **Safety invariants that must never regress:** AI-written text is never auto-sent without review; a bot never acts
  on a turn a human holds; tenant isolation on every event and credential.
- **Verification per phase:** API checks per `rules/api-service/08-verification.md` (fmt, vet, race tests, isolated
  Atlas DBs), Python tests for P8, web type-check and tests for P4–P6. Unavailable integration checks are reported
  NOT_RUN.
- **Deploy order:** consumers before producers for new fields; producers stop before consumers are removed.
- **Memory:** one session per phase in the epic; update the design's status as phases land.

## 6. Risks

| Risk | Mitigation |
| --- | --- |
| Dual-write drift in P3–P8 | single helper, consistency checker in CI and on prod snapshots |
| Bot replies twice or never during cutover | per-tenant flag checked by both router and bot-worker in the same transaction that claims the work |
| Stale bot reply after a human takes over | `expected_turn_version` on every action; bot drops 409 results |
| Auto-send safety regresses | P0 characterization tests and P8 shadow comparison before any tenant switches |
| Long migration leaves two models for months | each phase removes or freezes something; P9 has explicit removal steps |
| VPS memory with more containers | measure in P1 and P10; keep combined processes until resources allow |
| Web churn | old endpoints stay as wrappers until the web has moved |

## 7. Definition of done (whole migration)

- All tenants run on agents, inboxes, drafts and Bot Runtime; legacy tables, routes and the reply router are
  removed.
- Conversation code has no import of the AI client; bot-worker is the only AI caller besides the consult endpoint.
- Every deployable is HTTP-only or worker-only (push-gateway excepted).
- Characterization behaviors hold, re-expressed as agent tests; metrics are no worse than the P0 baseline.
- Design and system-design modules are updated and marked IMPLEMENTED with evidence; merge to `main` is verified for
  each phase.
