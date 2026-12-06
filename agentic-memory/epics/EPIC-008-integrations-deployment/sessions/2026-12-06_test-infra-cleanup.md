---
epic: EPIC-008
session: 2026-12-06_test-infra-cleanup
status: in-review
completed: false
date: 2026-12-06
---

# Test, script and Compose-deploy cleanup

## Scope

Owner decisions 2026-12-06: unit and integration tests that run in CI stay; end-to-end tests run against a deployed
cluster environment by URL; the Docker (Compose) production deployment is removed; fewer scripts; connector, Kafka and
Redis tests run in a pre-commit hook instead of CI for now.

## Starting evidence

Branch `claude/test-infra-cleanup` from `origin/main` at a6a39fe. Audit findings: CI ran Go tests only for api, media
and shared (the 19 connector test files and `test/mockplatform` never ran); the Kafka and Redis integration tests always
skipped in CI; `test/e2e/auth_e2e_test.go` called routes that no longer exist; `test/e2e/localstack` needed
`docker compose exec`. The server's `hexta-deploy.timer` was already disabled and production runs on k3s from Hexta-infra.

## Outcome and decisions

- Removed the Compose production deployment: `scripts/prod.sh`, `scripts/deploy-agent.sh`, `infrastructure/compose.prod*.yml`
  (6), `infrastructure/prod/`, `infrastructure/shared-infra/`, `infrastructure/README.deploy.md` and the `release-pr` job in
  `docker-ci-cd.yml` (Hexta-infra's `release.yml` now owns release tags). Hexta-infra keeps its own Compose copy for rollback;
  its `scripts/sync-compose.sh` no longer has a source here.
- Removed stale tooling: legacy Compose stack (`docker-compose*.yml`, `local-all.yml`, `infrastructure/configs/`,
  `init-scripts/`, `infrastructure/Makefile`), `debug-all.sh`, `ai-live.sh` + `compose.ai-live.yml`, `spam-messages.*`,
  `test-console.sh`, the stale e2e auth test, `test/stress`, `test/cmd/main.go`, `test/mock`, `test/config`, and the live Telegram
  test (`randomSecret` kept in the integration test). Root Makefile legacy targets removed; `make hooks` added.
- `test/e2e` (moved from `test/e2e/localstack`) now uses URLs only: `HEXTA_E2E=1`, `HEXTA_API_URL`, `HEXTA_WEB_URL`,
  `HEXTA_MOCK_URL`; no compose exec; an operator account (`HEXTA_E2E_OPERATOR_*`) only when tenants are not auto-approved.
- `.githooks/pre-commit` runs the connector, kafkatransport, bootstrap, cache and mock platform tests when those paths
  are staged; integration tests skip themselves without their `*_TEST_*` environment.
- Docs updated; `config_test.go` no longer checks `infrastructure/prod/api.yaml` (production config lives in Hexta-infra).

## Verification and evidence

`go vet` (api, media, shared, connector, test) PASS; `go test` for connector, shared, api config and bootstrap, `test/...` PASS;
`gofmt` PASS; `scripts/check-agent-instructions.py` PASS. CI result: see the PR.
Cluster e2e run: NOT_RUN (needs a test environment whose connector talks to a mockplatform).

## Remaining work and handoff

Deploy a test namespace with a mockplatform and the connector pointed at it (Hexta-infra), then run `make -C test e2e`.
Merge `loadgen` verification into the mockplatform bulk jobs (RQ2). Remove Hexta-infra's `sync-compose.sh` if its Compose copy is retired.
