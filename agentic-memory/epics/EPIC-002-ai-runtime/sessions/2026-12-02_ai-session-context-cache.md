---
epic: EPIC-002
session: 2026-12-02_ai-session-context-cache
status: in-review
completed: false
date: 2026-12-02
---

# Whole-session AI context, context caches and worker throughput (overnight task T3b)

## Scope

The owner asked on 2026-12-02 for two things:
- the AI should use the whole conversation session instead of the last few messages;
- that context should be cached, so that the AI path reaches the throughput goals of the split services.

Design: [AI session context and context cache](../../../designs/2026-12-02_ai-session-context-cache_design.md).

## Starting evidence

- **Branch:** `feat/ai-session-context`, cut from `main` at `f328716`.
- **What each component saw before this change:**
  - The Jev router received 2 history messages plus the current one.
  - Go sent at most 20 turn messages.
  - The whole context had to fit 16000 UTF-8 bytes.
- **Gaps:**
  - Retrieval embedded only the current message.
  - The AI path had no cache.
  - There was one durable worker, and Go polled every 2 s.

## Outcome and decisions

**Go (`reply_router_service.go`)**
- `sessionHistory` sends the whole turn: at most 400 messages and 200000 characters, keeping the newest messages when a session does not fit.
- Each item carries its message id.
- Outbound sends that failed are left out, because the customer never saw them.
- AI runs are polled after 0.25, 0.5 and 1 s, then every 2 s. Total polling stays at about 80 s, longer than the 65 s execution budget.

**Proto (additive):** `ConversationMessage.id = 3`. Go and Python bindings were regenerated with the pinned tools.

**Python**
- `hexta_ai/context.py` builds the session context in two parts:
  - **Recent window:** up to 12 messages and 6000 characters, sent verbatim.
  - **Rolling summary:** every older message, at most 1500 characters.
- **L1 cache:** `ai_runtime.session_summaries`, new Atlas migration `20261201190833`.
  - **Key:** tenant and session. The cached prefix must match a SHA-256 digest before it is reused.
  - **Updates:** incremental fold. When two runs race, the row covering more messages wins.
  - **Failures:** a store or summarizer failure degrades to the recent window and never fails the run.
- **Summarizer:**
  - Real providers make one structured call with stable `SUMMARY_INSTRUCTIONS`.
  - The fake and disabled providers use a deterministic extractive digest.
  - PII is redacted before summarizing.
- **Graph:** the classifier, Jev and the answer prompt all receive the summary plus the recent window, and the byte budget check applies to that bounded context. Jev's default history is now 6 messages, its validated maximum.
- **History-aware retrieval:** `AI_RAG_HISTORY_MESSAGES` (default 2). The plain query and the history query are both searched and merged per chunk, keeping the higher similarity.
- **L2 embedding cache:** `CachedEmbeddings`, an LRU with TTL keyed by model and SHA-256 of the text. It wraps the runtime embeddings.
- **L3 prompt cache:** the answer payload is ordered summary → conversation → knowledge → message.
  - Anthropic gets a second `cache_control` breakpoint on the session block.
  - `Usage.cached_input_tokens` is read from provider usage and logged as a count only.
- **Throughput:**
  - `AI_WORKER_CONCURRENCY` (default 4) claim loops per process, safe under `SKIP LOCKED`; the pool grows with it.
  - The gRPC receive limit is now 8 MiB.

## Verification and evidence

| Check | Result |
|---|---|
| Go `-race` service and AI client tests, with a disposable pgvector database (`API_TEST_DATABASE_URL`) | PASS |
| New Go tests: whole session, skipping undelivered sends, character budget, poll schedule | PASS |
| `pytest` in `services/ai` with an Atlas-migrated test database (`AI_TEST_DATABASE_URL`), including the new session context and provider tests | 399+ PASS, none skipped |
| Offline benchmark (`python -m hexta_ai.bench.context`) | Results in [ai-context-bench.json](../../../evidence/2026-12-02_overnight/ai-context-bench.json) |

The benchmark uses the fake provider with simulated latency and real PostgreSQL:

- **Prompt size:** stays at about 3.4 KB from 40 to 320 messages. The full history grows to 34.6 KB and exceeds the 16 KB budget from about 160 messages.
- **L1 cache:** for a 200-message session, the summarizer folds 188 messages instead of 17,766.
- **L2 cache:** a 90% hit rate on a Zipf question stream.
- **Workers:** 120 runs at 1, 4, 8 and 16 workers. Every run succeeded at each level.

| Workers | Runs/s | p95 latency |
|---|---|---|
| 1 | 1.44 | 39.4 s |
| 4 | 5.65 | 10.3 s |
| 8 | 10.38 | 5.4 s |
| 16 | 19.85 | 2.85 s |

Summary: [ai-context-bench.md](../../../evidence/2026-12-02_overnight/ai-context-bench.md).

Live providers (real token counts and provider cache hits) are NOT_RUN: paid calls are not approved.

## Remaining work and handoff

- Run the benchmark with a live provider once the owner approves paid calls. Then compare answer quality with the P0 eval harness, with and without the session summary.
- A semantic answer cache (roadmap P5) and the reply style profile (P1) remain open.
