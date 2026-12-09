# Hexta

Hexta is a multi-tenant business platform for small and medium businesses. Shop owners connect their sales channels (Facebook Pages, Telegram bots), answer customers from one inbox, and let AI bots answer for them under their own rules. The same workspace holds products, orders, knowledge for the bots and scheduled posts.

This repository is a monorepo: Next.js apps, Go services, a Python AI service, shared packages, database migrations and the local Docker stack.

## Repository layout

| Path | What it is |
| --- | --- |
| `apps/web` | Main web app (Next.js): sign-in, tenants, inbox, bots, products, orders, publishing |
| `apps/landing` | Marketing site (Next.js) |
| `apps/docs` | Documentation site (Next.js) |
| `services/api` | Go API: HTTP API plus the messaging workers (`cmd/messaging-command`, `cmd/ingress`, `cmd/bot-worker`, `cmd/publishing-worker`) |
| `services/ai` | Python AI service: runs the bot answers (gRPC) |
| `services/connector` | Go service that talks to Facebook and Telegram and moves messages through Kafka |
| `services/media` | Go service that stores customer media and avatars |
| `packages/sdk`, `packages/ui` | TypeScript API client and shared React components |
| `packages/shared` | Shared Go packages (errors, logging, event contracts) |
| `proto` | gRPC contracts |
| `migrations` | Atlas migrations for the API, AI, connector and media databases |
| `infrastructure` | Docker Compose files for the local stack |
| `test` | End-to-end tests and the mock Meta/Telegram platform |
| `docs`, `agentic-memory`, `rules` | Documentation, project history and contributor rules |

## Quick start

You need Docker with Compose v2. Nothing else is required to run the system.

```sh
make up        # build and start everything, wait until healthy
make ps        # list containers
make logs s="api connector"
make down      # stop, keep data
make reset     # stop and delete all local data (asks first)
```

`make up` generates random local secrets in `infrastructure/.env.local` (git-ignored) and starts the stack from `infrastructure/compose.demo.yml`. Then open http://localhost:3000/register, create an account and sign in.

| Service | Address |
| --- | --- |
| Web | http://localhost:3000 |
| API health | http://localhost:8080/api/v1/health |
| Swagger | http://localhost:8080/api/v1/swagger/index.html |
| AI health | http://localhost:58000/health/ready |
| PostgreSQL | 127.0.0.1:55433 (`hexta_demo` / `local-demo-only`) |
| Redis | 127.0.0.1:56379 |
| Kafka | 127.0.0.1:59092 |
| Connector | http://127.0.0.1:58091 |

To try Facebook and Telegram without real accounts, start the stack with simulated providers: `./scripts/local.sh --mock up --build -d --wait` (add `--media` for the media service). Google login, live Telegram and the rest of the local options are in [`infrastructure/README.demo.md`](infrastructure/README.demo.md).

## Working on the code

Install the tools you need for the part you change:

| Tool | Version | Needed for |
| --- | --- | --- |
| Go | 1.26 (see `go.work`) | `services/api`, `services/connector`, `services/media`, `packages/shared`, `test` |
| Node.js and pnpm | Node 20+, pnpm 10 | `apps/*`, `packages/sdk`, `packages/ui` |
| Python and uv | see `services/ai/pyproject.toml` | `services/ai` |
| Atlas CLI | latest | database migrations |

Frontend:

```sh
make ts-install                 # pnpm install
make ts-dev filter=web          # dev server for one app (web, landing, docs)
make ts-build                   # build every workspace
pnpm --filter web lint
```

Backend: the Go services run most easily inside the Docker stack above (`make up` rebuilds them). To run one on the host, start the infrastructure with `./scripts/local.sh up -d --wait postgres redis kafka`, apply migrations, and read the service's own README (`services/api/README.md`, `services/connector/README.md`, `services/media/README.md`). `make swagger` regenerates the API docs.

Migrations are Atlas files under `migrations/`; the local database is the same one `make up` starts.

```sh
make migrate svc=api            # apply (svc: api, ai, connector, media, or omit for all)
make migrate-status svc=api
make migrate-init svc=api name=add_something   # new empty migration
make migrate-hash svc=api       # rewrite atlas.sum after editing a migration
make migrate-validate svc=api   # check atlas.sum
```

Never edit a migration that has already been applied; add a new one. Generated code (`proto`, Swagger) comes from its generator, not by hand.

## Tests

```sh
go test ./services/api/... ./services/connector/... ./services/media/... ./packages/shared/...
go vet ./services/api/... ./services/connector/... ./services/media/... ./packages/shared/...
sh scripts/check-gofmt.sh
pnpm --filter web lint
./scripts/local.sh --profile test run --build --rm ai-tests    # AI service tests with a disposable database
```

Many API tests need a disposable PostgreSQL database; they skip themselves without one. See the service READMEs and [`test/README.md`](test/README.md) for how to provide it and for the end-to-end and mock-platform tests. `make hooks` enables a pre-commit hook that runs the checks CI skips (connector, Kafka, Redis).

## Documentation

- [`infrastructure/README.demo.md`](infrastructure/README.demo.md): run and verify the local stack
- [`docs/README.md`](docs/README.md): vision, architecture and product specs
- [`proto/README.md`](proto/README.md): gRPC contracts and code generation
- [`AGENTS.md`](AGENTS.md): rules for contributors and coding agents

## Contributing

Open a pull request against `main`. CI runs Go build, vet, tests and migration validation, the frontend lint and build, the AI tests and the Docker image builds.
