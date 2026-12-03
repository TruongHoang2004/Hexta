---
status: implemented-in-review
epic: EPIC-002
updated: 2026-12-02
---

# AI session context and context cache

State: the owner asked on 2026-12-02 for this design and for its implementation (overnight task T3b). Provenance: owner request; the thresholds below are proposal defaults (*TARGET* until tuned with live data).

## 1. Problem (verified in code 2026-12-02)

- **The router sees 3 messages.** The Jev router receives the last `AI_JEV_HISTORY_MESSAGES` history items (default 2, hard maximum 6) plus the current message.
- **The answer model sees at most 20.** Go sends at most 20 earlier messages of the turn (`replyHistoryLimit`), each cut to 2000 characters. Python rejects more than 20 (`PreviewRequest.history`). Anything older is lost, so a customer who named a product 25 messages ago gets an answer without that product.
- **Long sessions are refused outright.** The whole context must fit `AI_MAX_INPUT_TOKENS` (16000 UTF-8 bytes) or the run fails with `INPUT_BUDGET_EXCEEDED`. Vietnamese text uses more than one byte per character, so a long but valid session hits this limit before it reaches 20 messages.
- **Retrieval ignores history.** Retrieval embeds only the current message, so "giá bao nhiêu?" after a product question finds nothing.
- **There is no AI-path cache.** Every run re-sends and re-processes the whole history, and the embedding of a repeated question is recomputed.
- **One durable worker per process.** Runs execute one at a time, and Go polls each run every 2 s. Queueing, not the model, sets the latency under load.

## 2. Goals and non-goals

**Goals**

- The AI answers from the **whole session** (the turn: one customer conversation until it closes), at a **bounded** prompt size per run regardless of session length.
- Cost and latency per message stay roughly constant as a session grows, and throughput scales with workers.
- Every guarantee still holds:
  - Go owns authorization and sending.
  - The run digest stays deterministic.
  - No payload is logged.
  - Tenants are isolated.
  - The paid-call recovery fence still applies.

**Non-goals**

- Cross-session customer memory: earlier closed turns are a separate privacy decision.
- A semantic answer cache. That is phase P5 of the [answer roadmap](../plans/2026-12-01_ai-reply-style-and-retrieval-context_plan.md).

## 3. Design

### 3.1 Whole session on the wire (Go → AI)

**Go.**
- `aiRequest` loads every earlier message of the turn: up to `replySessionLimit = 400` messages and `replySessionChars = 200000` characters, newest kept first when a cap applies.
- It skips outbound messages that were never delivered (failed or cancelled), because the customer never saw them.
- Each item carries its message id (UUIDv7, so ids sort by time).

**Proto (additive).** `ConversationMessage.id = 3`. The existing `turn_id` is the session key.

**Python.**
- `PreviewRequest.history` accepts 400 items, each with an optional `id`.
- The gRPC receive limit rises to 8 MiB. A full session is at most about 600 KB of UTF-8 text.

**Determinism.** The request is still a pure function of committed messages, so a Go retry produces the same bytes and the run digest still holds.

### 3.2 Bounded prompt: recent window plus rolling summary (Python)

`hexta_ai/context.py` builds a `SessionContext` from the history. It has two parts.

| Part | Contents | Limits |
|---|---|---|
| Recent window, verbatim | The newest messages | `AI_CONTEXT_RECENT_MESSAGES` (default 12) and `AI_CONTEXT_RECENT_CHARS` (default 6000) |
| Rolling summary | Every older message | At most `AI_CONTEXT_SUMMARY_CHARS` (default 1500) |

The summary is produced by `provider.summarize(previous_summary, new_messages)` and is incremental: each call folds only the messages that left the window since the last summary. Inputs are PII-redacted before summarizing. The summary is untrusted data and goes into the prompt as `conversation_summary`.

The rest of the graph uses the two parts as follows.

- **Classifier and answer prompts.** They receive `conversation_summary` plus the recent window.
  - The byte budget check now applies to this bounded context. A long session therefore no longer fails with `INPUT_BUDGET_EXCEEDED`.
