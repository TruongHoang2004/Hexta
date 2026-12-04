---
epic: EPIC-008
session: 2026-12-04_mock-test-console
status: in-review
completed: false
date: 2026-12-04
---

# Mock platform test console (manual and bulk customer messages)

## Scope

The owner asked (2026-12-03) for a virtual platform with a UI to send and receive messages at volume in tests and
demos: pick a tenant, then send customer messages manually or in bulk. It extends the existing mock provider platform
(`test/mockplatform`, [channel e2e session](2026-11-22_channel-e2e-mock-platform.md)).

## Starting evidence

Built in the 2026-12-03 session (uncommitted, tried on the VPS through its API), then moved to branch
`claude/mock-test-console` from `origin/main` at `2c08a07`.

## Outcome and decisions

- `GET /mock/tenants`: the tenants and enabled connections the console can send to. With `MOCK_CONNECTOR_DB_URL` /
  `MOCK_API_DB_URL` (read-only sessions), it reads them from the connector and API databases. Without them, it lists
  the mock's own Pages and bots. A real Facebook Page enabled in the connector database may be messaged; its webhooks
  are signed with the shared app secret.
- `POST/GET /mock/bulk`, `POST /mock/bulk/{id}/cancel`: open-loop bulk sends (≤100000 messages, ≤500/s, ≤10000
  customers, 4 running jobs, 32 in flight), with live counters. Running jobs are never dropped from the 20-job
  history.
- UI (`ui.html`): Target (tenant → channel), Manual, Bulk (presets, custom question list), Bulk jobs, Faults.
- `scripts/test-console.sh up|down`: runs the console as a throwaway, hardened container on the server (loopback
  port and SSH tunnel; read-only DB sessions; test tenants only). `down` also removes the server copy of the binary
  and the app secret.
- `scripts/spam-messages.{py,sh}`: stdlib signed-webhook sender run inside the production Docker network
  (`--customer-offset` starts fresh conversations).

## Verification and evidence

- PASS: `go vet` and `go test -race -count=1 ./mockplatform/` in `test/` (bulk delivery and signatures, validation,
  cancel, running-job retention, tenants without a database).
- PASS: the local mock serves the UI (200) and `/mock/tenants`. The UI script passes `node --check`, and its
  endpoints match the server routes.
- Earlier evidence (2026-12-03, VPS): the console listed tenant "Test", and 1 manual + 20 bulk messages reached the DB.
- NOT_RUN: browser rendering of the UI in this session.

## Remaining work and handoff

Review and merge PR. Database-backed tenant listing has no automated test (needs connector and API databases).
