---
epic: EPIC-013
session: 2026-12-20_r1-thread-seq
status: done
completed: true
date: 2026-12-20
---

# R1: per-thread message sequence

## Scope

Phase R1 of the [migration plan](../../../plans/2026-12-20_thread-agent-session-migration_plan.md) (section 4, "R1 —
Per-thread message sequence"), design section 4.4 and invariant 5 of the
[thread, agent and session redesign](../../../designs/2026-12-20_thread-agent-session_design.md). Nothing from later
phases: `messaging_messages.turn_id` keeps being written and read, sessions still change hands in place, no route
changes. No user-visible change beyond the additive DTO fields. Parent epic: [EPIC-013](../README.md). R2 ran in
parallel in another worktree.

## Starting evidence

- Branch `feat/epic-013-r1-thread-seq` in worktree `Hexta-epic013-r1`, cut from `origin/main` `481db5cd` (merge of
  PR #228, R0). Go 1.27.4, Atlas v1.2.1, swag v1.16.4, pnpm 10.33.2. Delivered as
  [PR #230](https://github.com/TruongHoang2004/Hexta/pull/230) (merged; see the follow-up below).
- Plan checked against the code: every file and function R1 names exists (`MessagingRepository.InsertMessage`,
  `SaveTurn`, `CloseTurn`, the history query `Messages`, the session list `Sessions`, `apps/web/.../use-thread.ts`).
  Turn and message IDs are UUIDv7 (`messagingID`); no migration ever inserted turns or conversation messages with
  other IDs (the P6 draft backfill inserted drafts only, which R1 leaves unnumbered). `CloseTurn` is the only code
  that closes a turn; `SaveTurn(create=true)` is called only by ingress and the simulator inbound.
- Deployment order read from `Hexta-infra` `origin/main` `3125a4c`: the `migrate-api` job is an Argo CD Sync hook in
  wave 0; the deployments (wave 1) use the default rolling update. So the previous image runs against the migrated
  schema while the new pods roll.
- The owner's `hexta-test` stack was already stopped when this session started (not by this session) and was never
  touched.

## Outcome and decisions

### Plan correction (owner decision, 2026-12-20)

The plan says R1 is compatible with the previous image and rolls back to it. That is false once the second
migration (the constraints) ships in the same release: the previous image writes none of the new columns, so its
message inserts (`thread_seq` must be set for non-drafts), turn creates (`first_seq`, `opened_at` NOT NULL) and
closes (`last_seq` set exactly when closed) fail during the rollout and after a rollback. Asked with three options
(fallback triggers that fill only NULLs, constraints in a later PR, stop-the-world release), the owner answered that
all Hexta data may be reset because it is not production. Implemented without a shim; the plan's R1 rollback line and
section 6 are amended, the epic README records the decision.

### Schema (Atlas)

`migrations/schema/api.sql` and `conversation.sql` (same text):

- `messaging_threads.last_seq bigint NOT NULL DEFAULT 0 CHECK (last_seq >= 0)`.
- `messaging_messages.thread_seq bigint NULL CHECK (thread_seq > 0)`; `messaging_messages_thread_seq_draft_check`:
  set exactly when `draft_state = 'none'`; unique index `idx_messaging_messages_thread_seq (tenant_id, thread_id,
  thread_seq)`. `idx_messaging_messages_history` stays (dropping it is not R1's job).
- `messaging_turns.first_seq bigint NOT NULL CHECK (first_seq > 0)`, `last_seq bigint NULL`, `opened_at timestamptz
  NOT NULL`; `messaging_turns_last_seq_check` (`last_seq` set exactly for closed turns) and
  `messaging_turns_range_check` (`last_seq >= first_seq - 1`, so an empty closed session is legal).

History `migrations/api`: `20261220110638_thread_seq_columns` (generated: nullable columns, `last_seq` default 0),
`20261220110641_thread_seq_backfill` (created with `atlas migrate new`, data only), `20261220110716_thread_seq_constraints`
(generated: checks, NOT NULL, unique index). History `migrations/conversation`: `20261220110732_thread_seq` (generated,
final state at once; `hexta_conversation` is applied nowhere and has no rows). `bot.sql` has no messaging tables and
is unchanged. The diffs were generated with the host Atlas CLI against Atlas's own disposable `docker://postgres` dev
database (the `dev` URL of `atlas.hcl`), not through `make migrate-diff`, whose `./scripts/local.sh up postgres` would
have started the `hexta-demo` stack's database.

Backfill on existing data: non-draft messages numbered per thread in `(turn_id, id)` order, so a message replayed onto
a closed turn after a later turn had opened stays in its own session's block (the history then shows it inside that
session, where message ID order showed it last); `last_seq` = the thread's message count; each turn's `first_seq`
follows the earlier turns' messages (turn ID order), `last_seq` is set for closed turns, a turn without messages gets
the empty range right after the previous turn; `opened_at` = first message time, else `last_activity_at`. The
constraints migration then validates every row (a full scan under an `ACCESS EXCLUSIVE` lock per table: seconds on
the test data).

### Code

- `InsertMessage` now takes `*types.MessagingMessage`: a non-draft gets `last_seq + 1` from one
  `UPDATE messaging_threads … RETURNING last_seq` in the caller's transaction and the number is written back, so send,
  approve and simulator responses and the realtime `message` event carry it. All callers (ingress, simulator inbound,
  simulated staff send, channel send, bot auto-send, draft approval through `recordProposalReply`, bot drafts) already
  lock the thread first; the UPDATE adds no new lock order.
- `SaveTurn(create)` reads the thread's `last_seq` under `FOR UPDATE` and stores `first_seq = last_seq + 1` and
  `opened_at` (the caller's `OpenedAt`, set to the first message's time by ingress and the simulator, else
  `last_activity_at`). `CloseTurn` stores `last_seq` = the thread's `last_seq`. Updates never touch the range.
- Readers: `Messages` orders by `thread_seq DESC`; the cursor is still the last message's ID (no contract change) and
  the next page is `thread_seq <` that message's number. `Sessions` takes the count from the range
  (`MessagingTurn.MessageCount`, open sessions up to the thread's `last_seq`) and the first message as the one
  numbered `first_seq`; `MessagingSession.OpenedAt` moved to `MessagingTurn.OpenedAt`.
- DTOs: `MessagingMessage.thread_seq`; `MessagingSession.first_seq`, `last_seq` (null while open); `opened_at` keeps
  its name. Swagger regenerated with `make swagger` (only these fields changed).
- Web: `MessagingMessage.thread_seq?` and the session range in `services/messaging.ts`; `use-thread.ts` orders by
  `thread_seq` (time and id only for messages without one) and also sorts a pushed message into place.
- `testutil.ThreadSeqCheckSQL` is the read-only R1 checker (plan exit): unnumbered conversation messages, numbered
  drafts, `count = max = last_seq` per thread, and session ranges increasing and disjoint in turn order within the
  numbers given out.

Behavior that changes, all within design 4.4: a message replayed onto a closed turn after R1 takes the next number,
outside that turn's range, so the session list no longer counts it in that session (before: counted by `turn_id`); a
session without messages reports `opened_at` = its creation time instead of the zero time.

### Tests

- New `repository/thread_seq_db_test.go` `TestThreadSeqBackfillAndNumbering`: seeds pre-R1 rows (replayed message,
  draft, empty closed turn, open turn, a thread without messages) with `DatabaseBefore`, applies the rest of the
  history, then checks numbers, ranges, `opened_at`, the checker, paging by number where message ID order differs,
  the session list, numbering by the repository write paths afterwards (send, close, replay outside the range, a new
  turn, a draft without a number), and that the schema refuses an unnumbered message, a duplicate number and a close
  without `last_seq`.
- New `core/service/thread_seq_test.go` `TestThreadSeqUnderConcurrentInboundAndSend`: eight simulator customer
  messages and four staff replies (retrying on version conflicts) race on one thread; numbers are dense 1..13, each
  returned message carries its stored number, the checker is clean, the open session covers all; after a manual close
  the next message is 14 and opens a session whose range and `opened_at` follow.
- New `core/types` `TestTurnMessageCountFromRange`.
- Adjusted fixtures that insert rows with raw SQL into the current schema (`bot_tool_db_test.go`,
  `stats_repository_db_test.go`, `turn_expiry_service_test.go`) and the call sites of the changed signatures
  (`channel_service_test.go`, `agent_events_db_test.go`, `messaging_session_test.go`). No assertion changed meaning.

## Verification and evidence

Run on the branch's working tree (all Go, SQL and web changes in place). DB-backed tests used a disposable Compose
fixture started for this session (project `hexta-r1-fixture`: PostgreSQL 17 with pgvector, Kafka 7.6.1, Redis 7.4 on
ports 55469, 59212 and 56499, the images of `infrastructure/compose.connector-test.yml`), with `media_fixture` and
`connector_fixture` migrated by `scripts/migrate.sh apply` and the role `hexta_api_app` created first, as in the R0
record.

| Check | Command | Result |
| --- | --- | --- |
| Format | `sh scripts/check-gofmt.sh` | PASS |
| Vet | `go vet ./services/api/... ./services/connector/... ./services/media/... ./services/bot/... ./services/conversation/... ./packages/shared/... ./test/...` | PASS |
| Race tests | `go test -race -p 1 -count=1` on the same seven patterns with `API_TEST_DATABASE_URL`, `MEDIA_TEST_DATABASE_URL`, `CONNECTOR_TEST_DATABASE_URL`, `API_TEST_APP_ROLE_PASSWORD`, `KAFKA_TEST_BROKERS`, `API_TEST_REDIS_ADDR` set | PASS: 64 packages ok, 0 failed, 404 s |
| New tests, repeated | `go test -race -count=5 -run TestThreadSeq ./internal/core/service/ ./internal/repository/` (in `services/api`) | PASS (5 runs each) |
| Kafka SASL/TLS live test | `TestSecurityPublishAndReadLive` | NOT_RUN: skipped, no secured broker (`KAFKA_TEST_SECURE_BROKERS`) |
| Redis AUTH/TLS live test | `TestRedisSettingsAuthenticateLive` | NOT_RUN: skipped, no secured Redis (`API_TEST_REDIS_AUTH_ADDR`) |
| Atlas history | `make migrate-validate` | PASS (api, ai, connector, media, bot, conversation) |
| Desired schema = history (the CI drift check) | `atlas migrate diff ci_schema_check --env api` / `--env conversation` / `--env bot` | PASS: "synced with the desired state" for all three |
| Fresh apply and upgrade | the DB tests apply the full API history to a new database; `TestThreadSeqBackfillAndNumbering` seeds before `20261220110638` and applies the rest | PASS |
| Swagger | `make swagger` | regenerated; diff limited to `thread_seq`, `first_seq`, `last_seq` and the `opened_at` description |
| Web lint and build | `pnpm install --frozen-lockfile`, `pnpm --filter web lint`, `pnpm --filter web build` | PASS |
| End-to-end suite | Temporary stack built from this working tree: `COMPOSE_PROJECT_NAME=hexta-r1-e2e ./scripts/local.sh --media up --build -d --wait` (fake AI, mock Meta and Telegram, local media; all services healthy, `migrate` applied up to `20261220110716`), then `cd test && HEXTA_E2E=1 HEXTA_API_URL=http://localhost:8080 HEXTA_WEB_URL=http://localhost:3000 HEXTA_MOCK_URL=http://localhost:58090 go test -count=1 -v ./e2e/...` | PASS: 5 tests with 10 subtests passed, 0 failed, 1 skipped (opt-in evidence seed), 34 s |
| R1 checker on the E2E data | `ThreadSeqCheckSQL` with `psql` on the stack's `hexta_demo` database after the suite | 0 findings; 10 threads, 26 conversation messages all numbered, 10 turns (all open) |
| Browser check of the desk | none | NOT_RUN: ordering is covered by the API tests; no manual UI pass was made |
| Web `*.test.mjs` | none | NOT_RUN: not in CI and no tested web file changed |

Follow-up on [PR #230](https://github.com/TruongHoang2004/Hexta/pull/230): CI `Test & Lint Backend (Go)` failed
`TestThreadSeqUnderConcurrentInboundAndSend` at the `opened_at` comparison. PostgreSQL stores microseconds while Go's
clock on Linux has nanoseconds; macOS clocks have microseconds, so the local runs passed. The ranges themselves were
right. The test now allows 1 µs; rerun locally with `-race -count=3` on a disposable PostgreSQL: PASS.

The temporary E2E stack was removed with its volumes and images (`down -v --rmi local`) and the generated
`infrastructure/.env.local*` files deleted. `hexta-test` stayed stopped and untouched; the test fixture was removed
after the runs.

## Remaining work and handoff

- Merge is the owner's: merging builds images and releases them to the test cluster. During that rollout the
  previous pods' message and turn writes fail until they are replaced (decided above). Inbound customer messages are
  not lost: `ingress` retries a valid event every second and commits its offset only after the write succeeded
  (`bootstrap/ingress.go` `consumeTopic`); simulator, staff and bot writes that reach an old pod in that window return
  errors.
- R2 edits the same `api.sql`, `migrations/api/atlas.sum` and CHANGELOG: whoever merges second rebases, keeps both
  migrations in timestamp order and runs `atlas migrate hash --env api` (and `--env conversation`) and
  `make migrate-validate`.
- For R5: `ThreadSeqCheckSQL` can seed `cmd/thread-state-check`; ingress history placement still attaches a replayed
  message to the closed turn's `turn_id` (outside its range) until R6 drops `turn_id`.

## Follow-up: merged and released (2026-12-20)

- The owner asked to merge. PR #230 was merged into `main` as `72c6932d` (merge commit) at head `0c998195`, with every
  check green. `Backend CI` and `Docker CI/CD` on `main` passed; `Dispatch Release to Hexta-infra` committed
  `684f5467` "chore(release): hexta sha-72c6932" to `Hexta-infra` `main`.
- Read-only `kubectl` against the test cluster (context `hexta-k3s`): Argo CD synced every Hexta application; all
  eleven deployments of namespace `hexta` run `sha-72c6932` with their pods ready, and no migration job is left (the
  Sync hook is deleted only after it succeeds, and the deployments roll only after it). The last 15 minutes of logs
  of `messaging-command`, `ingress`, `api` and `bot-worker` hold no error line.
- NOT_RUN: the R1 checker (`ThreadSeqCheckSQL`) on the cluster's database. It needs the data host, which needs the
  owner's approval; the checker passed on the E2E data only.
