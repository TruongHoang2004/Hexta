---
epic: EPIC-009
session: 2026-12-09_messaging-write-boundary
status: in-review
completed: false
date: 2026-12-09
---

# Messaging write boundary: messaging-command is the only writer of conversation tables

## Scope

Owner request (2026-12-09): make `messaging-command` the only place that writes messages. Owner decisions in this
session: the strict level (every write goes through the command process, including inbound messages and bot sends), and
moving the two settings cascades that the public API ran itself (send cancellation, turn realignment) to the command
process too. Branch `claude/messaging-write-boundary` (worktree `../Hexta-write-boundary`) from `claude/remove-auto-send-gates`
at `5405456` (one commit ahead of `main`, not merged).

## Starting evidence

Writers of `messaging_messages`, turns, threads and outbound intents outside `messaging-command`: the ingress worker
(`IngressService`, `DeliveryService`, turn expiry; the bot worker already sends through the command HTTP API) and, in the public API,
`ChannelRepository.CancelPendingIntents` and `MessagingRepository.RealignTurns`. All processes shared one write-capable
`MessagingStore` on one database role.

## Outcome and decisions

IMPLEMENTED in the branch (not merged):

- Contract `proto/hexta/messaging/v1/write.proto`, `MessagingWriteService`: `ApplyInbound`, `ApplySendResult`,
  `CancelPendingIntents`, `RealignTurns`. Events travel as the Kafka JSON of `packages/shared/events`, validated again
  server-side. Served by messaging-command on `messaging.write_listen_address` with `messaging.write_token`
  (`MESSAGING_WRITE_*`); constant-time bearer check; storage failure is `Unavailable` so callers retry.
- Ingress worker: the inbound and delivery-result consumers forward to the write boundary and commit the Kafka offset
  only after the call succeeds (dedup by event identity keeps retries safe). It keeps the quarantine ledger, the
  conversation-view projector, the outbox relay and knowledge sync. Turn expiry moved to
  messaging-command (`BuildTurnExpiry` is part of the command process). The reply router loop no longer exists on main (P9b).
- Public API: `ChannelService` and `ReplySettingsService` take `WithMaintenance`; when set (production wiring) the
  cascade runs after the settings transaction commits through the gRPC client instead of inside it. A pause repeated on an
  already paused connection requests the cancellation again, so a retry repairs a failed request.
- Owner-chosen path was "move to command"; it was implemented over the new gRPC endpoint, not the HTTP gateway, because
  the gateway is a user-facing reverse proxy that forwards the caller's JWT and these cascades have no user request.
- Database side, optional per environment: migration `20261209100000_messaging_write_boundary` (guarded, a no-op when the
  role `hexta_api_app` does not exist) gives that role read/write everywhere except the eight conversation tables, which
  it may only read. With `API_APP_DB_USER`/`DEMO_APP_DB_USER` empty every process keeps the owner role as before.
  messaging-command always connects as the owner. The role is created by `local/init.sql`; production runs on k3s from Hexta-infra, so creating the role and setting
  the env there is a follow-up (the Compose prod files were removed on main). Demo notes are in `infrastructure/README.demo.md`.
- Repository test `TestConversationTableWritesStayInTheWriterFiles` pins which repository files may write conversation
  tables.

Behavior changes to know about:

- Realignment is no longer atomic with the settings change: the settings commit first, then the command process
  recomputes. If that call fails the caller gets an error and the derived inbox/bot of turns stays stale until the next
  realignment (`cmd/turn-assignment-check` reports the drift). A retried identical settings change does not realign again.
- The `realigned_turns` count was removed from the `messaging.inbox_updated` and `messaging.inbox_connection_moved` audit
  details (unknown inside the transaction).
- Every deployment needs a new secret `MESSAGING_WRITE_TOKEN` (set it in Hexta-infra for k3s); the ingress worker and the API cannot
  apply events or cascades without a reachable messaging-command.

## Verification and evidence

Disposable infrastructure only (`infrastructure/compose.connector-test.yml` Postgres and Kafka, torn down afterwards).

- PASS: gofmt, `go vet ./...`, `go test -race -p 1 ./...` in `services/api` with a DB, Kafka and a restricted role, except
  the six failing tests below. This includes new tests: write server auth/validation/failure, deferred cascades,
  `TestRestrictedRoleCannotWriteConversationTables` (catalog check both ways and real refused writes),
  `TestChannelPauseUnderRestrictedRole`, `TestInboxBotChangeUnderRestrictedRole`, and the connector Facebook/Telegram
  integration tests with the ingress worker running as the restricted role.
- Negative controls (each failed as expected, then reverted): ingress without the write server; the write server as the
  restricted role; the cascade without maintenance under the restricted role; a fake conversation writer file.
- PASS: `make migrate-hash svc=api`, `make migrate-validate svc=api`, `scripts/check-agent-instructions.py`,
  `docker compose config` for demo (default and restricted) and prod (dummy secrets).
- The branch was rebased onto main without the unmerged commit `5405456`, so the six tests that failed on it no longer apply: all pass. They were: `TestBotRuntimeActsForV2Tenant`, `TestCharacterizationReplyBaselineReport` (its
  panic aborts the package binary), `TestBotSendAutoSendGatesAndHandoff`, `TestAutoSendNeverSendsAIWrittenAnswers`,
  `TestRouterKnowledgeAnswerStaysPendingWithCitations`, `TestAutoSendHoldsModelWrittenClarifications`. (Historical note.)
- NOT_RUN: the live Telegram test, the Redis realtime tests, the three connector subprocess integration tests (the connector fixture migration was not applied), the full demo stack (images, runtime), a load test of
  the extra gRPC hop on the inbound path (RQ2), the migration against a real production-shaped database.
- Not covered: the uncommitted `cmd/navigator` of the original working tree is not part of this branch and may build its
  own router; check it before merging if it lands.

## Remaining work and handoff

- Decide and fix the six auto-send tests on their own branch, then rebase.
- Measure inbound throughput and latency before and after (Hexta-loadtest) for RQ2.
- Production rollout order: deploy messaging-command with the write endpoint and `MESSAGING_WRITE_TOKEN`, then the API and
  ingress; create `hexta_api_app` and set `API_APP_DB_*` only afterwards, and verify with the privilege queries in the
  runbook.
- Not complete until merged into main.
