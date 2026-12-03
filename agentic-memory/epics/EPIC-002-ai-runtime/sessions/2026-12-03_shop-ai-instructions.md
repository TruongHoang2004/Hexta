---
epic: EPIC-002
session: 2026-12-03_shop-ai-instructions
status: in-review
completed: false
date: 2026-12-03
---

# Per-workspace AI instructions

## Scope

Owner, 2026-12-03: "Tôi nghĩ mỗi shop sẽ cần có một system prompt cho AI của riêng họ nữa đó". Each workspace owner can write free-text instructions for the AI that drafts replies: tone, how to address customers, greetings and closings, wording to prefer.

## Change (IMPLEMENTED)

- **API.** New table `tenant_ai_instructions` (Atlas migration `20261203033029`), holding at most 2000 characters and an optimistic version.
  - Endpoints: `GET/PUT /api/v1/tenants/{tenantID}/settings/ai-instructions`. Members read; only the owner writes. A version mismatch returns 409.
  - Saved text is trimmed. Control characters and `{}` are rejected.
  - Each change writes an audit entry with the new version and character count, not the text.
- **Reply router.** `ReplyRouterService.aiRequest` reads the instructions through `AIInstructionsSource` and sends them as `StartRunRequest.constraints`.
  - The text is split into chunks of at most 1000 runes, at most 20 chunks.
  - If the read fails, the job retries; a run never starts without the instructions.
- **AI service.**
  - The constraints become `shop_instructions` in the knowledge-answer context, placed first. For a catalog they share a cache block with the knowledge; otherwise they get a block of their own.
  - The routing classifier and the verbatim candidate generator no longer receive them.
  - `ANSWER_INSTRUCTIONS` describes `shop_instructions` as style-only guidance. It never adds or changes facts, never overrides the rules, and never stops a handoff or a clarifying question.
  - The automatic price template is unaffected.
- **Web.** A new "Hướng dẫn cho AI" card on the reply-mode settings screen.
  - Textarea with a counter, validation that mirrors the API, owner-only save and an optimistic version.
  - Loading, error and conflict states.
  - After the workflow review: state is reset when the user switches workspace.

## Verification

- **Go:** `go build`, `gofmt`, `go vet`.
- **Go with a database:** `go test -race ./services/api/...` against a throwaway Postgres, including the new tests:
  - concurrent first save;
  - stale version;
  - tenant isolation;
  - instructions reaching `StartRun` constraints;
  - the HTTP contract.
- **Web:** `eslint`, `tsc --noEmit`, and `node --test` for the rules module.
- **AI service:** `uv run pytest -q` passes. This includes the context order, cache blocks, the shop instructions never reaching the classifier, and no key when a shop has no instructions.
- **Live provider:** NOT_RUN.
