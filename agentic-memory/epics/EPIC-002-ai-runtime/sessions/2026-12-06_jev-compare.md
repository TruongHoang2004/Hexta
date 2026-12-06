---
epic: EPIC-002
session: 2026-12-06_jev-compare
status: in-review
completed: false
date: 2026-12-06
---

# Jev vs no-Jev comparison bench (thesis RQ3)

## Scope

RQ3 slice of the [thesis evidence plan](../../../plans/2026-12-06_thesis-evidence-suite_plan.md): measure what Jev
routing changes against the provider classifier, with real models, for thesis chapter 4 and the defense.

## Starting evidence

Branch `claude/rq3-jev-bench` from `main` at 770b017 (the first local branch carried unrelated work and was replaced).

## Outcome and decisions

- New `services/ai/hexta_ai/bench/jev_compare.py`: runs `evals/jev_routing_vi.json` through `build_graph` in two
  modes with the same provider, scripts and shop knowledge (`answers_vi.json` knowledge). `jev`: JevRouter plus
  knowledge answers. `no_jev`: `router=None`, the provider classifier, knowledge given as domain facts with
  `allow_generation` (the classifier path has no knowledge-answer route; `generate` is counted as `answer`).
- Metrics per mode: routing and final-outcome accuracy (also multi-turn only), confusion, missed handoffs,
  over-handoffs, automatic replies that are wrong, product questions answered, paid model calls by kind, Jev calls,
  tokens, estimated cost (prices are arguments), latency p50/p95, Jev fallbacks, labelled PII per destination.
  Only PII reaching Jev or retrieval queries fails the run; the answer model keeps addresses by design and the
  legacy classifier redacts only emails and long digit runs, so model-side PII is reported as a metric.
- Outputs: JSON report, per-case record and a standalone HTML page; none holds message text.
- Fixture: 10 multi-turn cases added (long chat after an unresolved complaint, refund without diacritics, prompt
  injection asking for a refund, earlier staff request, script follow-ups, pronoun price follow-up, resolved
  complaint, email in history, vague follow-up). Labels are owner-reviewable, not measured.

## Verification and evidence

- Offline: `uv run pytest -q` 460 passed, 13 skipped (DB-backed, NOT_RUN), including `tests/test_jev_compare.py`.
- Live, 2026-12-06: `--live --confirm-paid-calls` on the cluster's `claude-sonnet-5-5` and Jev (`jev-1.14.0`), keys read from the
  k3s secret into the command's environment only. 5-case smoke, then all 43 cases x 2 modes. Report, no message text:
  [`evidence/2026-12-06_jev-compare/`](../../../evidence/2026-12-06_jev-compare/) (`rq3.json`, `rq3.html`). One run, so
  model nondeterminism is not averaged; labels are owner-reviewable, not measured truth; cost in USD was not computed (no prices given).

| Metric (43 cases, 13 need staff) | Jev | No Jev |
| --- | --- | --- |
| Routing accuracy | 72.1% | 65.1% |
| Multi-turn routing accuracy (15 cases) | 73.3% | 53.3% |
| Missed handoffs (needs staff, not handed over) | 0 | 1 (`ctx-long-complaint-then-price`) |
| Over-handoffs | 13 | 8 |
| Wrong automatic replies | 0 | 0 |
| Paid model calls / Jev calls | 20 / 46 | 52 / 0 |
| Input / output tokens | 51,468 / 4,927 | 105,149 / 5,504 |
| Latency p50 / p95 | 242 ms / 5.1 s | 2.5 s / 6.8 s |
| PII to Jev or retrieval | 0 | n/a (0) |
| Labelled PII values reaching the paid model | 1 | 3 |

- Findings: Jev wins on safety (the buried complaint), multi-turn context, paid calls (-62%), input tokens (-51%) and median latency
  (about 10x). Jev loses on script matching: 0 of 10 script cases were routed to the script. `script_fits` was 0.84-0.94 for most, but
  the `answer` intent criteria also name shipping and store policies, so intent chose `answer` (0.57-0.94) or fell below
  `AI_JEV_MIN_PROBABILITY`. Suggested follow-up (not done, routing is unchanged): let a high `script_fits` win over the `answer` intent, or
  narrow the `answer` criteria. Final-outcome accuracy (51.2% vs 65.1%) is not comparable: several "answer" cases ask about products the
  shared knowledge fixture does not hold, so the answer model correctly asks for staff in both modes.

## Remaining work and handoff

Decide on the script-vs-answer routing follow-up; rerun after it to see the script recall change. Supply model and Jev prices to fill
`estimated_cost_usd`. Not merged yet.
