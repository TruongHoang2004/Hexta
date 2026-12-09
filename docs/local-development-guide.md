# Local development guide

The supported way to run Hexta locally is the Docker stack. The complete runbook (secrets, mock providers, Google login, verification, troubleshooting) is [`infrastructure/README.demo.md`](../infrastructure/README.demo.md); this page is the short version.

## Tools

- Docker with Compose v2 (enough to run the whole system)
- Go (version in `go.work`), Node.js 20+ with pnpm 10, Atlas CLI and GNU Make, for working on code outside Docker
- Python with uv, only for `services/ai` outside Docker

## Run the stack

```sh
make up        # build and start everything, wait until healthy
make logs s="api connector"
make down      # stop, keep data
make reset     # stop and delete all local data (asks first)
```

Add simulated Facebook and Telegram providers with `./scripts/local.sh --mock up --build -d --wait`, and a local S3 gateway for the media service with `--media` (implies `--mock`).

## Local addresses

| Service | Address | Notes |
| --- | --- | --- |
| Web | http://localhost:3000 | Register at `/register` |
| API | http://localhost:8080/api/v1/health | Swagger at `/api/v1/swagger/index.html` |
| AI HTTP / gRPC | http://localhost:58000/health/ready, 127.0.0.1:55051 | |
| PostgreSQL (pgvector) | 127.0.0.1:55433 | database `hexta_demo`, user `hexta_demo`, password `local-demo-only` |
| Redis | 127.0.0.1:56379 | |
| Kafka | 127.0.0.1:59092 | containers use `kafka:9092` |
| Connector | http://127.0.0.1:58091 | webhook proxy on 58092 |

## Frontend

```sh
make ts-install
make ts-dev filter=web     # web, landing or docs
```

`NEXT_PUBLIC_API_URL` defaults to `http://localhost:8080` (`apps/web/.env.example`).

## Migrations

```sh
make migrate svc=api            # api, ai, connector, media, or omit for all
make migrate-hash svc=api       # after editing a migration: fixes atlas.sum
make migrate-validate svc=api
```

## Tests

```sh
go test ./services/api/... ./services/connector/... ./services/media/... ./packages/shared/...
./scripts/local.sh --profile test run --build --rm ai-tests
```

Tests that need PostgreSQL skip themselves unless a disposable database URL is provided; see the service READMEs and [`test/README.md`](../test/README.md).

## Common problems

- **Atlas hash mismatch:** run `make migrate-hash svc=<service>`.
- **Port already in use:** the stack uses 3000, 8080, 55433, 56379, 58000, 55051, 58091, 58092 and 59092.
- **Google login:** needs credentials; see [Google login](../infrastructure/README.demo.md#google-login).
