---
epic: EPIC-009
session: 2026-12-03_p1-quick-wins
status: in-review
completed: false
date: 2026-12-03
---

# P1 quick wins: health topic folded into results, background loops moved to the worker

## Scope

Phase P1 of the [migration plan](../../../plans/2026-12-03_agent-based-conversation-migration_plan.md) (section 4). It
ran in parallel with P0 and P2, so it stayed out of `migrations/`, the `reply_*` services and the `tenant_*` services.
It shipped as two PRs because they deploy separately:

1. [PR #135](https://github.com/TruongHoang2004/Hexta/pull/135): retire `hexta.connector.health.v1`. Merged into
   `main` at `f537f38` (verified).
2. PR 2 (`feat/p1-worker-loops`): move the background loops out of the HTTP processes. In review when this note was
   written.

## Outcome and decisions

### PR 1: connector health folded into outbound results

- `delivery.SendCompleted` gains `connection_version`, which is additive and `omitempty`. The connector fills it from
  the intent on every result.
- `DeliveryService.ConsumeResult` marks the connection `auth_expired` with `MarkAuthExpired`:
  - in the same transaction and version-fenced;
  - independent of the attempt state, as the old health consumer was;
  - for older events without a version, it falls back to the attempt's version when the result is first applied
    (the behavior before this change).
- These were removed:
  - the health consumer and `ConsumeHealth`;
  - `packages/shared/events/connection` and its catalog entry;
  - the connector's health rows and publisher;
  - the topic from compose provisioning.
- Deploy hazard found and fixed: the connector relay dereferenced `publishers[topic]` without a nil check. Leftover
  health rows would have panicked the new connector, so they are now finished without being published.
- In-flight health events in Kafka are left unconsumed. Each one has a matching result that carries the same
  information.
- Left as-is on purpose:
  - the topic on existing brokers (an operator may delete it);
  - the `connector.outbound_events` topic CHECK, which still allows the old name (to be tightened in a later
    migration).

### PR 2: background loops moved to the worker

- `cmd/ingress` is now an Fx app (`bootstrap.BuildIngressWorker`). It runs:
  - the existing Kafka consumers (`RunIngress`, unchanged);
  - the outbox relay, moved from `api`;
  - turn expiry and knowledge sync, moved from `messaging-command`.
- It owns its AI run client and closes it after knowledge sync stops.
- A consumer failure calls `fx.Shutdowner` with exit code 1, which keeps the old "consumer failure stops the process"
  behavior.
- The worker decorates the shared `database.NewDatabase` connection with a silent gorm logger. The old consumer
  process was silent because its SQL carries customer message text. The default gorm logger used by the HTTP processes
  would log slow and failed SQL with its values. `TestIngressWorkerLogsNoSQL` covers this.
- The reply router stays in `messaging-command` until P8.
- The worker loads the shared configuration with the new `config.LoadWorkerConfig`, which skips JWT validation. The
  worker serves no HTTP and is not given the signing keys.
- Compose for prod and demo:
  - The worker mounts `api.yaml` and gets `API_DB_PASSWORD`, `AI_RUN_ADDR`, `AI_INTERNAL_TOKEN`, Kafka and Redis.
  - It keeps `API_DATABASE_URL`, which `./knowledge-resync` in that container reads.
  - The `kafka-topics` dependency moved from `api` to `ingress`.
  - Memory limits are unchanged (worker 256m). The local worker RSS was about 53 MB idle.
- Names unchanged: the service and binary stay `ingress`. The rename to `conversation-worker` is in P10, which already
  renames every deployable.

## Verification

- `sh scripts/check-gofmt.sh` and `go vet` (shared, API, connector): PASS.
- `go test -race -count=1 ./packages/shared/... ./services/api/... ./services/connector/...`: PASS. This ran with a
  disposable pgvector 17 server holding an Atlas-migrated `connector_fixture` (API databases created by testutil) and a
  disposable cp-kafka 7.6.1 (`KAFKA_TEST_BROKERS`). It covered the connector Facebook and Telegram integration tests,
  the outbox relay integration test and the new worker tests: composition, and a consumer failure exiting with code 1.
- Worker smoke run of the built binary against an Atlas-migrated database and the test broker, with no JWT keys:
  - an `order.confirmed` outbox row was published;
  - SIGTERM gave exit 0, with hooks stopping in reverse order (consumers, knowledge sync, AI client, turn expiry,
    relay, database);
  - with no `KAFKA_BROKERS` it gave exit 1.
- `docker compose config -q` with dummy env passed for demo, demo+mock(+media.local), prod, and prod plus each of
  external-infra, shared-edge, media and build.
- NOT_RUN:
  - `TestConnectorTelegramLive` (needs a real bot token);
  - a production deploy and memory measurement on the VPS;
  - the P0 characterization tests (PR #137 was not merged when this ran).

## Next

- After PR 2 merges and deploys, check `./scripts/prod.sh logs ingress` for the relay, turn expiry and knowledge
  sync, and `docker stats` for worker memory.
- Optional cleanup:
  - delete `hexta.connector.health.v1` from the production broker;
  - tighten `connector.outbound_events_topic_check` in a connector migration.
