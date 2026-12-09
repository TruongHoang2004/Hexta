# API service

The Go backend of Hexta (`services/api`): the public HTTP API plus the background processes that handle conversations, bots and publishing. Built with Gin, Gorm, Uber Fx and PostgreSQL; schema changes are Atlas migrations in `migrations/api`.

## Processes

Each directory under `cmd/` is its own binary. They share one code base and one database.

| Command | What it does |
| --- | --- |
| `cmd` (`main.go`) | Public HTTP API under `/api/v1`: auth, tenants, sales data, conversation reads; forwards conversation writes to `messaging-command` |
| `cmd/messaging-command` | The only process that writes the conversation tables: the write side of the inbox, an internal gRPC endpoint for inbound messages and delivery results, and the turn expiry job |
| `cmd/ingress` | Worker with no HTTP: Kafka consumers, the domain event outbox relay, the conversation view projector and AI knowledge sync. It forwards conversation writes to `messaging-command` |
| `cmd/bot-worker` | Bot runtime: decides replies for bot-held conversations and sends them through the `messaging-command` HTTP API |
| `cmd/publishing-worker` | Sends due posts to the connector and applies the results |
| `cmd/knowledge-resync` | One-off: queues all knowledge for re-embedding after an embedding model change (`make knowledge-resync`) |
| `cmd/platform-operator` | One-off: provisions a platform operator through trusted database access |
| `cmd/reply-baseline`, `cmd/turn-assignment-check` | Read-only reports; see the README in each directory |
| `cmd/ai-smoke` | Checks the Go to Python gRPC boundary against a local AI service |
| `cmd/tools` | Prints the Gorm schema for Atlas |

## Layout

```
services/api/
├── cmd/                     # one directory per process
├── config/                  # config.yaml and its loader
├── internal/
│   ├── present/             # HTTP controllers, DTOs, middleware, routers; gRPC servers
│   ├── core/                # services (business logic) and domain types
│   ├── repository/          # Gorm repositories (SQL lives here)
│   ├── mapper/              # one mapper per aggregate (domain <-> HTTP <-> database)
│   ├── infrastructure/      # clients: AI, connector, media, messaging, cache, database
│   ├── bootstrap/           # Fx composition for each process
│   └── testutil/            # disposable-database helpers for tests
└── docs/                    # generated Swagger
```

Dependencies point one way: presentation, then service, then repository. Fx composition lives in `internal/bootstrap`. See [`AGENTS.md`](AGENTS.md) and the rule modules in [`rules/api-service`](../../rules/api-service/README.md).

## Configuration

`config/config.yaml` lists every setting; values written as `${NAME}` come from the environment, and a `.env` file in the working directory is loaded if present (`.env.example` shows the common ones). The Docker stack uses `infrastructure/local/api.yaml` instead. The HTTP API and `messaging-command` need valid JWT secrets; the workers do not.

## Run

Run the whole system with `make up` from the repository root (see [`infrastructure/README.demo.md`](../../infrastructure/README.demo.md)); it builds these binaries from your working tree. Swagger is at `/api/v1/swagger/index.html` and is regenerated with `make swagger` from the repository root after an endpoint change.

## Database migrations

From the repository root, `make migrate svc=api` applies, `make migrate-hash svc=api` rewrites `atlas.sum` after you edit a migration, and `make migrate-validate svc=api` checks it. Applications never change the schema themselves. Do not edit a migration that has been applied; add a new one.

The conversation tables can only be written by `messaging-command`. If you create the restricted database role `hexta_api_app` before migrating, the migration `20261209100000_messaging_write_boundary` removes its write access to them; point the other processes at that role with `API_APP_DB_USER` and `API_APP_DB_PASSWORD` (`DEMO_APP_DB_*` in the demo stack). With those variables empty every process uses the owner role. A test in `internal/repository` lists which files may write those tables.

## Tests

From the repository root:

```sh
sh scripts/check-gofmt.sh
go vet ./services/api/... ./packages/shared/...
go test -race ./services/api/... ./packages/shared/...
```

Tests that need PostgreSQL skip themselves unless `API_TEST_DATABASE_URL` points at a disposable server (Atlas must be installed); each test then creates its own database. `KAFKA_TEST_BROKERS` enables the Kafka tests and `API_TEST_APP_ROLE_PASSWORD` the restricted-role tests; the connector integration tests also need `CONNECTOR_TEST_DATABASE_URL` (see [`services/connector/README.md`](../connector/README.md)). Never point these at a real database.
