# Media service: customer images, videos and files on Cloudflare R2

Status: DESIGN (owner decisions 2026-12-01 marked DECIDED; the rest is PROPOSAL until implemented and reviewed).
Phase 1 IMPLEMENTED and merged (PR #110, 2026-12-01; see "Phase 1 implementation notes"). Phase 2 IMPLEMENTED and merged (PR #111;
see "Phase 2 implementation notes"). Phase 3 IMPLEMENTED locally on `feat/media-outbound` (2026-12-01, not merged; see
"Phase 3 implementation notes").

## 1. Summary

Hexta currently stores no media. Customer photos, videos and files arrive from Facebook and Telegram, but only their
kinds are kept, as an `unsupported_media` placeholder. Avatars are not fetched, and staff cannot send attachments.

A new Go service, `media`, owns every binary object. Other services reach it only through gRPC.

DECIDED (owner, 2026-12-01):
- **Separate service.** Media is its own service with an internal gRPC API and its own database. Cloudflare R2 holds
  the bytes. The bucket is private, and objects are served only through short-lived presigned URLs.
- **Processing.**
  - Images: resized variants and re-encoding, which strips EXIF and GPS data.
  - Videos: the original is kept, plus a poster frame and probed metadata. Videos are not transcoded.
  - Other files: stored as they are.
- **Limits.** Images up to 10 MB, videos up to 100 MB, other files up to 100 MB.
- **Automatic deletion.** Media is deleted after a retention period (PROPOSAL: 180 days, configurable).

Design rules:
- **Bytes never travel over gRPC.**
  - Uploads from a browser go straight to R2 through a presigned PUT URL.
  - Remote media (Facebook CDN, Telegram) is downloaded by the media service itself.
  - Readers get presigned GET URLs.
- **Go API keeps business authorization.** Media trusts the tenant named by an internal caller holding the internal
  token, and checks that every object belongs to that tenant. Deciding who may see a conversation is the API's job.
- **Media is never required for delivery.** If media is down, messages still flow and show the old placeholder.

## 2. Architecture and data flow

```mermaid
flowchart LR
  FB[Facebook / Telegram] -- webhook --> C[connector]
  C -- "IngestRemote (gRPC)" --> M[media]
  C -- MessageReceived + media ids (Kafka) --> I[api ingress]
  I --> DB[(hexta: messages, attachments)]
  W[web Desk] -- HTTPS --> A[api]
  A -- "GetMedia / CreateUpload / CompleteUpload (gRPC)" --> M
  M --> MDB[(hexta_media)]
  M -- S3 API --> R2[(Cloudflare R2, private)]
  W -- presigned GET/PUT --> R2
  M -. worker: download, thumbnail, poster, retention .-> R2
```

Synchronous calls go over gRPC: connector or api to media. The asynchronous parts are the media worker's durable job
queue (Postgres, `FOR UPDATE SKIP LOCKED`, the same pattern as the connector outbox) and the existing
`MessageReceived` Kafka event, which gains additive fields. No new Kafka topic is needed. The API reads media status
at read time with one batched `GetMedia` call per conversation page.

### 2.1 Inbound customer media (Facebook, Telegram)
1. **Connector parses the webhook.**
   - For Facebook, each `attachments[]` item gives a kind and a CDN URL. The URL is signed and expires.
   - For Telegram, the message gives a `file_id` (largest photo size, video, document, animation).
2. **Connector relay registers each attachment before publishing**, the same place where it looks up sender names.
   - It calls `media.IngestRemote` with an idempotency key `hash(connection, source identity, index)`.
   - For Telegram, it first resolves `getFile` to a download URL. That URL contains the bot token, so it is passed
     only over the internal gRPC call and is never stored or logged.
   - `IngestRemote` only inserts a job and returns `media_id` with status `pending`, so the relay stays fast. If
     media is unreachable, the event is published without `media_id` (placeholder behavior, no delivery impact).
