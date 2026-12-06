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

Faults apply to sends only. Page tokens are derived from the app secret, so they survive a mock restart; Telegram webhooks do not. Nothing logs tokens, secrets or message text.

`loadgen` posts webhooks at a fixed open-loop rate (at most 512 in flight; the report shows schedule lag if it falls behind). Each text starts with `lg:<run>:<seq>`. With `-db` it polls `messaging_messages` read-only during and after the attack and reports lost and duplicate messages and webhook → visible latency, precise to `-poll` (default 200ms). The API stores the provider timestamp, not its commit time, so latency is measured from the first poll that saw the row. Each poll rereads the run's rows; long T1 runs need an API-side commit timestamp first.

Run both inside the target environment's network (the local Compose stack, see [the demo runbook](../infrastructure/README.demo.md#channels-mock-providers-and-live-telegram), or a cluster namespace). For T1/T2, raise `-rate`, `-duration` and `-customers`; for T5, stop Kafka (`./scripts/local.sh stop kafka`) during a run and start it again. Outbound load (T3) is not implemented yet.

```sh
go test -race ./mockplatform/...
```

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
