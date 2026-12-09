# Hexta Infrastructure

Local development and test Compose files. The current complete local stack and its runbook are in [README.demo.md](README.demo.md); start it with `make up` (`scripts/local.sh`). Production runs on k3s and is deployed from the separate [Hexta-infra](https://github.com/TruongHoang2004/Hexta-infra) repository (Helm charts, Argo CD, sealed secrets).

| File | Purpose |
| :--- | :--- |
| `compose.demo.yml` | The full local stack: web, API, ingress, AI, connector, Postgres (pgvector), Redis, Kafka and the migration jobs |
| `compose.mock.yml` | Adds the simulated Meta and Telegram providers (`scripts/local.sh --mock`) |
| `compose.media.local.yml` | Adds the media service on a local S3 gateway (Versity) instead of Cloudflare R2 (`scripts/local.sh --media`, implies `--mock`) |
| `compose.connector-test.yml` | Disposable database for the connector's integration tests |
| `local/` | Local API config, Postgres init, webhook proxy and S3 init |
| `.env.example` | Local environment template (copy to `.env.local`) |

Database migrations use Atlas: `make migrate-apply svc=api|ai|connector|media|all`, `make migrate-diff svc=<svc> name=<name>`, `make migrate-status`. Conventions are in [AGENTS.md](AGENTS.md).
