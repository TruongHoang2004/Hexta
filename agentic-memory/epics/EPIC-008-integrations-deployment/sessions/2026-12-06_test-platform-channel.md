---
epic: EPIC-008
session: 2026-12-06_test-platform-channel
status: in-review
completed: false
date: 2026-12-06
---

# "Test platform" channel: connect the local mock platform to production by URL

## Scope

The owner wants to send customer messages in bulk from the local mock console into production (`app.hexta.org`) and
see bot/staff replies come back, for the spike test after the k3s cut-over. Owner decision 2026-12-06: a dedicated
URL-connect channel type instead of switching the global `TELEGRAM_API_URL` during test windows, so real
Telegram/Facebook channels stay untouched. The spike test itself (replicas, metrics, run) stays with the deployment
session. Cross-service: connector, shared events, API, web, connector schema, mock platform.

## Starting evidence

Branch `claude/testplatform-channel` from `origin/main` at `402b77c`. Mock console from #165; channel type registry
from #174. Production ingress (Hexta-infra `charts/shared/templates/ingress.yaml`) routes only `/webhooks/facebook`
and `/webhooks/telegram/` to the connector; the API ConfigMap lists config keys explicitly.

## Outcome and decisions

- New platform/type `testplatform` ("Test platform"), behind `TEST_PLATFORM_ENABLED` (default off) on both the API and
  the connector; `TEST_PLATFORM_ALLOW_LOOPBACK` (connector, local development only). Shared `events.Platforms` and the
  connector `connections.platform` CHECK (migration `20261206043550_test_platform_channel`) accept it.
- Connector plugin `internal/plugin/testplatform`: Telegram Bot API wire format against the connection's own URL. The
  connector generates the bot ID and token (`POST /internal/testplatform/verify`, staged sealed in
  `connector.oauth_sessions`, app `testplatform`), so the owner enters only the URL. URL and token are sealed together
  as the connection credential. Webhooks at `/webhooks/testplatform/{connectionId}` with the secret header; parsed
  with the Telegram parser; attachments stay placeholders. `upsertBot` is now shared by Telegram and the test platform
  (callback path `/webhooks/<platform>/<id>`); Telegram behaviour is unchanged.
- SSRF guard: https on port 443 only (loopback http only with the dev flag); host resolved before verification and the
  dialed address checked on every connection (private, loopback, link-local/metadata, CGNAT, multicast, reserved,
  documentation, NAT64/6to4/Teredo, IPv4-mapped); no proxy, no redirects, timeouts, 16 KiB headers, 1 MiB body. No
  URL, token, secret or message text in logs, errors or responses.
- API: registry entry (`Connect: "url"`, `TestOnly`), `POST /tenants/{id}/channels/testplatform/connections`
  `{base_url}`, `rotate_token` with `base_url` moves a connection to a new URL (same bot); listed/connectable only when
  enabled (404 otherwise); pause/disconnect always possible. `channels.test_platform_enabled` defaults from
  `TEST_PLATFORM_ENABLED` so the cluster ConfigMap needs no new key.
- Web: Test platform connect form and Change URL form, filters and inbox source/icon/copy (vi/en).
- Mock: `MOCK_STATE_FILE` keeps bots/webhooks across restarts (0600; update IDs seeded from the clock so a restart
  never reuses a message ID); `MOCK_TUNNEL_BOT_API_ONLY` serves only the Bot API to tunnelled requests, caps their bots and fetches their attachment URLs only from public addresses. Runbook in
  `test/README.md`.

## Verification and evidence

- PASS (local, disposable Postgres 17 migrated with Atlas): `go test -race -p 1 ./services/connector/...` including
  the new DB lifecycle `TestTestPlatformConnectionLifecycle` and the existing `TestTelegramConnectionLifecycle`.
- PASS: `go test -count=1 ./services/api/... ./packages/shared/...` against a disposable database; `go vet` for
  api/media/shared/connector; `gofmt`; `go test ./mockplatform/` in `test/`; `pnpm --filter web lint` and
  `pnpm --filter web build`; Swagger regenerated with swag v1.16.6 (go.mod version).
- PASS (local end to end, real binaries): connector (http role, flag on, loopback allowed) + mock with state file:
  verify → PUT connect (`setWebhook` on the mock) → bulk 300 messages at 150/s → 300 pending `testplatform` events;
  mock restart → webhook restored, next message accepted; replies through the test platform client recorded by the
  mock; metadata/private/http URLs refused (422); tunnelled console request 404; disconnect removed the webhook; logs
  held no tokens, secrets, URLs or text.
- NOT_RUN: browser walkthrough of the web forms; live Cloudflare quick tunnel; production enablement. CI runs no
  connector or mock tests (pre-commit hook only).

## Remaining work and handoff

Enable in the cluster (deployment session, Hexta-infra): `TEST_PLATFORM_ENABLED=true` on api and connector, plus an
ingress path `/webhooks/testplatform/` (Prefix) to the connector in `hexta-webhooks`. Then follow the runbook. Disable
the flag after the spike test.
