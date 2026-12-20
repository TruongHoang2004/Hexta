# Hexta DDD Modularization, Service & Database Separation Plan

- **Date**: 2026-12-09
- **Status**: `TARGET` — in execution on `feat/ddd-separation` ([EPIC-011](../epics/EPIC-011-ddd-separation/README.md)); all work is local and unmerged. Phase 0 VERIFIED. Phase 1 IMPLEMENTED (local/demo). Phase 2: 2.1 (cross-BC FKs), 2.2 (outboxes) IMPLEMENTED; 2.3/2.4 PARTIAL (ports, depguard, schema test; module move done per extracted service). Phase 3 IMPLEMENTED locally (`services/publishing`, channel feed, split stack); production cutover NOT done. Phase 4 PARTIAL (`hexta_bot`, `bot.changed`, core tools API, tool service in `services/bot`). Phase 5 database layer only. Phase 6 partial (dead-code cleanup, architecture doc section 2.2a; Traefik in k3s and `ai_drafts` drop NOT done).
- **Decisions (2026-12-09)**: integration branch from `main`; scope through Phase 6; gateway = Traefik (k3s).
- **Author**: Architecture & Engineering Planning
- **Evidence Snapshot**:
  - `Hexta-publishing` branch `feat/publishing-p17` (`3aaac00`): `migrations/schema/api.sql` (69 tables), `connector.sql` (10 tables), `ai.sql` (4 tables), `media.sql` (3 tables) — **86 tables total**; `atlas.hcl`; `migrations/api/20261209100000_messaging_write_boundary.sql`; `infrastructure/compose.demo.yml`; `infrastructure/local/init.sql`.
  - `Hexta` branch `claude/remove-auto-send-gates` (`5405456`): `infrastructure/compose.prod.yml`; `bot-worker` -> `navigator` rename in progress.
- **Related Documents**:
  - [`AGENTS.md`](../../AGENTS.md)
  - [`agentic-memory/designs/2026-10-20_ddd-domain-map_design.md`](../designs/2026-10-20_ddd-domain-map_design.md)
  - [`agentic-memory/designs/2026-12-03_agent-based-conversation_design.md`](../designs/2026-12-03_agent-based-conversation_design.md)
  - [`agentic-memory/designs/2026-12-06_tenant-bot-customization_design.md`](../designs/2026-12-06_tenant-bot-customization_design.md)
  - [`agentic-memory/designs/2026-12-08_publishing-plugin-framework_design.md`](../designs/2026-12-08_publishing-plugin-framework_design.md)

---

## 1. Current Isolation Baseline (`IMPLEMENTED` vs `TARGET`)

While `connector` and `media` already run against physically isolated PostgreSQL databases on the shared PostgreSQL server, all five processes in `services/api` still share one database (`hexta` / `hexta_demo`) and one `public` schema, and `services/ai` uses schema-level isolation inside that same database.

| Component / Process | Current DB (`IMPLEMENTED`) | Current Schema & Role (`IMPLEMENTED`) | Target DB & Owner (`TARGET`) |
| --- | --- | --- | --- |
| `services/connector` | `hexta_connector` (isolated DB) | Schema `connector`, role `hexta_connector` (`REVOKE CONNECT FROM PUBLIC`) | Keep `hexta_connector` |
| `services/media` | `hexta_media` (isolated DB) | Schema `media`, role `hexta_media` (`REVOKE CONNECT FROM PUBLIC`) | Keep `hexta_media` |
| `services/ai` | `hexta` / `hexta_demo` (shared with API) | Schema `ai_runtime`, role `hexta_ai`, separate `atlas_ai_revisions` | Dedicated DB `hexta_ai` + `pgvector` |
| `services/api` (`api`, `messaging-command`, `ingress`, `bot-worker`/`navigator`, `publishing-worker`) | `hexta` / `hexta_demo` (shared DB) | Schema `public` (69 tables); `hexta_api_app` write-boundary revokes conversation table writes (`20261209100000`) | Split into `core-platform` (`hexta_core`), `conversation-service` (`hexta_conversation`), `bot-runtime-service` (`hexta_bot`), `publishing-service` (`hexta_publishing`) |

