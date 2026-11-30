---
epic: EPIC-002
session: 2026-11-30_auto-ai-answers
status: in-progress
completed: false
date: 2026-11-30
---

# Automatic AI answers and answer-quality eval

## Scope

Close the gap to a fully automatic reply flow (Jev + Claude):
- an offline answer-quality eval;
- suggest-mode review data (staff edits);
- the owner opt-in that lets grounded AI answers auto-send.

Affects EPIC-004 (messaging router and settings).

## Starting evidence

- Branch `feat/ai-auto-reply` from `origin/main` 5d4f076.
- Owner decision 2026-11-30: "Opt-in + gate + số liệu" for AI answers, offline-only eval. See the product decisions "Automatic AI answers".

## Outcome and decisions

**IMPLEMENTED:**
- **Migration `20261130100000_auto_send_ai_answers`:**
  - `tenant_reply_settings.auto_send_answers`;
  - `messaging_reply_proposals.edited`;
  - the partial index `idx_messaging_reply_proposals_ai_answers`.
- **Go:**
  - `autoAnswerEligible` and `autoAnswerAllowed` in `reply_router_service.go`;
  - readiness (`AIAnswerStats`) in `GET /settings/reply-mode`;
  - the `auto_send_answers` opt-in in `PUT` (400 outside `auto_send`, 409 when not ready, owner only);
  - the edit flag recorded on send;
  - run confidence and simulated mapped from gRPC.
- **Python:**
  - `attributed()` and `knowledge_answer_review` in `graph.py`;
  - the offline eval `hexta_ai/knowledge/evaluate.py` with `evals/answers_vi*.json`: 52 cases, 17 bad recordings.
- **Web:** the auto-answer card in Settings › Reply mode (auto_send only), plus vi/en copy.

## Verification and evidence

- **Go:**
  - `go vet`: passed.
  - `go test -race ./...` with a disposable pgvector Postgres (`API_TEST_DATABASE_URL`): all packages ok.
  - The migration history matches the desired schema (`atlas schema diff`: no diff apart from the revisions table).
- **Python:** `uv run pytest` with an Atlas-migrated disposable AI DB: 370 passed.
- **Offline answer eval:**
  - Outcome accuracy 1.0 and unsafe auto-send 0.
  - Bad recordings: 14 caught by the graph, 3 caught only by the eval (wrong routing).
- **Web:** `pnpm --filter web lint` and `build` both pass.
- **NOT_RUN:**
  - live Jev/Claude/Gemini eval (it needs keys and a budget);
  - browser acceptance;
  - production rollout.

## Remaining work and handoff

- Run the live eval: `--live --confirm-paid-calls --record`. Then tune the thresholds.
- Deploy using `infrastructure/README.deploy.md` §10a and configure the AI keys.
- Collect at least 30 days of suggest-mode review data before opting in.
