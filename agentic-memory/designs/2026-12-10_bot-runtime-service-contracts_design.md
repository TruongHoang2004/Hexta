# Bot runtime service contracts (phase 4 of the DDD separation plan)

- **Status**: `PROPOSED` except where marked DECIDED/IMPLEMENTED (owner answers of 2026-12-10: skip `internal/modules`, build producers first and create topics last, thread id on orders; the rest still awaits approval) — engineer's answers to the open questions of [the plan](../plans/2026-12-09_ddd-service-db-separation_plan.md) phase 4; not approved by the owner. Only the database layer (`hexta_bot`, `migrations/bot`) is implemented.
- **Epic**: [EPIC-011](../epics/EPIC-011-ddd-separation/README.md); follows the approved [publishing contracts](2026-12-10_publishing-service-contracts_design.md).

## 1. What moves

Fifteen tables and `bot_outbox` (plan section 3) into `hexta_bot`: bots, playbooks and versions, configure grants, test cases, runtime decisions, scripts and versions, script member permissions, knowledge documents and sync jobs, reply review examples, quick replies, tenant AI instructions and reply settings. Their cross-context foreign keys are already gone (phase 2.1). Processes: `bot-http` (CRUD routes), `bot-worker` (agent-event consumer, tool gateway, AI callback) and the knowledge-sync job now inside `ingress`.

## 2. Contracts (PROPOSED)

- **Identity and membership**: as for publishing. `bot-http` validates the JWT statelessly and asks core's workspace directory for standing, membership and the owner flag (the bot configure grant and script permissions stay local, keyed by user ID and checked together with current membership, so a removed member's grant is inert, as in the monolith).
- **Bot -> Conversation (unchanged invariants)**: the bot stays an untrusted generator. It reads `hexta.agent.events.v1` and acts only through the conversation Agent Action API with `expected_turn_version`; Go (conversation) remains the only sender. Nothing here lets a bot write conversation tables.
- **Conversation's `Agent` projection of bots**: new event `bot.changed` on `hexta.bot.events.v1` (enveloped snapshot per bot: id, tenant, name, enabled, brain kind, team, version), written to `bot_outbox` and consumed by the conversation context to maintain its bot `Agent` rows (the removed `agents.bot_id` and `bots.team_id` foreign keys become IDs reconciled by this feed). Needs a backfill command and the topic provisioned before the producer ships, exactly as for `channel.changed`.
- **Order tool (DECIDED by the owner 2026-12-10, IMPLEMENTED)**: `get_order_status` finds a conversation's orders through `orders.messaging_thread_id`, set with `messaging_turn_id` when the order is created from a session (migration `20261210085000` adds the column and backfills it from existing sessions). The tool no longer joins conversation tables, so the bot, core and conversation databases can separate.
- **Bot -> Core read tools** (`search_products`, `get_stock`, `get_order_status`): a read-only internal core API under `/api/v1/internal/v1/tenants/:id/tools/*` with the same bearer-token pattern as the workspace directory; `BotToolService` reads through a `CatalogTools` port (monolith: SQL; standalone: HTTP client with a short cache).
- **Bot <-> AI**: `AI_RUN_CALLBACK_ADDRESS` points directly at `bot-worker:50061`, removing the detour through `messaging-command`.
- **Audit**: local `bot_audit_logs` in `hexta_bot` when standalone, as for publishing.

## 3. Cutover (PROPOSED)

Same Expand -> Backfill -> Cutover -> Contract as publishing: apply `migrations/bot`, ship `bot.changed` with its backfill, copy the sixteen tables in a maintenance window with row-count verification, switch the deployment config and the gateway route (`/bots`, `/scripts`, `/knowledge`, `/quick-replies`, `/ai-instructions` under `/api/v1/tenants/:id`), soak 7 days, then drop the tables from `hexta`. Gate: stopping the bot service leaves human Inbox operations fully functional, and the full inbound -> bot -> send/proposal E2E passes.

## 4. Open

Whether the knowledge-sync job moves with the bot service (plan says yes) or stays in `ingress` until phase 5; and whether `bot.changed` should also carry the playbook's published version number for the Desk.