---

## 2. Strategic & Tactical DDD Model (`TARGET`)

### 2.1. Nine Bounded Contexts & Context Map

Hexta spans **9 Bounded Contexts**:
- **Core Subdomains**:
  1. **BC1 — Conversation Handling**: Omnichannel inbox, routing rules, turn concurrency gate, drafts/proposals, outbound intents, 24h expiry.
  2. **BC2 — Bot Automation & Knowledge**: Bots, versioned playbooks, deterministic/semantic rules, scripts, knowledge sync, test cases, tool gateway.
  3. **BC3 — Orders & Work Management**: Sales orders, order exception cases, versioned workflows, work item handoffs.
- **Supporting Subdomains**:
  4. **BC4 — Social Publishing**: Publishing groups/RBAC, posts, media pinning, library items, bulk scheduling, dispatch retries.
  5. **BC5 — Catalog, Customer & Inventory**: Products, variants, customer profiles, stock levels & movements.
  6. **BC6 — Channel Integration (`connector`, ACL)**: Provider OAuth grants, channel bindings, webhooks, outbound senders, 3-phase publish jobs.
  7. **BC7 — AI Execution Runtime (`ai`)**: Durable LLM runs, RAG vector chunks, session summaries (strictly an untrusted generator).
- **Generic Subdomains**:
  8. **BC8 — IAM & Tenant Administration**: Identities, sessions, platform operators, tenants, members, invitations, registration requests.
  9. **BC9 — Media Storage (`media`)**: Binary objects, remote ingestion, variants, reference pinning.

```mermaid
flowchart LR
    EXT["External Platforms\n(Facebook, Telegram, Zalo, TikTok)"]
    LLM["External LLM Providers\n(Gemini / OpenAI)"]

    subgraph Generic["Generic Subdomains"]
        IAM["BC8: IAM & Tenant\n(Identity, Session, Tenant, Member)"]
        MEDIA["BC9: Media Storage\n(MediaObject, Variant, Pin)"]
    end

    subgraph Supporting["Supporting Subdomains"]
        CONN["BC6: Channel Integration\n(Grant, ChannelBinding, PublishJob)"]
        PUB["BC4: Social Publishing\n(Group, Post, Library)"]
        CAT["BC5: Catalog, Customer & Inventory\n(Product, Variant, Customer, Stock)"]
        AI["BC7: AI Execution Runtime\n(AIRun, KnowledgeIndex, Summary)"]
    end

    subgraph Core["Core Subdomains"]
        CONV["BC1: Conversation Handling\n(Thread, Turn, Message, Proposal, Inbox, Agent)"]
        BOT["BC2: Bot Automation & Knowledge\n(Bot, Playbook, KnowledgeDoc, TestCase)"]
        ORD["BC3: Orders & Work Management\n(Order, OrderCase, Workflow, WorkItem)"]
    end

    EXT -->|"ACL: Webhooks / Graph API"| CONN
    CONN -->|"U/OHS -> D/PL: Kafka ingress & result"| CONV
    CONV -->|"U/PL -> D/ACL: Kafka outbound.intent"| CONN

    PUB -->|"U/PL -> D/ACL: Kafka publishing.intent"| CONN
    CONN -->|"U/OHS -> D/PL: Kafka publishing.result"| PUB

    CONV -->|"U/OHS -> D/PL: Kafka agent.events"| BOT
    BOT -->|"D -> U/OHS: Agent Actions (HTTP/gRPC)"| CONV

    BOT -->|"U/OHS -> D/CF: gRPC StartRun & UpsertKnowledge"| AI
    AI -->|"Callback: NotifyRunCompleted + ExecuteTool"| BOT
    AI -->|"ACL"| LLM

    BOT -->|"D -> U/OHS: Read-only Tool RPC"| CAT
    BOT -->|"D -> U/OHS: Read-only Tool RPC"| ORD

    CAT -->|"U/OHS -> D/ACL: Product & Customer refs"| ORD
    ORD -->|"U/PL -> D: Kafka orders.events"| CAT

    IAM -->|"U/OHS -> D: AuthN & Membership facts"| CONV
    IAM -->|"U/OHS -> D: AuthN & Membership facts"| BOT
    IAM -->|"U/OHS -> D: AuthN & Membership facts"| ORD
    IAM -->|"U/OHS -> D: AuthN & Membership facts"| PUB

    CONV -->|"gRPC: CreateUpload / GetMedia"| MEDIA
    PUB -->|"gRPC: SetPinned / GetMedia"| MEDIA
    CONN -->|"gRPC: IngestRemote / GetMedia"| MEDIA
```

