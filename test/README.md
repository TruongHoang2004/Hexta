# Hexta Testing Suite (`test/`)

Integration and performance testing harnesses for the [Hexta](https://github.com/TruongHoang2004/Hexta) platform.

---

## 🧪 Overview

Where each kind of test runs:

| Kind | Where | Runs |
| :--- | :--- | :--- |
| Unit and database integration (api, media, shared; Python AI) | CI (`backend-ci`) | Every PR |
| Connector, mock platform, Kafka and Redis integration tests | Pre-commit hook (`make hooks`, `.githooks/pre-commit`) | On commit when those paths change |
| End-to-end ([`e2e/`](e2e/)) | A deployed environment, by URL only | By hand or after a deploy, never per PR |
| Mock providers and load ([`mockplatform/`](mockplatform/), [`cmd/loadgen/`](cmd/loadgen/)) | Tools, not tests | On demand |

---

## 🚀 Running tests

### Pre-commit (connector, mock platform, Kafka/Redis)
`make hooks` enables the hook. It runs `go test` for `services/connector`, `packages/shared/kafkatransport`, `services/api/internal/bootstrap`, `services/api/internal/infrastructure/cache` and `test/mockplatform` when staged files touch them. Integration tests skip themselves unless their environment is set:

| Variable | Used by |
| :--- | :--- |
| `API_TEST_DATABASE_URL` | API database tests (needs Atlas on `PATH` and CREATE DATABASE rights) |
| `CONNECTOR_TEST_DATABASE_URL` | Connector store and the connector integration tests (`infrastructure/compose.connector-test.yml`) |
| `KAFKA_TEST_BROKERS` | Outbox and connector integration tests |
| `API_TEST_REDIS_ADDR` | Realtime stream tests |
| `API_TEST_APP_ROLE_PASSWORD` | Restricted database role tests (the role `hexta_api_app` must exist before the disposable database is migrated; see [the connector README](../services/connector/README.md#isolated-verification)) |

Skip once with `git commit -n`.

### End-to-end against an environment
The scenarios in [`e2e/`](e2e/) register throwaway `@example.test` accounts, create a tenant, connect a bot and a Page on the provider mock, and drive media and bot replies. They use only URLs, so they run against any deployed environment whose connector talks to a `mockplatform` instead of Meta and Telegram (for example a test namespace on k3s):

```bash
cd test
HEXTA_API_URL=https://<api host> HEXTA_WEB_URL=https://<web host> HEXTA_MOCK_URL=https://<mock host> make e2e
```

| Variable | Meaning |
| :--- | :--- |
| `HEXTA_API_URL`, `HEXTA_WEB_URL`, `HEXTA_MOCK_URL` | Required |
| `HEXTA_E2E_OPERATOR_EMAIL`, `HEXTA_E2E_OPERATOR_PASSWORD` | A platform operator, only if the environment does not auto-approve tenant requests |
| `HEXTA_E2E_S3_HOST` | Optional: host presigned attachment URLs must use |
| `HEXTA_EVIDENCE_DIR`, `HEXTA_EVIDENCE_SEED` | Optional evidence capture and seed (see `seed_test.go`) |

Without `HEXTA_E2E=1` (set by `make e2e`) every e2e test is skipped.

### Demo businesses for the RQ1 UI walkthrough
[`cmd/seed`](cmd/seed/) creates three simulated businesses (a plant nursery, a phone and accessories shop, a badminton shop) on an environment that auto-approves tenant requests, using only the API URL and the Go standard library. Each gets an owner and invited staff, priced / free (price `0`) / unpriced products, customers, knowledge documents, an active script, a two-step workflow (acceptance then direct) and three orders: confirmed with a work item, a ready draft and an incomplete draft (no customer, unpriced line). All catalog data is invented and marked "(mô phỏng)". Every run uses fresh `@example.test` accounts; the generated password is written only to the `-out` file (mode 0600).

```bash
cd test
go run ./cmd/seed -api https://<api host> -out ../../seed-accounts.json
```

`-only garden,phone,badminton` limits the businesses, `-run` sets the suffix used in emails and slugs. No channel is connected.

---

## Mock providers and load generator

`mockplatform` stands in for Meta and Telegram so the connector can run without provider accounts. It implements what the connector calls (Graph `dialog/oauth`, `oauth/access_token`, `me/accounts`, `{page}/subscribed_apps`, `{page}/messages`; Bot API `getMe`, `setWebhook`, `deleteWebhook`, `sendMessage`), builds provider-shaped webhooks independently of the connector parser, and signs Facebook webhooks with the shared app secret.

| Endpoint | Purpose |
| --- | --- |
| `GET /` | Customer chat page for manual runs |
| `POST /mock/customers/{facebook,telegram}` | Send a customer message `{account_id, customer, text}` or a photo (`media: "image"`) to the connector |
| `GET /mock/messages?platform&account&customer&after` | Customer messages and sends received from the connector |
| `GET`/`PUT /mock/faults` | Send latency (global or per Page/bot ID), error rate and kind: `server_error`, `rate_limit`, `blocked`, `auth_expired`, `chat_not_found`, `window_24h` |
| `GET /mock/state`, `GET /mock/stats` | Pages, bots and webhook state; counters |
| `GET /mock/telegram/webhook?bot=` | A bot's webhook URL and secret, for `loadgen` only |
| `POST /mock/bulk`, `GET /mock/bulk`, `POST /mock/bulk/{id}/cancel` | Bulk customer messages `{platform, account_id, count, rate, customers, texts}` (up to 500/s, 4 running jobs) |

Faults apply to sends only. Page tokens are derived from the app secret, so they survive a mock restart; Telegram bots and webhooks survive only with `MOCK_STATE_FILE` (see below). Nothing logs tokens, secrets or message text.

`loadgen` posts webhooks at a fixed open-loop rate (at most 512 in flight; the report shows schedule lag if it falls behind). Each text starts with `lg:<run>:<seq>`. With `-db` it polls `messaging_messages` read-only during and after the attack and reports lost and duplicate messages and webhook → visible latency, precise to `-poll` (default 200ms). The API stores the provider timestamp, not its commit time, so latency is measured from the first poll that saw the row. Each poll rereads the run's rows; long T1 runs need an API-side commit timestamp first.

Run both inside the target environment's network (the local Compose stack, see [the demo runbook](../infrastructure/README.demo.md#channels-mock-providers-and-live-telegram), or a cluster namespace). For T1/T2, raise `-rate`, `-duration` and `-customers`; for T5, stop Kafka (`./scripts/local.sh stop kafka`) during a run and start it again. Outbound load (T3) is not implemented yet.

```sh
go test -race ./mockplatform/...
```

---

## Test platform: send from this machine into a deployed Hexta

The "Test platform" channel type connects a workspace to this mock by URL. Messages sent from the mock console (one by one or in bulk) reach a deployed Hexta, for example production, and bot and staff replies come back to the console. Real Telegram and Facebook channels are not involved: the connector generates its own bot token for the URL and calls only that URL, and the mock treats the bot like any Telegram bot.

Prerequisites:

- The API and the connector both run with `TEST_PLATFORM_ENABLED=true` (default off; see [the connector README](../services/connector/README.md#test-platform)). Off, the type is not listed and its routes answer 404.
- The connector's `TELEGRAM_WEBHOOK_BASE_URL` origin (production: `https://app.hexta.org`) routes `POST /webhooks/testplatform/*` to the connector, as it does `/webhooks/telegram/*`.
- `cloudflared` is installed (`brew install cloudflared`). A quick tunnel needs no Cloudflare account.

1. Start the mock with a state file, so a restart keeps the bot and its webhook, and with everything except the Bot API closed to tunnel traffic:

```bash
cd test
openssl rand -hex 32 > ~/.hexta-mock-app-secret
chmod 600 ~/.hexta-mock-app-secret
MOCK_APP_SECRET_FILE=~/.hexta-mock-app-secret MOCK_STATE_FILE=~/.hexta-mock-state.json MOCK_TUNNEL_BOT_API_ONLY=true go run ./cmd/mockplatform
```

The app secret only signs simulated Facebook webhooks; any 16+ byte value works. The state file holds webhook secrets and is written with mode 0600: keep it out of the repository.

2. In a second terminal, open a quick tunnel to the mock and note the `https://<name>.trycloudflare.com` URL it prints:

```bash
cloudflared tunnel --url http://localhost:8090
```

3. In Hexta, as the workspace owner: Settings › Channels › Add connection › Test platform, paste the tunnel URL and connect. The connector creates a bot on the mock (`curl -s localhost:8090/mock/state` lists it with `webhook_set: true`) and the channel appears as active.

4. Send customer messages from the console at http://localhost:8090, or start a bulk run for the bot (the mock speaks the Telegram wire format, so `platform` is `telegram`):

```bash
curl -s -X POST localhost:8090/mock/bulk -d '{"platform":"telegram","account_id":"<bot id>","count":1000,"rate":100,"customers":200}'
curl -s localhost:8090/mock/bulk
```

5. Bot and staff replies appear in the console and in `curl -s 'localhost:8090/mock/messages?account=<bot id>'` (`direction: outbound`).

When `cloudflared` restarts, the URL changes: use Change URL on the connection (the bot stays the same, so threads continue). Disconnect the connection when the test is over; a stopped tunnel only makes replies fail.

Notes:

- With `MOCK_TUNNEL_BOT_API_ONLY=true`, requests through the tunnel reach only `POST /bot<token>/<method>` and `/healthz`; the console, webhook secrets and bulk endpoints answer only locally. Tunnelled requests create at most 200 bots, and attachment URLs in their sends are fetched only from public addresses, without redirects. The mock does not authenticate bot tokens, so anyone who knows the tunnel URL and a bot ID can call that bot's methods (for example re-point its webhook): close the tunnel after the test.
- The connector calls a test platform URL only over https on port 443, and refuses private, loopback, link-local, CGNAT and metadata addresses when it connects, follows no redirect and bounds time and response size. For a local stack, set `TEST_PLATFORM_ALLOW_LOOPBACK=true` on the connector and connect `http://localhost:8090` without a tunnel.
- With a state file, update and message IDs start from the current time in microseconds, so a restarted mock never reuses an ID that Hexta would drop as a duplicate.
- Attachments sent to Hexta stay placeholders; replies with attachments are fetched by the mock from their presigned URLs.
- The connector sends replies one intent at a time, so replies to a large bulk run come back at the rate the tunnel round trip allows.

---

## 🛠 Useful commands

| Command | Action |
| :--- | :--- |
| `make test` | Mock platform unit tests |
| `make e2e` | End-to-end scenarios against `HEXTA_*_URL` |
| `make tidy` | Tidy Go module dependencies |

---

## 🔗 Repository & Contributing

Maintained within the [Hexta monorepo](https://github.com/TruongHoang2004/Hexta).
All tests must follow the project rules in [`AGENTS.md`](../AGENTS.md) and use English for test cases, logs, and assertions.
