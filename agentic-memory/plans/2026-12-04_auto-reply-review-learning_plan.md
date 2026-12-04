# Plan: fully automatic AI replies and learning from staff review

State: approved by the owner 2026-12-04 ("cho AI tự gửi, review tự động thành mẫu"; filters and priority sorting on
both the inbox and the review example list: "Cả hai").

## Owner decisions (2026-12-04)

- D-AUTO: model-written AI answers (`knowledge_answer_review`, including answers built on live tools) may be sent by
  the bot itself when the tenant opts in. Replaces D2 for opted-in tenants. Every gate below must hold.
- D-LEARN: every AI answer staff review (sent unedited, edited then sent, discarded) automatically becomes a review
  example of that tenant, masked of customer personal data, and is given to the answer model as guidance.
- Inbox filters by type and a priority sort; the review example list filters by outcome and sorts by a per-example
  priority set by staff.

## 1. Auto-send of written answers (Go)

- `tenant_reply_settings.auto_send_written_answers` (default false): only in `auto_send` mode, cleared when leaving
  it, enabled only while the readiness bar holds (same bar as the price template).
- Gate `autoWrittenEligible`: route answer, source ai, not simulated, reason `knowledge_answer_review`, ≥1 citation,
  Jev routed with probability ≥ 0.8, confidence ≥ 0.85. Tenant check reuses `autoAnswerAllowed` (row lock, readiness,
  shared daily cap of 100).
- Python marks a written answer whose text had a contact masked as `knowledge_answer_masked`, never auto-sent.
- The readiness bar minimum (30 reviewed) becomes deployment-configurable (`REPLY_AUTO_ANSWER_MIN_REVIEWED`, 5–1000,
  default 30) so a demo deployment can lower it; the 85% unedited rate is unchanged.

## 2. Review examples (Go → AI knowledge)

- Table `reply_review_examples` (tenant, proposal unique, outcome sent|edited|discarded, question, ai_text,
  final_text, priority 0 low | 1 normal | 2 high, revision, created/updated, deleted_at). Written in the same
  transaction as the send/discard (non-stale, AI answer or clarify proposals only).
- Go masks before storing: the customer's display name, the thread's order numbers, phones and emails. The AI ingest
  masks phones, emails and addresses again for `review` sources.
- New knowledge source type `review` (Go sync jobs, AI `knowledge_sources` check). Priority is an attribute (no
  re-embedding on change). Deleting an example removes it from AI knowledge.
- HTTP: `GET /tenants/{id}/review-examples?outcome=&sort=priority|newest`, `PATCH .../{exampleId}` (priority),
  `DELETE .../{exampleId}`; tenant members read, owner changes (same as knowledge documents).

## 3. AI use of examples (Python)

- Catalog and search exclude `review` sources; a separate search returns up to 3 examples above the similarity floor,
  ranked by similarity plus a priority boost; low priority examples are used only when nothing else matches.
- The answer context gets `reviewed_examples` (question, staff reply or "discarded: ai reply"). Prompt: follow
  their tone and decisions; never cite them; facts and numbers only from cited knowledge/tool records. Examples are
  not citable, so the number-grounding check never accepts a number that only an example holds.

## 4. Web

- Reply mode screen: toggle "AI tự gửi câu trả lời tự viết" with readiness text.
- Inbox: filters add `review` (chờ duyệt) and `handoff` (chuyển nhân viên); sort `newest` | `priority` (review
  waiting → handed off → mine → bot → others; newest first within a rank; keyset cursor `rank_threadId`).
- Knowledge: "Mẫu từ review" list with outcome filter, priority sort, priority select and delete.

## Verification

Go unit + DB tests (gates, masking, example lifecycle, sync, filters/sort), Python tests (ingest masking, example
retrieval, prompt context, non-citable), web typecheck/lint, then production demo on tenant Test.
