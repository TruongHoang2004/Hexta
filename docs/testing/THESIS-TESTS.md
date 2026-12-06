# Thesis test runbook and evidence

How to rerun every test behind thesis chapter 4 (scenario groups K1–K4, research questions RQ1–RQ3) and where the
evidence of the last run lives. Everything in parts A–B runs on one machine against disposable containers; part C
needs a deployed environment, paid model calls or a person in the UI and is run by the owner.

Last run: 2026-12-06, commit `fa41a1c` (Hexta) and `a02803e` (Hexta-infra), macOS arm64, Go 1.27.4, Node 24,
Python via `uv`, Atlas v1.2.1. Logs and screenshots: [`evidence/2026-12-06/`](evidence/2026-12-06/).

| # | Suite | Thesis scope | Result 2026-12-06 | Evidence |
| - | --- | --- | --- | --- |
| 1 | Backend Go unit + PostgreSQL integration, `-race` | K1, K2, K3, K4 (Go) | PASS: 491 top-level tests, 0 failed, 8 skipped (need Kafka/Redis, covered by 2) | `01-backend-go.jsonl`, `s1-backend-go.png` |
| 2 | Connector, Kafka outbox, Redis realtime integration | K3 | PASS: 140 tests, 0 failed; 2 live SASL/TLS tests NOT_RUN | `02-integration-go.jsonl`, `s2-integration.png` |
| 3 | gofmt, go vet, Atlas migration integrity and schema drift | contracts, data | PASS | `03-go-schema-checks.log`, `s3-schema.png` |
| 4 | Python AI runtime (pytest) | K4 | PASS: 520 passed, 1 skipped | `04-ai-python.log`, `s4-ai-python.png` |
| 5 | Frontend and SDK (types, 35 SDK tests, lint, Next.js build) | UI, contracts | PASS | `05-frontend.log`, `s5-frontend.png` |
| 6 | Provider mock platform and test tools | K3 tooling | PASS: 16 tests; loadgen/seed build | `06-test-module.log`, `s6-test-module.png` |
| 7 | Helm charts (6 Hexta + PostPilot) and data host Compose | K3 deploy | PASS | `07-deploy-packaging.log`, `s7-deploy.png` |
| 8 | AI offline simulation (worker scaling, L1/L2 caches) | K4, table ai-sim | PASS: 120/120 runs at 1–16 workers, 1.43 → 19.85 runs/s; L2 hit rate 90.3% | `08-ai-sim.log`, `08-ai-sim-report.json`, `s8-ai-sim.png` |
| 9 | E2E on a deployed environment with the provider mock | K1–K3 | NOT_RUN | part C |
| 10 | Load on the k3s cluster through the Test platform channel | RQ2 | NOT_RUN | part C |
| 11 | Jev vs no-Jev with a real model | RQ3 | NOT_RUN (paid calls) | part C |
| 12 | RQ1 UI walkthrough | RQ1 | NOT_RUN (manual) | part C |

`report.html` in the evidence folder shows every suite on one page; the `s*.png` files are screenshots of its sections.

## A. Disposable infrastructure

Run from the repository root of a clean checkout (`git worktree add ../Hexta-evidence origin/main`). Ports below avoid
the local demo stack (`hexta-demo` uses 59092, 55433, 56379); change them if they are taken.

