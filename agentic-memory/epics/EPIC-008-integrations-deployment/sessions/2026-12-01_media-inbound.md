---
epic: EPIC-008
session: 2026-12-01_media-inbound
status: in-progress
completed: false
date: 2026-12-01
---

# Media phase 2: inbound customer media and avatars

## Scope

Phase 2 of the [media service design](../../../designs/2026-12-01_media-service_design.md): the connector registers
inbound Facebook/Telegram attachments and customer avatars with the media service, the API stores attachments and the
thread avatar and resolves status and presigned URLs at read time, and the Desk renders them. Phase 3 (staff uploads)
is out of scope. Cross-domain: EPIC-004 (messaging Desk).

## Starting evidence

Branch `feat/media-inbound` from `origin/main` at `450380b` (PR #110, media phase 1, merged). Worked in the separate
worktree `../Hexta-media-inbound` because untracked `infrastructure/` files in the main checkout clash with `main`.

## Outcome and decisions

IMPLEMENTED and merged into `main` ([PR #111](https://github.com/TruongHoang2004/Hexta/pull/111), `50131c7`); release PR #112 merged (`sha-50131c7`), server apply not yet observed:
- **Event contract** (`packages/shared/events/messaging`): `MessageReceived` gains `media [{media_id, kind}]`
  (kinds image|video|file, at most one per `unsupported_media_kinds` entry, distinct UUIDs) and
  `sender_avatar_media_id`; `ConversationChanged` gains `avatar_media_id`. Additive; placeholders stay populated.
- **Connector**: plugins capture remote references aligned with the placeholder kinds; `InboundService` seals them
  (AES-GCM, credential key) into a private `connector_media` field of the outbox row; the relay opens them, resolves
  Telegram `getFile`, calls `IngestRemote` (idempotent keys), registers avatars once per contact per UTC day (Facebook
  `profile_pic` from the same Graph call as the name; Telegram `getUserProfilePhotos`) and always strips the private
  field before Kafka. Only live inbound messages register attachments. Bounds: 1.5 s per call, 4 s per event, breakers
  for media and Telegram. Optional env `MEDIA_GRPC_ADDR` + `MEDIA_INTERNAL_TOKEN`. Details: `services/connector/README.md`.
- **API**: migration `20261201101608_inbound_media_attachments` (table `messaging_message_attachments`,
  `content_type` value `media`, `avatar_media_id` on threads and the conversation view). Ingress stores attachments
  and the avatar, deletes the replaced avatar after commit (best effort). Reads call `GetMedia` once per page outside
  the read transaction (2 s timeout); a media failure yields `status: unavailable`, never a failed request. Message DTO
  gains `attachments`, thread DTO `avatar_url`; Swagger regenerated. Media messages are handed to staff like
  placeholders (the bot reads text only). Config `media.grpc_addr` / `media.internal_token`.
- **Web**: attachments (image thumbnail + lightbox, video, file download, pending/failed/expired notices), avatars
  in the list and customer panel, refresh with backoff while processing and before URL expiry.
- **Compose**: `compose.prod.media.yml` sets the media env on connector, api and ingress.

PROPOSAL (owner review): audio is stored as `file`; Telegram stickers are not stored; Facebook stickers as images;
captions stay dropped; the conversation view keeps the last avatar when a snapshot has none (avatars are never cleared).

## Verification and evidence

- `go test -race -count=1` for `services/api/...` (with `API_TEST_DATABASE_URL` on a disposable pgvector 0.8.1-pg17
  container, Atlas-migrated per test), `services/connector/...`, `packages/shared/...`, `services/media/...`: PASS.
  New DB test covers ingest → attachments/avatar → detail and list read with a fake media catalog.
- Connector repository DB tests (`CONNECTOR_TEST_DATABASE_URL`, disposable container): PASS (subagent run, before the
  live-inbound-only change, which touched no repository code).
- `go vet` for api, connector, shared, test: PASS. `gofmt`: clean. `make migrate-validate svc=api`: PASS.
- Swagger: `go run github.com/swaggo/swag/cmd/swag@v1.16.6 init …` (the go.mod version; the global swag v1.16.4 fails
  to parse Go 1.27's standard library, so `make swagger` fails on this machine).
- `pnpm --filter web lint` and `pnpm --filter web build`: PASS.
- `docker compose … compose.prod.media.yml config`: media env merged into api, ingress, connector.
- NOT_RUN: end-to-end with a running media service and R2; live Facebook/Telegram; browser acceptance of the Desk.

## Remaining work and handoff

Confirm the server applied `sha-50131c7`; then deploy with the media overlay and verify a live photo/video/file and avatar on both
channels. Known gaps: older message pages in the Desk do not refresh expired URLs (only the newest page is re-read);
the thread header shows no avatar; a connector rollback would publish the sealed `connector_media` ciphertext
(encrypted; consumers ignore it). Phase 3 (staff outbound media) not started.
