# Migration plan: thread, agent and session redesign

Status: R0–R3 IMPLEMENTED and merged (2026-12-20). The rest was re-planned the same day as one refactor, R4, with
no data conversion (owner, 2026-12-20: "không cần quan tâm đến dữ liệu … chưa có production. Chúng ta có thể reset
db"); R4 is IMPLEMENTED in a pull request (not merged, 2026-12-21); R5 is PROPOSAL and not started. The former phases R4–R7 (thread keyed by agent, single-handler sessions
in two steps, messages leaving the session, contraction) and their conversion and cutover sections are superseded by
R4 and kept below only as the list of what R4 must cover. The target design is DECIDED:
[thread, agent and session redesign](../designs/2026-12-20_thread-agent-session_design.md) (owner decisions D1–D14
and the engineer proposals E1–E12, approved by the owner as written on 2026-12-20). Epic:
[EPIC-013](../epics/EPIC-013-thread-agent-session/README.md).

## 1. Goal

Move from the inbox model (connection → inbox → first agent → bot; one turn that changes hands in place; messages
bound to a turn; four bot kinds; a human agent row per member) to the target model (connection → agent; agent is a
bot or a team; thread keyed by connection, customer and agent; a session has exactly one handler; messages numbered
per thread), without a period in which a customer message is lost, answered twice or left with nobody responsible.

Strategy (revised 2026-12-20, after R3): R0–R3 shipped as additive phases. Because Hexta has no production data
(owner, 2026-12-20), everything left ships as one refactor, R4, straight to the target model: the conversation data is
deleted instead of converted, legacy columns and tables are dropped instead of contracted, and nothing has to keep
the previous image working during rollout. The guarantee that matters is about the new model: once R4 is deployed, no
customer message is lost, answered twice or left with nobody responsible.

## 2. Current state touched by the migration (`main` 0072defe)

| Area | Current artifacts |
| --- | --- |
| Schema, live (`migrations/schema/api.sql`, history `migrations/api`) | `messaging_threads`, `messaging_turns`, `messaging_messages`, `messaging_conversation_views`, `messaging_reply_proposals`, `messaging_uploads`, `messaging_connections`, `agents`, `teams`, `team_agents`, `inboxes`, `inbox_connections`, `bots`, `bot_runtime_decisions`, `tenant_reply_settings`, `stats_hourly` |
| Schema, future split (`conversation.sql`, `bot.sql`, own histories, applied nowhere) | The same tables per context; kept in step by the CI drift check |
| Go API services | `ingress_service`, `messaging_command_service`, `messaging_turn_actions`, `messaging_bot_actions`, `messaging_proposal_commands`, `messaging_session_commands`, `reply_turn_helpers`, `reply_router_service`, `playbook_rules`, `bot_runtime_service`, `turn_expiry_service`, `bot_inbox_service`, `reply_settings_service`, `messaging_maintenance_service`, `conversation_projector`, `messaging_query_service`, `delivery_service`, `sales_service` (session orders), stats rollup |
| Go API repositories | `messaging_repository`, `messaging_query_repository`, `messaging_session_repository`, `messaging_turn_expiry`, `messaging_conversation_events`, `conversation_view_repository`, `agent_events`, `agent_sync`, `agent_repository`, `bot_inbox_repository`, `inbox_routing`, `turn_assignment`, `reply_repository`, `delivery_repository`, `channel_repository`, `stats_rollup_sql` |
| HTTP | Writes on `messaging-command`: `/turns/:id/actions/{send,transfer,resolve,ask-bot}`, `/turns/:id/{close,outcome,attachments}`, `/drafts/:id/{approve,reject}`, `/simulator/messages`, bot routes `/bot/tenants/:tenantId/turns/:id/actions/{send,transfer}`. Reads and settings on the API: `/conversations*`, `/agents`, `/teams`, `/inboxes*`, `/bots*`, `/settings/reply-mode` |
| Events (`packages/shared/events`) | `agent/agent_event.go`, `messaging/conversation_changed.go`, `bots/bot_changed.go`; proto `hexta/messaging/v1/write.proto` (`RealignTurns`), `hexta/ai/v1/service.proto` (`turn_id`, `control_generation`) |
| Other Go modules | `services/conversation` (projects bot agents and connections into `hexta_conversation`; not deployed), `services/bot` (tool store reads `bot_runtime_decisions`, `bots.agent_id`) |
| Python AI | `run_mapper.py` (`session_id = turn_id`), `context.py` (summary cache per session); unchanged by this plan |
| Web (`apps/web`) | `modules/conversations` desk (`services/messaging.ts`, `turn-actions.ts`, `utils.ts`, `types.ts`, hooks, `components/inbox/*`), settings (`components/bots-inboxes/*`, `components/reply-mode/*`), `modules/settings` channels, `modules/statistics` bot filter, `components/layout/nav-config.ts`, i18n groups `desk`, `botsInboxes`, `replyMode` |
| Tests | Go unit and DB tests listed per phase; `test/e2e` (`client_test.go`, `seed_test.go`, `ai_test.go`, `media_test.go`); `test/cmd/loadgen` reads `messaging_messages` directly |
| Processes | `api`, `messaging-command` (only writer of conversation tables), `ingress` (consumers, projector), `bot-worker`, `stats-worker`, `web`. No process or topic is added or removed |

## 3. Phase overview

