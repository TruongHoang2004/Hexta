---
epic: EPIC-009
session: 2026-12-06_bot-customization-design
status: in-progress
completed: false
date: 2026-12-06
---

# Tenant bot customization: design, P1–P5

## Scope

Research and propose how each tenant configures how its bots answer customers (persona, style, rules, tools), with
Hexta providing only context and tools. Related: [EPIC-002 AI runtime](../../EPIC-002-ai-runtime/README.md).

## Starting evidence

Design drafted from a stale checkout at `1eb8776`; P1 built from `origin/main` 52fac9b. Current levers: tenant-wide AI instructions (style-only, 2000 runes), scripts,
knowledge, products; `bots.settings` unused; Python prompts hard-coded in `providers/base.py`.

## Outcome and decisions

Design PROPOSAL: [tenant bot customization](../../designs/2026-12-06_tenant-bot-customization_design.md) — per-bot
versioned playbook (persona, rules, tools, knowledge scope), deterministic rules in Go, bounded tool-calling agent in
Python, non-configurable platform floor, playground and test cases. Open questions B1–B7 await the owner.
Nothing DECIDED or IMPLEMENTED.

Follow-up (same day): the owner asked to apply the design. P1 implemented on branch `claude/bot-playbook` (worktree
from `origin/main` 52fac9b); see design section 10. The design was corrected against `main` (live tools, bot kinds,
per-bot opt-ins already landed).

## Verification and evidence

- `go build ./...`, `go vet ./internal/...`, gofmt clean (services/api).
- Atlas: `make migrate-diff svc=api name=bot_playbooks`, `make migrate-validate svc=api` — pass.
- New tests: `TestPlaybookNormalize`, `TestPlaybookInstructions`, `TestPlaybookPresetsAreValid`,
  `TestBotPlaybookRulesWithoutDatabase`, `TestLargestPlaybookFitsTheAIConstraintBudget`,
  `TestAIRequestUsesTheBotPlaybook`, `TestPublishedPlaybookReachesTheBotsAIRun` (DB) — pass.
- Full `go test ./services/api/...` against a disposable pgvector/PG17 container: all packages pass except
  `TestKnowledgeSyncQueueAgainstPostgres` once in the full run; it passes 3/3 alone and does not touch playbook code
  (timing-sensitive, pre-existing).
- Swagger regenerated with swag v1.16.6 (additions only).
- `pnpm --filter web lint` and `pnpm --filter web build` — pass.
- NOT_RUN: browser acceptance of the editor, live AI provider run with a playbook, Python tests (no Python change).

## Remaining work and handoff

P1 needs review, merge and browser acceptance. Owner answered B1–B7 (design section 9): Jev stays first and also tags intent (buying / after-sales / information); paraphrase allowed but no internal IDs in customer messages; delegated `bot.configure`; per-bot knowledge by tags; no per-bot model; tests gate only auto-send. Next: P2 (rules in Go + Jev intent tag), then P3 playground.

## Follow-up: P2 (same day)

Owner asked to continue with P2. Implemented on `claude/bot-playbook` (design section 11): playbook rules and opening
hours, Jev customer intent stored on the turn and shown in the inbox, internal-ID guard in Python and Go.

Verification:
- Proto `Run.customer_intent = 29` regenerated for Go and Python with protoc 34.1 / pinned plugins.
- Python `uv run pytest`: 497 passed, 13 skipped (new `tests/test_customer_intent.py`, graph ID test).
- Atlas: migration regenerated as one unpublished file; `make migrate-validate svc=api` pass.
- Go: build, vet, gofmt clean; full `go test ./services/api/...` against a disposable PG17 container — all packages pass
  (new `playbook_rules_test.go`, `TestBotSendIntentLabelAndInternalIDs`).
- Swagger regenerated (5 new paths, no operation lost); web lint + build pass.
- NOT_RUN: browser acceptance, live Jev call with the intent question (paid), live AI provider.

Next: browser check, intent eval cases, then P3 (playground and test cases; B7 gates auto-send on tests).

## Follow-up: P3 (same day)

Implemented on `claude/bot-playbook` (design section 12): playground (AI preview, rate-limited), shop test cases and runner,
B7 gate on automatic AI answers and on publishing while they are on, web panels.

Verification:
- Go: build, vet, gofmt; full `go test ./services/api/... ./packages/shared/...` against a disposable PG17 container — all pass
  (new `bot_playground_service_test.go` incl. the gate flow, `preview_client_test.go`); migration regenerated as one unpublished
  file, `make migrate-validate svc=api` pass; Swagger regenerated (new paths only).
- Web: `pnpm --filter web lint` and `build` pass.
- NOT_RUN: browser acceptance; a real AI preview call (no live provider); Python tests were not re-run (no Python change in P3).

Next: browser check, then P4 (per-bot tool selection, tag-scoped knowledge, `bot.configure` permission, decision trace) or `/ship`.

