---
epic: EPIC-013
session: 2026-12-20_r3-agents-routing
status: in-review
completed: false
date: 2026-12-20
---

# R3: agents and connection routing

## Scope

Phase R3 of the [migration plan](../../../plans/2026-12-20_thread-agent-session-migration_plan.md) (section 4, "R3 —
Agents and connection routing"; data conversion sections 5.1 and 5.2), decisions D2–D5, D7, D9 and proposals E1, E5,
E10, E11 of the [design](../../../designs/2026-12-20_thread-agent-session_design.md). Routing moves from the inbox to
connection → agent; sessions still behave as today (single-handler sessions are R5). This is the first phase with a
user-visible change. Parent epic: [EPIC-013](../README.md).

## Starting evidence

- Branch `feat/epic-013-r3-agents` in worktree `Hexta-epic013-r3`, cut from `origin/main` `322c1736` (merge of PR
  #231, R2, which was released to the test cluster as `sha-322c173` the same day). Delivered as
  [PR #232](https://github.com/TruongHoang2004/Hexta/pull/232) (open).
- The owner asked to continue with R3 after R2 (2026-12-20). That settles item 2 of the plan's section 10 (timing
  against the thesis defense) by the owner's instruction; the thesis text and screenshots still describe inboxes (R8).
- Plan section 8 risk: `claude/remove-auto-send-gates` (the reply router) is unmerged, but `main` already removed the
  auto-send gates in another change (`autoSendEligible`), so the branch is superseded and does not block R3.
- Plan checked against the code: every file and function it names exists. Gaps filled below.

## Outcome and decisions

### Gaps filled (engineer decisions within the decided design; none changes it)

1. **The default agent can be moved.** Design section 5 makes `is_default` "the agent of new connections and
   simulator threads" without saying who sets it. `PUT /agents/:id` takes `is_default: true` (the flag moves; the
   current default cannot be set false). Without it the former reply mode could not be expressed for simulator threads.
2. **`PUT /bots/:id` stays** for the AI answer opt-ins; agent settings change the same name, enabled and review
   fields. `POST /bots` is removed (bots are created with their bot agent).
3. **Human agent rows** (removed in R7) get the default team and an empty name; script bot agents stay unroutable.
4. **The conversation detail reports its agent** (`GET /conversations/:id/messages` `agent`: id, type, team_id,
   is_default, bot_agent_id, review_required). The plan's web bullet asks the API to report each conversation's
   agent; the desk needs the bot to return to, whether it is on, and the team a team transfer must name (the API now
   refuses another team).
5. **A connection keeps its agent.** A new connection gets a `connection_agents` row with the default agent at
   connect time, and the conversion writes a row for every connection of an inbox. Changing the default agent later
   moves only connections without a row. Before, every connection of the default inbox followed the reply mode. This
   is D2 (a connection always has exactly one agent); the channels screen changes each connection's agent.
6. **D14 (a team agent's team change moves its threads)** is not realigned in R3: the dual-written team of open turns
   follows on their next write. Threads carry no agent until R4.
7. **`bot.changed`** for a bot of `services/conversation`'s projection: a new bot agent joins the tenant's default team
   in that database; without one, `Apply` fails and the consumer retries.

### Schema (Atlas)

`agents`: `name` (NOT NULL default '', required 1–80 for routing agents), `team_id` (NOT NULL, foreign key to `teams`),
`session_inactivity_minutes` (60–10080, default 1440), `is_default` (one per tenant, partial unique index); `type`
allows `team` (`agents_team_kind_check`: a team agent has kind team). New `connection_agents (connection_id PK,
tenant_id, agent_id, created_at, updated_at)` with foreign keys to `messaging_connections` (cascade) and `agents`.
Same text in `api.sql` and `conversation.sql`; `connection_agents` is in the conversation context of the boundary test.

History `migrations/api`: `20261220123822_agent_routing_columns` (generated), `20261220123921_agent_routing_conversion`
(created with `atlas migrate new`, data only), `20261220123948_agent_routing_constraints` (generated);
`migrations/conversation/20261220123935_agent_routing` (generated, final state; no rows there).

Conversion (plan 5.1, 5.2) on existing data:

- Every tenant, and every tenant id an agent names (no foreign key since the bounded-context split), gets its default
  team if it had none.
- Names come from the bots; every agent starts in the default team.
- A team bot's agent becomes a team agent of the bot's team, same id (the bot row keeps `agent_id`).
- Each inbox maps to its first agent when that is an AI bot agent (enabled or not) or a converted team agent;
  otherwise (no first agent, a person, a script bot) to one new team agent per fallback team, named after the team,
  with the largest window of the inboxes mapping to it.
- An AI bot agent takes the default inbox's fallback team (else the oldest inbox's) and the largest window of its
  inboxes; a NOTICE reports agents whose inboxes differed.
- The default agent is what the default inbox maps to; a tenant without a default inbox gets the default team's new
  team agent. A former reply mode off therefore becomes a team agent default (E10 for new tenants too).
- Every `inbox_connections` row becomes a `connection_agents` row; disconnected connections had none and get none.
- Inboxes, `inbox_connections`, `tenant_reply_settings`, script and team bot rows are left for R7.

The previous image during the rollout: its inbox routing reads inbox tables that the conversion leaves intact, so it
keeps routing as before; but it inserts human agents and bot agents without `team_id` and `name`, which the new
constraints refuse (new members and new bots fail until the new pods run). Rollback: previous image; inbox tables are
untouched, so settings changed after the conversion are lost (plan); the owner accepted resets of the test data.

### API (`services/api`)

- `types.AgentRouting` replaces `InboxRouting` (`repository/agent_routing.go` replaces `inbox_routing.go`): the thread's
  connection agent, else the default agent; only an active AI bot agent takes new turns, a team agent or a disabled bot
  agent leaves them to the agent's team. Callers: ingress, simulator inbound, `routeNewTurn`, `botIntake`,
  `applyTurnAction`, bot actions, ask-bot, bot runtime, reply router, expiry (window from the agent).
- Removed: person first agents and team round-robin (`PersonMemberID`, `teamMember`), the script branch of
  `planReply` (`ReasonBotNoScript`, the `kind` parameter of `decide`), the `BotKinds` registry, brains other than ai.
- The turn assignment dual write stores the thread agent's team and stops writing `inbox_id`; the checker compares the
  team and no longer the inbox.
- A team transfer must name the conversation agent's team (was: the default team); `to_agent_id` refuses a team agent.
- `AgentSettingsService` (replaces `ReplySettingsService` and the bot/inbox service): `CreateAgent` (kind ai creates
  the AI bot with its agent), `UpdateAgent`, `SetConnectionAgent` (locks the connection row, realigns that
  connection's open turns through the command process), `UpdateBot`, teams. Every change locks the default agent's
  row (`LockDefaultAgent`, which also repairs missing defaults). `agentSync.ensureDefaults` creates the default team,
  the disabled default AI bot with its agent and the default team agent (E10); `connectionAdded` writes the
  `connection_agents` row; a disconnect keeps it.
- Routes: added `POST /agents`, `PUT /agents/:id`, `PUT /connections/:id/agent`; removed `/inboxes*`,
  `/settings/reply-mode` and `POST /bots`. `GET /bots`, `PUT /bots/:id` and the playbook routes stay. Swagger
  regenerated.
- `RealignTurns` takes only `connection_id`; `inbox_id` (2) is reserved in `proto/hexta/messaging/v1/write.proto`;
  Go bindings regenerated (protoc 34.1, protoc-gen-go v1.36.11, protoc-gen-go-grpc 1.6.1).
- `bot.changed`: validation accepts brain ai without a team; only AI bots are announced (also by the backfill).

### Web (`apps/web`)

- Settings › Agents (`settings/agents`) replaces Bots & inboxes and Reply mode: routing agents (kind, team, state,
  window, channels, default), the agent form, each bot agent's reply style (playbook editor, tests), the workspace AI
  instructions and who may configure bots. Settings › Teams (`settings/teams`) holds the team list and form. The old
  paths redirect to Settings › Agents.
- Settings › Channels shows each connection's agent; the owner changes it there (`ConnectionAgentField`).
- Desk: the directory holds members only; return-to-bot, the "bot is off" state, the draft's mode label and the team
  of a team transfer come from the conversation's own agent (`detail.agent`).
- Navigation and i18n: groups `botsInboxes` and `replyMode` become `agents` (with `teamsPage`), nav labels
  `nav.agents` and `nav.teams`; strings that named inboxes or the reply mode were reworded (en and vi).
  `apps/web/AGENTS.md` module table updated.

### Tests

Per the R0 fate table:

- Deleted: `person_bot_test.go`, `team_bot_test.go`, `script_bot_test.go` (its `TestRefusedBotReplyEndsWithStaff`
  moved to `agent_fixture_test.go`), `reply_settings_controller_test.go`, `TestReplySettingsOwnerOnlyWithOptimisticVersion`,
  `TestDefaultInboxBotDrivesReplyMode`, `TestBotKinds`.
- Rewritten: `agent_routing_test.go` (was `inbox_routing_test.go`), `multi_bot_test.go`, `bot_auto_answer_test.go`,
  the realign tests of `messaging_maintenance_service_test.go`, `grpc/messaging_write_test.go`,
  `agent_controller_test.go`, `agent_foundation_db_test.go`, `testutil/agent_foundation.go`, `types/agent_test.go`,
  the channel part of `turn_assignment_consistency_test.go`, `bot_agents_test.go` (conversation projection),
  `bot_changed_test.go`, web `turn-actions.test.mjs` and `agent-forms.test.mjs` (was `bot-inbox-forms.test.mjs`).
- Ported: the shared fixture `setMode` (18 files) now expresses a former reply mode with agents
  (`agent_fixture_test.go`); `enableBot`, `optIn`, the bot action, messaging controller and characterization
  `newTurnHandling` helpers; E2E `ai_test.go` and `seed_test.go` use agent settings and `PUT /bots/:id`.
- New: `repository/agent_routing_db_test.go` `TestAgentRoutingConversion` (seeds pre-R3 rows: AI bot on two inboxes,
  disabled AI bot, script bot, team bot, person first agent, inbox without a first agent, a reply-off tenant, a tenant
  without inboxes) and `dto` and controller contract cases for the agent settings.

## Verification and evidence

Run on the branch's working tree. DB-backed tests used a disposable Compose fixture (project `hexta-r1-fixture`,
recreated for this session: PostgreSQL 17 with pgvector, Kafka 7.6.1, Redis 7.4 on ports 55469, 59212, 56499), with
`media_fixture` and `connector_fixture` migrated and the role `hexta_api_app` created first, as in the R0 record.

| Check | Command | Result |
| --- | --- | --- |
| Format | `sh scripts/check-gofmt.sh` | PASS |
| Vet | `go vet` on the seven workspace patterns | PASS |
| Race tests | `go test -race -p 1 -count=1` on the seven patterns with the test database, app role, Kafka and Redis variables set | PASS: 65 packages ok, 0 failed, 369 s |
| Kafka SASL/TLS and Redis AUTH/TLS live tests | `TestSecurityPublishAndReadLive`, `TestRedisSettingsAuthenticateLive` | NOT_RUN: skipped, no secured broker or Redis |
| Atlas history | `make migrate-validate` | PASS (all six histories) |
| Desired schema = history | `atlas migrate diff ci_schema_check --env api` / `conversation` / `bot` | PASS: in sync |
| Upgrade with data | `TestAgentRoutingConversion` (seeds before `20261220123822`), `TestAgentFoundationBackfillCoversEveryTenant` (seeds before the P2 foundation and applies P2 to R3), `TestBotAgentBackfillMigration` (an agent whose tenant row is gone) | PASS |
| Proto | `protoc` 34.1 with protoc-gen-go v1.36.11 and protoc-gen-go-grpc 1.6.1 on `write.proto` | regenerated; the diff only drops `inbox_id` and updates the comment |
| Swagger | `make swagger` | regenerated (inbox and reply-mode routes removed, agent routes and the detail's `agent` added) |
| Web | `pnpm --filter web lint`, `pnpm --filter web build` | PASS |
| Web node tests | `node --test` on the six `*.test.mjs` of `apps/web/modules` | PASS: 29 tests |
| End-to-end suite | temporary stack `COMPOSE_PROJECT_NAME=hexta-r3-e2e ./scripts/local.sh --media up --build -d --wait` from this working tree (migrations up to `20261220123948`), then `cd test && HEXTA_E2E=1 HEXTA_API_URL=http://localhost:8080 HEXTA_WEB_URL=http://localhost:3000 HEXTA_MOCK_URL=http://localhost:58090 go test -count=1 -v ./e2e/...` | PASS: 5 tests with 10 subtests, 0 failed, 1 skipped (opt-in evidence seed), 31 s |
| Checkers on the E2E data | R1 `ThreadSeqCheckSQL`, R2 `TeamMembersCheckSQL`, plus: every tenant has one default agent, every live connection has a `connection_agents` row, every row names a bot or team agent | 0 findings each |
| Browser pass of Settings › Agents, Teams, Channels and the desk | none | NOT_RUN: no manual UI pass; covered by lint, build, node tests and the API contract tests only |

First E2E run: the bot scenario failed (its Telegram and Facebook connections were made before the bot became the
default agent, so they kept the default team agent they got at connect time: gap 5 above). `setBotMode` now also
points every connected channel at the bot agent, as an owner does in Settings › Channels; the second run passed.

The E2E stack and the fixture were removed with their volumes; the generated `infrastructure/.env.local*` deleted.
`hexta-test` was not touched.

## Remaining work and handoff

- Merge is the owner's; merging releases to the test cluster and changes the settings screens.
- R4 keys threads by agent and removes `RealignTurns`; R5 makes sessions single-handler. R7 drops inboxes,
  `inbox_connections`, `tenant_reply_settings`, team and script bot rows, `agents.type` and human agent rows.
- Thesis text and screenshots (inboxes, "Bots & inboxes") are R8.
