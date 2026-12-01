# Media service (`services/media`)

Owns every binary object Hexta stores: customer images, videos and files, and contact avatars. The bytes live in a
private Cloudflare R2 bucket and are served only through short-lived presigned URLs. Other services reach media only
through internal gRPC; bytes never travel over gRPC.

Design: [2026-12-01 media service](../../agentic-memory/designs/2026-12-01_media-service_design.md). Phase 1 (this
module) is the service core; nothing calls it yet. Phase 2 wires the connector (inbound media, avatars) and the API
(attachments, `GetMedia`), phase 3 staff uploads.

## Layout

| Path | Responsibility |
| --- | --- |
| `cmd/media` | Binary: server and worker in one process; `media healthcheck` probes the health endpoint |
| `internal/bootstrap` | Environment configuration, wiring, graceful shutdown |
| `internal/transport` | gRPC server (`hexta.media.v1.MediaService`), bearer-token interceptor, `GET /healthz` |
| `internal/service` | Use cases (`media.go`) and the worker (`worker.go`: leased jobs, processing, retention, purge) |
| `internal/repository` | `hexta_media` database (pgx): objects, sealed remote sources, variants, leases with a fence |
| `internal/storage` | R2 through the S3 API: put, get, head, delete, presigned GET/PUT |
| `internal/fetch` | Hardened remote download (SSRF rules below) |
| `internal/sniff`, `internal/imaging`, `internal/video` | Magic-byte typing, pure Go image variants, ffprobe/ffmpeg poster |
| `internal/secret` | AES-256-GCM sealer (a copy of the connector's; internal packages cannot be shared across modules) |
| `internal/testutil` | Test-only fake S3 server |

The contract is `proto/hexta/media/v1/service.proto`; its Go bindings live in `packages/shared/gen/go/media/v1` so
the API and the connector import the same package (generation command in `proto/README.md`).

## RPCs

All calls need metadata `authorization: Bearer <MEDIA_INTERNAL_TOKEN>` (constant-time comparison). Media trusts the
tenant named by the caller and checks it on every object; business authorization stays in the Go API. Errors:
`InvalidArgument`, `NotFound`, `ResourceExhausted` (over a size limit), `FailedPrecondition`, `Unauthenticated`;
anything else is `Internal` without detail.

| RPC | Behavior |
| --- | --- |
| `IngestRemote` | Validates the URL against the allowlist, seals it in `media.remote_sources` and inserts a `pending` job; returns at once. Idempotent on `(tenant_id, idempotency_key)`; a key reused for another kind is `FailedPrecondition`. |
| `CreateUpload` | Image, video or file (not avatar) up to the kind's limit. Returns a presigned PUT (15 minutes) whose signature covers `Content-Type` and the exact `Content-Length`. The job waits until `CompleteUpload`. |
| `CompleteUpload` | HEADs the uploaded object, checks the declared size and queues processing. Idempotent. |
| `GetMedia` | 1-100 ids. Returns the tenant's objects in request order; unknown and other tenants' ids are omitted. Ready objects carry presigned GET URLs per variant (`variants` filters; TTL 60-3600 s, default 600). |
| `DeleteMedia`, `DeleteTenant` | Mark objects `deleted` (the worker removes their R2 keys) and return the count. |

## Worker

Runs in the same binary. Jobs are rows of `media.objects` leased with `FOR UPDATE SKIP LOCKED`, a fence and a
10-minute lease; network and processing happen outside any transaction, under a job deadline 30 s shorter than the
lease, and the result is written with a fenced UPDATE. Retries back off from 15 s, doubling to at most 10 minutes; the
6th failed attempt, or a permanent failure, makes the object `failed` with an `error_code`. Attempts are counted when
a job is claimed, so a job that crashes the process (for example by running out of memory) also uses up its attempts
and fails after the 6th. The sealed URL is deleted when the job succeeds or finally fails.

- **Lanes.** Images and avatars run two at a time; videos and files (up to 100 MB, buffered in `/tmp`) one at a time.
- **Download** (`internal/fetch`): https only; host allowlist `*.fbcdn.net`, `*.fbsbx.com`, `lookaside.fbsbx.com`,
  `api.telegram.org` (port 443, no credentials); redirects only to allowed hosts (at most 5); loopback, private,
  link-local, CGNAT, multicast and reserved addresses refused by the dialer after DNS resolution; proxies ignored;
  30 s idle timeout (no response or no body bytes) within a 5-minute transfer budget; body streamed with a cap at the
  kind's limit (images and avatars 10 MB, videos and files 100 MB). R2 uploads time out after 4 minutes, other R2 calls
  after 30 s.
- **Type** comes from magic bytes only. Images: JPEG, PNG, WebP and GIF (first frame).
- **Images** are decoded in pure Go, oriented by their EXIF tag, flattened onto white and re-encoded as JPEG (no
  EXIF/GPS): `full` (max 2048 px), `thumb` (320 px), plus `small` (64 px) for avatars. The original is not kept.
  Memory is bounded before decoding: the header gives size and pixel format, and an image over 16 MP or over a
  160 MB estimated decode peak is refused (`too_many_pixels`). The estimate counts the decoder's worst case per
  format (a progressive JPEG keeps 4 B/px of coefficients per component, a 16-bit PNG 8 B/px, interlaced PNGs twice);
  tests measure the real peak of the worst admitted images against the budget. Scaling halves in steps and never
  allocates more than a quarter of its input. Only one decode runs at a time in the process.
- **Videos** keep the original; `ffprobe` reads size and duration and `ffmpeg -frames:v 1` makes the `poster`
  (re-encoded to max 1280 px). Each run has a 30 s timeout, one thread, `-max_pixels 16000000`, the `file` protocol
  only and a demuxer forced from the sniffed type, and it holds the same process-wide slot as image decodes. Without ffmpeg, or when it fails, the video is still `ready` with
  `error_code = poster_unavailable`.
- **Files** are stored as they are and always served with `Content-Disposition: attachment` (sanitized filename).
- **Retention** (at start, then daily): objects past `expires_at` (`created_at` + `MEDIA_RETENTION_DAYS`; avatars never
  expire), objects still `pending` after 24 h and `failed` objects after 7 days become `deleted`.
- **Purge** (every 30 s): removes every key under the prefix of `deleted` and `failed` objects and records
  `purged_at` (partial index on unpurged rows). A storage error moves the object to the back of the queue and a later
  run retries it. A worker that loses its lease on a deleted or failed object queues another purge, for keys it may
  have written after the first one.
- **Logs** carry object ids, error codes and counts only, never URLs, tokens, filenames or customer names.

R2 keys: `t/<tenant>/<yyyy>/<mm>/<object id>/<variant>.<ext>`; an upload waits at `.../original.upload`.

## Configuration

| Variable | Required | Notes |
| --- | --- | --- |
| `MEDIA_DATABASE_URL` | yes | Login `hexta_media`, database `hexta_media` |
| `MEDIA_INTERNAL_TOKEN` | yes | Bearer token for callers; at least 24 characters. `_FILE` variant accepted |
| `MEDIA_URL_KEY` | yes | 64 hex characters (`openssl rand -hex 32`); seals pending remote URLs. `_FILE` variant accepted |
| `R2_ACCOUNT_ID` | yes* | Endpoint `https://<id>.r2.cloudflarestorage.com` (*not needed with `MEDIA_S3_ENDPOINT`) |
| `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY` | yes | R2 API token limited to Object Read & Write on the bucket. `R2_SECRET_ACCESS_KEY_FILE` accepted |
| `R2_BUCKET` | yes | Private bucket |
| `MEDIA_S3_ENDPOINT` | no | S3 endpoint override for tests and local runs (for example a MinIO URL) |
| `MEDIA_RETENTION_DAYS` | no | Default 180 (proposal), 1-3650 |
| `MEDIA_GRPC_ADDR` / `MEDIA_HEALTH_ADDR` | no | Default `127.0.0.1:50052` / `127.0.0.1:8092`; the image sets `0.0.0.0` |
| `MEDIA_FFMPEG_PATH` / `MEDIA_FFPROBE_PATH` | no | Default `ffmpeg` / `ffprobe` on `PATH` |
| `MEDIA_TEMP_DIR` | no | Download buffer directory; default the system temp dir (`/tmp`, a tmpfs in production) |

Production wiring is the optional overlay `infrastructure/compose.prod.media.yml` (plus
`compose.prod.media-external-infra.yml` with the shared data services), described in
[infrastructure/README.deploy.md](../../infrastructure/README.deploy.md), "Media service". Container budget: `mem_limit`
512m = 160 MB `/tmp` tmpfs + one 160 MB decode or ffmpeg run + the Go runtime (`GOMEMLIMIT=224MiB`). The local
demo stack runs no media service, but `make migrate-apply svc=media` and `make migrate-diff svc=media` work against
its Postgres (`infrastructure/local/init.sql` creates `hexta_media`).

## Dependencies

- `github.com/aws/aws-sdk-go-v2` (`service/s3`, `credentials`): the S3 API client and presigner for R2. The SDK's
  default request checksums are limited to "when required" for R2 compatibility.
- `golang.org/x/image`: WebP decoding and allocation-free scaling (`draw.ApproxBiLinear`, applied in halving steps) in
  pure Go, so images never reach a native decoder. `draw.CatmullRom` is not used: its temporary buffer is
  32 bytes per (target width x source height).
- `github.com/jackc/pgx/v5`, `github.com/google/uuid`, `google.golang.org/grpc`, `google.golang.org/protobuf`: same
  versions as the API and the connector.
- `ffmpeg`/`ffprobe` (Alpine package in the runtime image, not a Go dependency): video probe and poster frame.
- Tests use no extra dependency: the fake S3 server is `internal/testutil` (httptest).

## Tests

```sh
go vet ./services/media/... && go test -race ./services/media/...
```

Unit tests cover sniffing, image variants and orientation, the pixel cap, the allowlist, the SSRF dialer, redirects,
size caps, retention selection, configuration and the gRPC auth/validation codes. Video tests run when ffmpeg is
installed. Database tests (worker, leases, retention, upload flow, tenant isolation) need a disposable database named
`media_fixture`, migrated with Atlas:

```sh
docker run -d --rm --name media-fixture -e POSTGRES_USER=media_test -e POSTGRES_PASSWORD=test-only \
  -e POSTGRES_DB=media_fixture -p 127.0.0.1:55432:5432 pgvector/pgvector:0.8.1-pg17
export MEDIA_TEST_DATABASE_URL='postgres://media_test:test-only@127.0.0.1:55432/media_fixture?sslmode=disable'
MEDIA_DATABASE_URL="$MEDIA_TEST_DATABASE_URL" MIGRATE_TARGET=media sh scripts/migrate.sh apply
go test -race ./services/media/...
docker stop media-fixture
```

The tests delete every row of `media.objects` in that database before each case; never point them at a real one.