3. **The event carries `media` items** `{media_id, kind}` next to the existing `unsupported_media_kinds`.
4. **API ingress stores `messaging_message_attachments` rows.** The message gets `content_type = media` (new value).
5. **The media worker processes the object.**
   - It downloads with a size cap and checks the real type from magic bytes.
   - It creates the variants, uploads them to R2 and marks the object `ready`, or `failed` with an error code.
6. **The Desk loads the conversation.** The API calls `GetMedia` for the visible messages and embeds the presigned
   variant URLs (10-minute TTL) in the message DTO. A `pending` attachment shows a spinner; the web re-fetches.

### 2.2 Customer avatars
After the sender-name lookup, the connector ingests the avatar:
- Facebook: `profile_pic` from the same Graph call.
- Telegram: `getUserProfilePhotos`, then `getFile` on the smallest size of at least 160px.

The avatar is ingested with kind `avatar` and the idempotency key `hash(connection, sender, day)`, at most once a
day per contact. The event gains `sender_avatar_media_id`, and the API stores it on the thread. The web shows the
avatar, falling back to the initial-letter avatar.

### 2.3 Staff outbound media (phase 3)
1. **Request.** The web calls `POST /api/v1/tenants/{tenantID}/turns/{turnID}/attachments` with
   `{filename, content_type, size_bytes, client_upload_id}`. The API checks that the actor may reply on the turn,
   then calls `CreateUpload`.
2. **Upload.** The web PUTs the bytes straight to R2 with the presigned URL.
3. **Complete.** The web calls `POST .../attachments/{mediaID}/complete`. Media HEADs the object, sniffs the first
   bytes and checks the size, then processes it.
4. **Send.** The existing send-message command takes `attachments: [media_id]`. The connector sends:
   - Facebook: an attachment by URL, using a presigned GET with a 1-hour TTL.
   - Telegram: `sendPhoto`, `sendVideo` or `sendDocument` by URL.

### 2.4 Retention and garbage collection
- A daily worker job marks objects whose `expires_at` has passed as `deleted` and removes their R2 keys.
  - Retention starts when the object is created: `MEDIA_RETENTION_DAYS`, PROPOSAL 180.
  - Avatars keep only the latest version per contact; older ones are deleted when replaced.
- Uploads still `pending` after 24h, and `failed` objects after 7 days, are removed.
- The Desk shows deleted media as "Tệp đã hết hạn lưu trữ".
- `DeleteTenant` removes all objects of a workspace when the workspace is deleted.

## 3. Data model and Atlas migrations

### 3.1 New database `hexta_media`
The owner is the new login `hexta_media`. The schema lives in `migrations/schema/media.sql`, with history in
`migrations/media/` and an Atlas env `media`, plus `make migrate-diff svc=media`, `migrate.sh` and the CI
validation target.

Table `media.objects`:

| Column | Type | Notes |
| --- | --- | --- |
| `id` | uuid PK | |
| `tenant_id` | varchar(36) NOT NULL | Every RPC checks the tenant on every id. |
| `kind` | varchar(16) NOT NULL | CHECK in (`avatar`, `image`, `video`, `file`). |
| `source` | varchar(16) NOT NULL | CHECK in (`remote`, `upload`). |
| `status` | varchar(16) NOT NULL | CHECK in (`pending`, `processing`, `ready`, `failed`, `deleted`). |
| `idempotency_key` | varchar(128) NOT NULL | UNIQUE (`tenant_id`, `idempotency_key`). |
| `content_type` | varchar(100) NULL | Sniffed. |
| `size_bytes` | bigint NULL | CHECK ≤ the kind's limit. |
| `sha256` | char(64) NULL | |
| `width`, `height` | int NULL | |
| `duration_ms` | int NULL | |
| `filename` | varchar(255) NULL | Sanitized; files only. |
| `error_code` | varchar(64) NULL | |
| `attempts` | int NOT NULL DEFAULT 0 | |
| `available_at` | timestamptz NOT NULL | Next attempt. |
| `lease_until` | timestamptz NULL | |
| `fence` | bigint NOT NULL DEFAULT 0 | |
| `created_at`, `updated_at`, `ready_at`, `expires_at`, `deleted_at` | timestamptz | `expires_at` is NOT NULL for non-avatar objects. |

