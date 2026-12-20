---
epic: EPIC-013
session: 2026-12-20_r4-target-model
status: done
completed: true
date: 2026-12-20
---

# R4: target model in one refactor

## Scope

Phase R4 of the [migration plan](../../../plans/2026-12-20_thread-agent-session-migration_plan.md) (section 4, work
packages W1–W7): the conversation domain goes to the target model of the
[design](../../../designs/2026-12-20_thread-agent-session_design.md) in one branch and one pull request. The
conversation data is deleted instead of converted (owner, 2026-12-20). Parent epic: [EPIC-013](../README.md).

## Starting evidence

- Branch `feat/epic-013-r4-target-model` in worktree `Hexta-epic013-r4`, cut from `origin/main` `229365b2` (merge of
  PR #233).
- R0–R3 are merged. Two local branches touch code R4 rewrites and are not on `main`
  (`claude/remove-auto-send-gates`, `feat/tenant-model-choice`); they are not part of this work.
- The owner's local stack `hexta-test-*` was stopped when this session started (containers exited); it was not started,
  rebuilt or reseeded.

## Outcome and decisions

Status by work package when this session stopped (2026-12-20, the owner asked to stop: out of budget). The branch
`feat/epic-013-r4-target-model` was pushed to `origin` at the owner's request after the stop; there is no pull request.

| Package | State | Commit |
| --- | --- | --- |
| W1 schema reset | done, verified (see below) | `8a3e0011` |
| W2 threads keyed by agent, routing | production code done, NOT tested | `76c0dbf8` |
| W4 messages without a session | production code done, NOT tested | `42940927` |
| W3 single-handler sessions, thread state | production code done except `cmd/thread-state-check`, NOT tested | `dfc29214` |
| W5 contracts and dead code | production code done except the guard lists and Swagger, NOT tested | `06a72c6c` |
| W6 web desk | not started (a subagent was started and stopped before it changed any file) | |
| W7 tests | not started: the existing Go tests of the packages listed under "Remaining work" no longer compile | |

Commit order is W1, W2, W4, W3, W5 (W4 was committed before W3 by mistake; reorder when squashing fixups). The W2
commit also carries three deletions that belong to W5 (`cmd/turn-assignment-check`, `repository/turn_assignment.go`,
`repository/messaging_agents.go`) and `reply_turn_helpers.go` (its helpers moved to `session_lifecycle.go`, W3). Only
the tip is meant to build: each commit groups files by package, not a buildable step.

### Engineer decisions (gaps the design and plan leave; none changes D1–D14 or E1–E12)

1. **Agent kind rename needs two generated steps.** `agents.kind` `ai` becomes `bot` (design section 5). A generated
   migration cannot both drop the old check and add the new one around a data change, so the API and conversation
   histories take four files: reset (data), target model (generated, the kind check accepts `ai` and `bot`), rename
   (data), final check (generated). The pattern is R3's.
2. **Waiting fields.** `waiting_since` and `waiting_reason` are both set exactly while a thread waits. Reasons:
   `new_conversation` (a customer wrote to a team agent), `bot_off`, the bot's handover reasons
   (`customer_requested_staff`, `insufficient_information`, `ai_error`, `business_review`) and `staff_handoff` (a
   member's release without another reason). A session closed with `handed_off` or `released` stores the same reason
   in `handoff_reason`.
3. **"The member has replied" (E6) is derived, not stored.** A member session has a reply when its range holds an
   outbound message whose delivery did not fail. The expiry scan and the locked recheck both read it from the
   messages; the design's column list has no flag for it.
4. **Return to the bot from a waiting thread.** Design 4.2 allows `waiting` → `bot`, but its route table only has the
   session route `POST /turns/:id/actions/transfer` and a waiting thread has no session. Added the thread action
   `POST /conversations/:id/actions/return-to-bot` (`expected_thread_version`; owner only, as no member handles a
   waiting thread). The session route keeps `to: "bot"` for a member session (the handling member or the owner).
5. **Review examples stay.** `reply_review_examples` rows name deleted proposals but are learning data (knowledge);
   the plan's delete list does not name them.
6. **Session closes and sends.** Closing a bot session (any cause) cancels its sends that were not dispatched; a
   manual close also cancels the member's. A release, reassignment or return to the bot leaves the member's sends in
   flight to be delivered, as a transfer did before. Every close supersedes the session's live proposal (its draft is
   rejected), except the approval that takes the conversation over, which sends that proposal.
7. **A bot-written message's author** (`author_agent_id`) is the thread's agent; a member's message has none
   (`actor_id` names the member). Before, every bot message named the tenant's default bot agent.

8. **Summary counts.** `GET /conversations/summary` reports `waiting_staff_count` (threads in state `waiting`) and
   `review_pending_count` (bot sessions whose draft waits for review). Before, one count held both. The `waiting`
   filter lists waiting threads only (plan); `review` lists the others. The desk bell keeps the waiting count.
9. **Approve answers with the conversation.** `POST /drafts/:id/approve` returns `{message, conversation}`; after a
   takeover `conversation.turn` is the approver's new session (design 6.1: "answers with the new member session").
   `POST /turns/:id/actions/transfer` and the three thread actions return the conversation too.
10. **Thread version conflict.** A thread action with a stale `expected_thread_version` answers 409
    `THREAD_VERSION_CONFLICT` with the current conversation as data (the session actions keep `TURN_VERSION_CONFLICT`).
11. **Ask-bot answers the thread's newest customer message**, not the session's: a member who took a waiting thread
    asks about messages that arrived before their session opened. The bot's own send still answers the newest customer
    message of its own session.
12. **A member's ask-bot draft and invariant 1.** On a member's session the bot may record only a draft that the
    member asked for (never a message, never a state change); everything else a bot does needs its own open bot session.
13. **First reply time** is literal "per session by range": a member who takes a waiting thread has no customer message
    inside their session before their first reply, so that session is in no first-reply figure. The wait of a `waiting`
    thread is in no statistic; measuring it would be a new figure (not built).
14. **Old events.** A `messaging.conversation.changed` payload without `agent_id` and `state` is ignored by the
    projector (`LegacyShape`), and the view writer inserts nothing for a thread that does not exist. The bot worker
    drops an agent event whose thread, session or message is gone; `conversation.transferred` events fail validation
    and are skipped.
15. **Owner sees one more thing the design does not spell out:** the owner can no longer send without taking the
    conversation (send is the handler's), and an idle conversation has no action at all until the customer writes.

### Go production code (W2–W5): where things are

- Types: `core/types/messaging.go` (thread state, session handler, close causes, `InboundPlacement`, `ExpiryDue`),
  `agent.go` (agent kinds `bot`/`team`, `AgentRouting`, action inputs), `reply.go` (`Stale`, `DraftApproval`).
- Repository: `messaging_threads.go` (customer threads, `ConnectionAgentID`, `TeamMember`), `messaging_sessions.go`
  (`OpenSession`, `SaveTurn`, `CloseTurn`, `SetThreadWaiting`, the single thread state write),
  `messaging_ranges.go` (range reads, send cancellation, `sendActivitySQL`), `agent_events.go`,
  `messaging_conversation_events.go`, `conversation_view_repository.go`, `messaging_query_repository.go`,
  `messaging_turn_expiry.go`, `agent_routing.go`, `stats_rollup_sql.go`.
- Services: `messaging_thread_routing.go` (`routeInbound`, design 4.3), `session_lifecycle.go` (`lockedSession`,
  `endSession`, `botHandoff`, `placeInbound`), `messaging_thread_actions.go` (claim, assign, return to bot),
  `messaging_turn_actions.go` (transfer, send), `messaging_session_commands.go`, `messaging_proposal_commands.go`,
  `messaging_bot_actions.go`, `reply_router_service.go` (`decideJob`), `bot_runtime_service.go`,
  `turn_expiry_service.go`, `conversation_projector.go`.
- HTTP: `dto/messaging.go`, `dto/agent.go`, `controller/messaging_action_controller.go` (thread actions, send,
  transfer), `messaging_draft_controller.go`, `router/messaging_command_routes.go`.

### W1 schema (Atlas)

Histories, all appended (no applied file edited, no squash):

| History | Files |
| --- | --- |
| `migrations/api` | `20261220143651_r4_conversation_reset` (data), `20261220143724_r4_target_model` (generated), `20261220143746_r4_agent_kind_bot` (data), `20261220143757_r4_agent_kind_check` (generated) |
| `migrations/conversation` | `20261220143806_r4_conversation_reset` (data), `20261220143820_r4_target_model` (generated), `20261220143821_r4_agent_kind_bot` (data), `20261220143828_r4_agent_kind_check` (generated) |
| `migrations/bot` | `20261220143828_r4_bot_reset` (data), `20261220143840_r4_target_model` (generated) |
| `migrations/ai` | `20261220143840_r4_reset_session_summaries` (data) |

Data files were created with `atlas migrate new <name> --env <env>` and hashed with `atlas migrate hash`; schema files
with `atlas migrate diff <name> --env <env>` from the edited desired SQL. Atlas ran on the host (v1.2.1) with the root
`atlas.hcl`, which is what the `make migrate-init` and `make migrate-diff` targets run inside the local stack's
migrator container; the make targets were not used because they start the default Compose project's Postgres on the
ports of the owner's stack.

What the reset deletes and keeps is in the header of `20261220143651_r4_conversation_reset.sql`. The role revoke
migration (`20261209100000_messaging_write_boundary`) needed no follow-up: R4 creates no table, and the grants of an
altered table stay.

## Verification and evidence

W1 only is verified. For W2–W5 the only check run is compilation.

| Check | Command | Result |
| --- | --- | --- |
| Atlas history integrity | `make migrate-validate` | PASS (api, ai, connector, media, bot, conversation) |
| Desired schema = history | `atlas migrate diff ci_schema_check --env <env>` for api, ai, connector, media, bot, conversation | PASS: in sync, no file written |
| Fresh apply on empty databases | `MIGRATE_TARGET=<env> ./scripts/migrate.sh apply` with the URL of an empty database of a disposable PostgreSQL 17 (pgvector image), for api, conversation, bot and ai | PASS: 86, 10, 4 and 7 migrations |
| Upgrade with data | API history applied to `20261220123948`, rows seeded by hand (AI bot, script bot, human agent, team agent, inbox with a human first agent, thread, open turn, messages, proposal, view row, rollup state), then `atlas migrate apply --env api` | PASS: 4 migrations; the bot agent (kind `bot`) and the team agent remain, one AI bot, no conversation rows, `team_members` kept, inbox and reply-settings tables gone |
| Go production build | `go build ./services/api/... ./services/connector/... ./services/media/... ./services/bot/... ./services/conversation/... ./packages/shared/...` | PASS at `06a72c6c` |
| Proto bindings | `protoc` 34.1 with protoc-gen-go v1.36.11 and protoc-gen-go-grpc 1.6.1 on `ai/v1/service.proto` and `messaging/v1/write.proto`; `grpc_tools.protoc` from `services/ai/.venv` on `service.proto` | regenerated |
| Python RPC tests | `cd services/ai && uv run pytest -q tests/test_rpc.py` | PASS: 10 tests (the rest of the Python suite NOT_RUN) |
| gofmt, `go vet`, `go test -race`, web lint/build/tests, full `pytest`, E2E, browser pass, `cmd/thread-state-check` | | NOT_RUN: the Go tests do not compile yet; W6 and W7 are not started |

## Remaining work and handoff

In this order:

1. `cmd/thread-state-check` (W3, read-only): thread state against its open session (bot/member has exactly one open
   session of that handler kind, idle/waiting has none), disjoint increasing session ranges per thread, one engaged
   thread per `(tenant_id, external_key)`, `thread_seq` dense with `max = count = last_seq`, waiting fields set exactly
   while waiting. Put the SQL in a repository type like the removed `TurnAssignmentRepository` did.
2. Swagger: `make swagger` (routes and DTOs changed), then `services/api/docs/contract_test.go`.
3. W7 Go tests. These packages' tests do not compile (from `go vet`): `packages/shared/events/{agent,bots,messaging}`,
   `packages/shared/pkg/outbox`, `services/api/internal/{bootstrap,core/service,core/types,infrastructure/ai,
   mapper/agent/httpmap,mapper/reply/persistencemap,present/grpc,present/http/controller,present/http/dto,repository}`,
   `services/conversation/internal/{consumer,repository}`; `services/bot` tests insert `brain` and
   `control_generation`; `internal/testutil/agent_foundation.go` still describes human agents. Use the R0 fate table:
   rewrite against the new model only, no conversion tests; delete tests of removed things (turn assignment, realign,
   reply settings mapper, routeless wrappers `Command`, `SendChannel`, `SendProposal`, `DiscardProposal`,
   `RegenerateProposal`, which no longer exist). Invariants 1–7 of the design are tests. Add a DB test that seeds
   pre-R4 rows before `20261220143651` and asserts the reset (the manual check above). Update the guard lists in
   `write_boundary_test.go` and `bounded_context_boundary_test.go`. Tests that seed at an old migration
   (`testutil.DatabaseBefore`) now run the R4 reset over their seeds: adjust what they assert afterwards.
4. W6 web (`apps/web`): the contract is the Go DTOs and the swagger comments of the controllers. Changes: conversation
   `thread` has `agent_id`, `state`, `version`, waiting fields, `last_seq`; `turn` may be null and has `handler_kind`,
   `handler_member_id`, `handoff_reason`; no `control`, `handling_state`, `assignee_id`, `needs_human`,
   `control_generation`, `last_handler_id`, message `turn_id`; filters `all|mine|waiting|bot|review` plus `agent_id`;
   summary has two counts; thread actions `claim`, `assign`, `return-to-bot` with `expected_thread_version`; transfer
   body `{expected_turn_version, to: team|bot, reason?}`; approve returns `{message, conversation}`; `resolve` and
   `needs-human-panel.tsx` go; agents `kind` `bot|team` without `type`/`member_id`, teams `member_ids` only, bots
   without `brain`/`kind`/`team_id`; history grouped by `thread_seq` and session range with the waiting stretch between
   sessions; agent name on list rows and header; the channel agent field says that conversations with a person
   involved finish on the old agent (E2); statistics text for closed conversations, handoffs and first reply; i18n
   `en` and `vi`.
5. E2E (`test/e2e`): the scenarios of plan W7; then the checks of the task (gofmt, vet, race tests on disposable
   databases, Atlas checks again, web lint/build/tests, `pytest`, E2E on a temporary stack, browser pass,
   `cmd/thread-state-check` on the E2E data).
6. Records: this file, the epic README, system-design modules 03, 04, 06, 07, 09, the plan's status line, CHANGELOG;
   then the pull request (it must say that merging deletes all conversation data on the test cluster, changes the
   desk and cannot be rolled back in place). Do not merge it.

Other notes:

- Later fixes to a package commit: `git commit --fixup <hash>` and, before pushing,
  `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash 229365b2` (also the moment to put W3 before W4).
- The disposable fixture of this session (Compose project `hexta-r4-fixture`) was removed with its volume. A copy of
  its Compose file (PostgreSQL 17 pgvector on 55479, Kafka on 59222, Redis on 56509) is in the shared notes folder of
  this session group as `r4-fixture.compose.yml`; the R0 record describes the databases, the role and the variables
  the Go tests need.
- The owner's `hexta-test-*` stack was not touched (it was already stopped).

## Follow-up: second working session (2026-12-20, stopped again at the owner's request)

Continued in the coordinating session from the handoff above, with four parallel workers on disjoint directories.
Stopped before verification; the branch is pushed with everything committed.

| Commit | What | State |
| --- | --- | --- |
| `f69ed3f3` | Repository tests on the target model, `cmd/thread-state-check` (+ README, DB test), R4 reset DB test, guard lists, testutil (`agent_foundation.go` on the new model; new `DatabaseSteps`, `DatabaseURL`). Production fix: `writeThreadState` never persisted `state`, `version` and the waiting fields (read-only GORM mapping); it now updates the table directly | DONE: `go test -race -p 1 -count=1 ./services/api/internal/repository/... ./services/api/internal/testutil/... ./services/api/cmd/thread-state-check/...` PASS, 50 tests |
| `8525ea57` | W6 web: desk actions by thread state, history by `thread_seq` and session range, agent filter, two summary counts, agents bot/team, channel agent note (E2), statistics notes, i18n | DONE: web lint, build, `node --test` (45) PASS; browser pass NOT_RUN |
| `44374587` | `core/service`, `core/types` and `bootstrap` tests rewritten toward the target model | UNFINISHED: compiles; tests not run to completion |
| `c8cd696e` | Tests of `packages/shared`, `services/conversation`, `services/bot`, mapper, DTO, controllers, router, gRPC, infrastructure; Swagger regenerated; E2E helpers and new scenarios in `test/e2e/thread_session_test.go`; controller fixes (the list passes `agent_id`) | UNFINISHED: compiles; tests not run to completion; E2E not run |

Web contract gaps the web worker reported (not fixed): the session inside a conversation has no `first_seq`/`last_seq`
(the desk reads ranges from `GET /conversations/:id/sessions`); an empty session returns `first_message_id: ""` (jump
pages by `first_seq`).

Remaining, in order:

1. Run and fix: `go test -race -p 1 -count=1` over `./packages/shared/... ./services/conversation/... ./services/bot/...
   ./services/api/...` (disposable PostgreSQL, Kafka, Redis as the R0 record describes). Finish what `44374587` and
   `c8cd696e` left: the fate table of the R0 record, invariant tests named after design section 8, no conversion tests.
2. Optional small API addition for the web: `first_seq`/`last_seq` on the session inside a conversation DTO.
3. `make migrate-validate`, Atlas drift check, gofmt, `go vet`, `uv run pytest` in `services/ai`, web lint/build/tests.
4. E2E on a temporary stack built from the branch; the fixed host ports belong to the owner's `hexta-test` stack
   (stopped at the time of writing); ask before pausing it. Then `cmd/thread-state-check` on the E2E data and a
   browser pass of the desk and settings.
5. Records (this file, epic README, system-design modules 03, 04, 06, 07, 09, the plan's status line, CHANGELOG),
   then the pull request (merging deletes all conversation data on the test cluster, changes the desk, cannot be
   rolled back in place). Do not merge it.
6. Before review: squash fixups and put W3 before W4 if wanted (`git rebase -i --autosquash 229365b2`).


## Follow-up: third working session (2026-12-20 to 2026-12-21)

Continued alone (no parallel workers) from the remaining list above. In progress; this section is updated as work
lands, so it is the handoff if the session stops.

Test fixture: a disposable Compose project `hexta-r4-tests` (PostgreSQL 17 pgvector on 55489, Kafka 7.6.1 on 59232,
Redis 7.4 on 56519; `connector_fixture` and `media_fixture` migrated with `scripts/migrate.sh apply`; role
`hexta_api_app` created first), the R0 variables pointed at it. The owner's `hexta-test-*` stack was stopped and not
touched.

Found at the start: the second session's "compiles" hid 16 core service test files behind temporary build tags
(`w7a`, `w7apending`, `w7b`, `w7c`), so a green `go test` did not run the thread action, bot action, router, expiry,
projector and session tests at all; and two skip guards (`requireThreadStateWrites`) still skipped every bootstrap and
controller conversation test whose prerequisite had been fixed in `f69ed3f3`. Both are gone: no Go file carries a
build tag, and no conversation test skips.

| Commit | What |
| --- | --- |
| folded into the W2 commit `76c0dbf8` by the autosquash | Production fix: a tenant without a default agent failed ingress (GORM scans `[]*string` into `string` and rejects the NULL of the agent lookup); `ConnectionAgentID` and `LockConnection` scan `sql.NullString` |
| `9cf1c5c6` | Six tagged files that compiled run again; skip guards removed |
| `d816dcc1` | `thread_seq`, expiry, drafts, bot actions, attachments ported; the test facade rebuilds the view before `Summary` too |
| `f8c36dbd` | Sessions, projector, bot agent on/off (`reply_mode_decisions_test.go` renamed `bot_agent_decisions_test.go`) |
| `22aa4696` | Agent event paths; `characterization_agent_migration_test.go` renamed `session_rules_test.go` and rewritten; `thread_invariants_test.go`: `TestInvariant1…7`, one per design section 8 invariant |

Test mapping decisions (fate table "rewrite"; no conversion tests):

- `TestCharacterizationNewTurnHandlingByReplyMode` and `…ExpiryDueMatrix` (pure tables): removed; the first has no
  function left (the routing rule is tested on both ingress paths), the second is `core/types` `ExpiryDue` matrix.
- `…NewTurnByReplyModeOnBothIngressPaths` → `TestNewConversationByAgentOnBothIngressPaths` (adds a disabled bot agent);
  `…RouterHandoffReasonMatrix` → `TestBotHandoverReasonMatrix`; `…ControlGenerationFencesInFlightAIRun` →
  `TestClosedSessionFencesInFlightAIRun`; `…TurnCommandConflictMatrix` → `TestThreadActionConflictMatrix`;
  `…StaffRequestedProposalSurvivesNewCustomerMessage` → `TestMemberRequestedDraftSurvivesNewCustomerMessage`
  (decision 12); `…ExpiryByHandlingState` → `TestExpiryByThreadState`; `…ReplyBaselineReport` → `TestReplyBaselineReport`
  (waiting threads by reason instead of open turns by needs-human reason); `…AutoSendGateMatrix` →
  `TestAutoSendGateMatrix` (basis is the context revision).
- `TestPreSessionSnapshotReplayKeepsBackfilledSessionFields`: removed (it covered the EPIC-009 view backfill).
- The needs-human parts of the session tests are removed with the flag (E6).

Later commits of the third session:

| Commit | What |
| --- | --- |
| `ea066109` | The session inside a conversation gains `opened_at`, `first_seq`, `last_seq` (the web contract gap above); the snapshot and the view carry them and the session's `handoff_reason` (list rows had none); migrations `20261220181229_r4_view_session_range` (api) and `20261220181231_r4_view_session_range` (conversation), generated, four nullable columns |
| `d56ff22d` | Web: `withLatestSession` merges the conversation's latest session into the loaded list (node test added) |
| `ee86385e` | System design modules 03, 04, 06, 07, 09, epic README, plan status, changelog |

Engineer decision 16 (gap left by the design): the session inside the conversation DTO carries `opened_at` besides
the `first_seq`/`last_seq` of design 6.1, because a client cannot place or label a session without its open time. It
adds fields; nothing visible changes except that the desk shows the latest session's divider without waiting for the
session list.

Verification of the third session (disposable fixture `hexta-r4-tests`, Go 1.27.4, Atlas v1.2.1):

| Check | Command | Result |
| --- | --- | --- |
| Race tests, all workspace modules | `go test -race -p 1 -count=1 ./services/api/... ./services/connector/... ./services/media/... ./services/bot/... ./services/conversation/... ./packages/shared/... ./test/...` with the R0 variables | PASS at `22aa4696`: 66 packages with tests, 689 tests (182 subtests) passed, 0 failed, 13 skipped: the Kafka SASL/TLS and Redis AUTH/TLS live tests (no secured broker or Redis) and the 11 E2E tests (run separately below). Affected packages rerun after `ea066109`: PASS |
| Vet | `go vet` on the same patterns | PASS |
| Swagger | `make swagger`, `go test ./services/api/docs/` | regenerated; PASS |
| Atlas | `make migrate-validate`; `atlas migrate diff ci_schema_check --env <env>` for api, ai, bot, conversation, connector, media | PASS; in sync, no file written |
| Fresh apply | `scripts/migrate.sh apply` on empty databases for conversation (11 migrations) and bot (4); api through every DB test template; ai (7) | PASS |
| Python | `uv run pytest -q` in `services/ai` with `AI_TEST_DATABASE_URL` on an Atlas-migrated disposable database | PASS: 522 passed, 0 skipped |
| Web | `pnpm --filter web lint`, `pnpm build`, `node --test` over every `*.test.mjs` | PASS: lint clean, build ok, 46 tests |

Engineer decision 17 (found by the E2E run, `0154d4ed`): placement of a customer message on an idle thread compares
by whole seconds. Platform times have no finer resolution (Telegram `date`), so a customer who wrote within the second
a member closed the session was stored as delayed history: the thread stayed idle and nobody answered, against D12
and invariant 2. History now means a source time before the second of the session's last activity; replays never
reach placement (ingress deduplicates by source identity). The rule itself predates R4 (`a736f3c6`).

E2E, checker and browser pass (temporary stack `COMPOSE_PROJECT_NAME=hexta-r4-e2e ./scripts/local.sh --media up
--build -d --wait`: fake AI provider, mock Meta and Telegram, media on the local S3 gateway; the owner's `hexta-test`
stack was already stopped, so nothing of it was paused, rebuilt or reseeded):

| Check | Command | Result |
| --- | --- | --- |
| E2E suite | `cd test && HEXTA_E2E=1 HEXTA_API_URL=http://localhost:8080 HEXTA_WEB_URL=http://localhost:3000 HEXTA_MOCK_URL=http://localhost:58090 go test -count=1 -v ./e2e/...` | First run FAIL: `TestBotHandsOverMemberClaimsRepliesClosesAndTheBotTakesTheNextMessage` (decision 17). After `0154d4ed` and a rebuild: PASS, 10 tests passed (the five R4 scenarios of plan W7 and the five media and router scenarios), 0 failed, 1 skipped (opt-in evidence seed) |
| Evidence seed | same plus `HEXTA_EVIDENCE_SEED=1 HEXTA_EVIDENCE_DIR=<scratch>` `-run TestSeedEvidenceTenant` | PASS |
| `cmd/thread-state-check` on the E2E data | `API_DATABASE_URL=<stack database> go run ./services/api/cmd/thread-state-check -samples 5` | PASS, exit 0: 38 threads (9 bot, 3 idle, 18 member, 8 waiting), 47 sessions (27 open), 101 messages, 0 findings in all seven checks |
| Browser pass | Headless Chrome driven by `playwright-core` from a scratch folder (Claude in Chrome was not available in this session), signed in as the seeded owner: desk list, a bot session with a draft in review, a waiting conversation, a member session with a rejected upload, claiming a waiting conversation from the desk, Settings › Agents, Teams, Channels, Statistics | PASS after `663bb063`; 0 console errors. Found and fixed: a waiting conversation marked its closed bot session "current", and a long end cause overflowed the session card. Not a regression: the desk bell re-reads the summary on its poll interval, so it lags a claim by up to one interval (the server count was already right). Keyboard, responsive and dark-mode paths: NOT_RUN |

The temporary stack was removed with its volumes and images (`docker compose -p hexta-r4-e2e down -v --rmi local`)
and the generated `infrastructure/.env.local*` deleted.

Final run on the branch tip `663bb063` (after the autosquash, before this record): race tests over the seven workspace
modules PASS: 66 packages with tests, 690 tests (182 subtests) passed, 0 failed, 13 skipped (the two secured live
tests and the 11 E2E tests, which passed against the stack above); `sh scripts/check-gofmt.sh` and `go vet` PASS.

Handoff: the pull request is open and waits for the owner's review; it is not merged. After the merge: verify the
release on the test cluster (the reset runs there), then tick R4 in the epic README. Left as they were: the local
branches `claude/remove-auto-send-gates` and `feat/tenant-model-choice` (they touch code R4 rewrote), the desk bell's
poll lag, keyboard/responsive/dark-mode checks of the desk.

Commit hashes in this record are those after `git rebase -i --autosquash 229365b2` (2026-12-21), which folded the one
fixup into the W2 commit and changed every hash after `8a3e0011`; the tree was checked identical before and after. W4
still precedes W3 in the history (not reordered: the packages only build at the tip either way).

## Release on the test cluster (2026-12-21)

The owner asked to merge: PR #234 merged as `7330abd5`. Backend CI and Docker CI/CD on `main` passed; the release
dispatch bumped `Hexta-infra` `main` to `sha-7330abd` (`e93a0728`); Argo CD synced every application (Synced,
Healthy). Jobs `migrate-api` and `migrate-ai` completed with `migrator:sha-7330abd`; all eleven Hexta deployments run
`sha-7330abd`; `https://app.hexta.org/api/v1/health` and `/login` answer 200.

| Check | Result |
| --- | --- |
| Atlas revision of `hexta` | `20261220181229` (the last R4 migration) |
| Kept settings (read-only counts) | 5 tenants, 5 bot agents and 4 team agents, 5 teams, 10 team members, 4 connections, 3 connection agents, 5 bots |
| `thread-state-check` on the cluster database (owner approved; run from the operator machine through an SSH tunnel to the data host, password read from the cluster secret, never printed) | exit 0: 0 threads, 0 sessions, 0 messages, 0 findings (the reset ran) |

Found after the rollout:

1. **bot-worker failed every second** (`Bot worker step failed`; PostgreSQL `cached plan must not change result type`).
   PgBouncer keeps server-side prepared statements across clients; the one for `SELECT * FROM bot_runtime_decisions`
   was prepared before the migration changed the table's columns, so every reuse failed. Not an R4 code defect (the
   local stack has no PgBouncer). Fixed on the cluster with `kubectl -n hexta rollout restart deploy/pgbouncer` (test
   environment); errors stopped once the old pods drained (about a minute). Every later schema change would hit it
   again: `Hexta-infra` follow-up rolls PgBouncer with each release.
2. **stats-worker failed on an empty database** (`EarliestActivity` scanned the NULL of `min(created_at)` into a
   `*time.Time`; a pre-existing EPIC-012 defect exposed by the reset). Fixed by the follow-up pull request
   (`sql.NullTime`, test `TestStatsRollupStateOnAnEmptyDatabase`), which also ships `thread-state-check` in the API
   image so it runs in the ingress pod.

Not checked on the cluster: a live conversation through a real Page or Telegram bot (needs the owner's channels).