## Follow-up: P4 (same day)

Implemented on `claude/bot-playbook` (design section 13): per-bot live tool selection (`disabled_tools`, proto field 13,
Go refusal in `BotToolService`), playbook hash and rule IDs in the bot send audit, delegated `bot.configure` (B4)
with `bot_configure_grants` and `/bot-permissions` endpoints, web tool switches and grant management.

Verification:
- Go: full `go test ./... -count=1` in `services/api` against a disposable PG17 container — pass; migration
  `20261206180004_bot_configure_grants` validated with Atlas; Swagger regenerated with `swag@v1.16.6` (only the three
  `/bot-permissions` paths added).
- Python: `uv run pytest -q` — 500 passed, 13 skipped (bindings regenerated for field 13).
- Web: `pnpm --filter web lint` and `build` pass.
- Known flake: `TestKnowledgeSyncQueueAgainstPostgres` occasionally fails in the full suite and passes alone (unrelated).
- NOT_RUN: browser acceptance of P1–P4; a real AI preview call; intent eval cases.

Next (after P4): P5 tag-scoped knowledge per bot (B5).

## Follow-up: P5 (same day)

Owner detailed B5 (2026-12-06): untagged knowledge is shared by every bot; tags come from product categories plus new
knowledge-document tags; `search_products` follows the bot's scope. Implemented on `claude/bot-playbook` (design
section 14): document tags + `/knowledge-tags`, playbook `knowledge_tags`, proto `KnowledgeDocument.tags` (7) and
`StartRunRequest.knowledge_tags` (14), AI store tags with scoped catalog/search, scoped product search, web fields.

Verification:
- Migrations generated with Atlas (`20261206180005_knowledge_document_tags`, `20261206040031_knowledge_source_tags`);
  `atlas migrate validate` pass for api and ai; AI migrations applied to a disposable pgvector database.
- Go: gofmt, `go vet ./...`, full `go test ./... -count=1` in `services/api` against a disposable PG17 container — pass
  (new: document tags and tag list against Postgres, scoped product search, playbook tag validation, sync tags,
  run/preview client mapping). Swagger regenerated with `swag@v1.16.6` (only `/knowledge-tags` and new fields).
- Python: `uv run pytest -q` with `AI_TEST_DATABASE_URL` on the disposable database — 516 passed, none skipped (new:
  pgvector scope test, tag decide test, graph scope test, run mapper).
- Web: `pnpm --filter web lint`, `tsc --noEmit` and `build` pass.
- NOT_RUN: browser acceptance of P1–P5; a real AI preview call; `make knowledge-resync all=1` on a real environment.

Next: browser check, intent eval cases, review/merge of PR #187; after deploy run `make knowledge-resync all=1`.

## Follow-up: browser acceptance of P1–P5 (same day)

Local `hexta-demo` stack built from `claude/bot-playbook` (offline fake AI), a throwaway `@example.test` owner, member
and local platform operator seeded through the API (credentials only in the git-ignored
`infrastructure/.env.local.p5-seed`).

Checked in the browser: playbook editor (style, examples, hours, rules, tools, knowledge tags), save draft, playground
(answer from knowledge, intent chip, review chip; a question outside the bot's tag scope hands off as
`knowledge_insufficient`), shop test add/run/fail/pass, publish (version 1), "Who can configure bots" grant, the granted
member editing and saving a draft without bot/inbox controls, knowledge document tags (form, chips, normalized spacing)
and the AI store receiving tag keys after `knowledge-resync -all-tenants`.

Fixed during the check:
- Playground always answered "AI unreachable": the demo `api` service had no `AI_CONSULT_URL`/`AI_INTERNAL_TOKEN`
  (compose), and the preview client sent `"constraints": null` for a playbook without style lines, which the AI service
  rejects (422). Lists are now never null (test added).
- Saving a shop test reloaded the page and lost the test: the test form was nested inside the editor form. The playground
  and test panels now sit outside it; the save button targets the form by id.
- Knowledge tags are sorted by the UI locale (Vietnamese order) instead of byte order.

Then fixed (owner request): test phrases compare numbers as values (thousands separators ignored, a unit written
against a number is its own word, so "500000" matches "500.000đ"); test failures are structured codes
(`route`, `intent`, `rule`, `missing_phrase`, `forbidden_phrase`, `rate_limited`, `run_error`) with expected/actual
values that the web words in Vietnamese or English; playground and test inputs carry explicit accessible names;
model-written VND amounts are grouped with dots ("500000đ" → "500.000đ", digits unchanged so the number grounding check
holds), and the offline fake quotes prices the same way. Verified in the browser after rebuilding api, ai and web; Go
full suite, Python (504 passed), web lint/typecheck pass. Production (Hexta-infra) must also give the API `AI_CONSULT_URL` and `AI_INTERNAL_TOKEN` for the
playground.