Indexes:
- partial `(available_at) WHERE status IN ('pending','processing')`: the job queue;
- `(expires_at) WHERE status <> 'deleted'`: retention;
- `(tenant_id, created_at)`.

The remote URL is never stored. A pending remote job keeps it only in `media.remote_sources`:

| Column | Type | Notes |
| --- | --- | --- |
| `object_id` | uuid PK, FK to objects | |
| `url_ciphertext` | bytea NOT NULL | Sealed with `MEDIA_URL_KEY`, the same AES-GCM sealer as the connector. |
| `expires_at` | timestamptz NOT NULL | |

Rows are deleted once the download succeeds or finally fails.

Table `media.variants`:

| Column | Type | Notes |
| --- | --- | --- |
| `object_id` | uuid FK | PK with `name`. |
| `name` | varchar(16) | `full` (image re-encode, max 2048px), `thumb` (320px), `small` (64px, avatars), `poster` (video frame), `original` (video and file bytes). |
| `r2_key` | varchar(300) NOT NULL | `t/<tenant>/<yyyy>/<mm>/<object id>/<name>.<ext>` |
| `content_type`, `size_bytes`, `width`, `height` | | |

Image originals are not kept, because the re-encoded `full` variant drops EXIF and GPS data (PROPOSAL).

### 3.2 API database (`migrations/schema/api.sql`, `make migrate-diff svc=api`)
- New table `messaging_message_attachments`:
  - columns `tenant_id`, `message_id` (FK to `messaging_messages`), `position` smallint, `media_id` uuid, `kind`
    varchar(16), `created_at`;
  - PK (`tenant_id`, `message_id`, `position`), index (`tenant_id`, `media_id`);
  - CHECK `position` between 0 and 9.
- `messaging_messages.content_type` CHECK gains `media`.
- `messaging_threads.avatar_media_id uuid NULL`, projected to `messaging_conversation_views.avatar_media_id`.

### 3.3 Connector database
No change. Avatar refreshes are deduplicated by the idempotency key in media.

## 4. Contracts

### 4.1 gRPC `proto/hexta/media/v1/service.proto` (new; Go bindings for media, api and connector)
```proto
service MediaService {
  rpc IngestRemote(IngestRemoteRequest) returns (Media);     // connector
  rpc CreateUpload(CreateUploadRequest) returns (Upload);    // api, phase 3
  rpc CompleteUpload(CompleteUploadRequest) returns (Media); // api, phase 3
  rpc GetMedia(GetMediaRequest) returns (GetMediaResponse);  // api (Desk), connector (outbound URL)
  rpc DeleteMedia(DeleteMediaRequest) returns (DeleteMediaResponse);
  rpc DeleteTenant(DeleteTenantRequest) returns (DeleteTenantResponse);
}
enum Kind { KIND_UNSPECIFIED = 0; KIND_AVATAR = 1; KIND_IMAGE = 2; KIND_VIDEO = 3; KIND_FILE = 4; }
enum Status { STATUS_UNSPECIFIED = 0; STATUS_PENDING = 1; STATUS_PROCESSING = 2; STATUS_READY = 3; STATUS_FAILED = 4; STATUS_DELETED = 5; }
message IngestRemoteRequest { string tenant_id = 1; Kind kind = 2; string idempotency_key = 3; string url = 4; string filename_hint = 5; }
message CreateUploadRequest { string tenant_id = 1; Kind kind = 2; string idempotency_key = 3; string filename = 4; string content_type = 5; int64 size_bytes = 6; }
message Upload { Media media = 1; string put_url = 2; map<string, string> put_headers = 3; google.protobuf.Timestamp expires_at = 4; }
message CompleteUploadRequest { string tenant_id = 1; string media_id = 2; }
message GetMediaRequest { string tenant_id = 1; repeated string media_ids = 2; repeated string variants = 3; int32 url_ttl_seconds = 4; }
message GetMediaResponse { repeated Media media = 1; }
message Media {
  string id = 1; Kind kind = 2; Status status = 3; string content_type = 4; int64 size_bytes = 5;
  int32 width = 6; int32 height = 7; int32 duration_ms = 8; string filename = 9; string error_code = 10;
  map<string, string> urls = 11;                 // variant name -> presigned GET (ready only)
  google.protobuf.Timestamp urls_expire_at = 12; google.protobuf.Timestamp expires_at = 13;
}
message DeleteMediaRequest { string tenant_id = 1; repeated string media_ids = 2; }
message DeleteMediaResponse { int32 deleted = 1; }
message DeleteTenantRequest { string tenant_id = 1; }
message DeleteTenantResponse { int32 deleted = 1; }
```
- Authentication: metadata `authorization: Bearer <MEDIA_INTERNAL_TOKEN>`, the same pattern as `AI_INTERNAL_TOKEN`.
- Errors use gRPC codes: `InvalidArgument`, `NotFound` (also for another tenant's id), `ResourceExhausted` (over a
  limit), `FailedPrecondition`.