### 2.2. Tactical Aggregate Boundaries & Invariants

Every Aggregate defines a single ACID transaction boundary. Cross-Aggregate references use IDs only; `Tenant` must never become a God Aggregate.

1. **Conversation Handling (BC1)**:
   - `ConversationThread` (Root): unique `(tenant_id, connection_id, external_key)`, at most one `open` turn at a time.
   - `ConversationTurn` (Root — Concurrency Gate): holds `assignee_agent_id`, `team_id`, `version` (fencing token), `last_activity_at`, `expires_at`. Every write (`send_message`, `transfer`, `resolve`) validates `expected_turn_version` and current assignee.
   - `Message` (Root + `MessageAttachment[]`): **kept separate from `ConversationTurn`** so unbounded message lists do not lock or bloat turn state; enforces idempotency via `external_message_id`.
   - `ReplyProposal` (Root): draft awaiting review (`pending` -> `approved` / `discarded`); **kept separate from `ConversationTurn`**, re-checks `ConversationTurn.version` on approval before emitting an outbound intent.
   - `OutboundIntent` (Root + `OutboundAttempt[]`): protects provider delivery idempotency (`client_message_id`, `request_hash`) and isolates provider retry churn from `ConversationTurn`.
   - `Inbox` (Root + `InboxConnection[]`), `Agent` (Root, `human|bot` + `review_policy`), `Team` (Root + `team_agents`).
   - `messaging_conversation_views` is a CQRS read projection, not an Aggregate.
2. **Bot Automation & Knowledge (BC2)**:
   - `Bot` (Root + `BotConfigureGrant[]`): identity, brain kind, enabled/readiness flags.
   - `BotPlaybook` (Root + immutable `BotPlaybookVersion[]`): at most one draft version and one published pointer; published versions (`persona`, `rules[]`, `tools`, `knowledge_scope`) are immutable.
   - `Script` (Root + immutable `ScriptVersion[]` + `ScriptMemberPermission[]`): candidate for gradual consolidation into `BotPlaybook` `reply_template` rules.
   - `KnowledgeDocument` (Root) + `KnowledgeSyncJob` (async sync state) + `BotTestCase` (Root).
   - `bot_runtime_decisions` is an append-only telemetry/audit log.
3. **Orders, Work, Catalog & Inventory (BC3 & BC5)**:
   - `Order` (Root + `OrderItem[]`): enforces order FSM (`draft -> confirmed -> processing -> fulfilled/cancelled/returned`), monetary totals, and **price snapshotting** (`unit_price`) on confirmation.
   - `OrderCase` (Root + `OrderCaseLine[]` + `OrderCaseEvent[]`): post-sale exceptions isolated from `Order` with independent optimistic `version`.
   - `WorkflowDefinition` (Root + immutable `WorkflowVersion[]` + `WorkflowStep[]`) & `WorkItem` (Root + `WorkEvent[]`): `WorkItem` references `order_id` by ID; `OrderConfirmed` must never implicitly spawn a `WorkItem`, and `WorkItem` completion never mutates order/inventory/payment state.
   - `Product` (Root + `ProductVariant[]`) and `Customer` (Root).
   - `InventoryItem` (Root per `(tenant_id, variant_id)` + append-only `StockMovement`): **strictly separated from `Product` and `Order`** due to high write contention; enforces `available_qty = on_hand_qty - reserved_qty >= 0`. Order <-> Inventory coordination uses a Saga (Reserve -> Deduct / Release compensation).
