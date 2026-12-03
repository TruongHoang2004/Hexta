---
epic: EPIC-002
session: 2026-12-03_full-catalog-knowledge
status: in-review
completed: false
date: 2026-12-03
---

# Whole-catalog knowledge for small workspaces instead of vector search

## Scope

On 2026-12-03 the owner reviewed whether Hexta needs RAG and decided: "Tôi cần tối ưu, tạm thời chưa implement RAG vội". That means optimize cost and answer quality, and do not depend on vector search for now. Vector search stays in the code as the fallback for large workspaces.

## Evidence

- Production has 1 workspace, with 0 products, 0 knowledge documents and 0 scripts. AI is disabled, so no real catalog size could be measured.
- Retrieval embeds only the latest messages and returns the top 6 chunks. Questions that compare or list products ("dưới 300k có mẫu nào") need records that a top-k search can miss.
- Claude Sonnet 5.5 pricing is $2/MTok input and $0.10/MTok for cache reads; a 5-minute cache write costs 1.25x input. For a typical small shop (about 45k tokens of knowledge):
  - a whole catalog read from the cache costs about $0.0045 of input per answer;
  - an uncached write costs about $0.11 per answer;
  - a search context costs $0.004–0.012 per answer.

## Change (IMPLEMENTED)

- **Full catalog:** `KnowledgeService.catalog` and `KnowledgeStore.catalog` return all of a workspace's live chunks, ordered by source and chunk, when their estimate fits `AI_KNOWLEDGE_FULL_MAX_TOKENS` (default 120000, UTF-8 bytes; 0 turns the mode off). Otherwise they return None.
  - Scripts are filtered by active version, as in search.
  - Workspaces are isolated by `tenant_id`.
- **Graph:** `retrieve_knowledge` tries the catalog first and falls back to `retrieve`.
- **Prompt cache:** for a catalog, the Anthropic user message carries three blocks, in this order: `knowledge` (cache breakpoint), the session (cache breakpoint), then the question. Together with the system prompt this uses 3 of the 4 breakpoints.
  - The `ANSWER_INSTRUCTIONS` wording changed from "two objects" to "several objects".
- **Input budget:** the default `AI_MAX_INPUT_TOKENS` rises from 16000 to 200000 (the cap rises from 64000 to 600000) so that a full catalog fits.
- **Embeddings:** Gemini embeddings are optional for workspaces under the limit. Deploy docs and env examples are updated.

## Review fixes (adversarial review, 32 agents, 5 confirmed defects)

- **Size gate:** the gate measured only chunk text. A catalog under the limit could render 2–3x larger (ids, titles, attributes, JSON) and fail every answer with INPUT_BUDGET_EXCEEDED.
  - Fix: `catalog()` now measures the rendered JSON.
  - Fix: `answer_candidate` falls back to search when the catalog still exceeds the budget. This check runs before any paid call.
  - Fix (only when AI is real): startup logs an error when `AI_KNOWLEDGE_FULL_MAX_TOKENS` + 40000 > `AI_MAX_INPUT_TOKENS`.
- **Auto-send attribution:** the check compared the cited product against every catalog product, so most answers became review-only.
  - First fix, `in_question()`, scoped competitors to the question's title words. A second adversarial review (13 agents) confirmed it let wrong answers auto-send:
    - an answer offering an unasked, out-of-stock product (váy/đầm);
    - a colour variant on a vague follow-up;
    - a category question answered with one product;
    - a document-only citation answering a product question.
  - Replaced by `catalog_competitors()`. It keeps the products whose identity words (category and SKU included) appear in the question or the latest turns, plus every product the answer itself names, plus cited and non-product records. Tests now cover all four cases.
- **Third adversarial review (20 agents):** it confirmed 15 ways a wrong answer could still auto-send. Most also affected the search path, so they were not new to this PR. `attributed()` now holds an answer for review when it has:
  - a magnitude shorthand or a percentage ("80k", "12 triệu", "50%");
  - a stock number not written as "còn N" or "tồn kho N", including a stock count reused as a price;
  - negative availability or another item ("hết", "khác", "cũng", "không còn");
  - a question, including the latest customer turns, about another product;
  - an availability or size claim cited only to a document.

  `catalog_competitors()` now matches the answer against identity words, so category and SKU words count. `fold()` treats `ð` as `d` and drops apostrophes. Every case has a regression test.
- **Cache breakpoint on searched knowledge:** this paid for cache writes that were never read.
  - Fix: knowledge leads, as a cached block, only when the graph put a catalog first. Searched knowledge keeps the session-first layout.
- **Offline fake provider and demo:** they answered from the first catalog record.
  - Fix: simulated providers always search.
- **Bench knowledge stub:** it had no `catalog()`. Fix: added it.
- **Refuted:** "a whole catalog costs more than RAG".
- **Not changed:** OpenAI and Gemini also receive the catalog first, which helps their automatic prefix caching; no explicit breakpoints are set for them.

## Verification

- `uv run pytest -q` (offline), after all review fixes: 419 passed, 13 skipped.
- `./scripts/local.sh --profile test run --build --rm ai-tests` (isolated pgvector database), after all review fixes: 432 passed. This includes the new store test for catalog order, workspace isolation, script filtering, deleted sources, the size limit and the 0 setting.
- Live Claude calls: NOT_RUN. The cache hit rate is unmeasured until AI is enabled in production; check `cached_input_tokens` in the `AI provider call completed` log lines.

## Open

- The answer-quality eval (`knowledge/evaluate.py`) still measures the search path only.