- **Jev** (superseded 2026-12-03, owner decision): Jev does not receive the model-written summary. It reads the session itself, redacted: the newest messages verbatim within a character budget and an extractive digest of older customer messages, with no model call. See the Jev design §2.1.
- **History-aware retrieval.**
  - The retrieval query becomes the message plus the last `AI_RAG_HISTORY_MESSAGES` customer messages (default 2), PII-redacted.
  - When there is history, both the plain query and the history query are searched. The results are merged per source, keeping the higher similarity, then the existing floor, top-k and budget apply.

### 3.3 Cache layers

| Layer | Where | Key | Invalidation | Saves |
|---|---|---|---|---|
| L1 session summary | PostgreSQL `ai_runtime.session_summaries` (durable, shared by all AI replicas) | `(tenant_id, session_id)`, plus `covered_count` and `covered_digest` (SHA-256 over the ids and texts of the summarized prefix) | Prefix digest mismatch: rebuild. New messages left the window: incremental fold. | One summarizer call per message that leaves the window, instead of re-summarizing the whole session each run |
| L2 embedding cache | In process, LRU (`AI_EMBED_CACHE_SIZE`, default 4096) with TTL (`AI_EMBED_CACHE_TTL_SECONDS`, default 3600) | `(embedding model, SHA-256(text))` | Model change: different key. TTL. | Repeated questions and history queries: no embedding call |
| L3 provider prompt cache | Provider side (Anthropic `cache_control`; OpenAI automatic prefix cache) | Stable prefix: instructions, then summary and window | Provider TTL (about 5 min) | Input-token cost and time-to-first-token on consecutive turns of a session |

**L1 details.**
- **Correctness.** A summary is reused only if the digest of the messages it covers equals the digest of the same prefix in the current request. A cache can therefore never inject text from another session or tenant: the tenant is in the key, and the digest is checked. A cache outage, read or write, falls back to building the context without the cache, and the answer is unaffected.
- **Concurrency.** Two runs of one session may both summarize. The upsert keeps the row that covers more messages (`ON CONFLICT ... WHERE excluded.covered_count > covered_count`).
- **Retention.** Rows are deleted 30 days after their last use, by the same worker sweep.

**L3 details.**
- Message order is `instructions` → `conversation_summary` + `conversation` → `knowledge` + `customer_message`. Consecutive turns of one session then share the longest possible prefix.
- Anthropic gets a second cache breakpoint after the conversation part.
- Cached input tokens are reported in the usage record (`cached_input_tokens`) and logged as counts only.

### 3.4 Throughput

- **Worker concurrency.** `AI_WORKER_CONCURRENCY` (default 4) claim loops per process. The claim already uses `FOR UPDATE SKIP LOCKED`, so the loops and replicas never take the same run. The pool size grows with concurrency.
- **Adaptive polling in Go.**
  - The reply router polls a run after 250 ms, then 500 ms, then 1 s, then every 2 s.
  - The polling deadline stays at about 80 s, longer than the 65 s execution budget.
  - A fast run is therefore picked up after about 0.25–0.75 s instead of 2 s.
- **Horizontal scale.** AI replicas are stateless apart from PostgreSQL: runs, leases and L1 summaries are all shared. Adding replicas adds workers.

## 4. Failure and security

| Failure | Behavior |
|---|---|
| Summary or provider failure | The run uses the recent window only (`context_degraded` step) instead of failing. A stale or partial summary is never used. |
| L1 storage unavailable | Same as a summary failure. |
| Paid calls | The summarizer runs inside the run, after `begin_paid_execution`, so a crash never repeats a paid summarize plus answer. |
| Logging | Counts, cache hit/miss and sizes only, never text. |

## 5. Verification

- **Tests.**
  - Full session reaches the graph.
  - Window and summary split at both limits.
  - Incremental fold versus rebuild on digest mismatch.
  - Tenant and session isolation of L1 keys.
  - Cache outage fallback.
  - Embedding cache hit, miss and TTL.
  - Concurrent workers never double-claim.
  - Go: adaptive poll schedule; failed sends are excluded from history.
- **Benchmark** (`python -m hexta_ai.bench.context`, offline: fake provider with simulated latency, real PostgreSQL). Measured as session length grows:
  - prompt bytes per run;
  - summarizer calls with and without L1;
  - embedding calls with and without L2;
  - runs per second and p50/p95 latency for 1, 4 and 8 workers.
- Live-provider numbers (real tokens, real cache hits) are NOT_RUN until the owner approves paid calls.