4. **Social Publishing (BC4)**:
   - `PublishingGroup` (Root + `PublishingGroupChannel[]` + `PublishingGroupMember[]`): channel-scoped RBAC (`manager/approver/editor`).
   - `PublishingPost` (Root + `PublishingPostMedia[]` + `PublishingReview[]` + `PublishingAttempt[]`): enforces `<= 10` images OR `1` video, no link + media together, and dispatch gate (`approved_revision == revision` unless direct-publish authorized).
   - `LibraryItem` (Root + `LibraryMedia[]`): independent media pinning and copy-on-create into posts.
5. **Channel Integration (BC6), AI Runtime (BC7), IAM & Tenant (BC8), Media (BC9)**:
   - `PlatformGrant` (single refresher lock + `version` bump on rotating refresh tokens), `ChannelBinding`, `PublishJob` (`Prepare` -> single `Commit` guarded by `committing` -> `Poll`).
   - `AIRun` (durable run state, lease, cancel), `KnowledgeIndex`, `SessionSummary`.
   - `Identity` (Root), `Session` (Root — separate high-churn token rotation), `TenantRegistrationRequest` (Root), thin `Tenant` (Root), separate `TenantMember` & `TenantInvitation` (Roots).
   - `MediaObject` (Root + `MediaVariant[]` + `RemoteSource`).

---

## 3. Complete 86-Table Ownership Matrix (`TARGET`)

Every table currently defined in `migrations/schema/{api,connector,ai,media}.sql` is assigned to a single owning service and database:

| # | Target Service | Target Database | Tables Owned (86 existing + new per-service outbox/projection tables) |
| --- | --- | --- | --- |
| 1 | **`core-platform`** *(Modular Monolith)* | `hexta_core` | **26 existing + `core_outbox`** *(from `domain_events`; sunset `ai_drafts`)*:<br>`identities`, `sessions`, `platform_operators`, `tenants`, `tenant_members`, `tenant_invitations`, `tenant_registration_requests`, `channels`, `channel_oauth_states`, `customers`, `products`, `product_variants`, `inventory_items`, `stock_movements`, `orders`, `order_items`, `order_cases`, `order_case_lines`, `order_case_events`, `workflow_definitions`, `workflow_versions`, `workflow_steps`, `work_items`, `work_events`, `audit_logs`, `ai_drafts` *(legacy sunset)*, `domain_events` *(migrated to `core_outbox`)* |
| 2 | **`conversation-service`** | `hexta_conversation` | **17 existing + `conversation_outbox`**:<br>`messaging_threads`, `messaging_turns`, `messaging_messages`, `messaging_message_attachments`, `messaging_uploads`, `messaging_ingress`, `messaging_ingress_quarantine`, `messaging_reply_proposals`, `messaging_conversation_views`, `messaging_connections`, `outbound_intents`, `outbound_attempts`, `inboxes`, `inbox_connections`, `agents`, `teams`, `team_agents`, `conversation_outbox` *(new)* |
| 3 | **`bot-runtime-service`** | `hexta_bot` | **15 existing + `bot_outbox`**:<br>`bots`, `bot_playbooks`, `bot_playbook_versions`, `bot_configure_grants`, `bot_test_cases`, `bot_runtime_decisions`, `scripts`, `script_versions`, `script_member_permissions`, `knowledge_documents`, `knowledge_sync_jobs`, `reply_review_examples`, `quick_replies`, `tenant_ai_instructions`, `tenant_reply_settings`, `bot_outbox` *(new)* |
| 4 | **`publishing-service`** | `hexta_publishing` | **10 existing + `publishing_outbox` + `publishing_channel_refs`**:<br>`publishing_groups`, `publishing_group_channels`, `publishing_group_members`, `publishing_posts`, `publishing_library_items`, `publishing_library_media`, `publishing_post_media`, `publishing_uploads`, `publishing_attempts`, `publishing_reviews`, `publishing_outbox` *(new)*, `publishing_channel_refs` *(new projection)* |
| 5 | **`connector-service`** | `hexta_connector` | **10 existing (`connector.*`)**:<br>`connections`, `grants`, `channels`, `receipts`, `events`, `sync_jobs`, `oauth_sessions`, `outbound_attempts`, `outbound_events`, `publish_jobs` |
| 6 | **`ai-service`** | `hexta_ai` | **4 existing (`ai_runtime.*`)**:<br>`runs`, `knowledge_sources`, `knowledge_chunks`, `session_summaries` |
| 7 | **`media-service`** | `hexta_media` | **3 existing (`media.*`)**:<br>`objects`, `remote_sources`, `variants` |