| Phase | Name | Size | State | User-visible change |
| --- | --- | --- | --- | --- |
| R0 | Approvals and safety net | S | merged (#228) | none |
| R1 | Per-thread message sequence | M | merged (#230) | none |
| R2 | Teams of members | M | merged (#231) | none |
| R3 | Agents and connection routing | L | merged (#232) | Settings: "Agents" and "Teams" replace "Bots & inboxes" and "Reply mode"; each channel shows its agent; script, team and person bots are gone |
| R4 | Target model in one refactor (replaces the former R4–R7) | XL | not started | Conversation history is reset. Desk shows each conversation's agent; handing over, taking and returning open and close sessions; "resolve" disappears; waiting conversations sit between sessions; changing a channel's agent starts new conversations |
| R5 | Documentation and thesis (the former R8) | S | not started | none |

R1 and R2 ran in parallel. R4 depends on R1–R3; R5 follows R4.

## 4. Phases in detail

R0–R3 below are the record of what shipped. R4 is the work left. The sections "Former R4" to "Former R7" are kept as
the detailed checklist R4 must cover, read without their backfill, compatibility and rollback parts.

Every phase lists schema, code, tests, an exit check and a rollback. "Schema" always means the desired SQL in
`migrations/schema/api.sql` plus a versioned migration under `migrations/api`, and the same change in
`conversation.sql` or `bot.sql` with its own history.

### R0 — Approvals and safety net

- DONE (2026-12-20): the owner approved E1–E12 as written (design section 10). The open questions of design
  section 11 stay open and block no phase; any later amendment goes into the design before code.
- Repair the end-to-end helpers that still call removed routes: `test/e2e/seed_test.go` `claimThread` and `sendOn`
  post to `/turns/:id/claim`, `/handoff` and `/messages` and ignore the response status. They move to the action
  routes that `client_test.go` already uses, and check the status.
- Sort the tests that pin current behavior by fate, in the session record: **keep** (survives: tenant isolation,
  idempotent send and replay, history placement, review gate, draft rules, delivery), **rewrite** in R5 (who holds a
  conversation, handoff, claim, expiry, events, projection), **delete** in R3 (person, script and team bots, inbox
  routing). Recorded in the
  [R0 session](../epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r0-safety-net.md); it is the per-file list
  for the "Tests" paragraphs of R2–R7 below and names the files those paragraphs miss.
- Write down the one-off database dump and restore procedure used before R5 (periodic backups stay declined; this is
  a single pre-cutover dump of the `hexta` database): section 6.1.

Exit: `go test ./... -race` and the E2E suite are green on `main` on the local stack; the fate table is recorded.

### R1 — Per-thread message sequence

Schema:

- `messaging_threads.last_seq bigint NOT NULL DEFAULT 0`.
- `messaging_messages.thread_seq bigint NULL` with unique `(tenant_id, thread_id, thread_seq)`.
- `messaging_turns.first_seq`, `last_seq`, `opened_at` (nullable in this migration).
- Data migration: number the non-draft messages of each thread in `(turn_id, id)` order (both are UUIDv7, so each
  stored session stays contiguous even where a replayed message was attached to a closed turn later); set
  `last_seq`; set each turn's range from its own messages; a turn without messages gets an empty range right after
  the previous turn; `opened_at` is the first message time, else `last_activity_at`.
- Second migration: check `thread_seq` is set exactly for non-draft rows; `first_seq` and `opened_at` NOT NULL;
  `last_seq` set exactly for closed turns.

Code:

- `MessagingRepository.InsertMessage` gives every non-draft message `last_seq + 1` with one
  `UPDATE messaging_threads … RETURNING` in the caller's transaction (ingress, simulator, staff send, bot auto-send,
  draft approval).
- `SaveTurn` on create sets `first_seq` and `opened_at`; `CloseTurn` sets `last_seq`.
- Readers: the history query orders and pages by `thread_seq`; the session list takes message count and first
  message from the range. Message DTO gains `thread_seq`; session DTO gains `first_seq`, `last_seq`, `opened_at`.
- Web: `use-thread.ts` orders by `thread_seq`; nothing else changes.

Tests: numbering under concurrent inbound and send on one thread; the backfill on a database with replayed history;
pagination by sequence.

Exit: a checker query finds no non-draft message without a number, `max(thread_seq) = count = last_seq` per thread,
and disjoint ranges per thread. Rollback: previous image; the new columns are unused by old code.

Amended 2026-12-20 during R1 ([R1 session](../epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r1-thread-seq.md)):
the rollback line above does not hold. The second migration ships in the same release, and the previous image writes
neither `thread_seq`, `last_seq`, `first_seq` nor `opened_at`, so its message inserts and turn creates fail the new
constraints while the deployments roll (the migration job runs first) and after a rollback to it. The owner decided
not to add a compatibility shim: the test environment's Hexta data may be reset (not production). Rollback is the
previous image plus a reset of the `hexta` database, or a new migration that drops the R1 constraints.

### R2 — Teams of members

Schema: `team_members (tenant_id, team_id, member_id, created_at)`, backfilled from `team_agents` joined to
`agents.member_id`.

Code:

- `agentSync.memberJoined` also inserts the default team's `team_members` row. Removing a tenant member deletes
  that member's `team_members` rows (today nothing mirrors a leave).
- Team create and update write both tables; `types.Team` gains `MemberIDs`; `validTeam` validates active members.
  DTO: `member_ids` added, `agent_ids` kept until R7.
- Web: `team-form.tsx`, `team-list.tsx`, `services/bots-inboxes.ts` use member ids.

Tests: backfill mapping (`agent_foundation_db_test.go`), team service tests, member removal.

Exit: a checker finds `team_members` equal to `team_agents` mapped through agents. Rollback: previous image.

Amended 2026-12-20 during R2 ([R2 session](../epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r2-team-members.md)):
the API has no member removal path, so "removing a tenant member" has no caller yet. `agentSync.memberLeft` removes the
member from every team in both `team_members` and `team_agents` (so the exit check keeps holding) and is tested; the
change that adds member removal must call it. The team request accepts `member_ids` or `agent_ids`.

### R3 — Agents and connection routing

Routing moves from the inbox to connection → agent. Sessions still behave as today.

Schema:

- `agents`: add `name`, `team_id`, `session_inactivity_minutes`, `is_default`; allow team agents (`type = 'team'`,
  neither `member_id` nor `bot_id`) by relaxing `agents_type_check`, `agents_link_check`, `agents_kind_type_check`.
- `connection_agents (connection_id primary key, tenant_id, agent_id, created_at, updated_at)`.
- Data migration (section 5.1 and 5.2), then `team_id` NOT NULL and the one-default-agent unique index.

Code (API):

- `AgentRouting` replaces `InboxRouting`: resolved from the thread's connection through `connection_agents`, else
  the default agent (also for simulator threads). It carries the agent, its kind and team, the active bot agent,
  the review policy and the inactivity window. `inbox_routing.go` becomes `agent_routing.go`.
- Callers move to it: `ingress_service`, the simulator inbound, `routeNewTurn`, `botIntake`, the return-to-bot and
  team targets of `applyTurnAction` and `resolveTransfer` (the team target is the agent's team, no longer the
  default team), `messaging_bot_actions`, `askBotLocked`, `bot_runtime_service`, `reply_router_service`, and the
  expiry candidates (window from the agent).
- The turn assignment dual write stores the agent's team and stops writing `inbox_id`.
- Removed: person first agents and team round-robin (`PersonMemberID`, `teamMember`), the non-AI branch of
  `planReply` (`ReasonBotNoScript`), the `BotKinds` registry, brain validation other than `ai`.
- Settings: an agent service (owner writes) creates a team agent, creates a bot agent together with its AI bot,
  updates name, team, enabled, review policy and window, and sets a connection's agent. Changes are serialized on
  the default agent's row. `agentSync.ensureDefaults` creates the default team, the default team agent and the
  disabled default AI bot with its agent (E10); `connectionAdded` writes the `connection_agents` row and a
  disconnect keeps it.
- Routes: add `POST /agents`, `PUT /agents/:id`, `PUT /connections/:id/agent`; remove `/inboxes*`,
  `/settings/reply-mode` and bot creation by brain. `GET /bots` and the playbook routes stay.
- `RealignTurns` keeps only `connection_id` (called when a connection's agent changes, until R4); `inbox_id` is
  reserved in `write.proto`.
- `bot.changed`: validation accepts brain `ai` only and no team.

Web:

- Settings › Agents replaces `components/bots-inboxes/*` (inbox list and form, bot list and form) and
  `components/reply-mode/*`; the playbook editor, permissions and tests move under the bot agent. Settings › Teams
  keeps the team list and form. `modules/settings` channels shows and changes each connection's agent.
- `nav-config.ts` and i18n: `botsInboxes` and `replyMode` groups become `agents` and `teams`.
- Desk: `agentDirectory` stops assuming one bot agent per tenant; "return to bot" and the "bot is off" hint come
  from the conversation's own agent, which the API reports on each conversation.

Tests: delete `script_bot_test.go`, `team_bot_test.go`, `person_bot_test.go`; rewrite `inbox_routing_test.go`,
`multi_bot_test.go`, `reply_mode_decisions_test.go` and the new-turn part of
`characterization_agent_migration_test.go` against agents; `testutil/agent_foundation.go`;
`bot-inbox-forms.test.mjs`; `test/e2e/ai_test.go` switches from the reply-mode endpoints to agent settings.

Amended 2026-12-20 during R3 ([R3 session](../epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r3-agents-routing.md),
"Gaps filled"): the owner can move the default flag (`PUT /agents/:id` `is_default`); `PUT /bots/:id` stays for the AI
answer opt-ins; the conversation detail reports its agent (the desk needs its bot and team); a connection keeps the
agent it got at connect time (changing the default moves only connections without a row); a team agent's team change
(D14) is not realigned until threads carry their agent (R4); the previous image cannot create members or bots during
the rollout (new NOT NULL columns).

Exit: every connection resolves to exactly one agent; new-turn handling for a bot agent with review, a bot agent
without review, a disabled bot agent and a team agent equals the former `suggest`, `auto_send`, `off` and "no bot";
no code reads `inboxes` or `inbox_connections`. Rollback: previous image; inbox tables are untouched after the
conversion, so settings changed after it are lost on rollback.

### R4 — Target model in one refactor

One branch and one pull request, reviewed by work package (one commit or a short series per package). API,
workers, web and migrations ship together in one release. Nothing has to stay compatible with the previous image.

**W1. Schema reset (Atlas, append-only history).** New migrations under `migrations/api`, and the same end state in
`migrations/schema/conversation.sql` and `bot.sql` with their own histories:

- Delete all conversation data: `messaging_threads`, `messaging_turns`, `messaging_messages`,
  `messaging_message_attachments`, `messaging_uploads`, `messaging_ingress`, `messaging_ingress_quarantine`,
  `messaging_reply_proposals`, `messaging_conversation_views`, `outbound_intents`, `outbound_attempts`,
  `conversation_outbox`, `bot_runtime_decisions`, the stats rollup tables (`stats_hourly`,
  `stats_active_customers`, `stats_rollup_state`); clear `orders.messaging_thread_id` and `messaging_turn_id`.
  Tenants, members, connections, teams, `team_members`, agents, `connection_agents`, bots, playbooks, scripts and
  knowledge stay.
- Create the target shapes directly (design section 5): threads with `agent_id` NOT NULL, `state`, `version`,
  `waiting_since`, `waiting_reason` and the two unique keys; sessions with handler, range, `handoff_reason` and the
  close causes; messages with `thread_seq` and no `turn_id`; the view with the thread state and an optional session.
- Drop what the target model does not have: `inboxes`, `inbox_connections`, `team_agents`,
  `tenant_reply_settings`, human agent rows, `agents.type` and `agents.member_id`, kind `ai` renamed `bot`, the
  legacy turn columns (`control`, `assignee_id`, `needs_human`, `needs_human_reason`, `control_generation`,
  `last_handler_id`, `assignee_agent_id`, `team_id`, `inbox_id`), `control_generation` on proposals, decisions and
  the view, `bots.brain` and `bots.team_id`.
- Also empty `ai_runtime.session_summaries` through the AI history (`migrations/ai`): its keys are old session ids.
- Applied migrations are not edited and the history is not squashed (MIG-006 stands; squashing is a separate owner
  decision). Write each step so it also passes on an empty database (`make migrate-validate`, fresh apply in CI).

**W2. Threads and routing (former R4).** `UpsertThread` locks the customer's threads by `external_key` and applies
design section 4.3; an existing thread's routing comes from `thread.agent_id`; changing a connection's agent only
changes `connection_agents` under the connection row lock; `RealignTurns`, `realignTurnsSQL`, the realign half of
`messaging_maintenance_service` and the `inbox_id` of `write.proto` go; a team agent's team change (D14) needs no
realignment because a thread reads its team through its agent.

**W3. Single-handler sessions and thread state (former R5b).** All items of the former R5b except the conversion
migration, the legacy-column relaxation, the `handoff` filter alias and the derived `HandlingState`: thread state
machine (design 4.1–4.2), thread actions claim and assign, session actions, bot actions, the single open and close
helpers, expiry (E6), events, projection, queries and filters, AI history across sessions (E9), statistics, and
`cmd/thread-state-check`.

**W4. Messages without a session (former R6).** Every reader of `messaging_messages.turn_id` uses ranges or
proposals; drafts find their session through their proposal.

**W5. Contracts and dead code (former R7).** `bot.changed` without `brain` and `team_id` (and the
`services/conversation` projection); team DTO without `agent_ids`; no `handling_state`, `control` or `turn_id` in
conversation and message DTOs; `control_generation` reserved in the AI proto and removed from the Python request
builder; the reply settings facade, `cmd/turn-assignment-check`, turn assignment types, the routeless wrappers
(`Command`, `SendChannel`, `SendProposal`, `DiscardProposal`, `RegenerateProposal`) and tests that only exercise
them are deleted; guard lists in `write_boundary_test.go`, `bounded_context_boundary_test.go` and the role revoke
migration name the final tables.

**W6. Web.** The desk items of the former R5b plus: agent name on list rows and in the header, message order and
grouping by `thread_seq` and session range, no `turn_id` on messages; resend and uploads keyed by the open session.

**W7. Tests.** Rewrite the files the R0 fate table marks "rewrite in R5" and the former R4–R7 lists name, against the
new model only: no conversion or backfill tests. The design's invariants 1–7 are tests. E2E covers: bot answers →
hand over → waiting → claim → reply → close → next message back to the bot; a team agent's thread; take over from
the bot; return to the bot; approve a draft in review mode; a channel's agent changed while a member holds a
conversation (E2); a new message after the change starts a new thread.

Verification: `gofmt`, `go vet`, `go test -race` on disposable databases, `make migrate-validate` and the Atlas drift
check for `api`, `conversation`, `bot` and `ai`, web lint, build and unit tests, `pytest` for `services/ai`, the E2E
suite on a temporary stack built from the branch, a browser pass of the desk and settings, and
`cmd/thread-state-check` on the E2E data. A check that cannot run is NOT_RUN.

Exit: the definition of done (section 9) holds on the test cluster after the release. Rollback: none in place. If the
release is broken, fix forward; restoring the previous image also needs its schema, i.e. a reset of the `hexta`
database to the previous release (the data is test data).

### R5 — Documentation and thesis (the former R8)

The content of the former R8 below, done after R4 is merged.

### Former R4 — Thread keyed by agent (superseded by R4; checklist only)

Schema: `messaging_threads.agent_id` (backfill: the agent of its connection; default agent for simulator threads),
then NOT NULL with a foreign key; unique `(tenant_id, external_key, agent_id)` replaces `(tenant_id, external_key)`;
`messaging_conversation_views.agent_id`; `close_cause` gains `rerouted`.

Code:

- `UpsertThread` locks the customer's threads by `external_key` and applies design section 4.3 (until R5 "engaged"
  means "has an open turn"; rule 3 closes the old agent's bot turn with `rerouted`).
- The routing of an existing thread comes from `thread.agent_id`; `authorizeBotAction` compares the thread's agent.
- Changing a connection's agent takes the connection row lock and changes only `connection_agents`.
  `RealignTurns`, `realignTurnsSQL` and the realign half of `messaging_maintenance_service` are removed.
- `ConversationChanged`, the projector, the list and detail DTOs carry `agent_id`; the list accepts an `agent_id`
  filter.
- Web: agent name on list rows and in the thread header.

Tests: agent change creates a new thread and leaves the old history intact; a thread waiting for staff or held by a
member keeps receiving the customer's messages (E2); concurrent first messages of one customer; the realign tests go.

Exit: the unique index holds and no thread lacks an agent. Rollback: previous image (the new key is a superset of
the old one while no connection changed agent; after a change, threads created under the new agent stay).

### Former R5 — Single-handler sessions (superseded by R4; checklist only)

**R5a (additive, ships alone).** Schema only: turns gain `handler_kind`, `handler_member_id`, `handoff_reason` and
the close causes `handed_off`, `taken_over`, `reassigned`, `released`, `returned_to_bot`; threads gain `state`,
`version`, `waiting_since`, `waiting_reason`; `messaging_messages.turn_id` becomes nullable; the view gains the
matching columns. Closed turns are backfilled where the handler is derivable (section 5.4). No behavior change.

**R5b (cutover: API, workers and web in one release).** A conversion migration for open turns (section 5.3) plus:

- Types: thread state, version and waiting fields; turn handler. `HandlingState` is derived from the thread state
  for the API response only and removed in R7.
- Ingress and simulator: the transitions of design section 4.2 (`idle` → `bot` or `waiting`, append, hand over when
  the bot is off).
- Thread actions (new): claim and assign, authorized by team membership (E8), guarded by
  `expected_thread_version`; routes `POST /conversations/:id/actions/{claim,assign}` on `messaging-command`.
- Session actions: `transfer` to the team or to the bot; close; draft approval takes over (E4). The `resolve`
  route, controller and service go.
- Bot actions: send on the bot's own open session; transfer closes it and sets the thread waiting; ask-bot answers
  a member session of a bot agent's thread.
- One opening helper and one closing write (`CloseTurn`) set ranges, cause and thread state together.
- Expiry: window from the agent; a bot session with a pending review and a member session without a member reply
  do not expire (E6); a waiting thread is not a candidate.
- Bot send cancellation, undispatched-send cancellation, pending-intent locking and send activity select by session
  range instead of `messaging_messages.turn_id`.
- Events: `turnWritten` emits `conversation.assigned` when a session opens and `conversation.resolved` when it
  closes; no agent event for a message outside a session; the bot worker acts only on an open bot session of its
  agent. `ConversationChanged` carries the thread state and an optional session; the projector, the view upsert
  order (`thread_version`) and `Rebuild` follow.
- Queries: filters `waiting` (thread waiting), `review`, `bot`, `mine` (I handle the open session), `all`;
  `handoff` becomes an alias of `waiting` until the web stops sending it; priority ranks and the waiting count
  follow the thread state; detail returns the thread, its latest session and live proposals; the session list
  returns handler and range.
- AI history: `RecentMessages` reads the thread by sequence across sessions (E9).
- Statistics: first response per session by range; closed conversations count `expired` and `closed_manually`;
  handoffs count `handed_off`.
- Legacy columns (`control`, `assignee_id`, `needs_human`, `control_generation`, `assignee_agent_id`, `team_id`)
  lose their NOT NULL and check constraints and are no longer written; `messaging_turns_review_pending_check` is
  restated on the handler.
- Web desk: `types.ts`, `utils.ts` (`threadAccess`, `turnState`, `sessionAccess`), `use-thread.ts`,
  `thread-panel.tsx`, `thread-header.tsx`, `assign-control.tsx`, `handoff-dialog.tsx`; `needs-human-panel.tsx`
  goes; `message-history.tsx` groups by session range and shows the waiting stretch; `session-panel.tsx` and
  `session-list-item.tsx` show the handler (bot name or member); the list filters and the `desk` i18n group follow.
  Uploads and resend stay keyed by session id; an upload in progress is dropped when a takeover opens a new session.
- New read-only checker `cmd/thread-state-check`: thread state against open session, disjoint ranges, one engaged
  thread per customer.

Tests to rewrite: `characterization_agent_migration_test.go`, `messaging_session_test.go`,
`turn_expiry_service_test.go`, `messaging_service_test.go`, `messaging_turn_actions_test.go`,
`agent_events_paths_test.go`, `conversation_projector_test.go`, `messaging_drafts_test.go`,
`messaging_bot_actions_test.go`, `bot_runtime_service_test.go`, `reply_router_service_test.go`,
`types/messaging_test.go`, `agent_events_db_test.go`, `stats_repository_db_test.go`, the messaging controller and
router tests, `turn-actions.test.mjs`, and the E2E scenarios.

Exit: design invariants 1–5 are tests; the checker reports zero findings on the converted database; E2E passes for
bot answers → hand over → waiting → claim → reply → close → next message back to the bot, a team agent's thread,
take over from the bot, return to the bot, and approve a draft in review mode. Rollback: previous images and restore
of the pre-cutover dump; the conversion is not reversible in place.

### Former R6 — Messages leave the session (superseded by R4; checklist only)

- The remaining readers of `messaging_messages.turn_id` move to ranges or proposals: `LatestInbound`, `lockedDraft`
  (through `ProposalByDraft`), the agent event flush, `bot_runtime_service`.
- Writers stop setting it; the column, its foreign key, `idx_messaging_messages_turn` and
  `idx_messaging_messages_one_pending_draft` are dropped (the one-live-proposal index already allows one pending
  draft per session). The message DTO drops `turn_id`; web `canResend` and `resentReplies` use the session range.

Exit: the column is gone from `api.sql` and `conversation.sql`; `test/cmd/loadgen` still passes (it reads only
`direction` and `body`). Rollback: previous image plus a migration that re-adds and refills the column from ranges.

### Former R7 — Contraction (superseded by R4; checklist only)

- Drop `inboxes`, `inbox_connections`, `team_agents`, `tenant_reply_settings`; delete human agent rows after
  clearing `author_agent_id` on member-written messages (`actor_id` already names the member); drop `agents.type`
  and `agents.member_id`; rename kind `ai` to `bot`; drop the legacy turn columns, `control_generation` on turns,
  proposals, decisions and the view, `bots.brain` and `bots.team_id`.
- Contracts: `bot.changed` loses `brain` and `team_id` (and the `services/conversation` projection its kind
  mapping); team DTO loses `agent_ids`; `handling_state` and `control` leave the conversation DTO;
  `control_generation` is reserved in the AI proto and removed from the Python request builder.
- Dead code: the reply settings facade and reply-mode types, `cmd/turn-assignment-check` and the turn assignment
  types and tests, the routeless wrappers `Command`, `SendChannel`, `SendProposal`, `DiscardProposal`,
  `RegenerateProposal` and the tests that only exercise them.
- Guards: table and writer lists in `write_boundary_test.go`, `bounded_context_boundary_test.go` and the role
  revoke migration name the new tables. Settings tables (`agents`, `teams`, `team_members`, `connection_agents`)
  stay writable by the API as agents and teams are today; conversation tables stay `messaging-command` only.

Exit: Atlas history and drift checks are clean for `api`, `conversation` and `bot`; no removed name remains in Go,
proto, Python or web. Rollback: previous image and restore; contraction ships only after R5 and R6 have run without
findings.

### Former R8 — Documentation and thesis (now R5)

Each phase updates the system-design modules it changes; this phase closes what is left:

- `agentic-memory/designs/system/`: `01-product-decisions.md` (conversation policy, sessions),
  `03-database.md`, `04-http-api.md`, `06-kafka-events.md`, `07-workflows.md`, `09-current-erd.md` and its overview.
- Rules: `rules/api-service/authorization.md` SEC-007 wording ("the turn it holds" becomes "the session it
  handles"); `apps/web/AGENTS.md` module table.
- `docs/specs/prd/mvp-4-channels-desk.md` and `mvp-5-bot-replies.md`: state models marked superseded with a link.
- EPIC-009 README: pointer to this epic for the parts it replaces; `ARCHIVE_INDEX.md` for removed sections.
- Thesis (folder `hexta-thesis`, not in git): the inbox line of the glossary and the owner role line
  (`chapters/03-system-design.tex`), the precondition in `chapters/03-pillar3-ai.tex`, and the screenshots
  `ui-ai-settings` and `ui-inbox`.

## 5. Data conversion

R4 converts nothing: conversation data is deleted (R4, W1). Sections 5.1 and 5.2 record what R3 converted; 5.3 to
5.5 are superseded and kept only for reference.

### 5.1 Agents (R3)

| Existing | Becomes |
| --- | --- |
| AI bot and its bot agent | Bot agent, same agent id. `team_id` is the fallback team of the inbox it is first on (several inboxes: the default inbox's, else the oldest; differences are reported). `session_inactivity_minutes` is the largest window among those inboxes. |
| Script bot and its agent | Removed from routing (E11). Its inboxes map to the team agent of their fallback team. The bot and agent rows stay until R7 because old messages and proposals reference the agent id. |
| Team bot and its agent | A team agent of `bots.team_id`, same agent id. |
| Person as first agent of an inbox | The team agent of the inbox's fallback team (E11). |
| Inbox without a first agent | The team agent of its fallback team. |
| Each team that needs one | One team agent named after the team. |
| Default agent | The agent the default inbox maps to. |

### 5.2 Connections (R3)

Each row of `inbox_connections` becomes a `connection_agents` row with the agent its inbox maps to. Connections
without a row get the default agent at read time.

### 5.3 Open turns at the R5 cutover (superseded: R4 deletes them)

| Open turn today | Becomes |
| --- | --- |
| `BOT_ACTIVE` | Open bot session; thread `bot`. |
| `STAFF_ACTIVE` | Open member session of `assignee_id`; thread `member`. |
| `WAITING_STAFF` | The turn is closed with cause `handed_off`, `handoff_reason` from `needs_human_reason` (else `staff_handoff`), `last_seq` the thread's `last_seq`. Thread `waiting` since the turn's `last_activity_at` with the same reason. |
| `UNKNOWN` combinations | As `WAITING_STAFF` (fails closed to staff), and reported. |

### 5.4 Closed turns (superseded: R4 deletes them)

`handler_kind = 'member'` with `handler_member_id = last_handler_id` when a member handled it; else `'bot'` when
the turn has a bot-written message or a bot proposal; else no handler (a turn that closed while waiting). A closed
session without a handler is legal only for turns converted from the old model.

### 5.5 Verification (superseded for R4: there is nothing to compare)

Each conversion ships with a read-only check run before and after on a disposable copy: row counts per table, the
R1 numbering check, every connection and thread resolves to an agent, and `cmd/thread-state-check` after R5.

## 6. Deployment order and compatibility

**R4 (current).** One release of every image and the web. The Argo CD order already runs the migration job before
the deployments. During the rollout the old pods meet the new schema and fail on writes; that is accepted (test
data). Inbound events that arrive in that window are either processed by the new pods once they start or fail and
are lost; customers on the test cluster are test accounts. Events of the old shape still queued in Kafka
(`hexta.agent.events.v1`, `hexta.messaging.conversations.v1`) refer to deleted threads and sessions: the bot worker
and the projector must drop an event whose thread or session does not exist instead of retrying it, and W3 tests
that. No dump is taken (section 6.1 is superseded). Nothing changes in `Hexta-infra` unless W5 renames a process.

The rest of this section describes the former phases.

- One database (`hexta`) and one image tag for `api`, `messaging-command`, `ingress`, `bot-worker` and
  `stats-worker`; the migration job runs before the deployments (existing Argo CD order).
- R2, R5a, R6 and R7 migrations are compatible with the previous image for the length of a rollout. R1 is not (see its
  amendment): its constraints reject the previous image's message and turn writes.
- R3 and R4 change settings routes and the thread key; API and web roll out together and the web may show errors on
  the removed settings screens for the length of the rollout.
- R5b is a stop-the-world cutover: scale `ingress`, `bot-worker` and `messaging-command` to zero, take the dump,
  run the migration, deploy every process and the web, scale up. Kafka keeps inbound events during the window and
  `ingress` catches up, so no customer message is lost. In-flight events of the old shape are harmless: a bot
  decision for a turn that the conversion closed fails its version check; the conversion migration rebuilds
  `messaging_conversation_views` from the write tables (the SQL of `ConversationViewRepository.Rebuild`, which no
  command calls today) instead of replaying old snapshots.
- No topic, process or secret changes in `Hexta-infra`. `services/conversation` is not deployed; its projection is
  kept compiling and its schema in step.

### 6.1 One-off dump and restore for the R5b cutover (superseded: R4 resets the data)

Periodic backups stay declined (owner, 2026-12-03). This is a single dump of the `hexta` database, taken inside the
R5b window after the writers are stopped and before the conversion migration runs; restoring it is the only way back
from R5b. Status: the commands were rehearsed on a disposable PostgreSQL of the same image on 2026-12-20 (dump,
simulated conversion, restore with owner, grants, settings and the `vector` extension intact); they have NOT been
run on the data host. Names and paths are those of `Hexta-infra` `main` at `3125a4c`; check them against its current
`main` before the window. The procedure needs root on the data host and cluster admin on the k3s master.

| Item | Where |
| --- | --- |
| Data host | Server `hexta-infra`; Compose project `infra` in `/opt/hexta-infra/hexta/compose/infra` (repository `Hexta-infra`, `hexta/compose/infra`), run through `./infra.sh` |
| PostgreSQL | Container `shared-postgres` (pgvector on PostgreSQL 17), data volume `infra_pg_data` |
| Access | `docker exec shared-postgres <tool> -U postgres` uses the container's local socket, which `pg_hba.conf` trusts: no password is typed or passed. The superuser password stays in `hexta/compose/infra/.env` (mode 600) and is not needed |
| Database | `hexta`, owner `hexta_api`: schemas `public` (API tables), `atlas_schema_revisions`, `ai_runtime` and `atlas_ai_revisions` (role `hexta_ai`), extension `vector` |
| Left alone | Every other database of that server (`hexta_connector`, `hexta_media`, the k3s datastore, PostPilot): never dumped, dropped or restored here |
| Dump directory | `/root/hexta-backups` on the data host (the directory the infra runbook already uses), mode 700 |

Before the window:

1. Space. `df -h /root` and
   `docker exec shared-postgres psql -U postgres -Atc "SELECT pg_size_pretty(pg_database_size('hexta'))"`. The dump
   is normally smaller than the database; keeping the converted database during a restore (step 3 of the restore)
   needs the database size again. The disk was 81% full on 2026-12-06 (`Hexta-infra` `hexta/README.md`).
2. Rehearsal (section 5.5). Take a dump as below on a normal day, restore it into a disposable PostgreSQL of the same
   image away from the data host, apply the R5b migration and run `cmd/thread-state-check` there. The file holds
   customer messages and account password hashes: keep it mode 600 outside any repository and delete the copy after
   the rehearsal.

Dump, inside the window:

1. Stop the writers. The Hexta applications sync automatically with self-heal, so a manual scale is reverted: first
   remove `automated` from `hexta/argocd/hexta/api.yaml` in `Hexta-infra` and push (the same switch as the runbook's
   rollback), then `kubectl -n hexta scale deployment ingress bot-worker messaging-command --replicas=0` and wait
   until `kubectl -n hexta get pods` shows none of the three. The dump reads one snapshot, so the processes that
   keep running (`api`, `stats-worker`, `ai`, `ai-worker`, `pgbouncer`) do not disturb it.
2. On the data host:

   ```sh
   install -d -m 700 /root/hexta-backups && cd /root/hexta-backups && umask 077
   stamp=$(date -u +%Y%m%dT%H%M%SZ)
   docker exec shared-postgres pg_dump -U postgres -d hexta --format=custom > "pre-r5b-hexta-$stamp.dump"
   docker exec shared-postgres pg_dumpall -U postgres --globals-only > "pre-r5b-globals-$stamp.sql"
   ```

   The second file (roles and their password hashes) is needed only if the whole server is lost; roles are not
   touched by a restore of one database.
3. Check the dump before any migration runs. Both commands must succeed; keep the two small files next to the dump:

   ```sh
   docker exec -i shared-postgres pg_restore --list < "pre-r5b-hexta-$stamp.dump" | grep -c 'TABLE DATA'
   sha256sum pre-r5b-*-"$stamp".* > "pre-r5b-$stamp.sha256"
   docker exec shared-postgres psql -U postgres -d hexta -Atc "
     SELECT 'threads', count(*)::text FROM messaging_threads
     UNION ALL SELECT 'turns', count(*)::text FROM messaging_turns
     UNION ALL SELECT 'messages', count(*)::text FROM messaging_messages
     UNION ALL SELECT 'api_migration', max(version) FROM atlas_schema_revisions.atlas_schema_revisions" \
     | tee "pre-r5b-$stamp.counts"
   ```

4. Continue the cutover: merge the R5b release and put `automated` back; the migration job runs before the
   deployments as usual.

Restore, only when the cutover is abandoned:

1. Stop every client of `hexta`: remove `automated` from the files under `hexta/argocd/hexta/` and push, put the
   previous image tag back in `hexta/values/common.yaml` (revert the release commit), then
   `kubectl -n hexta scale deployment --all --replicas=0`. `--all` includes `pgbouncer` (chart `hexta-shared`),
   whose pooled server connections would otherwise keep the database in use.
2. No session may remain:
   `docker exec shared-postgres psql -U postgres -Atc "SELECT usename, count(*) FROM pg_stat_activity WHERE datname = 'hexta' GROUP BY 1"`
   prints nothing.
3. Move the converted database aside and restore the dump under the original name:

   ```sh
   cd /root/hexta-backups && sha256sum -c "pre-r5b-$stamp.sha256"
   docker exec shared-postgres psql -U postgres -v ON_ERROR_STOP=1 -c 'ALTER DATABASE hexta RENAME TO hexta_r5b_failed'
   docker exec -i shared-postgres pg_restore -U postgres -d postgres --create --exit-on-error < "pre-r5b-hexta-$stamp.dump"
   docker exec shared-postgres psql -U postgres -d hexta -c 'ANALYZE'
   ```

   `--create` recreates `hexta` with its owner, its `CONNECT` grants and its database settings from the archive.
   Without the disk space for two copies, `DROP DATABASE hexta WITH (FORCE)` replaces the rename; the converted
   state is then gone.
4. The counts query of the dump step, run again, must print exactly the content of `pre-r5b-$stamp.counts`.
5. Put `automated` back and push. The migration jobs of the previous release find their history already applied and
   the deployments start.

Limits. A restore discards everything written after the dump. If the migration failed before any new process
started, nothing was consumed and nothing is lost. If the new release already ran, customer messages it consumed are
still in Kafka (`hexta.ingress.received.v1`, within retention) but behind the consumer group's committed offset:
replaying them means resetting that group to the dump time while `ingress` is stopped, a separate decision at
rollback time. The connector database is not rolled back, so it can hold receipts and send results for messages the
restored `hexta` no longer has; how the previous release treats them is NOT verified. Remove
`hexta_r5b_failed` and the dump files once R7 has shipped without findings: they hold customer data and no schedule
replaces them.

## 7. Cross-cutting rules

- Atlas only (MIG-001 to MIG-008). Applied migrations are never edited. The three desired schemas change together.
- `messaging-command` stays the only writer of conversation tables.
- The design's invariants are enforced by tests in the phase that introduces them, not by review.
- One PR per phase; R4 is one PR reviewed by work package. Each PR updates the EPIC-013 session record and the system
  design modules it changes, and runs: `gofmt`, `go vet`, `go test -race`, `make migrate-validate`, web lint and
  build, the E2E suite on the local stack. DB tests use disposable databases; a check that cannot run is NOT_RUN.
- Bot agent ids do not change in R4, so playbooks, tests and permissions keep their references; conversation history,
  proposals and statistics are reset.

## 8. Risks

| Risk | Mitigation |
| --- | --- |
| R4 is one very large change; a defect found late blocks everything. | Work packages as separate commits; the branch runs the full test suite and E2E before review; the invariants are tests. |
| R4 cannot be undone in place. | Accepted (no production data). Fix forward, or reset the database to the previous release. |
| Old-shape events in Kafka after the release. | Consumers drop events whose thread or session does not exist (R4, W3 tests). |
| Three schema files drift apart. | R4 edits all three (and `migrations/ai`); the CI drift check must stay green. |
| A handover now produces two sessions, so "closed conversations" and "first response" change meaning. | R4 restates the measures and the statistics page text; history before R4 is gone anyway. |
| The owner changes a channel's agent and expects an immediate switch, but conversations in which a person is involved finish on the old agent (E2). | Say so in the settings screen (E2 is decided). |
| A team without active members would hide waiting conversations from everyone but the owner (E8). | An agent's team must have at least one active member; the owner can always claim. |
| Thesis text and screenshots no longer match the product. | R5; decide the timing against the defense date. |

## 9. Definition of done (whole migration)

- A connection has exactly one agent; an agent is a bot or a team; a thread is unique per connection, customer and
  agent and never changes agent.
- A session has exactly one handler; a handover closes one session and a person opens the next; a waiting thread
  has no open session.
- Every conversation message has a dense per-thread number; no message references a session.
- Inboxes, script, team and person bots, human agent rows, the reply-mode facade and the legacy control columns are
  gone from schema, code, contracts and web.
- R4 and R5 are merged into `main`, the checker reports zero findings on the test cluster after the release, and the
  system design modules describe the implemented model.

## 10. Before starting R4

1. Done (2026-12-20): E1–E12 approved; the owner allows resetting the data and planning the rest as one refactor.
2. Done: `feat/inbox-compact-layout` merged (PR #226); R3 merged (PR #232).
3. Owner decision on timing against the thesis defense: R4 changes the desk the thesis shows.
4. The local branches `claude/remove-auto-send-gates` (reply router) and `feat/tenant-model-choice` touch code R4
   rewrites: merge or drop them first.
