# Plan: thesis evidence suite for the three research questions

Status: approved by the owner 2026-12-06; RQ3 slice in progress. Primary sessions:
[EPIC-002 2026-12-06 Jev comparison](../epics/EPIC-002-ai-runtime/sessions/2026-12-06_jev-compare.md).

## Goal

Evidence for thesis chapter 4 (`../hexta-thesis`) that also works as a live defense demo. Chapter 4 lists three
gaps: no load numbers on a real server (RQ2), no real-model run (RQ3), no manual UI acceptance (RQ1).

Owner decisions (2026-12-06): RQ1 is shown through the app UI only; RQ2 needs a bulk sender with a measuring UI,
run on the real server; RQ3 compares routing with and without Jev using real models.

## RQ3 — Jev vs no-Jev (first)

- `services/ai/hexta_ai/bench/jev_compare.py`: the routing fixture through `build_graph` twice with the same
  provider, scripts and shop knowledge: `router=JevRouter` (knowledge answers) and `router=None` (provider
  classifier; knowledge passed as domain facts so `generate` is possible). Reports routing/outcome accuracy,
  missed handoffs, over-handoffs, wrong automatic replies, paid model and Jev calls, tokens, estimated cost,
  latency and labelled PII per destination. JSON, per-case record (no message text) and a standalone HTML page.
- Fixture `evals/jev_routing_vi.json` gains multi-turn cases (long chat after a complaint, no diacritics,
  injection, PII in history).
- Live run needs `--live --confirm-paid-calls`, a real provider key and `TYPESAFE_API_KEY`.

## RQ2 — load lab on the test console

- Move loadgen's delivery verification (run marker, read-only `messaging_messages` polling, lost/dup/percentiles)
  into a shared package in `test/mockplatform`; bulk jobs use it through the existing read-only `MOCK_API_DB_URL`.
- Bulk job view gains stored/lost/duplicate/drain/latency percentiles and a per-second series;
  `GET /mock/bulk/{id}/report` as JSON/CSV.
- `ui.html` (plain HTML/JS): throughput and latency charts, lost/dup counters, report download, presets S1 burst,
  S2 noisy neighbour (two tenants at once), S3 Kafka outage (owner stops/starts Kafka), S4 send faults.
- Latency precision is the poll interval unless `messaging_ingress` holds a receive time; no schema change.
- Server runs through `scripts/test-console.sh` on test tenants with bot replies off; record machine shape.

## RQ1 — UI demo

- Extend the opt-in `TestSeedEvidenceTenant` (`test/e2e/localstack/seed_test.go`) to seed tenants A and B
  (members, priced / zero / unpriced variants, incomplete draft, two-mode workflow), usable against a server.
- `docs/demo/rq1-ui-demo.md`: steps, expected result and invariant (cross-tenant URL, logout revocation,
  invitation revoke, concurrent confirm 409, unpriced line blocked, workflow version isolation, return caps,
  concurrent claim 409). No member-removal endpoint exists; revocation is shown with logout and invitation revoke.

## Verification

`uv run pytest` (AI), `go test ./mockplatform/...` (test module), local `./scripts/local.sh --mock` load run,
server scenarios, seed test with `HEXTA_LOCAL_E2E=1`. Missing keys or server access are reported NOT_RUN.