**Table Count Check**: `27` (Core incl. `ai_drafts` + `domain_events`) + `17` (Conversation) + `15` (Bot) + `10` (Publishing) = **69 `api.sql` tables**; plus `10` (`connector.sql`) + `4` (`ai.sql`) + `3` (`media.sql`) = **86 tables total**.

---

## 4. Verified Cross-BC Couplings to Break (`IMPLEMENTED` Technical Debt)

1. **Bidirectional FK cycle (Conversation <-> Bot)**: `agents.bot_id REFERENCES bots` and `bots.team_id REFERENCES teams`. Must drop both SQL FKs and validate via internal contracts/events.
2. **Commerce -> Conversation FK**: `orders.turn_id REFERENCES messaging_turns`. Must drop SQL FK and keep `turn_id` / `source_turn_id` as an uncoupled UUID metadata column.
3. **Publishing -> Core FKs**: `publishing_groups`, `publishing_posts`, `publishing_uploads`, `publishing_library_items` -> `tenants`; `publishing_group_channels`, `publishing_library_items` -> `channels`. Must drop SQL FKs; enforce `tenant_id` via JWT/RBAC middleware and mirror channel metadata into `publishing_channel_refs` via `hexta.channels.events.v1`.
4. **Bot -> Core FKs**: `bot_configure_grants -> tenant_members`, `script_member_permissions -> tenant_members`, and `bots`, `scripts`, `knowledge_documents`, `knowledge_sync_jobs`, `reply_review_examples`, `quick_replies`, `tenant_ai_instructions` -> `tenants`. Must drop SQL FKs and validate membership via `MembershipChecker` port.
5. **Work Management -> Orders coupling**: `work_items -> orders` remains inside `hexta_core`, but `WorkflowService` must stop importing concrete Order repositories and depend only on a narrow `OrderEligibilityPort`.
6. **Shared `domain_events` outbox table**: Currently shared across `messaging-command`, `publishing-worker`, and `sales`, relayed centrally by `ingress`, and mutated directly by `services/api/internal/repository/reply_repository.go` (line 283) to cancel pending events. Must be split into per-BC outbox tables (`core_outbox`, `conversation_outbox`, `bot_outbox`, `publishing_outbox`) with a shared outbox library in `packages/shared/pkg/outbox`.
7. **Flat `services/api/internal/core/service` (~55 files)**: `SalesService` / `ISalesRepository` mixes Customer, Product, Order, Membership, and Audit; `bot-worker` (`navigator`), `api`, and `ingress` all read/write Bot & Knowledge tables directly.