- `GetMedia` allows at most 100 ids. `url_ttl_seconds` is clamped to 60–3600, default 600.

### 4.2 Kafka `hexta.ingress.received.v1`: `MessageReceived` (additive and backward compatible)
- `media`: `[{"media_id": "<uuid>", "kind": "image|video|file"}]`, at most 10 items. `Validate` allows text and media
  together, or media without text.
- `sender_avatar_media_id`: `"<uuid>"`, optional.
- Old events and old consumers are unaffected. A new event that has `media` also keeps `unsupported_media_kinds`
  for those kinds, so a consumer that has not been upgraded still renders the placeholder.

### 4.3 HTTP (API, Swagger)
- **Conversation detail and messages** (existing `GET` endpoints). The message DTO gains `attachments: [{media_id,
  kind, status, content_type, size_bytes, width, height, duration_ms, filename, thumb_url, url, poster_url,
  urls_expire_at}]`. The thread DTO gains `avatar_url`. Authorization is unchanged: whoever may read the
  conversation gets the URLs. If media is unavailable, the attachments come back with `status: "unavailable"` and
  no URLs; the endpoint does not fail.
- **Phase 3**, for the actor who may reply on the turn (existing send rules), and returning 413 when the size is over
  the kind's limit:
  - `POST /api/v1/tenants/{tenantID}/turns/{turnID}/attachments`
    - Request: `{filename, content_type, size_bytes, client_upload_id}`.
    - Response: `{media_id, put_url, put_headers, expires_at}`.
  - `POST /api/v1/tenants/{tenantID}/turns/{turnID}/attachments/{mediaID}/complete`
    - Response: the attachment DTO.
  - The send-message request gains `attachments: [media_id]`.

## 5. Security, performance, operations
- **Secrets.** R2 credentials exist only in media: `R2_ACCOUNT_ID`, `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`,
  `R2_BUCKET`. Other new values are `MEDIA_INTERNAL_TOKEN`, `MEDIA_DB_PASSWORD`, `MEDIA_URL_KEY` and
  `MEDIA_RETENTION_DAYS`, all in `prod/.env`. Use an R2 token limited to Object Read & Write on that one bucket.
- **SSRF (`IngestRemote`).**
  - `https` only.
  - Host allowlist: `*.fbcdn.net`, `*.fbsbx.com`, `lookaside.fbsbx.com`, `api.telegram.org`.
  - Redirects are followed only to allowlisted hosts.
  - Private and loopback IPs are rejected after DNS resolution.
  - 30s timeout, and the body is streamed with a cap at the kind's limit.
- **Never logged:** URLs, bot tokens, file names or names of customers.
- **Content.**
  - The type is decided by magic bytes, never by the extension or the declared type.
  - Images: at most 40 MP (blocks decompression bombs); decoded in pure Go (`image/jpeg`, `image/png`,
    `golang.org/x/image/webp`) and re-encoded as JPEG.
  - Videos: `ffprobe` and `ffmpeg -frames:v 1` run with a 30s timeout and CPU/memory limits, one at a time.
  - Files are served with `Content-Disposition: attachment` and `X-Content-Type-Options: nosniff`, set on the
    presigned GET response headers.
