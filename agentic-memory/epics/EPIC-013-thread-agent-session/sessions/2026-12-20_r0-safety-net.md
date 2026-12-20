---
epic: EPIC-013
session: 2026-12-20_r0-safety-net
status: done
completed: true
date: 2026-12-20
---

# R0: safety net before the model changes

## Scope

Phase R0 of the [migration plan](../../../plans/2026-12-20_thread-agent-session-migration_plan.md) (section 4),
without its approval item (done the same day): repair the end-to-end helpers that call removed routes, sort the
tests that pin conversation behavior by fate, write the pre-cutover dump and restore procedure, and record the
checks on `main`. No application code, schema, contract or deployment changes. Parent epic:
[EPIC-013](../README.md).

## Starting evidence

- Branch `test/epic-013-r0-safety-net`, cut from `origin/main` `8436f62b` (merge of PR #225) in its own worktree,
  rebased onto `2a7d5e53` before delivery: PR #226 (compact web layout) merged meanwhile and changes no Go,
  migration, script or infrastructure file, so the recorded Go results stand. Delivered as [PR #228](https://github.com/TruongHoang2004/Hexta/pull/228) (open).
- Routes checked against `services/api/internal/present/http/router/{router,agent_routes,messaging_command_routes}.go`
  and the request DTOs in `present/http/dto/messaging.go`.
- A local stack of the user (`hexta-test-*` containers from `Hexta-infra` `test/local.sh`) was running Hexta
  `5c45554`, an older commit that still has `publishing-worker` and no media service. It was never rebuilt, seeded
  or used. With the owner's approval it was paused for the E2E run (follow-up below) and started again.

## Outcome and decisions

### 1. End-to-end helpers (`test/e2e`)

`claimThread` and `sendOn` in `seed_test.go` posted to `/turns/:id/claim`, `/turns/:id/handoff` and
`/turns/:id/messages`, which EPIC-009 P9 removed, and `claimThread` discarded the response. Both are used only by
the opt-in evidence seed (`TestSeedEvidenceTenant`), so the breakage was silent.

- `claimThread` transfers the turn to the owner's own human agent with
  `POST /turns/:id/actions/transfer {expected_turn_version, to_agent_id}`, in one step from the bot or from the team
  queue (the service allows a claim from either), like `claim()` in `client_test.go`. The former handoff step is
  gone, so the seeded conversation no longer carries the `staff_handoff` reason.
- `sendOn` sends with `POST /turns/:id/actions/send {client_message_id, attachments, expected_turn_version}`.
- Both retry only a `409 TURN_VERSION_CONFLICT` (new helper `versionConflict`), at most 20 times, and fail the test
  with the status and body on anything else. `ownerAgentID` is shared with `claim()`.
- Every other path the suite and the tools under `test/cmd` call exists today: auth, tenant requests, channel
  connections and Facebook OAuth, `/conversations*`, `/turns/:id/attachments*`, `/drafts/:id/approve`, `/agents`,
  `/scripts*`, `/settings/reply-mode`, `/knowledge-documents`, and the mock platform's `/mock/*`. No other helper
  uses a removed route.

### 2. Test fate table

Read from test names, their comments and the identifiers each test touches; test bodies were read only where the
fate was unclear. Fates:

- **keep**: the pinned behavior survives the redesign; the test stays.
- **keep, port Rn**: the behavior survives, but the test reaches or reads it through something that goes in phase
  Rn. The port must not change what is asserted.
- **rewrite Rn**: the behavior itself changes in Rn (who holds a conversation, handoff, claim, expiry, agent
  events, projection, routing).
- **delete Rn**: the behavior is removed in Rn.

Files of `services/api/internal/{core/service,core/types,repository,present,bootstrap}` that are not listed (auth,
tenants, sales, workflows, order cases, inventory, knowledge, scripts, quick replies, overview, statistics math, AI
instructions, health, CORS, Kafka security, composition tests) do not pin conversation behavior and are **keep**.
`repository/session_repository_test.go` is about login sessions, not conversation sessions.

Shared fixtures decide most ports:

| Fixture | Defined in | Changes in | Used by |
| --- | --- | --- | --- |
| `newBotFixture(t, mode)`, `setMode`, `settings` (a tenant set up through the reply-mode facade) | `core/service/reply_router_service_test.go` | R3: agent settings replace the reply mode | 18 files of `core/service` |
| `actionsFixture`, `assignmentRefs` (human agents, default team) | `messaging_turn_actions_test.go`, `turn_assignment_consistency_test.go` | R3, then R5 | 6 files |
| `messagingFixture`, `messagingFacade` (`Command("claim" …)`, `SendChannel`, `SendProposal`, `DiscardProposal`; `Conversations` calls `Rebuild` in place of the projector) | `core/service/messaging_service_test.go`, `messaging_facade_test.go`, `bootstrap/messaging_facade_test.go` | R5: claim and assign become thread actions and the view changes; R7 removes the routeless wrappers | 21 files |
| `testutil.RequireAgentFoundation` | `internal/testutil/agent_foundation.go` | R3 (default team agent and default bot agent), R7 (human agents, `team_agents`, inboxes gone) | `agent_controller_test.go`, `agent_foundation_db_test.go`, `turn_assignment_consistency_test.go` |
| `testutil.DatabaseBefore` (seed at an old version, then apply the rest of the history) | `internal/testutil/database.go` | every data migration of R1–R7 runs over these seeds | `agent_drafts_db_test.go`, `agent_foundation_db_test.go`, `turn_assignment_db_test.go`, `channel_backfill_db_test.go`, `bot_agent_migration_test.go`, `order_thread_migration_test.go` |

`core/service`:

| File | Fate | Note |
| --- | --- | --- |
| `agent_events_paths_test.go` | rewrite R5 | Events of every write path: `conversation.assigned` becomes "session opened", `resolved` "session closed", `transferred` is retired, no event outside a session |
| `bot_agent_migration_test.go` | keep | Pins an applied migration (`bots.agent_id` backfill) |
| `bot_auto_answer_test.go` | rewrite R3 | The per-bot opt-in survives; the test drives it through the reply-mode facade, the default inbox and a script bot. Not named by the plan |
| `bot_events_test.go` | keep, port R3 | `bot.changed` in the registry transaction. R3 narrows it to AI bots without a team, R7 drops `brain` and `team_id`. Not named by the plan |
| `bot_playbook_service_test.go`, `bot_playground_service_test.go`, `playbook_rules_test.go` | keep, port R3 | Playbook, rules, playground, test cases and the configure grant; `TestPlaybookRulesDecideTheBotsReply` reads the handoff state (R5) |
| `bot_runtime_service_test.go` | rewrite R5 | The bot worker acts only on an open bot session of its agent; ask-bot answers a member session |
| `bot_tool_db_test.go`, `bot_tool_service_test.go` | keep | Tool authority and tenant isolation |
| `channel_service_test.go`, `channel_telegram_service_test.go`, `channel_testplatform_service_test.go` | keep, port R5 | Connect, pause, rotate and disconnect are untouched. The ingress-and-send tests take the turn with `Command("claim")` and send with `SendChannel`; idempotent intent, delivery results and failure categories survive |
| `channel_connections_test.go`, `channel_events_test.go`, `channel_identity_test.go`, `connection_events_test.go` | keep | Channel and connection registry |
| `characterization_agent_migration_test.go` | rewrite R3 and R5 | R3: `…NewTurnHandlingByReplyMode`, `…NewTurnByReplyModeOnBothIngressPaths` (by agent). R5: `…ExpiryDueMatrix`, `…ExpiryByHandlingState`, `…RouterHandoffReasonMatrix`, `…ControlGenerationFencesInFlightAIRun`, `…TurnCommandConflictMatrix`, `…StaffRequestedProposalSurvivesNewCustomerMessage`, `…ReplyBaselineReport`. `…AutoSendGateMatrix` keeps its meaning (invariant 6) and is ported |
| `conversation_projector_test.go` | rewrite R5 | R4 adds `agent_id` first. "Events roll back with the command" and "once per thread and transaction" survive |
| `conversation_stream_hub_test.go`, `messaging_realtime_test.go` | keep | Realtime hints per tenant, pushed only after commit |
| `inbox_routing_test.go` | rewrite R3 | Becomes agent routing: connection to agent, default agent for simulator threads, a disabled bot fails closed to the team. `TestInboxBotOffHandsBotTurnToTeam` changes again in R5 |
| `ingress_service_test.go`, `ingress_media_test.go` | keep | Authority, replay, no AI side effect, thread naming, media and avatar. R4 changes the thread key under them |
| `messaging_attachment_test.go` | keep, port R5 | Staff upload and send; uploads stay keyed by session id |
| `messaging_bot_actions_test.go` | rewrite R5 | Bot send on its own open session; a bot transfer closes it. Review gate, internal-id review and the intent label survive |
| `messaging_drafts_test.go` | rewrite R5 | Approving takes the conversation over (E4). "A draft is not history", "an auto-sent candidate has no draft" and approve replay survive |
| `messaging_maintenance_service_test.go` | split | Channel pause tests: keep (cancellation selects by session range from R5). `TestSettingsChangeDefersRealignmentToMaintenance`, `TestInboxBotChangeUnderRestrictedRole`, `TestTurnMaintenanceServiceValidatesScope`: rewrite R3 (agent settings; realign by connection only), delete R4 (realign removed) |
| `messaging_service_test.go` | rewrite R5 | Carry over unchanged in meaning: `TestMessagingConcurrentInboundReplay`, `TestMessagingAuditFailureRollsBack`, `TestMessagingInputBounds`, `TestSendActivityIsNotLostToAnEarlierTurnRead`, tenant revocation, pagination. `TestMessagingDeskLegacyUnassignedQueue` pins a legacy turn shape that the R5b conversion turns into a waiting thread: delete R5 |
| `messaging_session_test.go` | rewrite R5 | Survive: session list pagination and tenant isolation, outcome edit authorization, order linking, "the next message opens a new session", "a replay never resurrects a closed session" |
| `messaging_turn_actions_test.go` | rewrite R5 | `TestTurnActionLegacyWrapperEquivalence` is deleted in R5: the wrapped transitions change before the wrappers go in R7 |
| `multi_bot_test.go` | rewrite R3 | Several bot agents, one per connection. `TestDefaultInboxBotDrivesReplyMode`: delete R3. `TestInboxInactivityWindowExpiry`: window from the agent (E5) |
| `order_thread_migration_test.go` | keep | Pins an applied migration |
| `person_bot_test.go`, `team_bot_test.go` | delete R3 | Person and team bots |
| `reply_auto_answer_test.go`, `reply_router_callback_test.go`, `reply_router_instructions_test.go`, `reply_router_knowledge_test.go`, `reply_usage_test.go` | keep, port R3 | Auto-send gates, run callback and timeout, tenant instructions, citations, token usage. Assertions on "waits for staff with reason X" are restated on the thread in R5 |
| `reply_mode_decisions_test.go` | rewrite R3 | Against the bot agent's enabled and review settings. `TestReturnToBotIsRefusedWhileBotIsOff`, `TestPendingProposalWaitsForStaffAndBlocksExpiry`, `TestReviewMarkIsClearedBySendAndProjectedFromEvents` change again in R5 |
| `reply_review_learning_test.go` | split | Masked review examples: keep, port R3. `TestConversationFiltersAndPrioritySort`: rewrite R5 (filters and ranks follow the thread state). Not named by the plan |
| `reply_router_service_test.go` | rewrite R5 | `TestReplySettingsOwnerOnlyWithOptimisticVersion`: delete R3. `TestProposalSendAuthorityAndStaleGeneration`, `TestProposalDiscardSendsNothing` exercise routeless wrappers: delete R7 once the draft tests cover the same rules |
| `reply_script_matcher_test.go` | keep | `TestAICandidateAppliesGoGates` loses the control generation basis in R5 |
| `reply_session_context_test.go` | keep, port R5 | Budget and skip rules of the AI history survive; its input becomes the thread across sessions (E9). Not named by the plan |
| `script_bot_test.go` | split | `TestScriptBotNeverAsksTheAI`: delete R3. `TestRefusedBotReplyEndsWithStaff` pins invariant 2 (a bot that cannot act leaves the conversation with staff) with an AI bot: move it, do not delete it. The plan deletes the whole file |
| `turn_assignment_consistency_test.go` | rewrite R3, delete R5b | R3 changes what the dual write stores; R5b stops writing the assignment columns. The plan lists it under R7 only |
| `turn_expiry_service_test.go` | rewrite R5 | `TestMessagingResolveNeedsHumanAuthorization`: delete R5 (no resolve, E6). Survive: only confirmed sends count as activity, in-flight sends defer expiry, a replayed message opens no session, concurrent instances |

`core/types`:

| File | Fate | Note |
| --- | --- | --- |
| `agent_test.go` | split | `TestBotAgentStateFor`: rewrite R3. `TestBotKinds`: delete R3. `TestTurnAssignmentFor`: delete with the type in R7 (unused from R5b) |
| `messaging_test.go` | rewrite R5 | `TestMessagingInboundPlacementIgnoresReplayedHistory`: keep. `TestInactivityWindowPerInbox`: rewrite R3 (per agent) |
| `channel_test.go` | keep | Thread display names and the platform of a thread key |

`repository`:

| File | Fate | Note |
| --- | --- | --- |
| `agent_drafts_db_test.go` | keep, adjust R7 | Pins the draft backfill; R7 clears `author_agent_id` on member-written messages |
| `agent_events_db_test.go` | rewrite R5 | |
| `agent_foundation_db_test.go` | rewrite R2, R3, R7 | R2 adds `team_members`; R3 the default team agent and `connection_agents`; R7 drops human agents, `team_agents` and inboxes |
| `bounded_context_boundary_test.go` | keep | It reads `pg_tables`, so the ownership matrix must gain `team_members` in R2 and `connection_agents` in R3, not only in R7 as the plan says |
| `write_boundary_test.go` | keep | The restricted role still cannot write conversation tables. Its writer file list names `bot_inbox_repository.go` (replaced in R3) and `messaging_maintenance.go` (realign half removed in R4) |
| `stats_repository_db_test.go` | split | `TestStatsRollupCountsEveryMeasure`: rewrite R5 (first response per session by range, closed and handoff counts). Scope, tenant isolation, idempotence, buckets, lock and usage: keep, fixture ported |
| `turn_assignment_db_test.go` | adjust R3, delete R7 | Asserts the assignment columns after the full history |
| `outbox_repository_test.go` | keep | |

`present`:

| File | Fate | Note |
| --- | --- | --- |
| `grpc/messaging_write_test.go` | split | Auth and validation: keep. `TestMessagingWriteCascades`: rewrite R3 (`RealignTurns` by connection only), realign part deleted R4, send cancellation kept |
| `grpc/run_callback_test.go`, `grpc/bot_tools_test.go` | keep | |
| `http/controller/agent_controller_test.go` | rewrite R3 | `TestAgentsHTTPContract`: agents are bots or teams, teams carry `member_ids` (R2). `TestInboxAndBotHTTPContract`: delete R3, replaced by the agent settings contract |
| `http/controller/reply_settings_controller_test.go` | delete R3 | `/settings/reply-mode` goes. Not named by the plan |
| `http/controller/messaging_controller_test.go` | rewrite R5 | |
| `http/controller/messaging_action_controller_test.go` | rewrite R5 | Transfer body, no resolve, new claim and assign with `expected_thread_version`. The draft contract survives; approve answers with the new member session |
| `http/controller/messaging_bot_action_controller_test.go` | keep | Bot token scope is checked before the service; paths do not change |
| `http/controller/conversation_stream_controller_test.go`, `http/controller/catalog_tools_controller_test.go` | keep | |
| `http/router/messaging_command_routes_test.go` | split | Route list: rewrite R5. Gateway tests: keep |
| `http/router/messaging_query_routes_test.go` | keep | |

`bootstrap`:

| File | Fate | Note |
| --- | --- | --- |
| `connector_integration_test.go` | keep | Signed webhook to Kafka to one stored message to a tenant-authorized read. R4 changes the thread key under it |
| `connector_outbound_integration_test.go`, `connector_telegram_integration_test.go` | keep, port R5 | Claim through `Command`, send through `SendChannel`, delivery results |
| `messaging_test.go`, `worker_test.go`, `outbox_test.go`, `outbox_integration_test.go` | keep | Composition and relay; R5 adds the thread actions to the command process wiring |

`test/e2e` scenarios:

| Scenario | Fate | Note |
| --- | --- | --- |
| `TestInboundMediaAndAvatarsFromBothPlatforms` | keep | |
| `TestStaffUploadsAreDeliveredToBothPlatforms`, `TestUploadRejectionsAndProviderMediaFailure`, `TestProviderRejectsMediaShowsMediaRejected` | keep, port R5 | `claim` becomes the thread claim; the upload belongs to the member session it opens |
| `TestBotRepliesThroughTheReplyRouter` | rewrite R3 and R5 | R3: reply-mode endpoints become agent settings; the opt-in subtest moves to the bot agent. R5: "hands off" asserts a waiting thread with its reason; approving a draft takes over. The script answer and the cited answer survive |
| `TestSeedEvidenceTenant` (opt-in) | port R3 and R5 | `setReplyMode`, `claim`, `claimThread`, `sendOn` |
| New in R5 | add | The five flows of the R5 exit check |

Outside the five directories, for the phases that own them: `services/api/docs/contract_test.go` lists the routes
(R3, R5); `mapper/agent/httpmap/mapper_test.go` (R3) and `mapper/reply/persistencemap/mapper_test.go`
`TestSettingsCarryNoStoredMode` (R3); `packages/shared/events/agent`, `events/messaging` and `events/bots` tests
(R5, R4 and R5, R3 and R7); `services/conversation` bot agent projection tests (R3, R7); web
`turn-actions.test.mjs` (R5) and `bot-inbox-forms.test.mjs` (R3). `cmd/turn-assignment-check` and `test/cmd/loadgen`
have no tests.

Plan against the tree: every file the plan names in R2, R3 and R5 exists. What it misses or dates differently is
marked above: `bot_auto_answer_test.go`, `bot_events_test.go`, `reply_review_learning_test.go`,
`reply_session_context_test.go`, `reply_settings_controller_test.go`, the realign tests of
`messaging_maintenance_service_test.go` and `grpc/messaging_write_test.go` (R3 before R4), the surviving test in
`script_bot_test.go`, the turn assignment tests (R5b, not R7), `bounded_context_boundary_test.go` (R2 and R3, not
only R7), and `docs/contract_test.go`.

### 3. Dump and restore

Plan section 6.1. The commands were rehearsed on a disposable PostgreSQL 17 with pgvector (the image of the data
host): dump, a simulated conversion, restore under the original name. Owner, `CONNECT` grants, database settings,
the Atlas revision and a `vector` column with its HNSW index came back. Not run on the data host; the Argo CD and
`kubectl` steps were read from `Hexta-infra` `origin/main` `3125a4c` (the local checkout is 43 commits behind and
has uncommitted changes), not executed. The cluster runs PgBouncer in front of the database, so the restore scales
it down with the other clients.

## Verification and evidence

Run twice with the same results: on the unmodified tree at `8436f62b` (race tests 475 s) and on this branch's tree
with the helper repair (320 s); `services/` and `packages/` are identical in both. Go 1.27.4, Atlas v1.2.1.
DB-backed tests used a disposable Compose fixture started for this run (PostgreSQL 17 with pgvector, Kafka
7.6.1, Redis 7.4 on ports 55449, 59192 and 56479, the images of `infrastructure/compose.connector-test.yml`), with
`connector_fixture` and `media_fixture` migrated by `scripts/migrate.sh apply` and the role `hexta_api_app`
created before any test database.

| Check | Command | Result |
| --- | --- | --- |
| Format | `sh scripts/check-gofmt.sh` | PASS |
| Vet | `go vet ./services/api/... ./services/connector/... ./services/media/... ./services/bot/... ./services/conversation/... ./packages/shared/... ./test/...` | PASS |
| Race tests | `go test -race -p 1 -count=1` on the same seven patterns, with `API_TEST_DATABASE_URL`, `MEDIA_TEST_DATABASE_URL`, `CONNECTOR_TEST_DATABASE_URL`, `API_TEST_APP_ROLE_PASSWORD`, `KAFKA_TEST_BROKERS`, `API_TEST_REDIS_ADDR` set | PASS: 64 packages with tests, 667 tests passed (844 with subtests), 0 failed, 8 skipped (below) |
| Kafka SASL/TLS live test | `packages/shared/kafkatransport` `TestSecurityPublishAndReadLive` | NOT_RUN: no secured broker (`KAFKA_TEST_SECURE_BROKERS`) |
| Redis AUTH/TLS live test | `services/api/internal/infrastructure/cache` `TestRedisSettingsAuthenticateLive` | NOT_RUN: no secured Redis (`API_TEST_REDIS_AUTH_ADDR`) |
| End-to-end suite | `cd test && HEXTA_E2E=1 HEXTA_API_URL=http://localhost:8080 HEXTA_WEB_URL=http://localhost:3000 HEXTA_MOCK_URL=http://localhost:58090 go test -count=1 ./e2e/...` (what `make e2e` runs) | PASS (follow-up below): 5 tests with 10 subtests passed, 0 failed, 1 skipped (the opt-in evidence seed), 36 s |
| Repaired helpers | Same environment plus `HEXTA_EVIDENCE_SEED=1 HEXTA_EVIDENCE_DIR=<scratch> go test -count=1 -v -run TestSeedEvidenceTenant ./e2e/...` | PASS, 29 s: `claimThread` and `sendOn` ran against the API; the claimed conversation ended `STAFF_ACTIVE` with the owner and its staff photo failed with `media_rejected`, as the scenario intends |
| Migrations, web lint and build | `make migrate-validate`, `pnpm` | NOT_RUN: no schema or web change |

`go test ./...` from the repository root does not apply to a Go workspace without a root module; the seven patterns
are the workspace modules of `go.work`.

### Follow-up: E2E run (2026-12-20, owner approved pausing the local stack)

- The owner's `hexta-test` stack was stopped with `docker compose -p hexta-test stop` (containers and volumes
  kept). A temporary stack was built from this branch at `46fa3f71`, whose service, web and infrastructure sources
  equal `main` `2a7d5e53`: `COMPOSE_PROJECT_NAME=hexta-r0-e2e ./scripts/local.sh --media up --build -d --wait`
  (fake AI provider, mock Meta and Telegram, media service on the local S3 gateway). All services became healthy.
- Results are the two rows above. Passed: inbound media and avatars on both platforms, staff uploads delivered to
  both platforms, upload rejections, provider media rejection, and the reply router scenario (script answer
  auto-sent, cited answer waiting for staff then approved, request for a person handed off, auto-send opt-in).
- The temporary stack was removed with its volumes and images (`down -v --rmi local`), the generated
  `infrastructure/.env.local*` deleted, and `hexta-test` started again with `docker compose -p hexta-test start`:
  the same 13 containers on the same images, health endpoints answering, both volumes present.
- Side effect on `hexta-test`: its mock platform keeps state in memory, so after the restart it lists no Telegram
  bot while the stack's database has one active Telegram connection. That connection receives nothing from the mock
  until it is paused and resumed (or reconnected) in Settings › Channels, as `infrastructure/README.demo.md`
  describes. Not repaired here: it needs the owner's sign-in on that stack. The start also re-ran the stack's
  one-shot init and migration jobs with their own images (all exited 0).

## Remaining work and handoff

- R0's exit check (race tests and the E2E suite green on `main` on a local stack, fate table recorded) is met by
  the runs above. The host ports of `infrastructure/compose.demo.yml` are fixed, so a later E2E run again needs
  the ports of any other local stack.
- The R0 checklist line of the epic is ticked only after [PR #228](https://github.com/TruongHoang2004/Hexta/pull/228) is merged.
- Not changed here: PR #226 merged `feat/inbox-compact-layout`, which settles item 3 of the plan's section 10 and
  one risk row, and it reshaped desk components that the plan's R5 web list names; the plan text still says
  otherwise.
- R1 and R2 can start from the fate table; both must add their tables to `bounded_context_boundary_test.go`.

### Follow-up: merged (2026-12-20)

- [PR #228](https://github.com/TruongHoang2004/Hexta/pull/228) was merged into `main` as `481db5cd` on the owner's
  instruction after its checks passed (backend tests and lint, Go and schema checks, Python AI tests, issue
  reconciliation, Vercel). The merge commit carries `[skip ci]` and no workflow ran for it, so no image was built or
  released. Verified with `git merge-base --is-ancestor` on `origin/main` and the PR state.
- R0 is complete: the helper repair, the fate table and plan section 6.1 are on `main`, and the exit check was met
  by the recorded runs. The epic's R0 line is ticked; the epic itself stays in progress.
- After the E2E run the owner asked to leave the local `hexta-test` stack off until it is needed again. It is
  stopped with its containers and volumes kept (`docker compose -p hexta-test start` brings it back), so its fixed
  host ports are free for the E2E runs of R1 and R2. Its Telegram connection still needs a pause and resume once
  the stack runs again.
- Still open from this session, for whoever owns them: the dump on the data host (part of the R5b window), the two
  secured Kafka and Redis live tests, and the plan text about `feat/inbox-compact-layout` (merged as PR #226).
