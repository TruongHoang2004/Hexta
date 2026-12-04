---
epic: EPIC-002
session: 2026-12-04_auto-reply-review-learning
status: in-review
completed: false
date: 2026-12-04
---

# Fully automatic AI replies and learning from staff review

## Scope

Owner requests (2026-12-04): demo fully automatic replies ("cho AI tự gửi"), have every staff review update the bot's
context ("review tự động thành mẫu"), and add filters by type with priority sorting to both the inbox and the review
example list ("Cả hai"). [Plan](../../../plans/2026-12-04_auto-reply-review-learning_plan.md). Touches EPIC-009 (bot
decisions) and the web desk.

## Starting evidence

Branch `claude/auto-reply-demo` from `origin/main` at `2c08a07` (live tools released as `sha-549370a`). Production
tenant "Test" had 2 staff-reviewed AI answers (1 unedited), so the 30-answer readiness bar blocked any AI auto-send.

## Outcome and decisions

IMPLEMENTED on the branch (not merged):

- Owner decision D-AUTO (replaces D2 for opted-in tenants): `tenant_reply_settings.auto_send_written_answers`. In
  auto_send mode, once the readiness bar holds, the bot sends model-written answers (`knowledge_answer_review`,
  including tool-based ones) with ≥1 citation, Jev routing ≥ 0.8 and confidence ≥ 0.85, sharing the daily cap of
  100. A written answer in which the AI masked a contact gets `knowledge_answer_masked` and always waits for staff.
  Leaving auto_send clears both opt-ins. Audit `messaging.auto_send_written_answers_changed`.
- The readiness bar minimum is deployment-configurable: `messaging.auto_answer_min_reviewed` /
  `REPLY_AUTO_ANSWER_MIN_REVIEWED` (5–1000, default 30; invalid values fail startup). The 85% unedited rate is fixed.
- Owner decision D-LEARN: staff send (unedited/edited) or non-stale discard of an AI answer or clarifying question
  writes a `reply_review_examples` row in the same transaction and enqueues a `review` knowledge sync. Go masks the
  customer's display name and given name, the thread's order numbers, phones and emails; the AI ingest masks phones,
  emails and addresses again. Script proposals and stale discards are not examples.
- AI: `review` is a new knowledge source type (excluded from catalog and knowledge search). Up to 3 examples per
  answer, ranked by similarity plus a priority boost (high +0.1, low −0.1), appear in the answer context as
  `reviewed_examples`; the prompt treats them as style and decision guidance only. They are not citable, so the
  number-grounding check never accepts a number only an example holds. Example retrieval failure never blocks an
  answer.
- HTTP: `GET /tenants/{id}/review-examples?outcome=&sort=newest|priority`, `PATCH .../{id}` (priority 0–2,
  expected_revision), `DELETE .../{id}?expected_revision=` (tombstone, synced as removal); members read, owner
  changes.
- Inbox: filters `review` (bot answer waiting for review) and `handoff` (handed to staff, unassigned); `sort=priority`
  ranks review → handoff → mine → bot → other open → closed, newest first within a rank, keyset cursor `rank_thread`.
  The desk defaults to priority order.
- Web: reply mode screen shows two opt-in cards (written answers, price template); Knowledge screen gains "Mẫu từ
  review" with outcome filter, priority/newest sort, priority select and delete.
- Known risk, shown in the confirm dialog: the offline bad-recordings eval has written answers that pass every gate
  yet are wrong (another product's price that is in the data, a guess instead of a clarifying question, an answer
  that should have been handed off). With the written opt-in these may reach customers; the readiness bar, the
  confidence gate and the daily cap are the mitigation.

## Verification and evidence

- PASS: `go vet ./...`; `go test -race -count=1` for `internal/core/...`, `internal/present/...`,
  `internal/bootstrap/...`, `config`. New unit tests: written-answer gate, masking, review knowledge source, rank
  cursor.
- NOT_RUN locally (no isolated database: the local disposable Postgres was not permitted in this session): new DB
  tests `TestWrittenAnswersAutoSendOnlyForOptedInReadyTenant`, `TestStaffReviewsBecomeMaskedExamples`,
  `TestConversationFiltersAndPrioritySort`; CI runs them.
- PASS: `atlas migrate diff` generated `migrations/api/20261204065049_review_examples_and_written_answers.sql` and
  `migrations/ai/20261204065051_knowledge_review_sources.sql` (Docker dev databases).
- PASS (offline): `uv run pytest` 486 passed, 13 skipped; new `tests/test_review_examples.py`. Eval recordings
  updated: injected contacts now carry `knowledge_answer_masked`.
- PASS: web `eslint`; `tsc --noEmit` has one pre-existing error (`LayoutProps`, a Next-generated type not generated in
  the worktree). Swagger regenerated with swag v1.16.6.
- NOT_RUN: browser check of the new UI, production demo.

## Remaining work and handoff

Merge, release, then on production set `REPLY_AUTO_ANSWER_MIN_REVIEWED` low for the demo, review AI answers on tenant
Test until ready (≥ 85% unedited), switch Test to auto_send with the written opt-in, and send test-console messages.