- **Capacity on the 4 GB VPS.** `mem_limit: 384m`. Worker concurrency: 2 image jobs and 1 video job. The image is
  Debian slim with `ffmpeg` (about 90 MB), justified by the poster-frame requirement.
- **Transactions.** No network I/O inside a DB transaction. A job is leased with a fence, processed outside the
  transaction, then finished with a fenced UPDATE. Retries back off exponentially for at most 6 attempts, then the
  object becomes `failed`.
- **Compose.**
  - New services `media` and `migrate-media`.
  - `init-db.sh` and `shared-infra/provision-hexta.sh` create the role and database.
  - `compose.prod.external-infra.yml` puts media on `hexta-data`.
  - CI builds and publishes the `media` image, and the release PR covers it.

## 6. Phases
1. **Media service core.**
   - proto, the media module, the `hexta_media` DB and migrations;
   - R2 client, `IngestRemote` and `GetMedia`, the worker (download, image variants, video poster);
   - the retention job;
   - compose, CI, provisioning and docs.
   - Tests use a fake S3 server (`gofakes3`, in tests only) and httptest remotes.
2. **Inbound media and avatars.**
   - connector ingest in the relay;
   - the event fields;
   - API attachments and thread avatar, and the API calling `GetMedia`;
   - Desk rendering: image thumbnail and lightbox, video poster and player, file link, avatar.
3. **Staff outbound media.** Presigned upload, complete, send through Facebook and Telegram.

## 7. Open decisions (PROPOSAL until the owner confirms)
- Retention: 180 days (configurable).
- Image originals are not kept; only the EXIF-free re-encode is.
- Avatars are refreshed at most once a day per contact.
- Presigned GET TTL: 10 minutes for the Desk, 1 hour for outbound sends.

## 8. Phase 1 implementation notes (2026-12-01)

IMPLEMENTED (not yet merged or deployed; VERIFIED only by the local checks listed in the delivery report):
- `proto/hexta/media/v1/service.proto` exactly as in section 4.1; Go bindings in `packages/shared/gen/go/media/v1`
  (package `mediav1`) so media, api and connector import one package.
- `services/media`: all six RPCs (including `CreateUpload`/`CompleteUpload`), bearer token, `GET /healthz`, the worker
  (leases with fence, backoff, 6 attempts; SSRF-hardened download; magic-byte typing; image variants; video poster;
  files as-is; sealed remote URLs), daily retention and garbage collection, and a purge loop for R2 keys.
- `migrations/schema/media.sql`, `migrations/media`, Atlas env `media`, `migrate.sh`, Makefile.
- Compose as the optional overlays `compose.prod.media.yml` and `compose.prod.media-external-infra.yml` (review
  2026-12-01: a host without media settings must still deploy), provisioning, CI image and tests, deploy runbook.

Deviations and refinements (PROPOSAL until the owner reviews them):
- Schema: the per-kind size limit is two CHECK constraints and the queue index predicate is
  `status = 'pending' OR status = 'processing'`; a `CASE`/`IN` form made `atlas migrate diff` report drift every
  time. Semantics are unchanged.
- An upload's staging key (`.../original.upload`) is recorded as its `original` variant row until processing replaces
  the rows, so the purge also removes uploads that were never completed. Not-yet-completed uploads wait with
  `available_at = 'infinity'`.
- `GetMedia` omits unknown ids and other tenants' ids instead of failing the batch; single-object calls
  (`CompleteUpload`) return `NotFound`.
- `X-Content-Type-Options: nosniff` cannot be set through an S3/R2 presigned GET (only `response-content-*`
  overrides exist). Files are served with `Content-Disposition: attachment` and the sniffed type instead.
- GIF images are accepted (first frame, standard library). Avatars get `full`, `thumb` and `small`. Posters are
  re-encoded to at most 1280 px.
- Lanes: images and avatars two at a time; videos and files one at a time (files share the large lane to bound the
  `/tmp` tmpfs, 160 MB).