---

## 5. Six-Phase Execution Plan

```mermaid
flowchart LR
    P0["Phase 0\nConverge Branches &\nCapture Baseline"] --> P1["Phase 1\nIsolate hexta_ai\nDatabase"]
    P1 --> P2["Phase 2\nModular Monolith +\nDrop Cross-BC FKs +\nSplit Outboxes"]
    P2 --> P3["Phase 3\nExtract Publishing\nService & DB"]
    P3 --> P4["Phase 4\nExtract Bot Runtime\nService & DB"]
    P4 --> P5["Phase 5\nExtract Conversation\nService & DB"]
    P5 --> P6["Phase 6\nFinalize Core Platform,\nGateway & Cleanup"]
```

### Phase 0: Branch Convergence & Baseline Snapshot
- **Goal**: Establish a single clean `main` baseline before architectural changes.
- **Tasks**:
  1. Reconcile and merge active feature work (`feat/publishing-p17`, `claude/remove-auto-send-gates` / `bot-worker` -> `navigator` rename) into `main` per repository delivery workflow.
  2. Capture baseline CI and E2E test results (`go test`, `go vet`, `atlas migrate validate`, `ai-tests`, mock-platform messaging & publishing E2E).
- **Verification Gate**: `main` passes all Go, TypeScript, Python AI, and Atlas validation checks.

### Phase 1: Isolate `hexta_ai` Database (`services/ai`)
- **Goal**: Bring `services/ai` to full physical database isolation matching `connector` and `media`.
- **Tasks**:
  1. Update `infrastructure/local/init.sql` and production provisioning scripts to create database `hexta_ai` owned by `hexta_ai`, `REVOKE CONNECT FROM PUBLIC`, `GRANT CONNECT TO hexta_ai`, and `CREATE EXTENSION IF NOT EXISTS vector` inside `hexta_ai`.
  2. Update `AI_DATABASE_URL` in `infrastructure/compose.demo.yml`, `infrastructure/compose.prod.yml`, and `infrastructure/compose.prod.external-infra.yml` to target `/hexta_ai`.
  3. Provide a repeatable data migration script (`pg_dump`/`pg_restore`) for existing environments to copy `ai_runtime.*` and `atlas_ai_revisions` from `hexta` to `hexta_ai`, then drop `ai_runtime` from `hexta` after verification.
- **Verification Gate**:
  - `hexta_api` / `hexta_demo` connection cannot connect to `hexta_ai` and `hexta_ai` cannot connect to `hexta`.
  - `make migrate svc=ai`, `./scripts/local.sh --profile test run --build --rm ai-tests`, `cmd/ai-smoke`, and `cmd/knowledge-resync` all pass.

