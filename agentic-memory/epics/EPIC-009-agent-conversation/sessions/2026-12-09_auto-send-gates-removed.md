# 2026-12-09 — Auto-send gates removed (rewrite on main)

Status: in review. Completed: false.

## What

Owner decision 2026-12-06 (see `agentic-memory/designs/system/01-product-decisions.md`, "Auto-send gates removed"): `auto_send` sends every real candidate. The first attempt (commit 5405456) predated per-bot opt-ins, playbooks and the internal-ID guard, so it was redone on `main`.

- `autoSendEligible` allows everything except handoffs, simulated candidates, `internal_id_in_text` and `playbook_review` (and a script marked requires_review). `autoAnswerEligible`, `autoWrittenEligible`, `autoAnswerAllowed` are gone.
- Reply settings and bot updates no longer require readiness or a passing playbook test to set the opt-ins. Creating a bot with an opt-in no longer fails (the value is ignored). The playbook publish test gate is unchanged.
- Web: the opt-in cards, the bot form opt-in section and the "AI auto-send" badge were removed; some i18n strings are now unused.
- Tests rewritten to the new behavior; the six tests that failed on the old attempt pass.

## Verification

`go vet ./...`, `go test -race -p 1 ./...` with a disposable Postgres (one load-sensitive knowledge-sync test failed once under load and passed 3/3 alone). Web `tsc` shows only the existing `LayoutProps` error. NOT_RUN: browser check of the web changes, Kafka and connector integration tests.

## Open

- Remove the dead opt-in fields, stats and `PlaybookTestsGate` in a later contract change; delete unused i18n strings.
- The publish gate for playbooks still keys off the opt-in flags.
