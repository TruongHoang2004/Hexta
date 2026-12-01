---
epic: EPIC-008
session: 2026-12-02_media-local-e2e
status: in-review
completed: false
date: 2026-12-02
---

# Media end to end on the local stack (overnight run, task T1+T2)

## Scope

Prove media phases 2 and 3 end to end without real Facebook or Telegram accounts. The run covers three flows:

- customer images, videos, files and avatars arrive in the Desk;
- staff uploads reach both providers;
- provider refusals surface as `media_rejected`.

Plan: [overnight plan](../../../plans/2026-12-02_overnight-media-ai-autoreply_plan.md).

## Starting evidence

- Branch `feat/local-media-stack`, cut from `main` at `f328716` (phase 3 merged at `cde92bb`).
- The local stack had no media service.
- The mock spoke text only.
- The media fetcher allowed only provider CDN hosts over https.

## Outcome and decisions

- **Production bug fixed.**
  - `infrastructure/prod/api.yaml` and `local/api.yaml` are mounted over `config.yaml` but had no `media` section. The API (read) and `messaging-command` therefore ran with an unconfigured media client: attachments resolved as `unavailable` and staff uploads returned 503.
  - Ingress reads the environment directly and was unaffected.
  - The fix adds the section. `TestDeployedConfigsKeepEveryEnvironmentSetting` now guards every environment-backed key.
  - This is a plausible cause of the "phase 2 not visible in production" observation, separate from the open deploy-agent question.
- **Connector fix.** Graph errors 100/2018047 and 100/2018294 on attachment sends are now `media_rejected` instead of a generic transport error.
- **Media service, local and test only.**
  - `MEDIA_FETCH_LOCAL_HOSTS` and `MEDIA_FETCH_CA_FILE` let a stack download from the provider mock: http, any port, private address, trusted self-signed certificate.
  - Both are refused unless `MEDIA_ENV` is `local` or `test`. Production policy is unchanged.
- **Mock provider** (`test/mockplatform`):
  - Telegram: `getFile`, file downloads, `getUserProfilePhotos`, and `sendPhoto`/`sendVideo`/`sendDocument`.
  - Facebook: Graph PSID profile and Graph attachments.
  - Fixture JPEG, MP4 and PDF files; https listener with a persisted self-signed certificate.
  - Graph `me/accounts` honours `limit` (at most 100), as Meta does.
  - Every outbound media URL is downloaded, and the mock records kind, host, bytes and SHA-256, never the presigned URL.
  - New fault `media_rejected`.
- **Local stack.**
  - `./scripts/local.sh --media` adds `compose.media.local.yml`: the media service on a Versity S3 gateway at `http://s3.localhost:59000`.
  - MinIO images are no longer published on Docker Hub or Quay.
  - Browsers resolve `*.localhost` to loopback; containers resolve it through a network alias.
- **E2E suite.** `test/e2e/localstack` is gated by `HEXTA_LOCAL_E2E=1`.
- **Bot replies.** The suite also checks the reply router end to end with the offline AI (fake provider, keyword router, hashing embeddings):
  - in `auto_send` mode, a script answer is delivered by itself and recorded as sent by `system:bot`;
  - a knowledge question becomes a cited draft (`route=answer`, `source=ai`) that is never sent before review, then reaches the provider once staff send it;
  - "gặp nhân viên" hands the turn to staff with `customer_requested_staff`;
  - opting in to automatic AI answers returns 409 until the review bar is met.
  - Automatic sending of model-written answers (implemented on `main`, owner decision 2026-11-30) needs a real Jev route and live answer confidence. The offline AI marks every result simulated, so that path is covered by the Go DB tests only. Its local end-to-end run is NOT_RUN.

## Verification and evidence

| Check | Result |
|---|---|
| `HEXTA_LOCAL_E2E=1 go test ./e2e/localstack -v -count=1` (from `test/`) on a fresh `--media` stack | PASS, twice in a row (inbound for Telegram and Facebook; staff uploads for Telegram and Facebook; upload limits; provider `media_rejected` for Telegram and Facebook) |
| Bot replies (`TestBotRepliesThroughTheReplyRouter`) | PASS three times in a row after waiting for the knowledge sync |
| `go test ./...` in `services/media` and `services/connector` | PASS |
| `test/mockplatform` | PASS |
| `services/api/config` | PASS |
| gofmt | clean |

Details of the e2e checks:

- Video and PDF bytes delivered to the provider match the upload by SHA-256.
- Images are re-encoded (the `full` variant), so only their type and size are checked.

## Remaining work and handoff

- Real Facebook and Telegram delivery is NOT_RUN: no accounts were used.
- Production verification after deploy is pending. The fixed `prod/api.yaml` ships with the next release.
- Observability gaps seen, not fixed:
  - The connector logs nothing when the media breaker opens.
  - The API swallows media read errors without a log line.