### Phase 2: Modular Monolith in `services/api` + Break Cross-BC FKs + Split Outboxes
- **Goal**: Enforce logical BC boundaries and remove cross-BC SQL dependencies before physical service extraction.
- **Tasks**:
  1. **Atlas Migration — Drop Cross-BC FKs**: Add a new versioned migration in `migrations/api/` dropping all 7 cross-BC FK groups listed in Section 4 (retaining all indexes and intra-BC FKs), update `migrations/schema/api.sql`, run `make migrate-hash svc=api` and `make migrate-validate svc=api`.
  2. **Split Outbox Tables**: Introduce `core_outbox`, `conversation_outbox`, `bot_outbox`, and `publishing_outbox` (or migrate `domain_events` to `conversation_outbox`). Extract a reusable Go outbox relay/store package into `packages/shared/pkg/outbox`. Move `publishing-worker` onto `publishing_outbox` so it no longer depends on `ingress`.
  3. **Vertical Slice Refactor**: Reorganize `services/api/internal/` into `internal/modules/{iam,tenant,customer,catalog,inventory,order,workflow,conversation,bot,publishing}` with `domain/`, `app/`, `infra/`, `http/`, and `contract.go`.
     - Split `SalesService` / `ISalesRepository` into `customer`, `catalog`, and `order`.
     - Decouple `WorkflowService` behind `OrderEligibilityPort`.
     - Route `BotToolService` reads through `catalog`/`inventory`/`order` `contract.go` ports.
     - Enforce module boundaries via `depguard` in `.golangci.yml` (forbid importing another module's `infra` or `domain`).
  4. **Expand Postgres Role Boundaries**: Add app-boundary DB checks modeled on `20261209100000_messaging_write_boundary.sql` to verify at runtime that no query leaks across BC table groups.
- **Verification Gate**:
  - Zero cross-BC FKs in `migrations/schema/api.sql`; zero `depguard` violations.
  - All existing HTTP routes, Swagger contracts, Go unit/DB tests, and E2E suites pass unchanged.

### Phase 3: Extract `publishing-service` + `hexta_publishing`
- **Goal**: Physically extract Social Publishing (lowest cross-BC coupling, heavy batch/video polling workload).
- **Tasks**:
  1. Create `services/publishing/` (`cmd/publishing-http` and `cmd/publishing-worker`, or unified binary with subcommands).
  2. Provision `hexta_publishing` DB and `hexta_publishing` role (`REVOKE CONNECT FROM PUBLIC`), add `env "publishing"` to `atlas.hcl`, `migrations/publishing/`, and `migrations/schema/publishing.sql`.
  3. Move the 10 `publishing_*` tables + `publishing_outbox` + new `publishing_channel_refs` projection (populated via `hexta.channels.events.v1` from `core-platform`/`connector`).
  4. Validate tenant membership via stateless JWT + cached `core-platform` membership check (invalidated on `hexta.tenant.events.v1`), and verify media pinning via `MediaService` gRPC.
  5. Route `/api/v1/tenants/:id/publishing/*` via API Gateway to `publishing-http`. Remove publishing code/tables from `services/api` after soak verification.
- **Verification Gate**:
  - All scenarios in `docs/testing/publishing-acceptance.md` pass against `hexta_publishing`.
  - Temporarily stopping `hexta_core` does not halt `publishing-worker` dispatch or `hexta.publishing.result.v1` processing.

### Phase 4: Extract `bot-runtime-service` + `hexta_bot`
- **Goal**: Unify Bot/Playbook/Script/Knowledge CRUD, Knowledge Sync, Bot Worker (`navigator`), and AI Tool Gateway under a single service & DB.
- **Tasks**:
  1. Create `services/bot/` (`cmd/bot-http` + `cmd/bot-worker`, absorbing `knowledge-sync` from `cmd/ingress`).
  2. Provision `hexta_bot` DB and `hexta_bot` role, add `env "bot"` to `atlas.hcl`, `migrations/bot/`, and `migrations/schema/bot.sql`.
  3. Move the 15 Bot/Playbook/Script/Knowledge tables + `bot_outbox` into `hexta_bot`.
  4. Replace shared-DB reads/writes with explicit contracts:
     - **Bot <-> Conversation**: Keep `hexta.agent.events.v1` + Agent Action API (`expected_turn_version`); sync bot creation/disablement via `hexta.bot.events.v1` so Conversation manages its `Agent` projection.
     - **Bot <-> AI**: Point `AI_RUN_CALLBACK_ADDRESS` directly to `bot-worker:50061` (remove detour through `messaging-command`).
     - **Bot -> Core Platform**: Implement `AIToolService.ExecuteTool` (`search_products`, `get_stock`, `get_order_status`) via internal read-only gRPC/HTTP port on `core-platform`.
  5. Route `/api/v1/tenants/:id/bots/*`, `/scripts/*`, `/knowledge/*`, `/quick-replies/*`, `/ai-instructions/*` to `bot-http`.
- **Verification Gate**:
  - Stopping `bot-runtime-service` leaves human Inbox operations 100% functional.
  - E2E flow `Inbound -> bot-worker -> Deterministic Rule / AI + Live Tool -> send_message / ReplyProposal` passes.

### Phase 5: Extract `conversation-service` + `hexta_conversation`
- **Goal**: Isolate the high-throughput real-time Inbox domain from `core-platform`, eliminating shared DB usage between `api`, `messaging-command`, and `ingress`.
- **Tasks**:
  1. Create `services/conversation/` (`conversation-http` + `conversation-worker`, preserving single-writer optimistic fencing and `MessagingWriteService` gRPC if write-pod separation is retained).
  2. Provision `hexta_conversation` DB and `hexta_conversation` role, add `env "conversation"` to `atlas.hcl`, `migrations/conversation/`, and `migrations/schema/conversation.sql`.
  3. Move the 17 Conversation/Inbox/Agent/Team tables + `conversation_outbox` into `hexta_conversation`.
  4. Sync `TenantMember` -> human `Agent` and `Channel` -> `messaging_connections` via `hexta.tenant.events.v1` and `hexta.channels.events.v1`.
  5. Route `/api/v1/tenants/:id/messaging/*`, `/inboxes/*`, `/teams/*`, `/agents/*`, `/conversations/*` to `conversation-http`.
- **Verification Gate**:
  - `turn_assignment_consistency_test`, `inbox_routing_test`, `ingress_media_test`, and k3s inbox load tests pass.
  - `cmd/ingress` and `cmd/messaging-command` are fully retired from `services/api`.

### Phase 6: Finalize `core-platform` (`hexta_core`), Unified Gateway & Legacy Cleanup
- **Goal**: Leave `services/api` (`core-platform`) owning only `hexta_core` (IAM, Tenant, Channel Registry, Catalog, Customer, Inventory, Orders, OrderCases, Work Management, Audit).
- **Tasks**:
  1. Standardize API Gateway routing (Caddy/Nginx/Traefik in compose & k3s) so `apps/web` and `packages/sdk` keep calling a single origin with zero frontend URL breakage.
  2. Sunset legacy `ai_drafts` and obsolete `order_service.go` paths once confirmed unused.
  3. Update `docs/architecture/system-architecture.md`, `README.md`, and `.github/workflows/` CI/CD matrices for the new services and Atlas environments.
- **Verification Gate**: Full CI matrix + full mock-platform E2E suite pass with all 7 services running on 7 isolated databases.

---

## 6. Production Data Cutover Strategy (Zero-Loss Pattern)

For environments with existing production data, execute each database extraction (Phases 1, 3, 4, 5) using **Expand -> Backfill -> Cutover -> Contract**:
1. **Expand**: Provision new DB + role, apply Atlas migrations cleanly to create empty tables.
2. **Backfill**: `pg_dump --data-only` (or logical replication) for the BC's owned tables into the new DB; verify row counts and sequences.
3. **Cutover (2–5 min maintenance window)**: Pause writes for the migrating BC, drain/sync final delta rows + outbox pending records, switch service env + Gateway route to the new service/DB, resume traffic.
4. **Contract (after 7-day soak)**: Take verified snapshot backup, then drop migrated tables from `hexta_core` via a Contract Atlas migration.

---

## 7. Open Decisions (`OPEN` — Confirm Before Phase 0/1 Execution)

1. **Base Branch**: Merge `feat/publishing-p17` and `claude/remove-auto-send-gates` (`navigator`) into `main` first, or execute Phases 1–2 on a dedicated integration branch?
2. **Immediate Target Scope**: Execute Phase 0 -> Phase 2 first (Modular Monolith + `hexta_ai` + Drop Cross-BC FKs), or run sequentially all the way through Phase 6?
3. **Gateway Choice**: Which reverse proxy/gateway handles path routing across the 4 business HTTP services (`Caddy` already used for webhooks vs `Nginx`/`Traefik` on k3s)?
