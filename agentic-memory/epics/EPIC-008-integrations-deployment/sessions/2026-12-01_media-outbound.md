---
epic: EPIC-008
session: 2026-12-01_media-outbound
status: in-progress
completed: false
date: 2026-12-01
---

# Media phase 3: staff send images, videos and files

## Scope

Phase 3 of the [media service design](../../../designs/2026-12-01_media-service_design.md): the assigned sale uploads
files from the Desk composer and sends them to Facebook and Telegram customers. Cross-domain: EPIC-004 (Desk).

## Starting evidence

Branch `feat/media-outbound` from `origin/main` at `77f8ea8` (phase 2 PR #111 and release PR #112 merged), worktree
`../Hexta-media-inbound`. Production check at the time: `app.hexta.org` was healthy but its Swagger had no phase 2
schema about 25 minutes after #112 merged, so the `sha-50131c7` deploy had not been applied (cause not visible from
outside; server logs needed).

## Outcome and decisions

IMPLEMENTED (local, not committed or merged); refinements are listed in design section 10 (PROPOSAL):
- `SendRequested` gains `attachment {media_id, kind}` (text then empty); `SendCompleted` categories
  `media_unavailable`, `media_rejected`.
- API: migration `staff_media_uploads` (`messaging_uploads`), `POST …/turns/{id}/attachments`,
  `POST …/attachments/{mediaID}/complete` (command process), `GET …/attachments/{mediaID}` (read API), send with
  `attachments` split into one message + intent per attachment then the text; readiness and Telegram 20 MB checks
  before the send transaction; media env added for `messaging-command` in `compose.prod.media.yml`.
- Connector: `plugin.MediaSender` (Facebook attachment by URL, Telegram sendPhoto/sendVideo/sendDocument), URL resolved
  through `GetMedia` (1 h TTL) before the attempt is claimed; transient media errors redeliver within 1 minute of the
  intent, then fail `media_unavailable/media_transport`.
- Web: composer attach button, drag-and-drop and paste, upload chips with progress, polling until ready, send gated
  on readiness, idempotent retry; localized `media_unavailable` / `media_rejected` reasons.

## Verification and evidence

- API `go test -race -count=1 ./...` with `API_TEST_DATABASE_URL` (disposable pgvector 0.8.1-pg17, Atlas per test):
  PASS, including `TestStaffUploadsAndSendsAttachments` (ownership, 403/404/409/413, one intent per part, replay).
- Connector `go test -race -count=1 ./...`: PASS; DB tests with `CONNECTOR_TEST_DATABASE_URL` (disposable
  `connector_fixture`) PASS per the subagent run, including `TestOutboundMediaAttempt`.
- Shared events tests, `go vet`, `gofmt`, `make migrate-validate svc=api`: PASS. Swagger regenerated (swag v1.16.6).
- `pnpm --filter web lint` and `pnpm --filter web build`: PASS.
- NOT_RUN: real uploads to R2 (needs bucket CORS for `PUT` from the app origin), live Facebook/Telegram sends,
  browser acceptance.

## Remaining work and handoff

Commit, PR, merge and release; set R2 CORS before enabling uploads. Facebook media fetch-failure subcodes still use the
text classification (follow-up once verified live). Find out why release `sha-50131c7` was not applied on the server.