- Deletion marks rows `deleted` (the fence is bumped so in-flight work loses its lease). A purge loop removes every
  key under the prefix of `deleted` and `failed` objects every 30 seconds and records `purged_at` (column added after
  review); storage errors are retried. Avatars never expire; deleting replaced avatars is phase 2 work in the API.
- Memory (review 2026-12-01): the image limit is 16 MP plus a 160 MB per-format decode estimate (the design's 40 MP
  could need over 500 MB), one decode or ffmpeg run at a time, ffmpeg `-max_pixels`, `mem_limit` 512m (design:
  384m). Leases are 10 minutes with a job deadline; downloads have a 30 s idle timeout within a 5-minute budget
  (design: 30 s total).
- `remote_sources` has no key-version column; the sealer uses version 1 and a key rotation fails pending jobs only.
- The runtime image is `alpine:3.21` + `ffmpeg` instead of Debian slim: about 200 MB unpacked (58 MB gzipped) locally, against about 730 MB for Debian.

## 9. Phase 2 implementation notes (2026-12-01)

IMPLEMENTED (local, not merged; session `epics/EPIC-008-integrations-deployment/sessions/2026-12-01_media-inbound.md`):
connector registration of attachments and avatars, the `MessageReceived` and `ConversationChanged` fields, API
attachments, thread avatar and read-time `GetMedia`, Desk rendering, and the media env in `compose.prod.media.yml`.

Refinements (PROPOSAL until the owner reviews them):
- The webhook body is not stored, so the connector keeps each attachment's remote reference sealed (AES-GCM, the
  credential key) in a private `connector_media` field of its outbox row; the relay strips it before Kafka.
- Only live inbound messages register attachments (the API stores no echo or history message).
- Kinds: audio is stored as `file`; Facebook stickers as `image`; Telegram stickers and files over 20 MB (Bot API
  `getFile` limit) are not stored and keep their placeholder. Captions stay dropped (text stays empty with media).
- `placeholder_meta.media_kinds` is kept for `media` messages too, so kinds that were not stored still render.
- A realtime push of a new media message carries its attachments as `pending` without URLs; the Desk re-reads.
- The conversation view keeps the current avatar when a snapshot has none (avatars are only replaced in phase 2).
- The replaced avatar is deleted by the ingress after commit (best effort); a failure leaves one unreferenced object.

## 10. Phase 3 implementation notes (2026-12-01)

IMPLEMENTED (local, not merged; session `epics/EPIC-008-integrations-deployment/sessions/2026-12-01_media-outbound.md`):
staff uploads (`POST …/turns/{id}/attachments`, `…/{mediaID}/complete`, `GET …/{mediaID}`), sends with
`attachments`, connector media sends to Facebook and Telegram, and the Desk composer.

Refinements (PROPOSAL until the owner reviews them):
- **One provider call per intent is kept.** A send with attachments becomes one media message (and one intent) per
  attachment, in order, then the text message. The first message carries `client_message_id` and is the response;
  the others use keys derived from it (`uuid.NewSHA1(client_message_id, "part:<i>")`). The turn version moves once.
  `SendRequested` gains `attachment {media_id, kind}` (then `text` is empty).
- **Upload ownership.** The API table `messaging_uploads` binds each upload to its uploader and turn; only that member
  can complete it, read it and send it on that turn. Kind follows the declared content type (jpeg/png/webp/gif image,
  `video/*` video, else file); the media service still types the bytes.
- **Readiness and channel limits are checked before the send transaction** (`GetMedia`): a processing, failed or
  deleted attachment is 409; on Telegram, videos and files over 20 MB (Bot API send-by-URL limit) are 409.
- **The connector resolves a 1-hour presigned URL at send time** (image `full`, video and file `original`); a media
  that is not ready fails the intent as `media_unavailable` without a provider call; provider URL rejections are
  `media_rejected`.
- Upload and send routes run in the messaging command process, so it gets the media env too.
- Browser uploads need the R2 bucket CORS rule for `PUT` from the app origin (README.deploy.md, "Media service").
