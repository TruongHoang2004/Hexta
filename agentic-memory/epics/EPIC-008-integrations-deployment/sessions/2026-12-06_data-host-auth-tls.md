---
epic: EPIC-008
session: 2026-12-06_data-host-auth-tls
status: in-review
completed: false
date: 2026-12-06
---

# Optional Redis AUTH/TLS and Kafka SASL/TLS for a remote data host

## Scope

Owner decision 2026-12-06: the eztech host becomes data-only (shared Postgres/Redis/Kafka) and Hexta moves to k3s on
two new servers (GitOps repo Hexta-infra), reaching the data host over public IPs behind a firewall allowlist.
Postgres already uses TLS and `pg_hba`; Redis and Kafka relied on the allowlist only because the Go clients could not
authenticate. This session adds optional authentication and TLS to every Go Redis and Kafka client. No server changed.

## Starting evidence

Branch `claude/vigorous-bardeen-42b317` from `main` at `be59256`. `cache/redis.go` and `cache/realtime.go` passed only
`Addr`/`DB`; `kafkatransport` built writers/readers without `Transport`/`Dialer`.

## Outcome and decisions

- IMPLEMENTED: `packages/shared/kafkatransport` `Settings` → `NewSecurity` / `SecurityFromEnv` (`KAFKA_SASL_MECHANISM`
  `PLAIN|SCRAM-SHA-256|SCRAM-SHA-512`, `KAFKA_SASL_USERNAME`, `KAFKA_SASL_PASSWORD`, `KAFKA_TLS`, `KAFKA_TLS_CA_FILE`)
  and a variadic `WithSecurity` option on `NewTopicPublisher`, `NewMultiTopicPublisher` and `NewTopicReader` (existing
  call sites compile unchanged). Zero security keeps `kafka.DefaultTransport` / `kafka.DefaultDialer`.
- IMPLEMENTED: new `packages/shared/pkg/tlsclient` (TLS 1.2+, system roots plus an optional PEM CA file; never skips
  verification), shared by Kafka and Redis.
- IMPLEMENTED: API `redis.password|tls|tls_ca_file` and `kafka.sasl_mechanism|sasl_username|sasl_password|tls|tls_ca_file`
  as `${VAR}` placeholders in `config.yaml`, `infrastructure/prod/api.yaml` and `infrastructure/local/api.yaml`;
  `cache.RedisSettings` (from config or `REDIS_*` env) for the API Redis client and the ingress realtime bus. Every
  consumer/producer passes security: ingress consumers (env), outbox relay and bot worker (config), connector HTTP and
  worker roles (env). Invalid values fail startup with errors that name the setting, never a credential.
- `compose.prod.yml`: `x-redis-security` / `x-kafka-security` anchors merged into api, messaging-command, ingress,
  bot-worker, connector and connector-worker. Runbook section "Remote data services: authentication and TLS" in
  `infrastructure/README.deploy.md`; `.env.example` files list the variables.
- OPEN (owner): PLAIN without TLS is allowed but documented as unsafe; the `kafka-topics` job still uses plaintext
  `kafka:9092`, so a SASL-only broker needs topics created on the data host.

## Verification and evidence

- `sh scripts/check-gofmt.sh` PASS; `go vet ./services/api/... ./packages/shared/... ./services/connector/... ./test/...` PASS;
  `go test -race ./services/api/... ./packages/shared/... ./services/connector/...` PASS. DB-, Redis- and Kafka-backed
  integration tests skipped without `API_TEST_DATABASE_URL` / broker env: NOT_RUN.
- Opt-in live tests against throwaway local containers (removed afterwards): `TestRedisSettingsAuthenticateLive` PASS on
  Redis 7.4 `requirepass` plain port and TLS port with a private CA file; without the CA file the client refused the
  certificate. `TestSecurityPublishAndReadLive` PASS (publish + consumer-group read) on cp-kafka 7.6.1 `SASL_PLAINTEXT`
  with `SCRAM-SHA-512`, `SCRAM-SHA-256` and `PLAIN`, and `SASL_SSL` with `SCRAM-SHA-512` plus CA file; a wrong password
  and an untrusted CA were refused.
- `docker compose ... config --quiet` PASS for the base prod file, with shared-edge + external-infra, and with the media
  overlays; the documented CA-mount overlay example merges as intended.
- NOT_RUN: the remote data host, Hexta-infra chart, and any deployed stack.

## Remaining work and handoff

PR open, not merged. After merge: Hexta-infra chart and the data-host overlay can enable Redis `requirepass` and a
Kafka SASL listener (port 9094) and set the variables above on the workloads.
