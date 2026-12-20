# Consolidated Project Changelog

## 2026-12-21 — Threads, agents and single-handler sessions (EPIC-013 R4)

- The conversation domain moves to the target model in one release: a thread is keyed by customer and agent and has a
  state (`idle`, `bot`, `waiting`, `member`); each session has exactly one handler (the agent's bot or one team member)
  and a `thread_seq` range; a bot handover closes the bot session and the thread waits for the agent's team; messages
  belong to the thread. Thread actions `claim`, `assign`, `return-to-bot`; session transfer `to: team|bot`; `resolve`,
  `control`, `needs_human`, `control_generation`, inboxes, reply settings, human agent rows and script/team bots are
  gone. Migrations delete all conversation data (no conversion; owner, 2026-12-20). Events, protos, DTOs, the desk and
  Settings › Agents/Teams follow; `cmd/thread-state-check` checks the data invariants. Not compatible with the previous
  image and not reversible in place. Merged (PR #234) and released on the test cluster; release follow-ups: the stats rollup on an empty database, `thread-state-check` in the API image. See [the session](epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r4-target-model.md).

## 2026-12-20 — Agents and connection routing (EPIC-013 R3)

- A channel connection answers with one agent (`connection_agents`): a bot agent (an AI bot with a fallback team) or a
  team agent. `agents` gains `name`, `team_id`, `session_inactivity_minutes`, `is_default`; migrations convert inboxes
  (plan 5.1, 5.2). Routing, the dual-written team, expiry windows and team transfers follow the conversation's agent;
  person, script and team bots are gone. New `POST /agents`, `PUT /agents/:id`, `PUT /connections/:id/agent`;
  `/inboxes*`, `/settings/reply-mode` and `POST /bots` removed; `RealignTurns` by connection only; `bot.changed` is
  AI-only; the conversation detail reports its agent. Web: Settings › Agents and Teams replace Bots & inboxes and Reply
  mode; channels show their agent. See [the session](epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r3-agents-routing.md).

## 2026-12-20 — Teams of members (EPIC-013 R2)

- New `team_members (tenant_id, team_id, member_id)` table (API and conversation schemas), backfilled from
  `team_agents` through `agents.member_id`. Team create and update and a member joining write both tables;
  `agentSync.memberLeft` removes a member from both (no removal path calls it yet). The team API gains `member_ids`
  (response and request; `agent_ids` kept until R7) and the web team form names members by user ID. No visible change.
  See [the session](epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r2-team-members.md).

## 2026-12-20 — Per-thread message sequence (EPIC-013 R1)

- Every conversation message gets a dense per-thread number (`messaging_messages.thread_seq`, given out from
  `messaging_threads.last_seq` under the thread lock); sessions store their range (`messaging_turns.first_seq`,
  `last_seq`) and `opened_at`. Migrations `thread_seq_columns`, `thread_seq_backfill`, `thread_seq_constraints` (API)
  and `thread_seq` (conversation). History pages by number; the session list counts by range; the message DTO gains
  `thread_seq`, the session DTO `first_seq` and `last_seq`; the desk orders messages by number. Not compatible with
  the previous image (owner accepted a data reset). See [the session](epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r1-thread-seq.md).

## 2026-12-20 — Publishing removed (EPIC-010)

- Owner decision: PostPilot is the publishing product. Web/landing UI, API code and worker, `services/publishing`, shared publishing events, connector publisher role and posting plugin, AI caption endpoint, local stack wiring and the `hexta_publishing` Atlas env removed. Migrations drop the `publishing_*` tables, `publishing_outbox` and `connector.publish_jobs`. See [the session](epics/EPIC-010-publishing/sessions/2026-12-20_removal.md).

## 2026-12-10 — Bot, conversation databases and core cleanup (EPIC-011 phases 4-6)

- `hexta_bot` and `hexta_conversation` databases with Atlas envs, `bot.changed` feed, `orders.messaging_thread_id`, `bots.agent_id`, core catalog tools API, `services/bot` (tool service, decision and policy store, core client), removal of the unused order service and `AIDraft` model, and architecture doc section 2.2a. None is cut over in production.

## 2026-12-10 — Standalone publishing service, local split stack (EPIC-011 phase 3)

- Publishing now has its own Go module `services/publishing` (image `publishing` in CI). New `hexta_publishing` database and Atlas env, `channel.changed` events from the channel registry (`hexta.channels.events.v1`, backfill command), `PublishingDirectory`/`WorkspaceDirectory` ports, core internal workspace API, `cmd/publishing-http`, and an opt-in `--split-publishing` stack behind Traefik. Production topic/database/ingress wiring and the data cutover are NOT done.

## 2026-12-09 — Per-context outboxes (EPIC-011 phase 2.2)

- `core_outbox`, `conversation_outbox`, `bot_outbox`, `publishing_outbox` replace the shared `domain_events` for writes (legacy table kept until a contract migration); the relay moved to `packages/shared/pkg/outbox`; `publishing-worker` relays its own outbox instead of relying on ingress.

## 2026-12-09 — Cross-BC foreign keys dropped (EPIC-011 phase 2.1)

- Migration `20261209130926_drop_cross_bc_foreign_keys` drops 29 FKs between bounded-context table groups (api: 84 -> 55 FKs, none cross-BC). Grants/memberships are validated by services, not by cascade; see the session for the behavior change.

## 2026-12-09 — `hexta_ai` database split (EPIC-011 phase 1)

- Local/demo AI now runs in its own `hexta_ai` database (isolated role, pgvector); the shared API database no longer accepts the AI, connector or media logins. `scripts/ai-db-split.sh` copies existing `ai_runtime` data with row-count verification. Production provisioning is in Hexta-infra and still OPEN.

## 2026-12-09 — Auto-send gates removed (EPIC-009)

- Owner decision 2026-12-06: in `auto_send` mode the bot sends every real candidate, including AI-written answers. Removed the readiness bar, per-answer gates, per-bot opt-ins' effect, daily cap, the opt-in UI and the playbook test gate on enabling opt-ins. Handoffs and simulated candidates are never sent.
- Kept as holds: internal identifier in text (B2) and playbook `require_review` rules. The opt-in fields stay in the API for compatibility.
- Rewritten on the current `main` (the first attempt, commit 5405456, predated per-bot opt-ins and playbooks). Go tests pass; the web type check shows only the existing `LayoutProps` error. **Risk accepted by the owner:** unreviewed AI text can reach customers.

## 2026-12-08 — Publishing acceptance (publishing phase 17, EPIC-010)

- The mock platform now accepts Page posts, photos, videos and Reels; `./scripts/local.sh --mock` turns publishing on.
- Release checklist `docs/testing/publishing-acceptance.md`; posting permissions added to `docs/meta-app-review.md`.
- Local acceptance on the mock passed. **Not run on a real Facebook Page.**

## 2026-12-08 — AI caption suggestions (publishing phase 16, EPIC-010)

- The composer can ask AI for post text; the person decides whether to use it. `POST /publishing/captions`, AI service `POST /internal/v1/caption`.
- Uses the existing `AI_CONSULT_URL` and `AI_INTERNAL_TOKEN`; with AI disabled the button reports it is unavailable.
- **Deploy:** the AI service before the API. No rate limit per tenant yet: each request is a paid model call when a real provider is set.

## 2026-12-08 — Bulk scheduling (publishing phase 15, EPIC-010)

- Publishing › Bulk schedule: many posts at once, spread over times of day, with a preview; all or none.
- Endpoints `/publishing/posts/bulk` and `/bulk/preview`; API migration `20261208103701_publishing_bulk`.

## 2026-12-08 — Content library (publishing phase 14, EPIC-010)

- Publishing › Library: save reusable content, make posts from it, optionally archive it once published; restore or delete. Editing an item never changes posts already made.
- Endpoints `/publishing/library`; API migration `20261208103045_publishing_library`.

## 2026-12-08 — Approvals screen (publishing phase 13, EPIC-010)

- Publishing › Approvals: waiting posts with their author, approve or reject several at once with a note. Web only.

## 2026-12-08 — Video and Reels (publishing phase 12, EPIC-010)

- A post can carry one video, published as a video or a Reel; its status shows processing until Facebook finishes. Events gain formats `video` and `reel`. API migration `20261208101817_publishing_video`.
- **Deploy:** connector before the API and worker. The connector must reach `graph-video.facebook.com` and `rupload.facebook.com`.
- Not yet verified against a real Facebook Page.

## 2026-12-08 — Photos and albums (publishing phase 11, EPIC-010)

- Posts take up to 10 images, published as a photo or an album. Endpoints `/publishing/media`; events `hexta.publishing.intent.v1` gain `media_ids` and formats `photo`, `album`.
- Media service: `SetPinned` RPC; pinned objects survive retention. Migrations: media `20261208100725_pinned`, API `20261208101011_publishing_media`.
- **Deploy:** media first, then the connector, then the API and worker (an older connector rejects the new formats). The publisher and `publishing-worker` need `MEDIA_GRPC_ADDR` and `MEDIA_INTERNAL_TOKEN`.

## 2026-12-08 — Compose and calendar screens (publishing phase 10, EPIC-010)

- New Publishing sidebar group with a calendar and a post list: write for several Pages, publish now, schedule or save a draft, edit, retry, cancel, approve or reject, and settle unknown outcomes. Text and link posts only.
- The post list API now returns the latest scheduled first.
- First usable release of publishing, once the deploy steps of phases 7–9 are done.

## 2026-12-08 — Publishing worker, publish now and unknown outcomes (publishing phase 9, EPIC-010)

- New `publishing-worker` process sends due posts, applies publish results, retries safe failures and marks unanswered attempts unknown. Dispatching is off with `META_PUBLISHING_ENABLED`.
- Endpoints `/publishing/posts/{id}/publish` and `/resolve`; posts report error, retry time and platform post ID. Migration `20261208071845_publishing_attempts`.
- **Deploy:** create both publishing topics before the connector publisher and the worker start (a consumer started without its topic receives nothing until restarted). Production needs a `publishing-worker` process and a `CONNECTOR_ROLE=publisher` process (Hexta-infra).

## 2026-12-08 — Connector publisher for Facebook text and link posts (publishing phase 8, EPIC-010)

- New `CONNECTOR_ROLE=publisher` (also part of `all`) turns publish intents into leased jobs and posts to the Page feed at most once per attempt. Nothing produces intents until the worker exists.
- Migration `20261208045328_publish_jobs`.
- **Deploy:** apply the connector migration before this connector; a split deployment needs a publisher process (added with the worker).

## 2026-12-08 — Publishing event contracts and result relay (publishing phase 7, EPIC-010)

- New topics `hexta.publishing.intent.v1` and `hexta.publishing.result.v1`; nothing produces them yet. Connector migration `20261208033755_publishing_result_topic`.
- The connector's result relay now leaves rows with an unknown topic unsent instead of marking them published.
- **Deploy:** provision both topics (Hexta-infra) and roll out this connector before the publisher and worker.

## 2026-12-08 — Posts: create, schedule and approve (publishing phase 6, EPIC-010)

- `/publishing/posts` endpoints: create for several channels at once, edit, submit, cancel and all-or-nothing review. Text and link posts only; nothing is published until the worker exists. Off with `META_PUBLISHING_ENABLED`.
- Migration `20261208033313_publishing_posts` (`publishing_posts`, `publishing_reviews`).

## 2026-12-08 — Channel groups and publishing roles (publishing phase 5, EPIC-010)

- Owners and admins group channels, give members a role (manager, approver, editor, viewer) and mark groups that need approval, on Settings › Channels. Off with `META_PUBLISHING_ENABLED`.
- Endpoints `/publishing/groups` and `/publishing/access`; one resolver (`types.ResolvePublishingAccess`); migration `20261208032541_publishing_groups`.

## 2026-12-08 — Posting access per channel (publishing phase 4, EPIC-010)

- With `META_PUBLISHING_ENABLED` on the API (default off), Facebook login also asks for `pages_manage_posts` and `pages_read_engagement`; Settings › Channels shows posting access and "Grant posting access".
- The connector reads a new token's permissions (`debug_token`) and reads every page of the Page list (up to 500). Migrations `20261208024127_channel_granted_scopes` and `20261208024130_backfill_connection_channels`.
- Page selection after Facebook login now preselects already connected Pages.

## 2026-12-08 — Channels and grants (publishing phase 3, EPIC-010)

- New `channels` (API) and `connector.channels` / `connector.grants`. A channel is a tenant's platform account with a derived id (`events.ChannelID`), stable across reconnect; a grant holds its sealed token.
- Migrations `20261208021724_channels`, `20261208021726_backfill_channels` (API) and `20261208021719_grants_and_channels` (connector); the database no longer restricts `platform`. The connector copies existing connections into grants at startup.
- Messaging still reads `messaging_connections` / `connector.connections`; no behavior change.

## 2026-12-08 — Connector platform plugin framework (publishing phase 2, EPIC-010)

- Platforms are described by a `Descriptor` and optional interfaces; routes, senders, connection validation and authorization flows come from the registry instead of platform switches. Facebook, Telegram and the test platform are ported with no intended behavior change.
- Added the `Publisher` (prepare / commit / poll) and `Refresher` contracts, a shared plugin contract test, a fake publish-only platform and `GET /internal/platforms`.

## 2026-12-08 — Workspace switcher at the bottom of the sidebar (publishing phase 1, EPIC-010)

- The current-workspace box moved below the navigation; its list opens upward.

## 2026-12-08 — Publishing phase 0 (branch `feat/publishing-p0`, EPIC-010)

- Recorded the owner decision to merge PostPilot's publishing into Hexta on a platform plugin framework; no runtime change. [Design](designs/2026-12-08_publishing-plugin-framework_design.md).
- Backend CI now tests and vets `services/connector` against an Atlas-migrated disposable database, and checks connector schema drift.

## 2026-12-06 — "Test platform" channel type (branch `claude/testplatform-channel`, EPIC-008)

- New channel type `testplatform`, off unless `TEST_PLATFORM_ENABLED` is set on the API and the connector: an owner connects a Telegram-Bot-API-compatible platform by URL (the local mock behind a Cloudflare quick tunnel) to send bulk test traffic into production without touching real channels. The connector generates the bot token, guards every dial against private/loopback/link-local/CGNAT/metadata addresses, and serves webhooks at `/webhooks/testplatform/{id}`; connector migration `20261206043550_test_platform_channel`. Mock: `MOCK_STATE_FILE`, `MOCK_TUNNEL_BOT_API_ONLY`; runbook in `test/README.md`. Details: [session](epics/EPIC-008-integrations-deployment/sessions/2026-12-06_test-platform-channel.md).

## 2026-12-06 — Bot playground and test fixes from browser acceptance (P1–P5, branch `claude/bot-playbook`, EPIC-009)

- Playground works locally (preview never sends null lists; demo compose gives the API the AI preview address) and saving a shop test no longer reloads the page.
- Shop tests: numbers match as values ("500000" = "500.000đ"); failures are codes with expected/actual values, worded in the UI language (`failures[]` is now an object list).
- Bot answers group VND amounts with dots ("500.000đ"); knowledge tags sort in UI order; playground/test inputs have accessible names.

## 2026-12-06 — Knowledge per bot by tags (P5, branch `claude/bot-playbook`, EPIC-009)

- Owner decision B5: a bot's playbook can limit its knowledge to tags (product categories, new knowledge-document tags); untagged knowledge stays shared and product search follows the same scope.
- Contract: `KnowledgeDocument.tags` (7) and `StartRunRequest.knowledge_tags` (14); AI store filters catalog and search, a tag change does not re-embed. `GET /knowledge-tags`; migrations `20261206180005_knowledge_document_tags` (API) and `20261206040031_knowledge_source_tags` (AI). After deploy run `make knowledge-resync all=1`. Details: [design §14](designs/2026-12-06_tenant-bot-customization_design.md).

## 2026-12-06 — Per-bot tools, decision trace and bot configure permission (P4, branch `claude/bot-playbook`, EPIC-009)

- A bot's playbook can turn off live tools (product search, stock, order status): `StartRunRequest.disabled_tools` (proto field 13) keeps Python from offering them; Go refuses a call to a turned-off tool.
- Each bot send's audit records the playbook content hash and the rules applied (`playbook_hash`, `playbook_rules`).
- Owner decision B4: the owner can let members configure bots (playbook, playground, tests) without bot/inbox/reply-mode rights. Endpoints `/bot-permissions`, `/bot-permissions/me`, `PUT /bot-permissions/{userID}`; migration `20261206180004_bot_configure_grants`. Details: [design §13](designs/2026-12-06_tenant-bot-customization_design.md).

## 2026-12-06 — Bot playground, test cases and the tests gate (P3, branch `claude/bot-playbook`, EPIC-009)

- Owner playground: try a message on the draft or published playbook (route, text, intent, rules applied) through the AI service's preview, nothing sent; 40 AI calls per workspace per 10 minutes (new `ErrTooManyRequests`, 429). Shop test cases (≤ 10 per bot) with expectations and a runner; a passing run records the tested content hash.
- Owner decision B7: automatic AI answers (bot update and reply-mode screen) need the published playbook to have passed its tests, and while they are on a new version must pass before it is published. Endpoints `/bots/{id}/playground`, `/tests`, `/tests/run`; migration `20261206180003_bot_playbook_tests` adds `bot_test_cases` and `bot_playbooks.tests_*`. Details: [design §12](designs/2026-12-06_tenant-bot-customization_design.md).

## 2026-12-06 — Bot playbook rules and customer intent (P2, branch `claude/bot-playbook`, EPIC-009)

- Playbook rules (when keywords / outside opening hours / first message / photo / customer intent → answer with an active script, hand over, add AI guidance, require review), checked by the bot worker before the AI and on its answer; opening hours per bot.
- Jev also reads the customer's intent (buying / after-sales / information): `Run.customer_intent` (proto field 29) → `messaging_turns.customer_intent`, shown in the inbox. Owner decision B2: internal identifiers are removed from AI text (Python) and rechecked by Go; such replies always wait for review.
- Migration `20261206180002_turn_customer_intent`. Details: [design §11](designs/2026-12-06_tenant-bot-customization_design.md).

## 2026-12-06 — Per-bot reply style (bot playbook P1, branch `claude/bot-playbook`, EPIC-009)

- Each AI bot has a versioned playbook (draft → publish → restore): pronouns, tone, length, emoji, language, greeting/closing, do/don't, guidance and sample replies, plus three presets. The bot worker sends the published playbook as the AI's style guidance; a bot without one keeps the tenant AI instructions. Facts, prices, policies and send decisions are unchanged.
- Migration `20261206180001_bot_playbooks`; endpoints under `/tenants/{t}/bots/{id}/playbook` and `/bot-playbook-presets` (owner writes, members read); Settings › Bots & inboxes › "Phong cách trả lời".
- [Design](designs/2026-12-06_tenant-bot-customization_design.md): owner decided B1–B7 (Jev also tags intent; no internal IDs in customer messages; delegated edit permission; tag-scoped knowledge; tests gate auto-send only). P2–P6 TARGET. Details: [session](epics/EPIC-009-agent-conversation/sessions/2026-12-06_bot-customization-design.md).
## 2026-12-06 — Jev vs no-Jev comparison bench (branch `claude/rq3-jev-bench`, EPIC-002)

- `python -m hexta_ai.bench.jev_compare` runs the routing fixture through the graph with Jev and with the provider classifier and reports accuracy, missed handoffs, wrong automatic replies, paid calls, tokens, estimated cost, latency and PII per destination (JSON, record, HTML; no message text). Live mode needs `--live --confirm-paid-calls`, a real provider and `TYPESAFE_API_KEY`.
- 10 multi-turn cases added to `services/ai/evals/jev_routing_vi.json` (43 total). Live run (claude-sonnet-5-5, Jev 1.14.0): routing 72.1% vs 65.1%, multi-turn 73.3% vs 53.3%, missed handoffs 0 vs 1, paid model calls 20 vs 52, input tokens -51%, median latency 242 ms vs 2.5 s; Jev routed 0 of 10 script cases to the script (follow-up). Evidence: `agentic-memory/evidence/2026-12-06_jev-compare/`. Details: [session](epics/EPIC-002-ai-runtime/sessions/2026-12-06_jev-compare.md).

## 2026-12-06 — Test, script and Compose-deploy cleanup (branch `claude/test-infra-cleanup`, EPIC-008)

- Removed the Compose production deployment and its release-PR job, the legacy local stack, seven scripts and the stale e2e/stress/mock/config code. `test/e2e` is now URL-only for a cluster environment (`HEXTA_E2E=1`, `HEXTA_*_URL`); `make hooks` enables a pre-commit hook for the connector, Kafka, Redis and mock platform tests that CI does not run. Details: [session](epics/EPIC-008-integrations-deployment/sessions/2026-12-06_test-infra-cleanup.md).

## 2026-12-06 — Meta App Review preparation (branch `claude/meta-app-review`, EPIC-008)

- Final bilingual `/privacy` and new `/data-deletion` on hexta.org and app.hexta.org; `docs/meta-app-review.md` with app settings, use-case texts, reviewer steps and recording scripts. Production reviewer workspace created. Webhook verify/signature checks pass on k3s. Details: [session](epics/EPIC-008-integrations-deployment/sessions/2026-12-06_meta-app-review-prep.md).


## 2026-12-06 — Faster CI

- Backend CI split into parallel jobs (Go tests, Go & schema checks, Python AI tests); `-race` runs on main pushes only (owner decision 2026-12-06, a race may surface after merge); a main push runs only the race-enabled Go tests and the frontend workflow runs on pull requests only (the web image build covers main).
- DB tests copy a template database migrated once per Atlas history (`testutil.Database`) instead of applying the whole history per test.
- API image: binaries compiled on the runner with setup-go's build cache (`services/api/scripts/build-binaries.sh`, `BUILD_MODE=prebuilt`); local builds keep compiling in the image. Measured before: PR ≈ 5 min (backend 4m08s, API image 3m25s).

## 2026-12-06 — Per-bot AI answer opt-ins (EPIC-009)

- Each AI bot has its own `auto_send_answers` / `auto_send_written_answers` opt-ins and its own readiness (staff reviews of that bot's answers); the daily cap stays per tenant. `PUT /bots/:id` changes them; the Reply mode screen keeps working on the default inbox's bot. Migration `20261206180000_bot_auto_answers` carries existing tenant opt-ins to the default bot. Details: [plan](plans/2026-12-04_channel-routing_plan.md) ("AI bot opt-ins").

## 2026-12-06 — Channel → Inbox → Bot routing (EPIC-009, #168–#175)

- Bot concept approved (owner): a bot is any responder of a tenant (person, AI, script; kinds open-ended) acting only through the agent actions. `agents.kind`, kind registry `types.BotKinds`; an inbox may name a bot of any kind (`first_agent_id`); a person bot gets the inbox's new conversations assigned; a script bot answers only with scripts and never starts an AI run; every bot decision records its bot (`messaging_reply_proposals.bot_agent_id`); a refused bot reply hands the conversation to staff.
- Hexta knows channels only: the API channel registry holds every per-type rule, `GET /api/v1/channel-types`, channel-first copy. Details: [plan](plans/2026-12-04_channel-routing_plan.md), [session](epics/EPIC-009-agent-conversation/sessions/2026-12-04_channel-routing.md).

## 2026-12-06 — Optional Redis AUTH/TLS and Kafka SASL/TLS (in review, EPIC-008)

- Every Go Redis and Kafka client can authenticate and use TLS for a remote data host: `REDIS_PASSWORD`, `REDIS_TLS`, `REDIS_TLS_CA_FILE`, `KAFKA_SASL_MECHANISM` (`PLAIN`, `SCRAM-SHA-256`, `SCRAM-SHA-512`), `KAFKA_SASL_USERNAME`, `KAFKA_SASL_PASSWORD`, `KAFKA_TLS`, `KAFKA_TLS_CA_FILE` (env, and `${VAR}` placeholders under `redis.*` / `kafka.*` in the API configs). All unset keeps plaintext without authentication. New `kafkatransport.WithSecurity` option and `pkg/tlsclient`.
- Live checks against throwaway Redis and cp-kafka containers passed (SCRAM-SHA-512/256, PLAIN, SASL_SSL with a private CA). Remote host NOT_RUN. Details: [session](epics/EPIC-008-integrations-deployment/sessions/2026-12-06_data-host-auth-tls.md).

## 2026-12-04 — Fully automatic AI replies and learning from review (branch `claude/auto-reply-demo`, EPIC-002)

- Owner opt-in `auto_send_written_answers`: in auto_send mode, once the readiness bar holds, the bot sends its own written answers (cited, Jev ≥ 0.8, confidence ≥ 0.85, shared daily cap); answers with a masked contact always wait. The bar minimum is configurable per deployment (`REPLY_AUTO_ANSWER_MIN_REVIEWED`, default 30).
- Every staff send, edit or discard of an AI answer becomes a masked `reply_review_examples` row synced as AI knowledge source `review`; the answer model reads up to 3 similar examples as guidance (never citable, never a source of numbers). Owner sets priority or deletes on Knowledge › Mẫu từ review.
- Inbox filters `review`/`handoff` and `sort=priority`. Details: [session](epics/EPIC-002-ai-runtime/sessions/2026-12-04_auto-reply-review-learning.md).

## 2026-12-04 — Mock platform test console (EPIC-008)

- The mock platform UI picks a tenant and channel and sends customer messages manually or in bulk, with live job progress and cancel (`/mock/tenants`, `/mock/bulk`). It can read real tenants and connections through read-only database sessions. `scripts/test-console.sh` runs it on the server behind an SSH tunnel. `scripts/spam-messages.sh` sends signed webhooks to a test tenant. Details: [session](epics/EPIC-008-integrations-deployment/sessions/2026-12-04_mock-test-console.md).

## 2026-12-04 — Live read-only tools for the bot (branch `claude/ai-live-tools`, EPIC-002)

- New `AIToolService.ExecuteTool` (`proto/hexta/ai/v1/tools.proto`), served by messaging-command next to the run callback. Go authorizes every call against a waiting act-mode bot decision of an active tenant and exposes `search_products`, `get_stock` and `get_order_status` as bounded records without cost prices or customer data. Owner rule: the AI never chooses whose data it reads; orders come only from the run's own conversation thread, and the tool phase masks phones, emails and addresses.
- The answer model may call these tools before answering (`AI_TOOLS_ENABLED`, off by default; at most 3 rounds, 15 s). Tool records are cited like knowledge (`tool:*`), so the citation and number checks still apply. The Desk labels them as the product name or order number. Tool answers stay review-only. Details: [session](epics/EPIC-002-ai-runtime/sessions/2026-12-04_ai-live-tools.md).
## 2026-12-09 — Messaging write boundary: messaging-command is the only conversation writer (in review, EPIC-009)

- New internal gRPC `hexta.messaging.v1.MessagingWriteService` served by messaging-command. The ingress worker forwards inbound messages and delivery results to it (offset committed after success); the public API asks it to cancel a paused connection's sends and to realign turns after a bot or inbox change commits. The reply router and turn expiry now run in messaging-command.
- Optional database enforcement: migration `20261209100000_messaging_write_boundary` and a restricted login role `hexta_api_app` that cannot write the eight conversation tables. Off unless `API_APP_DB_USER` is set. Production needs the new secret `MESSAGING_WRITE_TOKEN`.
- Realignment is no longer atomic with the settings change and its audit count was dropped. Six auto-send tests already fail on the base commit and were skipped. Load impact of the extra hop NOT_RUN. Details: [session](epics/EPIC-009-agent-conversation/sessions/2026-12-09_messaging-write-boundary.md).

## 2026-12-03 — Agent conversation migration P0 safety net (in review, EPIC-009)

- Characterization tests (`TestCharacterization*`, `services/api/internal/core/service`) pin current new-turn handling per reply mode on both ingress paths, router handoff reasons, control-generation fencing of in-flight AI runs, the auto_send gate, turn command conflicts, a staff-requested proposal surviving a new customer message, and 24 h expiry by handling state. No behavior change.
- Read-only `reply-baseline` command (`services/api/cmd/reply-baseline`) prints JSON `hexta.reply_baseline.v1`: latency, handoff rate and reasons, auto-sent counts, proposal outcomes. Not run against production.
- New epic EPIC-009. Details: [session](epics/EPIC-009-agent-conversation/sessions/2026-12-03_p0-safety-net.md).

## 2026-12-03 — Jev reads the whole conversation (local, branch `feat/ai-jev-session-context`)

- Owner decision: Jev routes on the conversation itself, not on a model-written summary (an LLM/Claude Haiku summary as Jev input was rejected). Jev gets the newest messages verbatim (`AI_JEV_HISTORY_MESSAGES` 30, `AI_JEV_CONTEXT_CHARS` 4000; shop replies clipped to `AI_JEV_SHOP_MESSAGE_CHARS` 300) plus an extractive digest of older customer messages (`AI_JEV_EARLIER_CHARS` 1500), all typed-redacted, no model call. Previously it saw only the last 6 messages. Intent and `wants_human` instructions now consider earlier unresolved complaints.
- Five multi-turn cases added to `services/ai/evals/jev_routing_vi.json`. Offline tests: 425 passed, 13 skipped (DB-backed, NOT_RUN). Live Jev accuracy with longer context and TypeSafe's state size limit: NOT_RUN.

## 2026-11-26 — Knowledge answers wired end to end (in review)

- Go maps the AI Run grounded-answer fields: AI answers stay pending for staff review with cited sources stored on the proposal and labelled on the Desk; `requires_review` candidates are never auto-sent; AI handoff reasons accepted only from the AI vocabulary. Router requeues a job when the bot is turned back on during routing.
- Durable `knowledge_sync_jobs` outbox (migrations 20261127100000/100001, backfill of active products and scripts) and a `messaging-command` job push products, active scripts and new owner-managed knowledge documents (`/tenants/{id}/knowledge-documents`, Settings › Tài liệu) to the AI knowledge store.
- pgvector image `pgvector/pgvector:0.8.1-pg17-bookworm` (Debian 12, pinned) in every Compose file, CI and the Atlas AI dev image, superuser `CREATE EXTENSION vector` (init scripts + prod `postgres-extensions` job); `messaging-command` gets `AI_RUN_ADDR`/`AI_INTERNAL_TOKEN`. Rollout runbook in README.deploy.md §10a (REINDEX, amcheck, marker; volume-recreate rollback).
- Review follow-up: prod `postgres-collation-guard` one-shot refuses to start the glibc image on an Alpine-created volume without the `HEXTA_GLIBC_COLLATION_OK` marker (fresh installs get it from `init-db.sh`); the deploy agent refuses Alpine-era releases once the marker exists. Production AI is OFF by default (`AI_PROVIDER=disabled`); missing/partial AI settings disable AI with a log line instead of failing startup; Jev without key logged and off. Stock changes enqueue product knowledge sync in their transaction; `knowledge-resync` CLI (`make knowledge-resync`); failed/stuck sync counts logged. Redaction covers lowercase/unaccented addresses, `Q1`, `số 5, đường số 7`, glued and 9-digit phones. AI migrations renamed to 20261125223600/223601 (never applied outside disposable DBs).
- Offline demo: `AI_FAKE_ROUTER=keyword`, extractive fake answers with citations, diacritic-folding hashing embeddings; Vietnamese clarify text (`AI_CLARIFY_TEXT`).
- Details: [session](epics/EPIC-002-ai-runtime/sessions/2026-11-26_ai-knowledge-integration.md).

## 2026-11-26 — Jev routing, pgvector knowledge and Claude answers (in review, AI service)

- Python AI routes with Jev (TypeSafe System One, `jev-1.14.0`, flag `AI_JEV_ENABLED`, default off) after typed PII redaction; failures fall back to the deterministic matcher, then human.
- New additive gRPC: `UpsertKnowledge`/`DeleteKnowledge`, `StartRunRequest.allow_knowledge_answer`, Run fields 20–28 (`candidate_kind`, `requires_review`, citations, handoff reason, router metadata). Old callers keep old semantics.
- `ai_runtime.knowledge_sources`/`knowledge_chunks` with pgvector (migrations 20261125223600/223601; extension in `public`, needs a pgvector image and superuser-created extension). Gemini embeddings via LangChain.
- Claude (`claude-sonnet-5-5` default) structured, cited answers labelled `generated` + `requires_review`; refusals/errors hand off. New dependency `typesafe-sdk` 0.7.5.
- Go adapter and infrastructure images are follow-ups. Details: [session](epics/EPIC-002-ai-runtime/sessions/2026-11-26_ai-jev-rag.md).

## 2026-11-26 — Overview counts exception cases (in review, integrate/mvp5-6)

- `GET /tenants/{id}/overview` adds `exceptions` (in-progress and finalized cancellation/return cases of the order cohort, `cancelled_order_value`) and `pending_cases` (open cases awaiting the owner, capped at 50). Additive JSON; no migration.
- Order value now excludes orders whose cancellation case is finalized (returns unchanged; status buckets unchanged) — implementation decision pending owner confirmation.
- Web Overview shows "Đang huỷ / trả" and "Đã chốt huỷ / trả" tiles and lists pending cases in the stuck table; Orders page opens `?order=<id>`.
- Details: [session](epics/EPIC-007-orders-workflows/sessions/2026-11-26_overview-exceptions.md).

## 2026-11-22 — One connection model across channel types (in review)

- API: `GET/PATCH /tenants/{id}/connections` list and manage every connection type (with allowed `actions` per row); per-platform list/update routes removed; type registry `types.ChannelPlatforms`.
- Web: Channels settings is one list with a type filter and an "Add connection" dialog (Facebook OAuth or Telegram Bot Token).
- Details: [session](epics/EPIC-008-integrations-deployment/sessions/2026-11-22_unified-connections.md).

## 2026-11-22 — Event contracts in code (in review, PR #93)

- `packages/shared/events`: one file per event (`MessageReceived`, `ConversationChanged`, `SendRequested`, `SendCompleted`, `HealthChanged`, `OrderConfirmed`) on the unchanged topics, one event type per topic; `catalog` maps events to topics. Order/conversation topics keep their envelope.
- API outbox relay routes by catalog through one multi-topic writer; `ingress`/`outbound` packages and API-local event types removed.
- Details: [session](epics/EPIC-005-kafka/sessions/2026-11-22_event-contracts.md).

## 2026-11-22 — Realtime inbox updates (in review)

- New SSE route `GET /tenants/{tenantID}/conversations/stream` pushes each newly stored message whole (and delivery updates), so a customer message appears in the staff member's open chat at once; the conversation list refreshes quietly. Automatic reconnect, `resync` after gaps, connection status label.
- Messages are published after commit by `ingress` (real channels) and `messaging-command` (simulator and staff replies) over Redis pub/sub to an in-process hub in the API; PostgreSQL stays authoritative. `ingress` gains `REDIS_ADDR` in compose.
- Details and evidence: [session](epics/EPIC-004-messaging/sessions/2026-11-22_messaging-realtime.md).

## 2026-11-22 — Messaging read/write split (CQRS, in review)

- Conversation reads and writes are separate in the API: query/command services, controllers and stores; writes run in the new `messaging-command` process and the public API forwards to it (`messaging.command_url`).
- `GET /conversations` now reads the `messaging_conversation_views` read model, projected from `messaging.conversation.changed` events (outbox → `hexta.messaging.conversations.v1` → projector in the `ingress` process). The list is eventually consistent; message history and turn versions still read authoritative tables.
- New migrations create and backfill the view; compose demo/prod gain the `messaging-command` service and the new Kafka topic. No HTTP contract change.
- Details and evidence: [session](epics/EPIC-004-messaging/sessions/2026-11-22_messaging-cqrs-split.md).

## 2026-11-21 — Web wireframe rollout, MVP 1–4 (in review)

- `apps/web` is bilingual (vi default, en) through dependency-free typed dictionaries; errors show the API `trace_id` as a support code; a grouped, role-aware sidebar and shared primitives back every screen.
- Screens rebuilt to the PRD 2.1 wireframes: Desk (bot/waiting/mine/all, handoff dialog, delivery-unknown state), Orders (filters, confirmation checklist, 409 reload), Work and Workflows (my work / waiting for me tabs, handoff dialog), workspace picker, invitation, operator review and members; remaining screens localized; `/` redirects to sign-in.
- API additions (backward compatible): conversation `filter=bot`, order `status`/`assignee` filters, work-item `view`, member `email` on `GET /tenants/:id/users` (teammate emails visible to members — owner to confirm).
- PRD split into `docs/specs/prd/` (index + six MVP slices).
- Details: [session](epics/EPIC-007-orders-workflows/sessions/2026-11-21_web-wireframe-rollout.md).

## 2026-11-21 — Agent context reduction (in review)

- Thesis moved to sibling repo `hexta-thesis` (history preserved); design/brand/slides/UI-UX skills moved to `hexta-design-skills`; review aliases removed. Skill catalog 27 → 18.
- `.ignore` keeps lockfiles, generated code and memory ledgers out of search; SDK `dist/`, stray `node_modules` and stale per-app lockfiles untracked/removed; SDK builds on install via `prepare`.
- AGENTS.md loads the router and memory only when the task needs them; epic index trimmed to its table with status prose in `epics/STATUS.md`.
- Details: [session](epics/EPIC-001-system-design/sessions/2026-11-21_token-diet.md).

## 2026-11-18 — Load capacity targets (in review)

- Owner-set TARGET load goals T1–T5 on two hosts (infrastructure 2 vCPU / 4 GB, applications 2 vCPU / 16 GB): 300 msg/s sustained ingress (stretch 500), 1,000 msg/s burst, 100 outbound sends/s without cross-tenant blocking, 500 staff req/s, and a 5 min Kafka outage without loss or duplicates. Baseline ~1 msg/s measured locally: the shared kafka-go writer leaves `BatchTimeout` at its 1 s default.
- Recorded in [08-operations-security.md](designs/system/08-operations-security.md#load-capacity-targets-target-owner-set-2026-11-18) with the code bottlenecks to solve; thesis Chapters 1, 3 and 4 updated. No measurement yet.
- Kafka broker: Confluent `cp-kafka:7.6.1` (KRaft, per-message fsync, no topic auto-create) is now the only broker, in `compose.prod.yml`, `prod/api.yaml` and `compose.connector-test.yml`.
- Details: [session](epics/EPIC-008-integrations-deployment/sessions/2026-11-18_load-capacity-targets.md).

## 2026-11-16 — Single-host production deployment (in review)

- `infrastructure/compose.prod.yml`, `scripts/prod.sh` and `infrastructure/README.deploy.md`: Caddy HTTPS edge for hexta.org, Postgres/Redis/Kafka, Atlas migration jobs, api, ingress, ai, connector and web on one 2 vCPU / 16 GB host.
- New connector Dockerfile; API image includes the ingress consumer.
- Details and verification: [session](epics/EPIC-008-integrations-deployment/sessions/2026-11-16_single-host-deployment.md).

## 2026-11-16 — Telegram Bot connection ([PR #71](https://github.com/TruongHoang2004/Hexta/pull/71), merged)

- Owners connect a Telegram bot with its @BotFather token, rotate the token (same bot only), and pause/resume/disconnect it in Channel settings; 1 Bot = 1 tenant via the existing partial unique index.
- Connector seals the Bot Token and a per-connection webhook secret (AES-256-GCM), registers `/webhooks/telegram/{connectionId}`, accepts private 1-1 messages only (text, or media as placeholders), and drops group/channel updates before the outbox.
- Outbound reuses the single-attempt intent flow; new failure categories `bot_blocked` and `chat_not_found`; 401 marks the bot `auth_expired`.
- Inbox: platform-aware labels and delivery reasons, generic expired banner, composer locked for inactive connections. New connector settings `TELEGRAM_WEBHOOK_BASE_URL`, `TELEGRAM_API_URL`.
- Details, design amendments and verification: [session](epics/EPIC-008-integrations-deployment/sessions/2026-11-16_telegram-bot-connection.md).

## 2026-11-15 — Facebook platform connection (PR in review)

- Owners connect Facebook Pages through Meta OAuth and a Page picker; 1 Page = 1 tenant enforced by a partial unique index. Pause, resume, disconnect and reconnect from Channel settings.
- Connector stores Page tokens AES-256-GCM sealed, subscribes/unsubscribes webhooks, and sends text through the Send API exactly once per attempt; outcomes (`sent`/`failed`/`unknown`) and `auth_expired` health flow back over Kafka.
- API records reply intents through the transactional outbox; Inbox shows delivery status, media placeholders and an expired-authorization banner.
- New topics: `hexta.outbound.intent.v1`, `hexta.outbound.result.v1`, `hexta.connector.health.v1`. New connector setting `CONNECTOR_CREDENTIAL_KEY_FILE`; API settings `CONNECTOR_URL`, `CONNECTOR_MANAGEMENT_TOKEN`, `META_APP_ID`.
- Details, deviations and verification: [session](epics/EPIC-008-integrations-deployment/sessions/2026-11-15_facebook-platform-connection.md).

## 2026-11-14 — PRD and technical-design skills

- Added `dev-prd` skill (What/Why-only PRDs, Notion persistence, 13-section structure, readiness checks) and its Claude adapter.
- `dev-design` now respects PRD scope and enumerates every schema, HTTP, gRPC and Kafka contract change with DTOs.
- Condensed the `code-review` skill under its 4,000-byte budget (wording only); instruction validator passes.
- Details and verification: [session](epics/EPIC-001-system-design/sessions/2026-11-14_prd-design-skills.md).

## 2026-11-14 — Audit hardening (PR #68, in review)

- Sessions stay DB-authoritative; auth repositories bound by interface; unused session cache binding removed (audit R6).
- `trace_id` restored in API error responses; Tracer middleware registered.
- Connection pools for GORM and the AI run store (`psycopg-pool`).
- Connector webhook acceptance no longer serializes on a global advisory lock; admission limit is approximate.
- Tenant-membership middleware on tenant resource routes; composite tenant FKs for order items and product variants.
- Elasticsearch/Qdrant moved to an optional Compose profile; indexed product full-text search.
- Legacy Gemini agent, generation types and dead draft endpoint removed.
- Transactional outbox for `order.confirmed` with a fenced Kafka relay.
- Details and verification: [session](epics/EPIC-001-system-design/sessions/2026-11-14_audit-hardening.md).

## 2026-11-03 — Production-grade AI Shopping Consultant with LangGraph and Multi-Model Adapter

- Built standardized multi-model adapter ([`hexta_ai/models/adapter.py`](file:///Users/truonghoang/orca/workspaces/Hexta/ai/services/ai/hexta_ai/models/adapter.py)) using LangChain supporting `fake`, `openai`, `google` (Gemini), `ollama`, and custom models with strict Pydantic structured output governance (`StructuredConsultantDecision`).
- Implemented multi-layered guardrails ([`hexta_ai/guardrails/validator.py`](file:///Users/truonghoang/orca/workspaces/Hexta/ai/services/ai/hexta_ai/guardrails/validator.py)) for prompt injection detection and deterministic output fact-checking (auto-correcting hallucinated prices and stripping invalid product IDs).
- Implemented catalog retrieval and live hydration service ([`hexta_ai/catalog/service.py`](file:///Users/truonghoang/orca/workspaces/Hexta/ai/services/ai/hexta_ai/catalog/service.py)) supporting keyword search, numerical price filters, attribute matching, and stock checking).
- Designed and compiled stateful LangGraph shopping consultant state machine ([`hexta_ai/graph_consultant.py`](file:///Users/truonghoang/orca/workspaces/Hexta/ai/services/ai/hexta_ai/graph_consultant.py)) with input guardrail, catalog retrieval, structured model reasoning, and output fact-checking nodes.
- Added authenticated internal consultation endpoint `POST /internal/v1/consult` in [`hexta_ai/app.py`](file:///Users/truonghoang/orca/workspaces/Hexta/ai/services/ai/hexta_ai/app.py) while maintaining 100% backward compatibility with existing gRPC and `/internal/v1/preview` simulation contracts.
- Documented full system architecture and industry benchmarks in [production-ai-consultant design](designs/2026-11-03_production-ai-consultant_design.md).
- Fixed PR #62 contract compatibility: extended `session_id` max_length to 500 characters to support 110-character composite IDs (`tenantUUID:userUUID:sessionUUID`) from Go.
- Fixed tenant catalog isolation: `CatalogService.from_customer_context` now ingests real tenant products from Go (`customer_context.products`) and prevents falling back to hardcoded sample items when an empty catalog is provided.
- Fixed guardrail message synchronization: `OutputGuardrail` now reconstructs `reply_message` when draft order prices/items are corrected, eliminating hallucinated prices from the user-facing text.
- Fixed price filter leaks: enforced hard `min_price`/`max_price` filters during fallback search and recommendation hydration (e.g. `max_price=1000` returns no items; "áo dưới 300k" never recommends 320k items).
- Configured provider limits: defaulted `max_retries=0` to prevent retry storms/rate-limit loops (3 requests on 429), set explicit 30s timeout and 2048 max tokens.
- Fixed variant mapping and pricing: `CatalogService` and `OutputGuardrail` now prioritize `variant_id` over `product_id`, prevent variant overwrites, preserve variant identifiers throughout recommendations and draft orders, and enforce real variant pricing (e.g. Size L stays 200.000đ and retains `variant_id="size_l"`, matching Go's verification map).
- Fixed total amount message synchronization: `OutputGuardrail` checks `total_adjusted` (`abs(calculated_total - original_total) > 0.01`) to reconstruct `reply_message` whenever the model hallucinated a total amount (e.g. 1đ), ensuring customer text matches verified cart totals.
- Fixed Vietnamese decimal budget parsing: `extract_price_filters` and `parse_vietnamese_price_filter` now correctly distinguish decimal separators from thousand separators (e.g. "dưới 1,5 triệu" and "dưới 1.5tr" parse as 1.500.000đ, not 15.000.000đ).
- Fixed provider configuration & factory alignment: `ModelAdapter` now honors standard environment variables `GEMINI_API_KEY`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `AI_MODEL`, `AI_TIMEOUT`, and `AI_MAX_TOKENS`, adds first-class support for `anthropic`, and safely falls back to `FakeStructuredChatModel` when provider credentials are unset or initialization fails, preventing HTTP 500 errors.
- Fixed guardrail price and policy fact-checking: `OutputGuardrail` now verifies `reply_message` across all intents (`discovery`, `refinement`, `faq_policy`) against real catalog prices and standard store policy (7-day return, free shipping for orders >= 500.000đ), reconstructing messages with verified catalog prices when hallucinated numbers (e.g. 1đ) or unauthorized policy promises are detected.
- Fixed draft order customer budget enforcement: `OutputGuardrail` and `guardrail_output_node` now enforce hard `min_price` and `max_price` filters on draft order items, rejecting expensive items (e.g. 500k polo for "dưới 300k" request) and notifying the customer that the item exceeds their requested budget.
- Verification: 99 automated tests passed (8 new unit and graph tests covering provider fallback, Gemini/Anthropic config, discovery message reconstruction, and draft order budget constraints).

## 2026-11-03 — Modular tenant inbox preview (PR #61)

- Added `/tenants/[tenantId]/inbox/preview`, tenant navigation and typed UI components with a state hook, sample data and pure queue filtering. Sample-only filters/search/drafts/customer context; existing simulator `/inbox` preserved after rebase onto `2e5f18e`.
- Lint/TypeScript/build passed; lint/build repeated after rebase. Browser acceptance remains open; [PR #61](https://github.com/TruongHoang2004/Hexta/pull/61) unmerged when checked. [Single session/handoff](epics/EPIC-004-messaging/sessions/2026-11-03_inbox-components.md).
- Owner-requested consolidation replaces this PR's four repetitive changelog entries and three session records with one of each. Original evidence at `d0e7747`; removed paths indexed in [archive ledger](ARCHIVE_INDEX.md#2026-11-03--inbox-pr-memory-consolidation).

## 2026-11-03 — AI coding instruction architecture

Owner-approved domain instructions, six workflows, canonical-route-derived Antigravity selectors and Claude import/skill adapters. Reconciled memory/skill ownership and retained API provenance, framework-generated blocks and historical records. Added a read-only structure/adapter validator and native-client acceptance procedure. [Session](epics/EPIC-001-system-design/sessions/2026-11-03_ai-instructions.md) records evidence and limits; local/in-review, no application change or merge claim.

## 2026-11-03 — Shared LangChain model integration (local/unmerged)

- Replaced three direct SDK adapters with one `providers/langchain.py`: init_chat_model, with_structured_output and ainvoke for Gemini/OpenAI/Anthropic, normalized usage and safe parsing/error handling. Added LangChain integration dependencies and updated uv.lock; underlying SDKs remain transitive.
- Preserved LangGraph, fake mode, budgets, tracing policy and paid-call recovery. Integration-specific retry settings are verified with HTTP transport mocks (Google one total attempt, others zero retries). No schema/protobuf/business changes or live calls.
- Verification: 67 offline passes/six expected DB skips; full suite with isolated Atlas-migrated PostgreSQL 73 passes/no skips. compileall/scoped whitespace passed; obsolete SDK call/import paths removed. Task-owned test container removed; app services/data unchanged.
- [Follow-up session](epics/EPIC-002-ai-runtime/sessions/2026-11-03_langchain-providers.md), [updated design](designs/2026-11-03_ai-providers_design.md) and [runbook](../services/ai/README.md). Supersedes the direct-SDK choice below; live verification/review/merge remain open.

## 2026-11-03 — Provider-backed candidate routing (local/unmerged)

- Added official Gemini/OpenAI/Anthropic async adapters and deterministic fake factory; bounded structured calls, token budgets/usage, safe errors and disabled SDK retries. Locked SDKs and updated provider env examples/ignored local settings without replacing credentials.
- Refactored the shared graph to validated classification, active script, extractively grounded facts, clarification and human branches. Explicit generation opt-in, confidence, context bounds, PII heuristics and template checks preserve Go authority. Streaming port buffers complete structured output.
- Added compatible protobuf context/provider/usage fields and regenerated Python/Go bindings. Pure run mapper centralizes conversions. Existing PostgreSQL error_code stores a fenced paid-call marker; uncertain recovery fails rather than charging again. No schema/startup migration, customer sending or unrelated messaging/config changes.
- Verification: 70 tests passed with isolated Atlas-migrated PostgreSQL, including SDK transport mocks, gRPC persistence/digest and no-paid-replay recovery; 35 affected tests passed after the final input-estimate refinement. Go smoke/bindings compile and AI vet, compileall and scoped whitespace passed. Live provider calls/production acceptance/merge NOT VERIFIED.
- [Design](designs/2026-11-03_ai-providers_design.md), [primary session](epics/EPIC-002-ai-runtime/sessions/2026-11-03_ai-providers.md), [runbook](../services/ai/README.md). Node checkpoints, quotas, live evaluation and messaging integration remain open.

## 2026-11-02 — Simulator messaging inbox and manual responsibility

- [Design](designs/2026-11-02_messaging-inbox_design.md) and [session](epics/EPIC-004-messaging/sessions/2026-11-02_messaging-inbox.md): first local EPIC-004 slice, not merged/completed.
- Added `/tenants/{tenantId}/inbox` and sidebar access: filtered cursor list, bounded history, explicit simulator input, claim, owner assignment and assigned-sale simulated reply. Preserves failed draft text; uncertain reply retries retain the original request identity across refresh.
- Added pure core values, repository-owned ORM rows, aggregate HTTP/persistence mappers, transactional service/repository and six authorized endpoints; Fx wiring and generated Swagger/route contracts updated. Thread locking and current membership/version/context gates prevent conflicting ownership and stale replies. Messages/audits commit atomically; durable keys prevent duplicate retries. No real provider/AI calls, cache, business order effects or automatic migrations at startup.
- Atlas-generated additive schema/history: threads, turns and immutable simulated messages with tenant-aware references, unique open turn and request keys. History integrity, desired/history agreement, fresh fixtures and populated pre-migration upgrade passed on disposable PostgreSQL.
- Verification: seven new PostgreSQL service cases passed with race detection, HTTP flow/validation, DI graph and Swagger contracts passed; SDK strict check and web TypeScript/lint passed. Webpack production build passed; default Turbopack hit an execution-environment internal-port restriction. Final backend/build results and exact limits in the session.
- Manual browser/mobile/two-profile acceptance, real connectors/sending, full turn lifecycle, scripts/proposals, AI, outbound reconciliation and Kafka remain open. Application migration/rebuild and review/merge are still required. Unrelated concurrent config/dev-tool/dependency-link changes preserved.

## 2026-10-28 — Focused rules with a single selection router

- [rules/README.md](../rules/README.md) now selects modules by paths and behavior changes; no mandatory inventory/full-catalog or recursive link loading. Split combined HTTP, Fx/infrastructure and errors/auth/logging modules; preserved 91 API IDs/origins, moved cache implementation detail to design context.
- Reduced AGENTS to universal/startup/session instructions and selective routing; extracted approved frontend/delivery details into conditional rule files. API catalog README is optional metadata. Full-codebase audits retain coverage through sequential module review, not simultaneous full-rule context.
- [Design](ARCHIVE_INDEX.md#pruned-2026-10-28-selective-rule-routing-design) and [session](ARCHIVE_INDEX.md#pruned-2026-10-28-selective-rule-routing) document selection/limits. Verified rule uniqueness/counts, links/fences, router coverage and whitespace; no application tests/build/migration, hook/code or live CI/merge changes. Parent state unchanged.

## 2026-10-28 — Aggregate mappers, cache redesign and root rules

- Moved the single API catalog to [rules/](../rules/README.md), rebased links and added AGENTS navigation. Added mapper ownership/purity/boundary rules and shared-manager/aggregate-policy cache design; current catalog v0.2 has 91 IDs. Preserved earlier counts as historical snapshots with follow-up notes.
- [Design](designs/2026-10-28_aggregate-mappers-cache_design.md) and [session](ARCHIVE_INDEX.md#pruned-2026-10-28-mappers-cache-root-rules) distinguish owner decisions from proposed packages/protocol. Cache proposal covers DB-only authority, bounded stale display reads, after-commit invalidation/old aliases, fill fencing, outage/crash limits and measurement before benefit claims. No new wrappers, runtime code, schema or hook implementation.
- Verification: documentation links/fences, rule ID/count/origin consistency, old catalog removal and whitespace. No application tests, benchmark, provider calls, migration apply, live CI or merge verification. Parent state/completion unchanged; unrelated local work preserved.

## 2026-10-28 — API rule catalog for owner review

- Added [modular API rules](../rules/api-service/README.md), [design](ARCHIVE_INDEX.md#pruned-2026-10-28-api-rule-catalog-design) and [EPIC-001 session](ARCHIVE_INDEX.md#pruned-2026-10-28-api-rule-catalog). 73 unique IDs across 11 catalog files: 40 existing requirements, 18 observed patterns and 15 proposed refinements.
- Derived layer/stack/pattern inventory from current API and selected early Git history; specified persistence-only repository responsibilities, SQL-free services, controller validation, explicit contracts, Atlas-only migrations/no runtime DDL, Fx/config/security/cache/error rules and future full-source assessment evidence. Recorded current deviations and owner-review choices. AGENTS remains canonical; no hook or runtime change.
- Verification: document IDs/counts, relative/source links, balanced fences and whitespace only. No application test/build/schema apply/remote CI rerun or new merge/completion claim. Existing unrelated local work preserved; draft awaits owner review.

## 2026-10-28 — Current architecture compliance audit

- Added [review](reviews/2026-10-28_architecture-compliance_review.md) and [EPIC-001 session](ARCHIVE_INDEX.md#pruned-2026-10-28-architecture-compliance); updated architecture/epic navigation. Preserved unrelated local work. No runtime code changes.
- Recorded actual layers/patterns and six OPEN findings: raw persistence errors, missing auth SQL context, dormant legacy order atomicity, incomplete core isolation, ORM-coupled DTOs and bypassed session-cache wiring.
- Fresh verification: Go 85 pass/34 DB skips and vet; SDK strict check/35 tests; web lint/TypeScript/3 date tests; Go formatting; API/AI Atlas history validation; Python 23 pass/4 skips with test loopback access. No fresh browser/race/build/DB integration/remote CI or merge claims. Review artifacts local/in-review; parent epic state unchanged.

## 2026-10-27 — Thesis-first product roadmap

- Added [roadmap](plans/2026-10-27_thesis-first-ecosystem_plan.md) using the owner's 1Dec2026 milestone and live Notion HEX-4/6, sprint and outstanding-task reads. Preserved all 13 FR/5 NFR groups, simulation limits, early capacity review and evaluation/writing buffer.
- Proposed Hexta supervised use followed by one companion app at a time, demand-driven ordering and integration after standalone value. Updated EPIC-001/session/index and canonical architecture; no Notion writes or completion transition.
- Verification: source-backed document inspection, local links/fences and git whitespace checks only. No application, paid-provider, runtime or deployment tests.

## 2026-10-27 — Product-boundary correction

- Recorded owner clarification: Hexta for orders/business operations, PostPilot for fanpage management, ViralForge for content creation. The separate Hexta Platform/Sales product split remains an unaccepted historical proposal.
- Updated proposal, canonical architecture and EPIC-001 context/session/index. Shared identity/billing and exact conversation scope remain open. Documentation only; whitespace checked, no runtime changes/tests.

## 2026-10-27 — Hexta-centered SaaS ecosystem proposal

- Recorded owner direction and [architecture proposal](designs/2026-10-27_saas-app-platform_design.md): Hexta shared platform and sales/operations, ViralForge content generation, PostPilot publishing, canonical tenants, app-owned data and explicit artifact handoff.
- Linked [EPIC-001 session](epics/EPIC-001-system-design/sessions/2026-10-27_saas-app-platform.md), epic index and canonical architecture. Detailed SSO/entitlements/contracts/events/billing remain TARGET/OPEN.
- Verification: bounded current-source/document inspection, local links and whitespace checks only. No runtime/API/schema change, application tests, deployment, PR/CI refresh or merge/completion claim.

## 2026-10-20 — Initial DDD domain discovery

- Added [domain map](designs/2026-10-20_ddd-domain-map_design.md) and [EPIC-001 session](epics/EPIC-001-system-design/sessions/2026-10-20_ddd-domain-map.md); linked architecture and epic navigation. Existing unrelated changes preserved.
- Proposed nine business contexts, candidate aggregate ownership, core/supporting classification and incremental adoption. Distinguished active foundations, legacy inventory/order behavior and target messaging/scripts. AI execution and provider adapters do not own business authorization.
- Verification: current route/service/schema/model/fake-graph inspection, documentation links/fences and whitespace checks. No runtime tests, source/API/schema changes, live PR/CI update or new delivery-completion claim.

This document consolidates all historical development changelogs for the Hexta platform into a unified, high-density reference. Individual task changelogs have been synthesized into thematic milestones to optimize readability and context loading.

---

## 2026-10-19 — Resolve PR #53 documentation conflicts

- Merged origin/main (9784695, merged PR #52) into the documentation branch without rewriting published history. Resolved four documentation conflicts by preserving new changelog entries, historical-design notices and the correct API-prefixed Swagger URL alongside the implementation baseline.
- Added a dedicated EPIC-001 conflict-resolution session and refreshed its handoff/architecture base evidence. Documentation PR #53 now targets main; parent dependency is satisfied, but documentation completion remains false until its own confirmed merge.
- Verification: no unmerged paths/markers, Markdown link/fence and metadata consistency, whitespace and remote PR mergeability checks. Runtime code is unchanged; no runtime test claim added.

---

## 2026-10-19 — Canonical agent rules and epic-scoped sessions

- **Summary:** Moved all nine engineering-rule sections from GEMINI.md to root AGENTS.md. GEMINI.md is now only a read-AGENTS.md instruction; AGENTS.md is the canonical automatic entry point and contains the complete shared rules. The canonical rules describe epic/session startup and maintenance.
- **Memory layout:** Added eight epic directories with individual context/acceptance/remaining-work READMEs, separate dated session records, explicit status/completed fields, a status index and session template. Historical PR #51 bootstrap is done based on owner-confirmed merge; PR #52 slices retain last-known review status, and future feature epics remain incomplete. A session's completion does not complete its parent epic.
- **Navigation:** Replaced the global SESSION_CONTEXT.md with a short legacy redirect and updated root/memory README and system-design references. Shared architecture modules and the consolidated changelog remain references, not a combined session context. Preserved earlier design work and unrelated files.
- **Verification:** Documentation-only: check migrated nine-section rule content, epic/index/session metadata and completion consistency, local navigation links, redirect-only GEMINI.md, and git whitespace. No application runtime changes or new runtime test claims. Delivery is being committed on codex/system-design-epic-memory as a documentation-only PR stacked on the verified-open PR #52 branch; review/merge remain pending.

---

## 2026-10-18 — Canonical system design and session handoff

- **Summary:** Consolidated the complete system design into a dated index and eight focused modules: product decisions, component ownership, actual/target DB, implemented/target HTTP, exact Protobuf/AI lifecycle, Kafka events, workflows/concurrency, and operations/security/roadmap. Existing migration CREATE TABLE definitions and actual router/Protobuf code were inspected; approved requirements and unimplemented contracts are explicitly labeled.
- **Navigation:** New root AGENTS.md and agentic-memory/SESSION_CONTEXT.md direct future sessions to the canonical pack; GEMINI.md, root README and memory README link the same entry. Historical dated designs remain intact with a supersession notice. The handoff records branch/PR baseline, actual verification limits and open product/deployment inputs without relying on chat history.
- **Corrections:** Documented current Swagger route under /api/v1/swagger/index.html and corrected the local runbook. Clarified that PostgreSQL runs are whole-graph replay, memory adapter is test-only, Go conversation worker/Kafka/providers/checkpoints/Langfuse remain absent, and legacy order AI drafts are not messaging proposals. Memory files are persistent repository context, not magically auto-loaded Markdown.
- **Verification:** Documentation-only work: compare physical catalog to migration blocks, route inventory to router, wire field tags to Protobuf and runtime semantics to store/worker; check local Markdown links, duplicate headings/fences, secret-file exclusions and git whitespace. No new runtime test outcome is claimed; baseline 22-test/Docker evidence is historical.

---

## 2026-10-18 — Durable AI runs, complete local Docker profile and Kafka draft

- **Summary:** Runtime gRPC now commits accepted simulation runs in PostgreSQL and executes them with renewable fenced leases. Added one-command local web/API/AI/PostgreSQL/Redis startup and a draft Kafka use-case design requested by the owner.
- **Files:** New AI `store.py`, `durable.py`, `migrations/001_runs.sql`, Docker `local_smoke.py` and real PostgreSQL tests. Updated app readiness/RPC factory, locked psycopg runtime, test image target, Compose schema initialization/Atlas/API/web/test services, API local config, web public-URL build arg, root build-context excludes and `scripts/local.sh`. Fixed Go cache bootstrap's missing `service.IDraftCache` provider and added Fx graph regression test. Runbook: `infrastructure/README.demo.md`. Designs/plans: durable AI runs and Kafka event backbone under `agentic-memory/designs/`, corresponding local-stack plan.
- **Decisions/walkthrough:** StartRun transaction inserts tenant/run identity plus immutable request digest before acknowledgement. A worker uses SKIP LOCKED and short transactions; request execution occurs outside DB locks. Renewal/completion require the current unexpired lease token; cancelled/finished work cannot be overwritten. An expired attempt can be recovered up to three attempts; errors are sanitized. Graceful shutdown releases owned work without spending crash-recovery budget. Python role/schema is separate from Atlas-managed public tables; Atlas public scope and revision schema are explicit. The old memory adapter is retained for offline tests only. This is whole-run deterministic replay, not LangGraph node checkpoints or exactly-once provider effects.
- **Kafka draft:** Use cases cover ingress, conversations/takeover/config/scripts, AI requests/results, proposals, outbound attempts/receipts, expiry scheduling, independent orders and projections. Includes topic keys, outbox/inbox dedup, versioning, quotas, retry/DLQ/replay, retention/PII, local versus production topology and staged acceptance tests. Owner request supersedes prior optional-broker direction; no Kafka producer/consumer is implemented in this slice.
- **Verification:** Docker AI test target: 22 tests passed including real PostgreSQL concurrent acceptance/claim, changed-input conflict, cross-tenant lookup, expired-lease recovery and old-token fencing, persisted cancellation, exhaustion and replacement-worker execution. Existing offline suite: 21 passed (DB test intentionally skipped without explicit DSN). Go bootstrap test and generated gRPC/smoke packages passed; `go vet ./internal/bootstrap` passed. Full Docker build/start completed with web/API/AI/PostgreSQL/Redis healthy and init/Atlas jobs exit 0. Docker-only smoke passed web login page, API DB/cache health, register/login and authenticated tenant create/list. Accepted run and idempotent retry survived an actual AI container restart. Web production build/TypeScript passed. Shell syntax and whitespace checks passed.
- **Limits:** Python provider remains fake, legacy Go AI draft URL disabled locally; Go conversation dispatcher/send gate, real Pancake, node checkpoints, real provider adapters, Langfuse and Kafka implementation remain pending. Local secrets are generated in ignored `.env.local`, no paid API calls/customer sends. The stack is a local built-app profile, not hot reload or a public VPS deployment. Application containers remain running; ephemeral integration-test DB is stopped.

---

## 2026-10-18 — AI bootstrap review fixes

- **Summary/files:** Updated `services/ai/hexta_ai/graph.py`, `rpc.py` and HTTP/gRPC regression tests to address the supplied review.
- **Behavior:** Strip whitespace before validating message/script fields; whitespace-only values now fail HTTP 422 or gRPC INVALID_ARGUMENT. Construct a complete protobuf candidate privately and replace the stored run only after successful conversion, so serialization failures cannot expose partial text. Preserve cancellation if an adapter raises after cancellation. Synchronize graph-level and result-level steps. Keep the task done callback as the sole normal cleanup path, including tasks cancelled before their coroutine starts.
- **Verification:** 21 Python tests passed, including parameterized whitespace rejection over both transports, consistent graph steps, and an injected protobuf serialization failure after valid candidate fields. Existing authentication/idempotency/cancellation cases remain green. Rebuilt Docker stack is healthy; HTTP smoke and real Go-to-Python gRPC smoke passed after the fixes. The unrelated pre-existing `.gitkeep` change is preserved.

---

## 2026-10-18 — Go/Python gRPC simulation boundary

- **Summary:** Implemented owner-approved internal gRPC with StartRun/GetRun/CancelRun; HTTP health/preview and frontend HTTP/SSE remain separate. This is a verified simulation boundary, not the business-worker integration.
- **Files:** [NEW] `proto/hexta/ai/v1/service.proto`, `proto/README.md`, generated Python and Go bindings, `services/ai/hexta_ai/rpc.py`, `services/ai/tests/test_rpc.py`, `services/api/cmd/ai-smoke/main.go`; [MODIFY] AI app lifespan, runtime dependencies/uv lock, Dockerfile, Compose gRPC loopback mapping, READMEs, HEX-8/9 designs and HEX-10 plan.
- **Decisions/walkthrough:** StartRun validates the authorized snapshot, hashes the request under `(tenant_id, run_id)` and schedules one async graph task; same ID with changed input returns ALREADY_EXISTS. GetRun/CancelRun authenticate metadata and qualify tenant lookup. Cancellation suppresses even a late candidate from a runner that catches cancellation. Result echoes context/control revisions for the future Go acceptance gate. Errors are sanitized. A bounded 1000-run single-process RAM registry exercises the contract; restart loses results/idempotency and capacity includes finished runs. Durable acceptance, leases/checkpoints, provider adapters, trace exporter and business send policy remain pending. Plaintext gRPC is local/private only, not a public VPS profile.
- **Verification:** 11 Python tests passed (`cd services/ai && .venv/bin/python -m pytest -q`), covering authentication, validation, tenant-qualified lookup, request idempotency/conflict, completion, capacity, sanitized failure, cancellation and late output suppression. `go test ./internal/infrastructure/ai/rpc ./cmd/ai-smoke` compiled both packages. Docker build/start passed with all three containers healthy; actual `go run ./cmd/ai-smoke` passed Go/Python auth/idempotency/candidate interoperability. HTTP smoke still passed. Lock check and Python compile passed. Initial runtime build caught missing protobuf in production dependencies; added it explicitly and rebuilt successfully. No paid inference or customer messages.
- **Verification boundary:** Full-repo whitespace check reports an existing trailing blank line in the user's `graduation thesis/assets/.gitkeep`; that unrelated change was preserved. No full-app test result is claimed. HEX-10 remains in progress.

---

## 2026-10-18 — HEX-10 local AI environment bootstrap

- **Summary:** Added an isolated local Compose stack for PostgreSQL, Redis and a fake-only FastAPI/LangGraph service. Existing Go/web configs and user changes were preserved; no provider keys, hosted tracing or real sending are used.
- **Files:** `services/ai/` (project/uv lockfile, graph, protected preview endpoint, Dockerfile, tests and HTTP smoke script); `infrastructure/compose.demo.yml`; `infrastructure/README.demo.md`; `.gitignore` excludes Python environments/test caches. Plan: `agentic-memory/plans/2026-10-18_hex-10-local-ai-bootstrap_plan.md`.
- **Decisions:** Preview is a synchronous environment probe, not the durable runs API. Only an unambiguous active exact-match script renders; unknown/ambiguous or unresolved-variable cases return human handoff. Explicit fake mode prevents accidental real inference, and tracing is disabled around the simulation graph. Containers bind localhost ports 55433/56379/58000, use a separate Compose project/DB volume and leave the database initially empty.
- **Verification:** Python 3.14.5: `services/ai/.venv/bin/python -m pytest -q` passed 6 tests. `uv lock --check --offline` passed. Compose config validation and `up --build -d --wait` passed; all three containers healthy. `python3 services/ai/smoke.py` passed over real container HTTP for simulated readiness, authenticated script preview and unauthenticated rejection. No paid/provider requests were made.
- **Limits:** Go/web, business migrations, provider adapters, durable AI jobs/checkpoints, Pancake event/send simulation and Langfuse are not integrated in this stack yet. HEX-10 stays in progress. The Compose file is local-only and is not a VPS deployment profile. Docker Desktop was started for verification; the three local demo containers remain running.

---

## Table of Contents
1. [Security, Authentication & Identity](#1-security-authentication--identity)
2. [Multi-Tenancy & Core Domain](#2-multi-tenancy--core-domain)
3. [Monorepo Architecture & Modernization](#3-monorepo-architecture--modernization)
4. [CI/CD & DevOps Automation](#4-cicd--devops-automation)
5. [Autonomous Agents & Repository Governance](#5-autonomous-agents--repository-governance)
6. [Frontend & Design System](#6-frontend--design-system)


---

## 1. Security, Authentication & Identity

### [#4] Authentication Security Hardening
- **Date**: 2026-09-12 | **Scope**: `services/api`, `apps/web` | **PR / Issue**: [#4](https://github.com/TruongHoang2004/Hexta/issues/4)
- **Summary**: Patched hardcoded JWT secrets, resolved OAuth2 CSRF exposure, and enforced strict session ownership.
- **Key Technical Decisions**:
  - **Dynamic JWT Config**: Replaced static secrets with runtime configuration (`config.AppConfig.JWT`) injected via Uber Fx.
  - **Token Type Isolation**: Added `token_type` claims (`"access"` vs `"refresh"`) to block privilege escalation.
  - **OAuth2 CSRF Defense**: Replaced static state with 32-byte cryptographic random state stored in Redis/memory with 5-minute TTL and atomic single-use consumption (`ValidateAndConsumeOAuthState`).
  - **Session Ownership Guard**: Required caller ownership checks on `/api/v1/auth/logout` before revoking sessions.
  - **Secure Token Delivery**: Prevented token exposure in URL queries by delivering auth tokens via secure cookies (`auth_token` and `HttpOnly` `refresh_token`).
- **Impacted Files**: `services/api/internal/present/http/middleware/auth.go`, `services/api/internal/core/service/auth_service.go`, `services/api/utils/jwt.go`, `apps/web/app/auth/callback/page.tsx`.
- **Verification**: `go test ./services/api/internal/core/service/... ./services/api/internal/present/http/middleware/...`.

### [#5] OAuth Account Linking & Compound Unique Index
- **Date**: 2026-09-12 | **Scope**: `services/api`, `migrations/api` | **PR / Issue**: [#5](https://github.com/TruongHoang2004/Hexta/issues/5)
- **Summary**: Resolved unique identifier collision on OAuth login and enabled multi-provider account linking.
- **Key Technical Decisions**:
  - **Compound Unique Index**: Replaced single-column index on `identities.identifier` with compound index `(provider, identifier)`.
  - **Automated Account Linking**: Associated incoming Google OAuth logins with existing `local` accounts sharing verified email addresses.
  - **Nullable Password**: Made `identities.password` nullable (`*string`), eliminating plaintext dummy passwords (`"oauth2-dummy"`) for OAuth identities.
- **Impacted Files**: `services/api/internal/core/model/identities.go`, `services/api/internal/repository/identify_repository.go`, `migrations/api/*fix_identities_provider_unique_index.sql`.
- **Verification**: Atlas migration applied, verified compound index uniqueness in integration tests.

### [#6] Frontend Auth State & Token Storage Synchronization
- **Date**: 2026-09-12 | **Scope**: `apps/web`, `packages/sdk` | **PR / Issue**: [#6](https://github.com/TruongHoang2004/Hexta/issues/6)
- **Summary**: Unified token storage across cookies and localStorage to eliminate client-server hydration mismatch and stale auth states.
- **Key Technical Decisions**:
  - **Dual Storage Persistence**: Standardized SDK `DefaultBrowserStorage` to read and write to both cookies and localStorage.
  - **SSR Hydration Safety**: Replaced client-side state flipping with `useSyncExternalStore` in `AuthNav` component.
  - **Reactive Auth Sync**: Bound Zustand `useAuthStore` to storage changes for immediate header and navigation updates on login/logout.
- **Impacted Files**: `apps/web/store/useAuthStore.ts`, `apps/web/components/auth-nav.tsx`, `apps/web/app/auth/callback/page.tsx`.
- **Verification**: `pnpm --filter web run build` (8/8 static routes prerendered).

### [#8] SDK Silent Token Refresh Interceptor
- **Date**: 2026-09-12 | **Scope**: `packages/sdk` | **PR / Issue**: [#8](https://github.com/TruongHoang2004/Hexta/issues/8)
- **Summary**: Implemented seamless HTTP 401 recovery in `@hexta/sdk` using an Axios response interceptor with token request queuing.
- **Key Technical Decisions**:
  - **Single Flight Refresh**: Implemented an in-flight promise lock (`isRefreshing`) to ensure concurrent 401s trigger only one refresh call.
  - **Pending Request Queue**: Queued subsequent requests during token refresh and replayed them upon new token arrival.
  - **Circuit Breaker**: Cleared tokens and triggered `onAuthFailure` callback if the refresh endpoint itself returned 401.
- **Impacted Files**: `packages/sdk/src/index.ts`, `packages/sdk/src/index.test.ts`.
- **Verification**: Vitest test suite (`packages/sdk/src/index.test.ts`) passed with 100% interceptor coverage.

---

## 2. Multi-Tenancy & Core Domain

### [#7] Multi-Tenant Architecture & REST APIs
- **Date**: 2026-09-12 | **Scope**: `services/api`, `packages/sdk`, `apps/web` | **PR / Issue**: [#7](https://github.com/TruongHoang2004/Hexta/issues/7)
- **Summary**: Built the core multi-tenant foundation: schema models, Redis caching, RBAC authorization, and dynamic workspace switcher UI.
- **Key Technical Decisions**:
  - **Isolated Tenant Domain**: Created `tenants` and `tenant_members` tables with roles (`owner`, `admin`, `member`).
  - **Cache-Aside Architecture**: Implemented `TenantCacheWrapper` for Redis lookups by ID and slug with automatic cache invalidation on updates.
  - **RBAC Enforcement**: Protected tenant operations via `AuthMiddleware` and role assertions in `TenantService`.
  - **SDK & Web Integration**: Exposed tenant CRUD in `@hexta/sdk` and created workspace management dashboard in `apps/web/app/(dashboard)/tenant`.
- **Impacted Files**: `services/api/internal/core/model/tenants.go`, `services/api/internal/repository/tenant_*.go`, `services/api/internal/core/service/tenant_service.go`, `apps/web/app/(dashboard)/tenant/page.tsx`.
- **Verification**: `go test -v ./services/api/internal/core/service/...`.

### [#34] Core Business Schema Migrations & GORM Models
- **Date**: 2026-10-09 | **Scope**: `services/api`, `migrations/api` | **PR / Issue**: [#34](https://github.com/TruongHoang2004/Hexta/issues/34)
- **Summary**: Implemented relational schema migrations and GORM models for Product Catalog, Inventory, Order, Customer, and Audit/AI domains.
- **Key Technical Decisions**:
  - **Monetary Precision**: Applied `decimal.Decimal` (`numeric(15,2)`) across all prices, subtotals, and discounts.
  - **Tenant Scoping**: Embedded indexed `tenant_id` on all tables for defense-in-depth data isolation.
  - **Two-Phase Inventory Tracking**: Defined `inventory_items` with available, reserved, and on-hand quantities to prevent overselling.
  - **Atlas Integration**: Generated migration `20261009180000_create_core_business_schema.sql` and validated checksums via `atlas migrate validate`.
- **Impacted Files**: `services/api/internal/core/model/{products,inventory,orders,customers,audit_logs,ai_drafts}.go`, `services/api/cmd/tools/main.go`, `migrations/api/20261009180000_create_core_business_schema.sql`.
- **Verification**: `go build ./services/api/...` and `atlas migrate validate --dir file://migrations/api`.

### [#35] Inventory Repository, Stock Reservation, and Movement Tracking
- **Date**: 2026-10-09 | **Scope**: `services/api` | **PR / Issue**: [#35](https://github.com/TruongHoang2004/Hexta/issues/35)
- **Summary**: Implemented the Inventory Management System (IMS) persistence and service layers with atomic two-phase stock reservations and movement tracking.
- **Key Technical Decisions**:
  - **Atomic Conditional Updates**: Implemented `WHERE tenant_id = ? AND variant_id = ? AND available_qty >= ?` atomic conditional SQL updates to prevent race conditions and overselling.
  - **Immutable Stock Movement Ledger**: Automatically recorded outbound fulfillment and adjustment movements within the same transaction.
  - **Uber Fx Injection**: Provided `IInventoryRepository` and `IInventoryService` in `internal/bootstrap/`.
- **Impacted Files**: `services/api/internal/repository/inventory_repository*.go`, `services/api/internal/core/service/inventory_service*.go`, `services/api/internal/bootstrap/{repository,service}.go`.
- **Verification**: `go test -v ./services/api/internal/core/service/... ./services/api/internal/repository/...`.

### [#36] Order State Machine, Pricing, and REST Endpoints
- **Date**: 2026-10-09 | **Scope**: `services/api` | **PR / Issue**: [#36](https://github.com/TruongHoang2004/Hexta/issues/36)
- **Summary**: Implemented the Order Management System (OMS) service, repository, and REST endpoints enforcing the order lifecycle state machine with stock reservation coordination and decimal pricing.
- **Key Technical Decisions**:
  - **FSM State Invariants**: Enforced lifecycle state machine (`Draft` -> `Confirmed` -> `Processing` -> `Fulfilled` / `Cancelled`) with invalid transitions returning HTTP 400 Bad Request.
  - **IMS Coordination**: Integrated with `IInventoryService` to reserve stock upon order confirmation, release upon cancellation, and permanently deduct with outbound movement records upon fulfillment. Guaranteed atomic rollback if any item fails reservation.
  - **Monetary Precision**: Applied `decimal.Decimal` across line totals, subtotal, discount, and total amount.
  - **REST Endpoints & Swagger**: Added `POST /api/v1/orders`, `GET /api/v1/orders`, `GET /api/v1/orders/:id`, `PATCH /api/v1/orders/:id/status`, and `PATCH /api/v1/orders/:id/payment` with full Swagger annotations and `response.Response[T]` DTO wrappers.
- **Impacted Files**: `services/api/internal/repository/order_repository.go`, `services/api/internal/core/service/order_service*.go`, `services/api/internal/present/http/dto/order_dto.go`, `services/api/internal/present/http/controller/order_controller.go`, `services/api/internal/present/http/router/router.go`, `services/api/internal/bootstrap/{repository,service,controller}.go`, `services/api/docs/*`, `Makefile`.
- **Verification**: `go test -count=1 -race ./services/api/internal/core/service/...`, `go build ./services/api/...`, `make swagger`.

### [#37] AI Agent Engine with Tool Calling Registry and Draft Proposal Flow
- **Date**: 2026-10-09 | **Scope**: `services/api` | **PR / Issue**: [#37](https://github.com/TruongHoang2004/Hexta/issues/37)
- **Summary**: Implemented the conversational AI Agent service and HTTP SSE handlers in Go connecting to Google Gemini API via official SDK, establishing schema-governed tool calling registry, Redis draft caching (30-min TTL), and Server-Sent Events (SSE) streaming.
- **Key Technical Decisions**:
  - **Zero Direct DB Mutations**: Enforced invariant that AI Agent never executes direct database mutations. All purchase intent is captured as an Order Draft proposal for human review.
  - **Tool Calling Registry**: Defined schema-governed functions (`search_products`, `check_stock_availability`, `propose_order_draft`) with dynamic argument extraction and multi-tenant validation.
  - **Redis Draft Caching**: Cached proposed drafts under `hexta:draft:<tenant_id>:<draft_id>` with 30-minute TTL and unique UUIDs.
  - **Real-Time SSE Streaming**: Implemented `POST /api/v1/ai/agent/converse` emitting structured events (`token`, `tool_call`, `draft_proposed`, `done`).
  - **Multi-Tenant Boundary Enforcement**: Injected and verified `tenant_id` from JWT session context into all tool executions and draft lookups.
- **Impacted Files**: `services/api/internal/infrastructure/gemini/client.go`, `services/api/internal/core/service/ai_agent_service*.go`, `services/api/internal/present/http/dto/ai_dto.go`, `services/api/internal/present/http/controller/ai_controller.go`, `services/api/internal/present/http/router/router.go`, `services/api/internal/bootstrap/{service,controller}.go`, `services/api/docs/*`.
- **Verification**: `go test -race ./...` in `services/api` (All PASSED), `go vet ./...`.

---

## 3. Monorepo Architecture & Modernization

### [#1] Strongly-Typed AI Provider Configuration
- **Date**: 2026-09-12 | **Scope**: `services/api` | **PR / Issue**: [#1](https://github.com/TruongHoang2004/Hexta/issues/1)
- **Summary**: Added strongly-typed configuration support for LLM providers (Gemini, OpenAI, Anthropic) via environment variables and YAML config.
- **Impacted Files**: `services/api/config/config.go`, `services/api/config/config.yaml`.
- **Verification**: `go test -v ./services/api/config/...`.

### [#20] Go Module Path Migration from GitLab to GitHub
- **Date**: 2026-09-12 | **Scope**: Monorepo-wide Go modules | **PR / Issue**: [#20](https://github.com/TruongHoang2004/Hexta/issues/20)
- **Summary**: Migrated all Go module declarations, protobuf bindings, Atlas schema configurations, Swagger docs, and internal imports from `gitlab.com/ecommercehub1/...` to `github.com/TruongHoang2004/Hexta/...`.
- **Key Technical Decisions**:
  - **Monorepo Go Workspace**: Preserved `replace` directives and integrated `./test` into `go.work`.
  - **Namespace Alignment**: Updated protobuf `option go_package` and regenerated identity protobuf Go bindings.
- **Impacted Files**: `go.work`, `packages/shared/go.mod`, `services/api/go.mod`, 35+ Go source files in `services/api`.
- **Verification**: `go test ./...` and `go vet ./...` passed monorepo-wide.

### [#21] Documentation Standardization & Legacy Reference Elimination
- **Date**: 2026-09-13 | **Scope**: Documentation, Makefiles | **PR / Issue**: [#21](https://github.com/TruongHoang2004/Hexta/issues/21)
- **Summary**: Removed legacy GitLab templates and references, standardized project naming to Hexta, and created technical READMEs for `packages/shared`, `infrastructure`, and `test`.
- **Impacted Files**: `GEMINI.md`, `Makefile`, `services/api/README.md`, `packages/shared/README.md`, `infrastructure/README.md`, `test/README.md`.
- **Verification**: Verified zero broken markdown references and validated make targets.

### [#18] Local Development Guide & Monorepo Onboarding
- **Date**: 2026-09-12 | **Scope**: Monorepo root | **PR / Issue**: [#18](https://github.com/TruongHoang2004/Hexta/issues/18)
- **Summary**: Authored comprehensive local development and onboarding guides in `README.md` and `docs/local-development-guide.md`.
- **Key Technical Decisions**:
  - **Execution Modes**: Documented Full Docker Compose vs Hybrid execution (local Go/Node + containerized Postgres/Redis).
  - **Port Reference Matrix**: Mapped all service ports (API: 8080, Web: 3000, DB: 5432, Redis: 6379, MinIO: 9000/9001).
  - **Environment Templates**: Added `.env.example` templates across all sub-apps.
- **Impacted Files**: `README.md`, `docs/local-development-guide.md`, `infrastructure/.env.example`, `services/api/.env.example`, `apps/web/.env.example`.

---

## 4. CI/CD & DevOps Automation

### [#3] GitHub Actions CI/CD Pipeline & Toolchain Alignment
- **Date**: 2026-09-12 / 2026-10-05 | **Scope**: `.github/workflows/`, Dockerfiles | **PR / Issue**: [#3](https://github.com/TruongHoang2004/Hexta/issues/3), [#9](https://github.com/TruongHoang2004/Hexta/pull/9)
- **Summary**: Established production CI/CD workflows for Go backend, Next.js frontend, and multi-service Docker builds with GHCR publishing.
- **Key Technical Decisions**:
  - **Backend CI (`backend-ci.yml`)**: Setup Go via `go-version-file: 'go.work'`, automated race detection (`go test -race`), `go vet`, and Atlas directory hash integrity validation (`atlas migrate validate`).
  - **Frontend CI (`frontend-ci.yml`)**: Configured Node 20 with pnpm 10, cached dependencies, built `@hexta/sdk`, checked ESLint, and compiled Next.js standalone output.
  - **Docker CI/CD (`docker-ci-cd.yml`)**: Matrix Docker Buildx for `services/api`, `apps/web`, and `Dockerfile.migrate` with GitHub Actions cache backend (`type=gha`).
  - **Build Context & Container Optimization**: Excluded `node_modules` from `.dockerignore` (reducing context from 1.83GB to 300KB) and configured `pnpm-workspace.yaml` `onlyBuiltDependencies`.
- **Impacted Files**: `.github/workflows/*.yml`, `services/api/Dockerfile`, `apps/web/Dockerfile`, `.dockerignore`, `pnpm-workspace.yaml`.
- **Verification**: All 6 CI checks passing on GitHub Actions.

---

## 5. Autonomous Agents & Repository Governance

### [#10] Automated Codebase Scout & Tech Debt Audit
- **Date**: 2026-09-12 | **Scope**: `.agents/scripts/`, `.github/workflows/` | **PR / Issue**: [#10](https://github.com/TruongHoang2004/Hexta/issues/10)
- **Summary**: Implemented scheduled codebase scanning for security risks, Go 5-layer architectural leaks, Swagger compliance, and debt markers.
- **Key Technical Decisions**:
  - **Zero Dependency Python Engine**: Implemented using pure Python 3 standard library.
  - **Semantic Issue Deduplication**: Generates deterministic SHA-256 fingerprints to avoid duplicate issue generation.
  - **Scheduled Workflow**: Configured `.github/workflows/codebase-scout.yml` to run weekly and via `workflow_dispatch`.
- **Impacted Files**: `.agents/scripts/audit_codebase.py`, `.github/workflows/codebase-scout.yml`, `agentic-memory/audits/2026-09-12_codebase-audit.md`.

### [#22] Issue Lifecycle Manager & Parallel State Synchronization
- **Date**: 2026-09-12 | **Scope**: `.agents/scripts/`, `.github/workflows/` | **PR / Issue**: [#22](https://github.com/TruongHoang2004/Hexta/issues/22)
- **Summary**: Automated issue state reconciliation, task lock management, and PR association.
- **Key Technical Decisions**:
  - **Dual-Layer Sync**: Real-time GitHub Actions trigger on PR events + 30-minute cron fallback.
  - **Zombie Task Recovery**: Automatically strips stale `in-progress` locks after 2 hours of inactivity.
  - **Signal Association**: Maps branches and commits (`task/issue-<id>-...`, `Closes #<id>`) directly to issue lifecycle states.
- **Impacted Files**: `.agents/scripts/manage_issue_lifecycle.py`, `.github/workflows/issue-lifecycle-sync.yml`.

### [#26] Autonomous PR Review Agent with Auto-Merge & Escalation
- **Date**: 2026-09-13 | **Scope**: `.agents/scripts/`, `.github/workflows/` | **PR / Issue**: [#26](https://github.com/TruongHoang2004/Hexta/issues/26)
- **Summary**: Autonomous agent evaluating open PR risk, squash-merging low-risk PRs, resolving lockfile conflicts, and escalating critical PRs.
- **Key Technical Decisions**:
  - **Risk Classification Matrix**: Evaluates blast radius (critical paths: auth, migrations, configs, module definitions).
  - **Ephemeral Rebase Worktrees**: Performs conflict resolution in isolated git worktrees (`.worktrees_tmp*`) to protect primary trees.
  - **Automated Escalation**: Labels high-risk PRs with `needs-human-review` and posts idempotent review comments.
- **Impacted Files**: `.agents/scripts/pr_review_agent.py`, `.github/workflows/pr-review-agent.yml`, `.agents/skills/pr-review-agent/SKILL.md`.

### [Gov] Issue Lifecycle Rules Standardization
- **Date**: 2026-09-12 | **Scope**: `.agents/`, `GEMINI.md` | **Task**: Standardize lifecycle rules
- **Summary**: Enforced deterministic state progression (`ready` -> `in-progress` -> `in-review` -> `done`).
- **Key Technical Decisions**:
  - **Runner Constraint**: Autonomous task runners only pick tickets labeled `ready`.
  - **Definition of Done**: A ticket is strictly considered Done only after its Pull Request is merged into `main`.
- **Impacted Files**: `GEMINI.md`, `.agents/scripts/get_next_issue.py`, `agentic-memory/rules/github-workflow.md`.

### [Gov] Issue Creator Skill & Skill Execution Protocol
- **Date**: 2026-10-05 | **Scope**: `.agents/skills/issue-creator/`, `.agents/rules/`, `GEMINI.md`
- **Summary**: Standardized ticket formulation and 4-phase execution sequence (Pre-flight, Context Loading, Execution, Artifact & State).
- **Key Technical Decisions**:
  - **Issue Formulation CLI**: Validates components, acceptance criteria, and DoD before creating GitHub issues.
  - **Execution Protocol**: Mandates pre-flight validation and context loading before any code modification.
- **Impacted Files**: `.agents/skills/issue-creator/SKILL.md`, `.agents/scripts/create_issue.py`, `.agents/rules/skill-execution-protocol.md`, `GEMINI.md`.

---

## 6. Frontend & Design System

### [#32] Default Light Mode with Seamless Dark Mode Toggle Support
- **Date**: 2026-10-05 | **Scope**: `packages/ui`, `apps/web` | **PR / Issue**: [#32](https://github.com/TruongHoang2004/Hexta/issues/32)
- **Summary**: Switched the primary interface theme to Light Mode as the default experience while preserving dark mode functionality with a responsive theme toggle mechanism.
- **Key Technical Decisions**:
  - **Encapsulated Theme Provider & Toggle (`packages/ui`)**: Implemented `ThemeProvider` wrapping `next-themes` and `ThemeToggle` component with Sun/Moon transition icons, client hydration guards, and accessibility attributes.
  - **Tailwind CSS v4 Dark Variant (`apps/web/app/globals.css`)**: Configured `@custom-variant dark (&:where(.dark, .dark *));` to ensure class-based dark mode toggling works with Tailwind utilities. Defined clean slate light theme on `:root` and dark mode properties under `.dark`.
  - **Default Light Theme Configuration (`apps/web/app/layout.tsx`)**: Configured `ThemeProvider` with `attribute="class"`, `defaultTheme="light"`, and `enableSystem={false}` to guarantee light mode renders on initial load.
  - **Interactive Toggles in Headers**: Integrated `ThemeToggle` into both `AuthNav` and the workspace dashboard header in `tenant/page.tsx`.
- **Impacted Files**: `packages/ui/src/components/theme-provider.tsx`, `packages/ui/src/components/theme-toggle.tsx`, `packages/ui/src/index.ts`, `apps/web/app/globals.css`, `apps/web/app/layout.tsx`, `apps/web/components/auth-nav.tsx`, `apps/web/app/(dashboard)/tenant/page.tsx`.
- **Verification**: `pnpm --filter "./packages/*" run build`, `pnpm --filter web run lint`, and `pnpm --filter web run build` all pass with zero errors.


### [Task] Changelog: Health Controller 5-Layer Architecture Boundary Resolution
- **Date**: 2026-10-09 | **Scope**: `packages/`, `apps/`

### [#29] Comprehensive Unit Test Suites for Critical Core Services and SDK
- **Date**: 2026-10-10 | **Scope**: `services/api`, `packages/sdk` | **PR / Issue**: [#29](https://github.com/TruongHoang2004/Hexta/issues/29)
- **Summary**: Implemented unit and integration test suites for uncovered repository operations and TypeScript SDK clients, eliminating codebase coverage gaps.
- **Key Technical Decisions**:
  - **OrderRepository Test Coverage**: Added `TestOrderRepository_CRUD` verifying transactional order creation, item eager-loading, filterable list queries, and status/payment updates.
  - **SDK Test Expansion**: Expanded `@hexta/sdk` test suite to cover tenant lifecycle methods, member invites, token clears, and API error formatting.
- **Impacted Files**: `services/api/internal/repository/order_repository_test.go`, `packages/sdk/src/index.test.ts`.
- **Verification**: `go test -race ./services/api/... ./packages/shared/...` and `pnpm --filter @hexta/sdk test --run` pass with 100% success; `audit_codebase.py` coverage findings reduced to 0.

### [Docs] Vietnamese graduation thesis LaTeX scaffold
- **Date**: 2026-10-12 | **Scope**: `graduation thesis/`
- **Summary**: Added an editable scaffold following the supplied thesis PDF's cover, preliminary pages, five chapters, bibliography and appendices.
- **Files**: [NEW] `graduation thesis/main.tex`, `graduation thesis/README.md`, `graduation thesis/.gitignore`.
- **Decisions**: Single standalone XeLaTeX source; Vietnamese Unicode and TeX Gyre fonts; centralized cover metadata; optional official logo with placeholder fallback; continuous Arabic page numbering from abstract. Content and references remain clearly marked placeholders. Margins approximate the reference rather than claim institutional compliance.
- **Walkthrough**: Edit metadata, replace placeholders, add `assets/logo.png`, and compile twice to resolve generated lists and cross-references. Examples cover figures, tables, equations and numeric citations.
- **Verification**: Static checks passed for balanced environments, unique labels and all reference/citation keys. Built-in LaTeX compiler validation requested; see session outcome for compilation status. Manual review: compile with XeLaTeX using README instructions and inspect cover, lists and chapter breaks.

### [Docs] Thesis compiler compatibility
- **Date**: 2026-10-12 | **Files**: `graduation thesis/main.tex`, `graduation thesis/README.md`.
- **Fix**: Select UTF-8/T5/Latin Modern under pdfLaTeX; load fontspec only for XeLaTeX/LuaLaTeX. Use explicit TeX font filenames to avoid relying on system font discovery.
- **Verification**: Built-in compiler invoked after edits; initial diagnostic identified missing system font lookup and prompted explicit font file configuration. Final result recorded in chat.

### [Docs] Split thesis into editable LaTeX components
- **Date**: 2026-10-12 | **Scope**: `graduation thesis/`
- **Changes**: Main document now inputs 15 files across `config`, `frontmatter`, `chapters`, `backmatter`, and `appendices`. README documents editing locations, root-file directives, image paths and local compilation.
- **Decision**: Use `input` to preserve the original page-break behavior and keep the existing main.tex entry point. No thesis content changed.
- **Verification**: Expanded component files matched the original source exactly before saving. Built-in compiler was invoked but cannot access project files (`config/preamble.tex` not found in its isolated compilation). Local XeLaTeX/MacTeX is not installed yet, so multi-file compilation remains to be verified locally or on Overleaf.

## 2026-10-19 — Proposed next-work backlog

- Compared selected live Notion requirements/tasks against router, fake graph, legacy order DTO/AI, frontend inventory and epic context. Added a prioritized plan with dependencies, acceptance criteria, existing HEX task mappings and dataset/evaluation work.
- Added an EPIC-001 session and navigation; appended current #52/#53 merge/check evidence to epic/operations notes without rewriting historical sessions or claiming target implementation.
- Verification: read-only GitHub/Notion/code checks, local Markdown targets and git diff --check. No runtime tests rerun; no external tracker writes. New planning delivery remains in-review until merged.

## 2026-10-19 — Demo-first backlog revision

- Revised the active plan at the owner's direction: defer keys, mock-data work and first-demo infrastructure dependencies; deliver vertical workspace/customer/product/order slices, then configurable responsibility handoff and factual overview. Manual conversation records follow feedback; no fake customer-send action is proposed.
- Preserved earlier scope/evidence, added a separate EPIC-001 session and updated epic/index/operations sequencing. No code or external tracker changes.
- Verification: whitespace and new local links; application tests not rerun for this documentation-only revision.

## 2026-10-19 — First manual sales demo (D1–D3, local/unmerged)

- **Outcome:** Implemented workspace selection/team, customer/product entry/edit/archive and order draft/edit/assigned-sale confirmation UI. Records persist in PostgreSQL; no key, dataset preparation, channel simulator or external sending is required.
- **Files:** Added sales service/repository/controller/DTO/types and web sales components/client; updated Fx/router, existing models, SDK error detail handling and generated Swagger. Removed the obsolete HTTP order controller/status/payment mutation routes. Added migration 20261019030000 and sales/CORS/owner-invitation checks. Updated canonical architecture/DB/API/workflow/operations docs and local runbook; progress is recorded in the EPIC-007 session.
- **Decisions:** Transactional membership/reference/actor checks, batched product locks, order versions, missing-price flags and audited confirmation replace public auto-confirm/inventory behavior. Partial phone uniqueness permits customers without phone. Primary product variant is editable; additional variants/history are retained. CORS includes bearer/workspace headers with explicit origins. Confirmed orders are read-only in this slice.
- **Verification:** Go race suite and vet; 25 SDK tests; web lint/type checks; Swagger regeneration and Atlas integrity; fresh PostgreSQL migrations and existing local upgrade; six PostgreSQL sales scenarios including concurrent confirm/edit; API/web Docker production builds and healthy runtime; local HTTP and browser end-to-end smoke through reload of a confirmed order. The inherited make migrate-diff host configuration failed on Docker-only hostname resolution; the narrow migration was scoped manually and applied/validated through Atlas without reset.
- **Handoff:** Open http://localhost:3000/orders, register/sign in and enter records through the forms. Start/rebuild with scripts/local.sh up --build -d --wait api web. Next scope is D4 responsibility handoff after demo feedback. Delivery is not merged; no broad epic/Notion completion is claimed. New-create request idempotency and full workflow/cases/dashboard remain open.

## 2026-10-19 — Explicit workspace selection before orders

- Added a standalone workspace chooser, workspace cards/create-and-open action, and Change workspace navigation. Authentication and entry links now open /workspaces. Removed automatic first-tenant/localStorage fallback; explicit tab-session selection gates management screens and clears on login/logout.
- Verification: web lint/type checks passed. Local Docker rebuild was not executed: automatic approval review failed twice at model capacity, rather than rejecting the action as unsafe. The previous demo stays running; new browser verification is pending rebuild. No backend/schema change. See the dedicated EPIC-007 session; delivery remains incomplete/unmerged.

## 2026-10-19 — Tenant-first framework plan

- Captured owner-confirmed tenant hierarchy and commercial boundary: customer registration request requires Hexta approval; owners invite employees by email and recipients accept before access. Added a source-grounded plan for distinct platform/applicant/member authority, nested business routes, approval and invitation lifecycle, migration risks and acceptance criteria.
- Preserved existing sales code and all uncommitted work. Current direct create/add-member/plan mutation behavior is explicitly a gap; no payment engine, email provider, production capability or implementation completion is claimed. Updated EPIC-001 primary session, cross-epic handoff/index and canonical product/architecture decisions.
- Verification: read-only code inspection, local links and git whitespace. Planning only; no application tests/build or external tracker changes.

## 2026-10-19 — Tenant-first foundation (local/unmerged)

- **Outcome:** Account hub /tenants precedes tenant-qualified orders/catalog/settings. Customers apply; Hexta operator approval provisions owner access atomically. Owners issue email-addressed private invitations; matching recipients explicitly accept before membership.
- **Files:** [NEW] onboarding model/repository/service/controller/DTO/tests, additive migration 20261019040000, trusted operator CLI, web application/review/invitation/settings pages and client. [MODIFY] router/Fx, tenant commercial guard, SDK/generated dist, Swagger, Dockerfile, shell/auth navigation, Python smoke source and local runbook. See the [primary implementation session](epics/EPIC-001-system-design/sessions/2026-10-19_tenant-first-implementation.md).
- **Decisions/walkthrough:** Apply stores pending state; operator review locks request and provisions tenant/owner in one transaction. Invitations store only token digests, default seven-day expiry, serialize tenant before invitation and require explicit accept. Manual links clearly say no email sent. Path tenant context replaces tab selector state; old direct create/add/global sales and legacy AI routes are unregistered. Existing data remains intact; owner plan/status writes rejected.
- **Verification:** Full Go race suite/vet; isolated HTTP onboarding workflow; eleven PostgreSQL sales/onboarding scenarios including concurrency; 25 SDK tests; web lint/type checks; regenerated Swagger and Atlas integrity; six fresh migrations and existing-volume upgrade. Browser checked pending application/no extra access, existing tenant navigation and confirmed-order persistence. Revised Python smoke syntax passes; runtime not rerun. Final Docker rebuild result is recorded in the session.
- **Limit:** Automatic approval review rejected a temporary live operator grant for missing explicit privilege-change authorization; no grant executed. Live review/accept verification remains pending, separate from passing isolated tests. Email/payment/provider integrations and expanded workflows remain deferred. No commit/PR/merge or external tracker completion claimed.

- **Final runtime:** API/web production rebuild passed; web/API/PostgreSQL/Redis healthy, init/migrate exited successfully. Final browser reload verified chooser, nested orders/data preservation and manual-invitation notice; disposable test DB stopped. Operator binary presence checked without granting access.

## 2026-10-19 — Theme-aware Hexta logo

- [NEW] apps/web/public/brand/hexta-light.png and hexta-dark.png: approved generated transparent PNGs, retained unchanged. [NEW] apps/web/components/brand-logo.tsx: accessible shared logo with CSS theme switching and a fixed frame for transparent margins.
- [MODIFY] landing navigation/footer, login/register, workspace shell and invitation entry replace placeholder branding. Existing sales/onboarding edits preserved. No API/schema changes.
- Verification: web lint and tsc --noEmit passed; git diff --check passed. Browser checked landing light/dark switching and dark login on local dev server. Authenticated workspace not runtime-tested.
- Manual check: open home, toggle theme, then visit login/register and tenant/invitation headers. Local/unmerged; see [session](ARCHIVE_INDEX.md#pruned-2026-10-19-theme-aware-branding).

## 2026-10-19 — Icon-only Hexta favicon

- [NEW] apps/web/public/brand/hexta-icon.png: transparent icon-only master generated with ImageGen from approved logo; no wordmark. [NEW] apps/web/app/icon.png: 192px PNG. [MODIFY] apps/web/app/favicon.ico: 16/32/48px frames replace starter favicon. Sharp handles resize/format packaging.
- Next.js discovers icon files and emits versioned metadata links; no runtime theme hooks. Blue emblem works on light/dark tabs.
- Verification: web lint, tsc --noEmit and git diff --check passed. Browser confirmed both icon links and rendered PNG. ICO frame directory validated. Manual check: refresh/open tab and confirm blue Hexta emblem.
- Local/unmerged; [session](ARCHIVE_INDEX.md#pruned-2026-10-19-brand-favicon).

## 2026-10-19 — Demo PR and manual test handoff

- Package the latest icon/favicon assets with their existing memory and add infrastructure/TESTING.demo.md, linked from the runbook and affected epics. The checklist covers setup/resume, tenant boundaries, incomplete drafts/confirmation, validation/concurrency, approval authority, invitations and issue reporting. No new business behavior or live operator grant.
- Verification: current web lint/TypeScript checks, icon file format inspection and whitespace validation. Prior implementation test evidence remains scoped to its recorded snapshot. Manual scenarios are pending human execution; delivery review/merge remains open. See the primary handoff session for PR evidence.

- **Publication:** dc37ab3 commits latest icon/checklist; 0cf11e0 incorporates main with no application content changes. [PR #54](https://github.com/TruongHoang2004/Hexta/pull/54) opened and attached; mergeable, CI pending at publication. Manual acceptance/merge remain open.

- **Evening-test runtime:** rebuilt current API/web successfully; all required services healthy. HTTP icon/favicon content byte-matches the committed assets; existing demo data retained.


## 2026-10-19 — Thesis continuation from Notion

- Summary: populated the existing Vietnamese LaTeX abstract, five chapters, two appendices and bibliography from Notion rationale/PRD/HEX-3/HEX-5 and inspected repository evidence.
- Components: nine modified files under `graduation thesis/`; [session](ARCHIVE_INDEX.md#pruned-2026-10-19-thesis-continuation), epic summary and index updated.
- Decisions/walkthrough: replaced placeholders within existing sections; retained main/preamble/metadata/cover/contents and all heading order. Separate target messaging/workflows from implemented code, historical checks and unmeasured AI outcomes. No architecture/API/schema change.
- Verification: desktop LaTeX compilation succeeded; Python comparison against HEAD confirmed every existing chapter/section/subsection unchanged and all citation keys resolved. Preview opening queued. No exported PDF/page-image visual QA or fresh application test run; final pagination requires author review.
- Delivery: local/unmerged; personal details, academic literature and empirical evaluation remain.

## 2026-10-19 — Thesis author correction and UET emblem

- Summary: removed thesis bibliography/citations because Notion records the author's own thinking. Left related work, experiment data/scenarios, evaluation, abstract and conclusion/future-work empty; removed unsupported historical-test narrative, proposed methodology and editorial equation. Body placeholder instructions removed.
- Components: existing graduation thesis TeX sources; new assets/logo.png; metadata provenance comments; [session](epics/EPIC-001-system-design/sessions/2026-10-19_thesis-evidence-logo.md) and epic/index updates. No architecture/schema/API change.
- Decision/walkthrough: preserve every existing chapter/section and the references include, but references.tex emits no content. Original SchoolLogo macro loads the official UET-site emblem at its existing size. No replacement document, exported PDF or new tab.
- Verification: desktop compilation of the saved main.tex succeeded; heading comparison against HEAD and absence of citations/bibliography/body placeholders passed. Downloaded 512px emblem visually inspected. Main/preamble/cover/contents unchanged. Full rendered-page review and application tests not run.
- Delivery: local/unmerged; missing author inputs and empirical results intentionally remain blank.

## 2026-10-19 — Remove thesis installation/use appendix

- Removed the installation include from existing main.tex and deleted appendices/installation.tex; removed chapter 4's dangling reference and README inventory entry. Owner expects cloud users to work through the UI; deployment completion is not claimed. Other thesis structure/formatting preserved.
- Verification: built-in compilation of the saved main.tex succeeded. Document-only edit; no application tests or separate PDF export.
- [Session](epics/EPIC-001-system-design/sessions/2026-10-19_thesis-remove-installation.md): local/unmerged, in-review; completed false.

## 2026-10-19 — Thesis delivery preparation

- Consolidated the owner-approved thesis changes on codex/thesis-content from origin/main 5a1e719. PR #54 already merged with successful CI; no application changes included.
- Verification: current thesis project compiled through the open chapter; git diff --check passed. [Delivery session](ARCHIVE_INDEX.md#pruned-2026-10-19-thesis-delivery) records scope and merge authorization. PR merge state is authoritative for completion.

## 2026-10-19 — Live Notion/code reconciliation

- Compared all 42 task rows and acceptance criteria with current routes/services/tests and delivery memory. Added per-ticket assessment/next plan plus primary epic session; proposed HEX-15/16 initial-scope closure, HEX-10 setup review and partial progress for broad DB/API/UI/testing tasks. No Notion status/task writes.
- Reverified PR #54 merge and successful checks, and #52/#53/#55 merge evidence. Updated current epic/design navigation without rewriting historical sessions or claiming full MVP/research completion. Priority remains manual acceptance/fixes, versioned work handoff, factual overview, then manual conversation; keys/mock data remain deferred.
- Verification: live Notion schema/query (42 rows, has_more=false), remote PR facts, actual source inspection, local report links and whitespace. No application test reruns, account grants or implementation changes. Report delivery remains local/unmerged.

## 2026-10-19 — Repair current Notion sprint

- Owner authorized fixing the empty Sprint 2. Linked existing HEX-27/23/20/18 for 19–25 October, set partially implemented tasks/sprint in progress, added weekly scope and current sprint goal/deliverables without rewriting umbrella acceptance or historical completed tasks. No duplicate tasks or key/mock-data commitments.
- Verification: six successful remote updates followed by fetching sprint and four tasks; reciprocal relations, dates, notes and current plan confirmed. No application code/tests or privileges changed. See the primary repair session; local memory remains unmerged.

## 2026-10-20 — Delegated manual browser evidence

- User requested a subagent for local UI testing/screenshots. Nine bounded tenant/catalog/order/price cases passed; eight JPEGs retained under EPIC-007 evidence. Test-only customer/product and two confirmed orders retained.
- Verification: existing Docker stack healthy; browser create/edit/reload, empty draft, quantity 2 × price 10, confirmation/read-only reload, missing-price rejection and explicit-zero confirmation. No application failures in executed cases; remaining checklist NOT RUN. No automated test reruns, grants, code changes or downstream-effect audit.
- [Session](epics/EPIC-007-orders-workflows/sessions/2026-10-20_manual-browser-testing.md), epic/index and operations verification updated; local/unmerged, parent epic unchanged.

## 2026-10-20 — D4 configurable workflows and responsibility handoff

- Summary: implemented local versioned sequential workflow/work-item vertical slice on codex/order-workflows. Owners publish ordered steps and explicitly create work from confirmed orders; responsible employees hand over directly or await nominated acceptance; owners reassign/unassign, and final responsible employees complete work. Earlier versions/history persist.
- Components: [NEW] repository/workflowmodel, workflow repository/service/types/DTO/controller and tests; Atlas migration 20261020075908_order_workflows; typed web workflows service, Work/Workflows forms/pages. [MODIFY] Fx/router/CORS wiring, schema loader/generated Swagger, tenant navigation/order link, manual checklist and architecture/epic records. [Design](designs/2026-10-20_order-workflows_design.md), [session](epics/EPIC-007-orders-workflows/sessions/2026-10-20_order-workflows.md).
- Decisions/walkthrough: immutable ordered versions pin running work; waiting retains old responsibility until acceptance; owner assignment cancels nomination without advancing; row locks plus expected_version append one event transactionally. Durable creation UUID/hash replays exact requests and rejects changed payloads. Composite tenant FKs and pinned-step FK protect links; no stock/payment/message/order effects. Latest 100 events displayed, older events retained. Model-only repository subpackage avoids existing logging/DTO import cycle.
- Verification: API/shared Go race suite and vet passed; seven real PostgreSQL workflow cases passed, including acceptance/reassignment race, same-key creation concurrency and real Atlas constraints. Isolated HTTP validation/actor/transition test passed; CORS regression passed. Web lint/types and Docker API/Next.js production builds passed. Swagger regenerated with all prior JSON contracts semantically preserved. Atlas integrity, seven fresh migrations and existing demo upgrade passed. Disposable test container stopped/automatically removed; demo volume/services retained. Browser evidence pending at this entry.
- Reproduce: run scripts/local.sh up --build -d --wait api web; owner opens Workflows to publish steps, then Work to select confirmed order/member. Follow the D4 section of infrastructure/TESTING.demo.md. PostgreSQL tests use an isolated SALES_TEST_DATABASE_URL; actual-schema tests additionally require WORKFLOW_MIGRATION_DATABASE_URL with Atlas migrations applied.
- Delivery: owner authorized a scoped local commit; unmerged, parent epic remains in-progress. Existing unrelated reconciliation/evidence edits preserved. No issue/Notion lifecycle updates, cancellation/return/D5 or messaging scope.

- D4 browser follow-up: NOT RUN. IAB unavailable/empty inventory; native Chrome getApp returned no usable UI state and was interrupted after ~302 seconds. No D4 screenshots or browser mutations; prior sales screenshots do not verify D4. Automated/API/PostgreSQL/build evidence above is unchanged. Browser verification and review/merge remain open.

## 2026-10-20 — Current code ERD

- Added system/09-current-erd.md and editable Mermaid overview for af06cf4: 21 public business tables plus Python ai_runtime.runs, complete relationship overview and four all-column domain diagrams. Linked canonical design/database navigation and primary EPIC-001 session.
- Verified 22 tables/215 columns by parsing seven Atlas API migrations plus Python 001 and applying sales ALTER overlays; reviewed FK/unique constraints and GORM column mappings. Solid/dashed lines explicitly distinguish physical/application references; no invented users/future tables. No live row inspection, schema/code changes or application test rerun. Documentation is local/unmerged; epic states unchanged.

## 2026-10-20 — Atlas-only migrations for all current services

- Summary: configured root Atlas environments and desired SQL for API/public and AI/ai_runtime. Preserved existing API history; new guarded AI migration adopts compatible existing runs without losing data. Removed Python startup DDL, old SQL/config paths and all Go test AutoMigrate calls. Models remain persistence mappings, not runtime schema mutators.
- Components: root atlas.hcl, migrations/schema and migrations/ai; Docker migration image/Compose/API+AI+test migration gates; Make/script api/ai/all workflow; Go PostgreSQL/Atlas fixture helper, Python startup/adoption tests, CI and AGENTS/runbooks. Existing raw database-URL startup log removed. [Design](designs/2026-10-20_atlas-all-services_design.md), [session](epics/EPIC-003-local-docker/sessions/2026-10-20_atlas-all-services.md).
- Decisions: independent revision schemas; explicit job credentials; preflight every target/required URL before apply; compatible AI table shape validated rather than blind baseline. API never allows dirty. Test DBs are generated/disposable and migrated through actual histories; no SQLite substitute. SQL desired schemas avoid inherited GORM schema drift.
- Verification: API/shared PostgreSQL race suite and vet passed; 27 host and Docker Python tests passed, including legacy retention/incompatible rejection/independent histories/readiness-only startup. Atlas integrity, fresh and populated upgrade, repeat no-op, public Make apply/status and API/AI zero-drift passed. Local five-service stack healthy, init/API/AI migration jobs exit 0; tenant/order/customer/run aggregate counts unchanged. Shell syntax/YAML/whitespace checks passed. Initial permission/dev-schema/Compose-wait/test-path/SSL issues were corrected and affected checks rerun.
- Delivery: local/uncommitted/unmerged on codex/atlas-all-services. No HTTP/RPC/business schema change, provider action, production provisioning or tracker state update; earlier unrelated ERD/reconciliation/evidence preserved.

## 2026-10-20 — Publish workflow and Atlas PR

- Created [PR #57](https://github.com/TruongHoang2004/Hexta/pull/57) against main for D4 and Atlas-only service migrations. Rebased unpublished commits onto current main to exclude already-merged thesis work; application code unchanged. All 23 unrelated local files restored with hash verification and excluded from commits.
- Verified PR OPEN/non-draft and initial backend/frontend/container/lifecycle checks in progress on 74dd65a; no passing-CI or merge claim. D4 browser acceptance remains NOT RUN. Primary sessions now in-review/completed false; metadata publication follows separately.

## 2026-10-20 — Post-merge syntax and engineering-rule audit

- Verified PR #57 merged as 2abd305 with green CI and tracked source equality to origin/main. Added [review](ARCHIVE_INDEX.md#pruned-2026-10-20-code-rules-audit-review) and [EPIC-001 session](epics/EPIC-001-system-design/sessions/2026-10-20_code-rules-audit.md); appended merge corrections and evidence to epic/design summaries, preserving earlier history and unrelated local work.
- OPEN findings: predictable JWT fallbacks, browser-readable refresh tokens, four Swagger envelope declarations, legacy AI service boundaries, 13 SDK explicit any occurrences and 31/135 Go files needing gofmt. Principal findings predate #57; no application code changed.
- Fresh verification: Go vet/default tests, web lint/tsc, SDK 25 tests, AI 23 tests, 13 Python AST parses, Atlas integrity, shell/YAML syntax and whitespace pass. Four AI DB tests and Go DB fixtures skip without database URLs. Initial gRPC bind restriction resolved by permitted rerun. Merged CI is separate evidence; no fresh DB/race/build/browser acceptance claim.
- Next: coordinated auth hardening first, then contract/type/architecture/format cleanup. Review/session local/unmerged; no parent epic completion or external tracker transition claimed.

## 2026-10-20 — Delegated rule-compliance implementation

- **Summary:** Implemented audit R1–R6 through auth/Swagger, SDK/browser, legacy AI and formatting/logging/CI subagents on codex/rules-compliance; independent cross-module review corrected logout failure/refresh races and duplicated Swagger path prefixes. No commit/PR/deployment or schema change.
- **Components:** config/auth/main and HTTP DTO/controller/generated docs; SDK source/tests/builds and two browser logout callers; legacy AI repository/domain/provider/transport boundaries and Fx graph; formatting guard/backend+frontend CI; canonical AGENTS paths/security rules. Shared old repository test helper now provisions disposable Atlas databases.
- **Decisions:** API/SDK upgrade together to HttpOnly refresh-cookie contract; missing explicit separate signing keys fail closed. Logout failure preserves retry state and displays an error; confirmed logout fences/drains refresh. Legacy AI routes remain unregistered, with no new messaging/sending capability. Session-based prior refresh validity is retained; no per-token revocation added.
- **Verification:** full Go race suite80 top-level PASS, 11 packages, zero skips/failures against isolated PostgreSQL; subsequent Swagger contract race test and vet PASS; SDK35 tests, strict/no-any guard/build, web lint/tsc, all145 Go-file formatting, tracked guard, shell/YAML syntax, Atlas histories and whitespace PASS. Independent review resolved both introduced findings. Temporary test database removed; demo data preserved. No browser E2E or remote CI/production rollout.
- **Walkthrough/handoff:** [Primary session](epics/EPIC-001-system-design/sessions/2026-10-20_rule-compliance-fixes.md) documents ownership, checks, compatibility and limits; [audit follow-up](ARCHIVE_INDEX.md#pruned-2026-10-20-code-rules-audit-review) preserves findings/history. Artifacts local/unmerged, completed false; parent epics remain incomplete.

## 2026-10-21 — Compliance PR publication

- Prepare API/SDK cookie auth, explicit JWT configuration, Swagger, legacy AI boundaries and CI guards for review; preserve pending design/audit/browser-test text records in a separate documentation commit; screenshots remain local and excluded from publication. See [publication session](epics/EPIC-001-system-design/sessions/2026-10-21_compliance-pr.md) and [implementation details](epics/EPIC-001-system-design/sessions/2026-10-20_rule-compliance-fixes.md).
- Fresh verification: Go race/vet PASS (default PostgreSQL skips), SDK strict guard/35 tests/build PASS, web lint/tsc PASS, Atlas API/AI integrity and formatting/diff checks PASS. Historical database-backed checks remain separately attributed; browser E2E and production build not rerun.
- Compatibility: upgrade cookie-auth API and SDK together; configure distinct signing keys of at least 32 bytes and an explicit same-site frontend origin. Review/CI/merge remain pending; no parent epic is marked done.

2026-10-22 publication: [PR #58](https://github.com/TruongHoang2004/Hexta/pull/58) is open/non-draft against main; initial backend/frontend/Docker CI in progress at ab053d5, lifecycle check passed. [Publication session](epics/EPIC-001-system-design/sessions/2026-10-21_compliance-pr.md) is in-review/completed false. Screenshots excluded and kept local; review/merge and parent acceptance remain pending.

## 2026-10-23 — Small demo work units and compliance merge reconciliation

- **Summary:** [NEW] [nine-unit plan](plans/2026-10-23_demo-work-units_plan.md) and [EPIC-007 session](epics/EPIC-007-orders-workflows/sessions/2026-10-23_demo-work-units.md). Six acceptance units precede three conditional owner-overview units; each has scope, dependencies, acceptance, files and a copyable prompt.
- **Decisions:** verify existing features before adding replacements; preserve operator/browser NOT RUN gates; isolate parallel accounts/records/branches and serialize shared runtime/memory integration. No subagents launched or application changes.
- **Delivery:** GitHub verified owner-reported PR #58 merge into main as 656a6c4 at 2026-10-23T11:07:01Z. Six returned checks on head 2504d69 succeeded. [MODIFY] epic READMEs/index, publication follow-up and operations module; parent epics remain incomplete.
- **Verification:** source/checklist inspection and remote PR/check metadata; documentation whitespace/link checks only. No application tests or fresh browser results. Existing screenshot files preserved locally/untracked. Planning artifacts remain unmerged/in-review.

## 2026-10-23 — Delegated acceptance and owner overview

- **Summary:** [NEW] overview API/repository/service/types/DTO/controller, Fx wiring and generated Swagger; owner overview route/component/typed client/date helpers/tests. [MODIFY] tenant nav, selected order/work query handling, frontend test script/CI, router contract fixture and canonical API/workflow/operations modules. [Contract](designs/2026-10-23_owner-overview_design.md), [nine-unit execution/session index](epics/EPIC-007-orders-workflows/sessions/2026-10-23_work-unit-execution.md).
- **Decisions:** owner/current-membership checks and all matching count/row queries share one read-only REPEATABLE READ snapshot; independent creation cohorts, current responsibility versus nomination and unassigned subset semantics are explicit. No schema/cache/payment/AI/channel changes. UI request generations and persistent initial-error guards protect linked detail context.
- **Review:** independent review found and verified corrections for order-editor initialization and failed-link blank-editor context. Integrated regression found the old RegisterRoutes test signature; corrected and rerun. No unresolved actionable static findings.
- **Verification:** focused auth/SDK, sales6, invitation4, access4, workflow8 and overview6 checks passed (overlap is not a distinct-test total). Integrated Go race suite+vet with explicit disposable Atlas PG passed; web lint/types, date3 tests and final Docker default Next.js/API builds/start passed. Root browser verified bounded sales/order/work/overview paths and tenant switching. Remaining unrun cases are explicit; no parent/merged completion claim.
- **Limits:** existing demo data preserved and unrelated occupied ports avoided via temporary13000/18080 override. Dual-profile invitation/acceptance, operator, full browser auth/storage and mobile checks remain open. Automatic approval review rejected archive confirmation; the UI later showed the new test customer archived despite the cancellation attempt. Further archival stopped; test product remains active. Screenshot preview and private runtime files remain local, excluded from publication.

Draft overview delivery: [PR #59](https://github.com/TruongHoang2004/Hexta/pull/59), OPEN/draft against main at implementation3537e37. Initial backend/frontend/Docker CI in progress, lifecycle passed; [execution record](epics/EPIC-007-orders-workflows/sessions/2026-10-23_work-unit-execution.md) retains exact evidence/manual/approval gaps. Review/merge pending; no completion transition.


## 2026-10-28 — Prune obsolete/noisy project memory

- Owner-authorized source-backed cleanup removed 89 Markdown files (28 plans, 27 reviews, 12 designs, 5 per-task changelogs, 4 older audits, 13 superseded/admin sessions). [Archive ledger](ARCHIVE_INDEX.md#2026-10-28--source-backed-memory-pruning) records exact originals, replacements, Git/consolidated-draft recovery and hashes; this entry does not repeat their obsolete implementation instructions.
- Preserved active PR #59 work/acceptance evidence, open issue #56, current source review, detailed mapper/cache proposal, latest product roadmap and canonical contracts. GitHub verified pruned issue closure and PRs #9/#11/#52–55/#57/#58 merged; #59 remains OPEN/draft. No CI-success, runtime-test or parent-completion inference.
- Compacted memory/epic/system navigation and repeated architecture/operations status; legacy rules are short compatibility redirects. Updated historical links and canonical Kafka runbook reference; root rules retain all 91 IDs and selective loading. [Primary cleanup session](epics/EPIC-001-system-design/sessions/2026-10-28_memory-pruning.md) owns verification/limits. No application, dependency, schema or screenshot change.


## 2026-10-28 — Publish rules and memory cleanup for review

- Prepared isolated docs branch from current main, excluding overview application changes/screenshots while retaining referenced acceptance documents and main's newer audit. [Publication session](epics/EPIC-001-system-design/sessions/2026-10-28_rules-memory-pr.md) records validation and eventual PR identity. No runtime test or parent completion claim.

Publication: [PR #60](https://github.com/TruongHoang2004/Hexta/pull/60) OPEN/non-draft against main from codex/rules-memory-cleanup; connector creation 403 recovered via authenticated CLI, artifact attached. CI/review/merge not claimed complete; archive recovery uses shared main d09083c.


## 2026-11-03 — Direct platform connector design

- [NEW] [Design](designs/2026-11-03_connector-service_design.md) and [session](epics/EPIC-008-integrations-deployment/sessions/2026-11-03_connector-design.md). [MODIFY] EPIC-008 scope/index, related messaging/Kafka epics and system modules to supersede Pancake ingress with the direct connector decision.
- Proposed Go capability interfaces, fixture-first plugins, durable receipts/outbox, poll checkpoint fencing and normalized Kafka contract; API retains business authority. Historical imports do not trigger AI; at-least-once delivery requires consumer deduplication.
- Verification: source/document inspection, whitespace and local-link checks. Application/integration/live checks NOT_RUN (design only); direct Meta docs returned 429. Implementation, operational parameters and merge remain open. No application or generated files changed.


## 2026-11-03 — Connector redesign after owner rejection

- Marked original connector design REJECTED and preserved its history; corrected canonical navigation/authority notes. Added [Omni Bridge-based proposal](designs/2026-11-03_connector-omni-bridge_design.md) and [session](epics/EPIC-008-integrations-deployment/sessions/2026-11-03_connector-omni-review.md).
- Read local Omni Bridge plugins, base embedding, service interfaces, registry, webhook/sync and outbound listener. Proposal adapts inbound to Kafka; private libraries/reference source are not copied. Direct Kafka ACK replaces mandatory receipt/outbox as a proposed first-slice tradeoff, not an approved contract.
- Verification: static source inspection and documentation whitespace/relative-link checks. Application/live tests NOT_RUN. No reference repo or application code modified; no deployment/merge.


## 2026-11-03 — Shopping consultant Go SSE and Next.js integration (local/in-review)

- Added internal HTTP consult adapter/config, safe bounded transport, Fx binding,
  current tenant/catalog gates and named message/products/draft_order/quick_replies
  SSE at authenticated POST /api/v1/ai/converse; regenerated Swagger.
- Added member Storefront, floating Markdown/product/draft widget, POST SSE parser,
  quick replies and explicit sales checkout review/confirmation. Reused SDK,
  shared UI and sales services; react-markdown is the sole added runtime dependency.
- Tests: Go race suite and vet pass; web lint/build pass; 4 standalone SSE tests
  pass. Global gofmt check finds existing config/config_test.go formatting debt.
  Live Python, isolated DB and browser acceptance NOT_RUN; checked-in Python has
  no consult endpoint. No deployment/merge/completion claim.
- [Session](epics/EPIC-002-ai-runtime/sessions/2026-11-03_shopping-consultant.md)
  records impact, choices, test commands and handoff; [HTTP contract](designs/system/04-http-api.md#shopping-consultant-integration--local-2026-11-03)
  records URL/token setup, event data, bounded catalog and member-only scope.

Publication follow-up: [PR #62](https://github.com/TruongHoang2004/Hexta/pull/62) OPEN/non-draft against main from `codex/shopping-consultant-review`; integration checks repeated on main 009c117 plus scoped changes. Unrelated local edits excluded; live acceptance, CI and merge remain unverified.

2026-11-03 PR #62 CI follow-up: removed one trailing blank line via gofmt in services/api/config/config_test.go, fixing the formatting gate reported by Backend CI run 41579328602. Whole-repo formatting plus focused config race tests/vet pass; fresh remote CI remains pending. No behavior or workflow change.

2026-11-03 PR #62 CI follow-up: after Go/Atlas checks passed in run 41597517521, fixed AI test-image collection failure by copying smoke.py into only the Dockerfile test target. Image build and container offline suite pass (67 passed, six DB skips); production target unchanged and fresh CI DB acceptance pending.

2026-11-03 PR #62 owner-review follow-up: preserve variant labels in AI snapshot,
verified cards, drafts and checkout; deduplicate variant recommendations; resolve
legacy checkout IDs only when unambiguous; accept base/full consult URLs and proxy
prefixes. Scoped Go race tests/vet, global gofmt, Swagger regeneration, SDK/web
build/lint and seven standalone Node tests pass. New CI and live/browser acceptance
remain pending; [session](epics/EPIC-002-ai-runtime/sessions/2026-11-03_shopping-consultant.md) records compatibility details.
## 2026-11-03 — Direct Facebook connector ingress (local, in review)

- Added `services/connector`: BasePlugin/capability registry, signed batch webhook, trusted connection management, durable receipt/event outbox, fenced Kafka relay and sync framework. Added shared ingress JSON v1/Kafka transport and separate Atlas connector ownership; kafka-go is the new transport dependency.
- API consumer commits dedup/current-binding checks with received inbox messages before offsets. Web distinguishes Facebook from simulation and blocks simulated input/replies on real threads. No live send, AI scheduling, Facebook fetch or user provisioning claim.
- Final owner decision combines separate I/O service, durability/Kafka and Omni Bridge-style base/plugin behavior; direct Facebook supersedes Pancake. Local PostgreSQL/Kafka E2E and scoped race/vet/migration/frontend checks passed; live Meta and full crash/outage matrix remain NOT_RUN.
- Run/recover/configure: [connector runbook](../services/connector/README.md). Scope, exact evidence and follow-ups: [EPIC-008 session](epics/EPIC-008-integrations-deployment/sessions/2026-11-03_connector-ingress.md). Not merged/deployed; parent epics incomplete.

- Publication follow-up: [PR #66](https://github.com/TruongHoang2004/Hexta/pull/66) opened against main on owner request; implementation `f20b620`. OPEN/non-draft, CI pending at publication; not merged.
## 2026-11-10 — Chatbot / Desk control (local, unmerged)

- Added reasoned handoff and explicit bot-return endpoints; projected handling state from existing durable fields. New simulator work waits for staff; legacy unassigned staff work stays visible. Claim/assignment/return increments generation/version and audits transitions atomically.
- Updated Desk UI, bounded request DTOs, route contracts and generated Swagger. No new schema, dependency, external send or application DB migration.
- Verification and remaining integration/browser/delivery gaps: [session](epics/EPIC-004-messaging/sessions/2026-11-10_chatbot-desk-control.md).

## 2026-11-11 — Real consultant runtime connection

- Implemented the missing authenticated Python consult endpoint through existing LangChain provider infrastructure, bounded structured output and catalog checks. Real-provider credentials now fail closed.
- 2026-11-13 merge with main: owner chose main's LangGraph consultant (#63) to own `/internal/v1/consult`; the branch-local `consult.py` was removed. Fail-closed credentials retained in the provider factory and extended to the graph model adapter (no fake-model fallback for real providers).
- Added optional AI/API Compose wiring and scoped launcher; preserved fake preview for explicit offline use. No migration or live provider call.
- [Session](epics/EPIC-002-ai-runtime/sessions/2026-11-11_real-consultant.md) records verification and key-dependent live acceptance.

## 2026-12-20 — Thread, agent and session redesign: design and plan (proposal, EPIC-013)

- Owner decisions D1–D14 recorded: a connection has exactly one agent; an agent is a bot or a team; a thread is keyed by connection, customer and agent; a session has one handler and a handover opens a new session; messages are numbered per thread; inboxes, script and team bots go.
- Added the [design](designs/2026-12-20_thread-agent-session_design.md) and the [migration plan R0–R8](plans/2026-12-20_thread-agent-session-migration_plan.md), both PROPOSAL; engineer proposals E1–E12 await the owner. No code, schema or deployment change.
- [Session](epics/EPIC-013-thread-agent-session/sessions/2026-12-20_design-and-plan.md) records what was read and that no check was run.
- Follow-up the same day: PR #224 merged; the owner approved E1–E12 as written, so the design is DECIDED (not implemented). The plan's phase order stays a proposal and no phase has started.

## 2026-12-20 — Compact workspace shell and inbox layout (web, EPIC-004)

- Owner request: a denser workspace. In `apps/web` the header bar is removed and the account menu (language, theme, workspaces, sign out) sits at the foot of the sidebar; the sidebar collapses to an icon rail with flyout groups; the inbox is full height with a one-line list header whose filter is a dropdown; settings pages have no tab bar; the Operations sidebar group is hidden (routes still resolve); the storefront/checkout consultant pages and their UI code are deleted. No API, schema or deployment change.
- Rebased over the publishing removal; lint and build pass; desktop browser acceptance done in light and dark, mobile not checked. Open for the owner: the thesis and PRD (FR-2.8, S-08) still list a staff consultant screen; the consultant API is untouched.
- [Session](epics/EPIC-004-messaging/sessions/2026-12-20_compact-workspace-shell.md): branch `feat/inbox-compact-layout`, [PR #226](https://github.com/TruongHoang2004/Hexta/pull/226) open, not merged.
- Follow-up the same day: PR #226 merged into `main` as `2a7d5e53` on the owner's go-ahead after its checks passed; the rollout on the test cluster was not verified in that session.

## 2026-12-20 — Thread, agent and session redesign: R0 safety net (in review, EPIC-013)

- `test/e2e`: `claimThread` and `sendOn` (evidence seed) called routes removed in EPIC-009 P9 and ignored the response. They now use the agent actions (`/turns/:id/actions/transfer`, `/actions/send`), retry only a turn version conflict and fail on any other status. Tests and documents only; no application code, schema or contract change.
- Recorded the fate (keep, port, rewrite, delete, by phase) of every Go test file that pins conversation behavior and of each E2E scenario, with the files the plan's test lists miss. Added the one-off dump and restore procedure for the R5b cutover as plan section 6.1 (rehearsed on a disposable PostgreSQL, not run on the data host).
- `gofmt`, `go vet` and `go test -race -p 1` over the Go workspace pass with disposable PostgreSQL, Kafka and Redis (667 tests). The E2E suite passes on a temporary local stack built from the branch (sources equal to `main` `2a7d5e53`; 5 tests, plus the evidence seed that uses the repaired helpers). NOT_RUN: the secured Kafka and Redis live tests, the dump on the data host. [Session](epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r0-safety-net.md); [PR #228](https://github.com/TruongHoang2004/Hexta/pull/228), open.

## 2026-12-20 — EPIC-013 re-planned: one refactor with data reset

- Owner decision: no production yet, so the rest of the thread, agent and session redesign may ignore existing data and reset the database.
- [Plan](plans/2026-12-20_thread-agent-session-migration_plan.md): former phases R4–R7 merged into R4 (target model in one refactor, conversation data deleted, legacy schema dropped, no compatibility window or dump); former R8 is now R5. R0–R3 remain as shipped. Documents only.