```bash
# PostgreSQL for API/media/AI tests (same image and credentials as CI)
docker run -d --name hexta-evidence-pg -e POSTGRES_USER=atlas_test -e POSTGRES_PASSWORD=test-only \
  -e POSTGRES_DB=atlas_test -p 127.0.0.1:55440:5432 pgvector/pgvector:0.8.1-pg17-bookworm
docker exec hexta-evidence-pg psql -U atlas_test -d atlas_test -c 'CREATE DATABASE media_fixture'
MEDIA_DATABASE_URL='postgres://atlas_test:test-only@127.0.0.1:55440/media_fixture?sslmode=disable' \
  MIGRATE_TARGET=media sh scripts/migrate.sh apply

# Connector fixture (PostgreSQL + Kafka); the override moves it off 55439/59092 when hexta-demo runs
docker compose -f infrastructure/compose.connector-test.yml -f connector-fixture.override.yml up -d --wait
docker compose -f infrastructure/compose.connector-test.yml exec -T postgres psql -U postgres -c 'CREATE DATABASE connector_fixture;'
CONNECTOR_DATABASE_URL='postgres://postgres:fixture@127.0.0.1:55441/connector_fixture?sslmode=disable' \
  MIGRATE_TARGET=connector sh scripts/migrate.sh apply

# Redis for the realtime tests
docker run -d --name hexta-evidence-redis -p 127.0.0.1:56390:6379 redis:7.4-alpine
```

`connector-fixture.override.yml` (only needed when 59092 is taken):

```yaml
services:
  postgres:
    ports: !override ["127.0.0.1:55441:5432"]
  kafka:
    environment: { KAFKA_ADVERTISED_LISTENERS: "PLAINTEXT://127.0.0.1:59192" }
    ports: !override ["127.0.0.1:59192:9092"]
```

Without the override use `55439` and `59092` in the URLs below.

## B. Automated suites (commands as run on 2026-12-06)

`E=docs/testing/evidence/<date>`; every command appends `EXIT <code>` to its log.

1. **Backend Go** (CI job "Test & Lint Backend"):

   ```bash
   API_TEST_DATABASE_URL='postgres://atlas_test:test-only@127.0.0.1:55440/atlas_test?sslmode=disable' \
   MEDIA_TEST_DATABASE_URL='postgres://atlas_test:test-only@127.0.0.1:55440/media_fixture?sslmode=disable' \
   go test -race -count=1 -json ./services/api/... ./services/media/... ./packages/shared/... > $E/01-backend-go.jsonl
   ```

2. **Integration** (pre-commit hook scope plus the Redis stream test; serial because the API consumer group is fixed):

   ```bash
   CONNECTOR_TEST_DATABASE_URL='postgres://postgres:fixture@127.0.0.1:55441/connector_fixture?sslmode=disable' \
   API_TEST_DATABASE_URL='postgres://atlas_test:test-only@127.0.0.1:55440/atlas_test?sslmode=disable' \
   KAFKA_TEST_BROKERS=127.0.0.1:59192 API_TEST_REDIS_ADDR=127.0.0.1:56390 \
   go test -race -p 1 -count=1 -json ./services/connector/... ./packages/shared/kafkatransport/... \
     ./services/api/internal/bootstrap/... ./services/api/internal/infrastructure/cache/... \
     ./services/api/internal/present/http/controller/... > $E/02-integration-go.jsonl
   ```

   `TestSecurityPublishAndReadLive` (`KAFKA_TEST_SECURE_BROKERS`, `KAFKA_TEST_SECURE_TOPIC`) and
   `TestRedisSettingsAuthenticateLive` need a SASL/TLS broker and a Redis with AUTH; they skip otherwise.

3. **Go and schema checks** (CI job "Go & Schema Checks"):

   ```bash
   sh scripts/check-gofmt.sh
   go vet ./services/api/... ./services/media/... ./packages/shared/...
   make migrate-validate
   for env in api ai media; do atlas migrate diff ci_schema_check --env $env; done
   test -z "$(git status --porcelain -- migrations)"   # no migration generated = schemas match history
   ```

4. **Python AI** (CI job "Python AI Tests"). `compose.demo.yml` needs its local variables only to parse; give them
   throwaway values and a separate project name so the running demo stack is not touched:

   ```bash
   for v in DEMO_AI_INTERNAL_TOKEN LOCAL_CONNECTOR_MANAGEMENT_TOKEN LOCAL_JWT_ACCESS_SECRET LOCAL_JWT_REFRESH_SECRET LOCAL_BOT_TOKEN_SECRET; do export $v=$(openssl rand -hex 24); done
   docker compose -p hexta-evidence-ai -f infrastructure/compose.demo.yml --profile test run --build --rm ai-tests
   docker compose -p hexta-evidence-ai -f infrastructure/compose.demo.yml --profile test down -v
   ```

   (`./scripts/local.sh --profile test run --build --rm ai-tests` is the CI form when no demo stack runs.)

