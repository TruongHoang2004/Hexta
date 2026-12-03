# Run the current Hexta application locally with Docker

This is the primary runbook for the current runnable system: Next.js web, Go API and its Kafka ingress consumer, Python AI runtime, channel connector, PostgreSQL, Redis, Kafka, and database initialization/migration/topic jobs. Docker runs all application runtimes; host Go/Node/Python/uv installations are not required. This profile is separate from the legacy `docker-compose.yml` and never loads the root `.env`.

## Requirements and first start

Install Docker Engine/Desktop with Compose v2, start the engine, and open a POSIX shell (macOS/Linux/WSL) at the repository root. Ensure ports 3000, 8080, 55433, 56379, 58000, 55051, 58091, 58092 and 59092 are free (and 58090 with `--mock`). The first build downloads Go/Node/Python dependencies and needs network access. Resource needs depend on the host; this is not a measured VPS sizing recommendation.

```sh
make up      # same as ./scripts/local.sh up --build -d --wait
make ps      # ./scripts/local.sh ps -a
make logs s="api connector"
make down    # keeps data volumes
```

The launcher generates random local service/JWT/connector secrets in `infrastructure/.env.local` using a temporary Python container, appending only missing keys so existing values are preserved, and mirrors the connector secrets into the private `infrastructure/.env.local.secrets/` directory for the read-only connector. Both are git-ignored; do not commit or share them. No provider keys or Google OAuth credentials are needed; see [Google login](#google-login) to enable it. If launching from PowerShell, use WSL or create the equivalent env file and invoke `docker compose --env-file infrastructure/.env.local -f infrastructure/compose.demo.yml ...`.

Initialization creates a restricted `hexta_ai` role and `ai_runtime` schema. Atlas applies the existing Go business migrations to `public` with explicit revision metadata scope. A separate Atlas `migrate-ai` job applies the AI history; the Python service performs no startup DDL. API and AI use independent revision schemas. `db-init`, `migrate`, `migrate-ai`, `migrate-connector` and `kafka-topics` exiting with code 0 is expected; the long-running services are postgres, redis, kafka, api, ingress, ai, connector and web. The connector owns the separate `hexta_connector` database with its own `hexta_connector` login, as in production. Existing `hexta-demo` PostgreSQL volume is retained and initialized in place; no root/legacy database is used.

| Service | Host address | Purpose |
| --- | --- | --- |
| Web | http://localhost:3000 | Register/login and current tenant UI |
| Go API | http://localhost:8080/api/v1/health | Business API and DB/Redis health |
| Swagger | http://localhost:8080/api/v1/swagger/index.html | Existing HTTP API reference |
| AI HTTP | http://localhost:58000/health/ready | Runtime/DB/worker readiness and offline preview |
| AI gRPC | 127.0.0.1:55051 | Internal StartRun/GetRun/CancelRun |
| PostgreSQL | 127.0.0.1:55433 | Database hexta_demo; local-only user hexta_demo/password local-demo-only |
| Redis | 127.0.0.1:56379 | Local application cache |
| Connector | http://127.0.0.1:58091 | Channel webhooks/management (placeholder Meta app unless `--mock`; see [Channels](#channels-mock-providers-and-live-telegram)) |
| Webhook proxy | http://127.0.0.1:58092 | Only `/webhooks/*`, for a temporary tunnel to the connector |
| Kafka | 127.0.0.1:59092 | Host bootstrap address; containers use kafka:9092 |

Open `/register`, create an account, sign in, and open `/tenants`. No initial owner account or production seed data is injected. `NEXT_PUBLIC_API_URL` is baked into the web image as `http://localhost:8080`; changing it requires a web rebuild. Browser localhost and container names are different: API connects to `postgres:5432` and `redis:6379`, never host loopback. Google login is disabled unless configured as described below. Legacy Go AI HTTP routes are unregistered in this keyless demo; Python messaging integration remains separate.

## Google login

Google login is optional. Without credentials, "Sign in with Google" returns to `/login?error=google_unavailable` instead of opening Google.

1. In Google Cloud Console, create an OAuth client of type *Web application* and add `http://localhost:8080/api/v1/auth/google/callback` as an authorized redirect URI.
2. Append the client values to `infrastructure/.env.local` (the launcher keeps existing keys):

   ```sh
   GOOGLE_CLIENT_ID=<client-id>.apps.googleusercontent.com
   GOOGLE_CLIENT_SECRET=<client-secret>
   ```

3. Recreate the API container: `./scripts/local.sh up -d --wait api`.

## Verify the stack using only Docker

```sh
./scripts/local.sh exec -T ai /app/.venv/bin/python -m hexta_ai.local_smoke
./scripts/local.sh exec -T ai /app/.venv/bin/python -m hexta_ai.local_smoke submit local-restart-check
./scripts/local.sh restart ai
./scripts/local.sh up -d --wait ai
./scripts/local.sh exec -T ai /app/.venv/bin/python -m hexta_ai.local_smoke check local-restart-check
```

The source smoke creates a disposable local account and pending tenant application, checks web login/API health and verifies no active membership. Rebuild the AI image before using this revised smoke with the tenant-first API. It prints no tokens/passwords. The next commands verify an accepted completed run survives service restart and StartRun remains idempotent. Reusing this run ID is safe. Unit/integration tests separately exercise recovery of an unfinished leased run and rejection of a stale worker's completion. These checks never call a provider or send a customer message.

Run all AI tests, including an isolated real PostgreSQL integration database:

```sh
./scripts/local.sh --profile test run --build --rm ai-tests
./scripts/local.sh --profile test stop test-postgres
```

The test database uses ephemeral tmpfs and separate credentials; tests never truncate the application database. For optional host development: `cd services/ai && uv sync --frozen && uv run pytest` runs offline tests, skipping the explicit-DSN integration test. See `services/ai/README.md` for host gRPC smoke/codegen.

## Offline AI answers with citations (bot demo)

The demo `ai` service runs without provider keys: `AI_FAKE_ROUTER=keyword` (deterministic Vietnamese keyword
router), `AI_EMBEDDING_PROVIDER=fake` (hashing embeddings, `AI_RAG_MIN_SIMILARITY=0.15`) and the fake provider's
extractive answer. `messaging-command` (reply router) and `ingress` (knowledge sync job) reach it through
`AI_RUN_ADDR=ai:50051`; the knowledge sync job pushes products, active scripts and Settings › Tài liệu documents to the AI knowledge store a few seconds after each change.

1. Settings › Reply mode: choose `suggest` or `auto_send`. Add a product (Sales › Products) or a document
   (Settings › Tài liệu, owner only) and wait until its sync badge shows the bot can use it.
2. Send a customer message such as `áo thun basic giá bao nhiêu` or `đổi trả trong bao lâu` through a connected
   Telegram bot or Facebook Page. The Desk no longer has a simulator form; without a channel, an authenticated member
   can still post a simulated message to `POST /api/v1/tenants/{tenantId}/simulator/messages`
   (`external_key`, `display_name`, `body`, `request_key`).
3. The Desk shows an AI answer proposal with its sources ("Nguồn: …") that stays pending for staff review in
   every mode; vague messages (`alo`) get the Vietnamese clarifying question, staff requests hand off.

No paid call is made; answers are labelled `requires_review` and are never sent automatically.

Postgres now uses `pgvector/pgvector:0.8.1-pg17-bookworm` (Debian, glibc) instead of `postgres:17.7-alpine3.23`
(musl). Text sort order differs between the two C libraries, so an existing `hexta-demo` volume created by the alpine
image starts but its text indexes (including `varchar(36)` primary keys) are silently wrong until rebuilt. Either
reset the local data (`make reset`) or rebuild every index once, before using the stack:

```sh
./scripts/local.sh up -d --wait postgres
./scripts/local.sh exec -T postgres sh -c 'for db in $(psql -U hexta_demo -d hexta_demo -Atc "SELECT datname FROM pg_database WHERE datallowconn"); do
  psql -U hexta_demo -d "$db" -v ON_ERROR_STOP=1 -qc "REINDEX DATABASE \"$db\"" -c "REINDEX SYSTEM \"$db\"" || exit 1; echo "reindexed $db"; done'
```

A unique-index error during REINDEX means duplicates were written under the wrong order: `make reset` instead.
`db-init` creates the `vector` extension. Production has its own guarded procedure (README.deploy.md section 10a).

## Logs, rebuild, stop and data

```sh
./scripts/local.sh logs --tail 100 api ai migrate
./scripts/local.sh up --build -d --wait
./scripts/local.sh down
```

`down` preserves the named database volume and therefore users, tenants, runs and idempotency history. Restarting/rebuilding the AI container does not delete runs. Back up local DB explicitly if needed:

```sh
./scripts/local.sh exec -T postgres pg_dump -U hexta_demo hexta_demo > hexta-local-backup.sql
```

The dump includes local data and should be stored privately. **Destructive reset only when intentionally deleting all local accounts, business data, AI run history and Kafka data:** `make reset` (asks for confirmation; runs `./scripts/local.sh --profile test --profile tools down -v`). This removes this Compose project's volumes, not the legacy stack's bind mounts. Keep `.env.local` unless intentionally rotating credentials; deleting JWT secrets invalidates active sessions.

## Troubleshooting and boundaries

- Port in use: stop the conflicting local process/legacy stack or change the host mapping. If changing API/web ports, update the browser URL, CORS/frontend settings and web build argument together.
- Migration failure: inspect `logs migrate db-init`; do not delete a nonempty DB or bypass migration history. Atlas is scoped to public; Python owns ai_runtime. Old business data requires a planned upgrade, not an automatic baseline.
- Unhealthy AI: inspect readiness and service logs. AI_DATABASE_URL is mandatory at runtime; it fails closed instead of accepting volatile runs. DB downtime yields gRPC UNAVAILABLE. Logs suppress storage exception payloads and credentials.
- Containers healthy but a page fails: test `/login` and the API separately, verify the compiled public API URL, then inspect browser/network errors. This is a built application profile, not hot reload; rebuild after source changes.
- Kafka (cp-kafka, single-node KRaft) starts with the production topic list; producers never auto-create topics. Langfuse is not started by this profile. The connector uses a placeholder Meta app ID and generated secrets, so no real Facebook/Telegram channel is connected.

This starts all currently runnable application components, not all planned MVP features. Python runs a fake script/human graph, replays whole runs after lease recovery, and does not yet persist LangGraph node checkpoints. Go's future conversation worker, current-context send gate, Pancake webhook/send integration, three real-provider adapters, messaging UI and self-hosted Langfuse remain pending. Orders and messaging remain separate. No live connectors, paid inference, VPS deployment or domain is configured here. All published ports bind to loopback; do not deploy this profile unchanged on a public server.


## Manual sales demo (no provider keys or prepared dataset)

Start only the required application services, preserving the existing local volume:

```sh
./scripts/local.sh up --build -d --wait api web
```

Open http://localhost:3000/tenants. Register/sign in, submit a tenant application and wait for Hexta approval. Existing approved memberships remain available; choose a tenant card to enter its Orders, Customers, Products, Members & invitations and Service plan. Resource URLs include the tenant ID and support independent tabs/deep links. Old global page URLs redirect to the chooser.

Hexta review is at /platform and requires explicit platform operator authority. Trusted administrators provision an existing account through the packaged CLI, using a privately supplied database URL (never commit/print it):

```sh
# Export PLATFORM_DATABASE_URL securely in the operator environment first.
./scripts/local.sh exec -T -e PLATFORM_DATABASE_URL api ./platform-operator -user-id '<existing account ID>'
# Remove that authority when no longer needed.
./scripts/local.sh exec -T -e PLATFORM_DATABASE_URL api ./platform-operator -user-id '<existing account ID>' -revoke
```

This is a privileged administrator action, not a signup step. No first-user auto-grant exists. Approval provisions the tenant and initial owner atomically; ordinary applicants cannot approve themselves or change plan/status.

Inside a tenant, enter customers/products, save an incomplete order draft, choose customer/sale/items and explicitly enter prices. Save before confirming. Confirmation requires customer name/contact, priced item and delivery address when delivery is selected. Zero price is valid; blank is missing. Only the assigned sale confirms. Confirmed orders remain read-only; refresh verifies persistence.

Owners create email-addressed invitations in Members & invitations. The UI returns a private link and explicitly states **no email was sent**. Share privately with that recipient; they sign in with the matching email and explicitly accept. Opening the link alone grants no membership. Links expire after seven days; reissue revokes the old pending link and owner revocation is available. Real email delivery/verification remains deferred. Service plan is read-only and no payment collection is implied.

The first demo stops at confirmation. Workflow/handoff, cancellation/return cases, dashboard, messaging and AI/channel integration are later slices. No stock reservation, payment collection, customer sending, key setup or generated data is required. The previous generic order status/payment HTTP routes are removed; API clients must use explicit draft save and confirmation. Swagger documents the current routes.

Step-by-step acceptance checks for an evening test session: [manual demo checklist](TESTING.demo.md).

## Channels: mock providers and live Telegram

Facebook and Telegram send/receive need a provider. Locally there are two modes; switch by recreating the connector and API.

**Mock providers (no accounts, no public URL).** `./scripts/local.sh --mock …` adds [`compose.mock.yml`](compose.mock.yml): a `mockplatform` service ([test/mockplatform](../test/mockplatform)) that speaks the Meta Graph API and Telegram Bot API, and points the connector and API at it. Pass `--mock` on every command so the overlay stays applied.

```sh
./scripts/local.sh --mock up --build -d --wait
```

1. In a tenant you own, open Settings → Channels.
   - Telegram: paste any well-formed token such as `123456789:` followed by 35 letters or digits; the mock accepts it as bot `123456789`.
   - Facebook: Connect, then Continue on the mock consent page at `localhost:58090`, then pick a "Mock Shop" Page.
2. Open http://localhost:58090, choose the Page or bot, and send a message as a customer (text or photo). It appears in Desk.
3. Claim the conversation in Desk and reply; the reply appears on the mock page and Desk shows Sent.
4. Use "Send faults" on the mock page to make sends fail (`blocked` → Failed, `server_error` → Unknown) or slow down.

The mock keeps state in memory. After it restarts, Facebook Pages keep working (their tokens are deterministic), but Telegram bots lose their webhook until you pause and resume them in Hexta. The `meta_app_secret` local secret signs mock Facebook webhooks, as Meta's app secret would.

**Media (images, videos, files, avatars) without R2.** `./scripts/local.sh --media …` adds [`compose.media.local.yml`](compose.media.local.yml) on top of `--mock`. The overlay runs:

- the media service on a local S3 gateway (Versity, at `http://s3.localhost:59000`; browsers resolve `*.localhost` to loopback);
- an https listener on the mock, because Messenger attachment URLs must be https.

The media service may fetch from the mock only because `MEDIA_ENV=local` allows `MEDIA_FETCH_LOCAL_HOSTS`; production refuses both settings. On the mock page you can then send a photo, video or PDF. The Desk shows the media and the customer's avatar, and staff can attach files in the composer. The fault `media_rejected` makes the provider refuse attachments.

```sh
./scripts/local.sh --media up --build -d --wait
HEXTA_LOCAL_E2E=1 go test ./test/e2e/localstack -v -count=1   # from test/: media flows and bot replies
```

**Live Telegram through a tunnel.** Telegram needs a public HTTPS webhook. Without `--mock`, the connector calls the real Bot API and registers `TELEGRAM_WEBHOOK_BASE_URL`. `webhook-proxy` publishes only `/webhooks/*` on `127.0.0.1:58092`, so the tunnel never exposes the connector's `/internal/*` API.

```sh
cloudflared tunnel --url http://localhost:58092   # separate terminal; prints https://<random>.trycloudflare.com
# Add TELEGRAM_WEBHOOK_BASE_URL=https://<random>.trycloudflare.com to infrastructure/.env.local, then:
./scripts/local.sh up -d --wait connector api webhook-proxy
```

Connect a real bot token from @BotFather in Settings → Channels, message the bot from Telegram, and reply from Desk. A quick tunnel URL changes on every start: update the variable, recreate the connector, then pause and resume the bot so its webhook is registered again. Remove the variable (and pause or disconnect the bot) when done. Facebook live needs a real Meta app and is not covered here.

**Load generator.** The `mockplatform` image also contains `loadgen`, which posts signed webhooks straight to the connector at a fixed rate and checks the API database (read-only) for lost or duplicate messages and webhook → visible latency. Connect a mock Page or bot first, then:

```sh
./scripts/local.sh --mock run --rm --no-deps mockplatform ./loadgen -platform telegram -account <bot id> \
  -rate 20 -duration 30s -db 'postgresql://hexta_demo:local-demo-only@postgres:5432/hexta_demo?sslmode=disable'
```

Use `-platform facebook -account 1000000000000001` for the first mock Page. Results on Docker Desktop are not VPS capacity measurements; see [test/README.md](../test/README.md#mock-providers-and-load-generator).

## Atlas for all current services

The supported migration targets are `api`, `ai` and `all`; legacy `user`/`catalog` directories do not exist. Root `atlas.hcl` defines the environments. API migrations own public; AI migrations own ai_runtime. API revisions stay in atlas_schema_revisions; AI revisions use atlas_ai_revisions. db-init provisions the local AI role/schema and dedicated developer databases; application processes never migrate.

```sh
make migrate svc=all
make migrate-status svc=all
# Edit migrations/schema/api.sql or migrations/schema/ai.sql first.
make migrate-diff svc=api name=your_change
make migrate-validate
make migrate svc=api
```

`make migrate-diff` starts the dedicated developer databases and runs Atlas in the migration image. It does not connect a dev-schema cleanup to the application database. Review generated SQL; never edit old applied migrations. New migrations and their atlas.sum must be delivered together. GORM models must match the reviewed schema but are not a runtime migration source.

For host execution, privately export API_DATABASE_URL and AI_DATABASE_URL, then run `make migrate-apply-local svc=all`. API URL selects public with search_path=public; AI migration URL is database-level (no search_path), permitting the first explicit migration to create ai_runtime. Migration credentials must have the required schema/revision permissions. Existing local schema owners are supported without database-wide CREATE grants. The guarded AI initial migration uses --allow-dirty only to adopt the known pre-Atlas table and rejects incompatible columns/constraints/indexes; API never uses that flag.

Go integration tests require Atlas on PATH and API_TEST_DATABASE_URL pointing at a dedicated test PostgreSQL server with CREATE DATABASE privileges. Tests create randomly named databases, apply actual API history and drop those databases on cleanup; no GORM AutoMigrate or SQLite schema substitute. Python tests wait for test-migrate-ai and additionally exercise legacy adoption, incompatible rejection and independent histories in disposable databases. Offline database-free tests remain available without database URLs.


## Real OpenAI consultation

The optional `compose.ai-live.yml` overlay connects the existing authenticated web
consultant (`POST /api/v1/ai/converse`) to Python `/internal/v1/consult`. It uses
the existing LangChain OpenAI adapter, not the fake graph. Missing real-provider
credentials fail startup. The consultant endpoint also rejects an explicitly fake
provider rather than returning demo answers.

1. In the Git-ignored `services/ai/.env` (permissions 0600), set `OPENAI_API_KEY`
   and a private `AI_INTERNAL_TOKEN` of at least 24 characters. Optionally set
   `OPENAI_MODEL`; the default is the existing OpenAI adapter's `gpt-4o-mini`.
   The overlay explicitly selects OpenAI regardless of legacy AI_PROVIDER/AI_MODEL.
2. The existing local stack must already be provisioned with its private
   `infrastructure/.env.local` and database migrations. Do not use this command
   to migrate an unrelated application database.
3. Run `./scripts/ai-live.sh`. It rebuilds/restarts only AI and API with `--no-deps`.
   Provider keys enter only Python; Go receives the internal URL and service token.
4. Check `http://127.0.0.1:58000/health/ready`: provider must be `openai`,
   simulated must be false. Health confirms configuration, not provider billing
   or model access. Test one request in the signed-in tenant Storefront assistant
   to verify actual inference against authorized catalog data.

This path supports natural-language consultation and verified product suggestions.
It does not create orders, send Facebook messages or automatically reply to Desk
threads. Desk control transitions remain separate from this member-facing widget.
No automatic provider retries or hosted prompt tracing are enabled. Errors are
sanitized; responses are bounded and unknown product IDs are rejected. Model prose
is still AI-generated; structured product prices/IDs are rechecked by Go.

Rollback: use `./scripts/local.sh up --build -d --no-deps ai api` to restore the
base fake runtime and disable the optional consultant URL; existing data is retained.
Do not print resolved Compose configuration or include private env files in reports.