5. **Frontend** (CI job "Lint & Build Frontend Monorepo"):

   ```bash
   pnpm install --frozen-lockfile
   pnpm --filter "./packages/*" --if-present run build
   pnpm --filter @hexta/sdk run lint && pnpm --filter @hexta/sdk run test
   pnpm --filter web run lint && pnpm --filter web run build
   ```

6. **Mock platform and tools:** `cd test && go test -race -count=1 -v ./mockplatform/... && go vet ./... && go build -o /dev/null ./cmd/...`

7. **Deployment packaging** (Hexta-infra checkout): `./hexta/scripts/validate-charts.sh all`, and
   `hexta/compose/infra/infra.sh config` with a dummy `.env`.

8. **AI offline simulation** (thesis table ai-sim):

   ```bash
   docker exec hexta-evidence-pg psql -U atlas_test -d atlas_test -c 'CREATE DATABASE ai_bench'
   AI_DATABASE_URL='postgres://atlas_test:test-only@127.0.0.1:55440/ai_bench?sslmode=disable' MIGRATE_TARGET=ai sh scripts/migrate.sh apply
   cd services/ai && uv run python -m hexta_ai.bench.context --out $E/08-ai-sim-report.json \
     --database 'postgresql://atlas_test:test-only@127.0.0.1:55440/ai_bench?sslmode=disable'
   ```

   The numbers depend on the machine; compare shape (near-linear scaling, stable L1 prompt size, L2 hit ratio), not
   exact values, with the thesis table.

**Evidence page and screenshots:** `python3 docs/testing/evidence/render_report.py $E` writes `$E/report.html`;
open it in a browser and screenshot each section (`#s1`…`#s8`).

**Cleanup:**

```bash
docker rm -f hexta-evidence-pg hexta-evidence-redis
docker compose -f infrastructure/compose.connector-test.yml -f connector-fixture.override.yml down -v
```

## C. Runs that need the owner

These touch a deployed environment, cost money or need a person; record results as NOT_RUN until done.

- **RQ2 load on the k3s cluster (Test platform channel).** Prerequisites and steps: [test/README.md, "Test platform"](../../test/README.md#test-platform-send-from-this-machine-into-a-deployed-hexta).
  Use a test workspace with bot replies off. Start the mock with a state file, open `cloudflared tunnel --url
  http://localhost:8090`, connect the channel in Settings › Channels › Test platform, then start bulk runs from the
  console at `http://localhost:8090` (or `POST /mock/bulk`). Success rate = `accepted / sent` in `GET /mock/bulk`;
  screenshot the console and keep the JSON. Suggested steps: 10/s for 60 s, 50/s for 60 s, 100/s for 60 s; stop at the
  first rate where `failed` grows. Turn `testPlatformWebhooks` off afterwards (Hexta-infra `values/test/common.yaml`).
- **E2E scenarios** (`test/e2e`): need an environment whose connector talks to a `mockplatform`:
  `cd test && HEXTA_API_URL=… HEXTA_WEB_URL=… HEXTA_MOCK_URL=… HEXTA_EVIDENCE_DIR=… make e2e`.
- **RQ3 Jev vs no-Jev with a real model:** `cd services/ai && uv run python -m hexta_ai.bench.jev_compare --live
  --confirm-paid-calls --out jev.json --html jev.html` with the provider key and `TYPESAFE_API_KEY` set; try
  `--max-cases 5` first. This makes paid calls.
- **RQ1 UI walkthrough:** seed tenants with `go run ./cmd/seed -api https://<api host> -out <file outside the repo>`
  and follow [docs/demo/rq1-ui-demo.md](../demo/rq1-ui-demo.md); screenshot each invariant (cross-tenant URL,
  logout revocation, unpriced line blocked, concurrent confirm).
