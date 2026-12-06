---
epic: EPIC-002
title: Python AI runtime and durable gRPC jobs
status: in-progress
completed: false
updated: 2026-11-26
---

# Python AI runtime and durable gRPC jobs

## Delivery correction — verified 2026-10-28

PR #52 and #57/#58 are now verified merged into main. Pending-merge wording below describes historical session evidence, not current remote state. No fresh runtime/CI result or parent completion follows from this correction.

## Scope

Deliver a separate Python execution service with durable, tenant-qualified jobs and safe interoperability with Go.

## Decisions and context

- gRPC AIService.StartRun/GetRun/CancelRun is chosen; Go authorizes snapshots and eventual result acceptance.
- Fake graph supports unique active exact-match script or human fallback. PostgreSQL commits run/digest before acknowledgement; leases fence stale completion, cancellation persists.
- Current recovery is whole-graph replay, not LangGraph node checkpoints. No direct Pancake send or business DB writes from Python.

## Acceptance checklist

- [x] Shared Protobuf, generated Go/Python bindings, auth/input validation and Go smoke exist; PR #51 merge confirmed by owner.
- [x] PostgreSQL run acceptance, digest conflict, leases/recovery/cancellation and readiness implemented on PR #52 branch.
- [x] 22 Docker AI tests including real PostgreSQL passed at baseline; actual container restart retained run/idempotency.
- [x] PR #52 merge into main verified on 2026-10-28; historical test boundaries remain separate.
- [ ] Design/implement persistent node checkpoints and future result outbox with replay/cost safety when selected.

## Design and implementation references

- [05-grpc-ai.md](../../designs/system/05-grpc-ai.md)
- [2026-10-18_durable-ai-runs_design.md](../../ARCHIVE_INDEX.md#pruned-2026-10-18-durable-ai-runs-design)
- [service.proto](../../../proto/hexta/ai/v1/service.proto)

## Evidence and verification boundary

Code baseline 01b2e11; PR #51 merged (owner confirmation); PR #52 last known open/in-review, remote state not reverified in this organization task.

Status records the last verified local/PR snapshot, not live GitHub state. Recheck merge/CI before promoting to done.

## Sessions

- [2026-12-06_jev-compare](sessions/2026-12-06_jev-compare.md) — in-review; Jev vs no-Jev bench through the real graph with 10 new multi-turn cases; live run on claude-sonnet-5-5 + Jev (43 cases): evidence in `evidence/2026-12-06_jev-compare/`.
- [2026-12-04_auto-reply-review-learning](sessions/2026-12-04_auto-reply-review-learning.md) — in-review; opted-in tenants auto-send AI-written answers; staff reviews become masked review examples the answer model reads; inbox filters/priority sort and a review example list.
- [2026-12-04_ai-live-tools](sessions/2026-12-04_ai-live-tools.md) — in-progress (branch `claude/ai-live-tools`); live read-only tools in Go (`search_products`, `get_stock`, `get_order_status`) called by the answer model through `AIToolService`, off by default; Go race + isolated DB, 478 offline AI tests; live Claude NOT_RUN.
- [2026-12-02_ai-session-context-cache](sessions/2026-12-02_ai-session-context-cache.md) — in-review; whole-session context (recent window + cached rolling summary), L1 summary / L2 embedding / L3 prompt caches, history-aware retrieval, concurrent workers, adaptive Go polling; offline benchmark recorded; live providers NOT_RUN.
- [2026-11-26_ai-knowledge-integration](sessions/2026-11-26_ai-knowledge-integration.md) — in-review; Go adapter (citations, review gate, AI handoff reasons), knowledge sync outbox + knowledge documents, router toggle race fix, pgvector images everywhere, offline keyword router and Vietnamese clarify; Go race + DB, 233 AI tests with pgvector; live providers and prod rollout open.
- [2026-11-26_ai-jev-rag](sessions/2026-11-26_ai-jev-rag.md) — in-review; Jev router, typed redaction, pgvector knowledge RPCs and Claude grounded answers (Python side); 212 tests with disposable pgvector DB; Go adapter, infra image and live evaluation open.
- [2026-11-30_auto-ai-answers](sessions/2026-11-30_auto-ai-answers.md) — merged (PR #103, `500cf3e`); owner opt-in for automatic grounded AI answers (readiness bar, fail-closed Go/Python gates), offline answer-quality eval; live eval NOT_RUN.

- [2026-11-03_shopping-consultant](sessions/2026-11-03_shopping-consultant.md) — [PR #62](https://github.com/TruongHoang2004/Hexta/pull/62) Go SSE/web integration plus owner-review variant/checkout/URL fixes; fixture/build checks pass; live Python consult endpoint and browser acceptance remain open.

- [2026-11-03_langchain-providers](sessions/2026-11-03_langchain-providers.md) — owner-selected shared LangChain model path; 73 isolated/offline tests pass; local/in-review.

- [2026-11-03_ai-providers](sessions/2026-11-03_ai-providers.md) — local/in-review; adapters, guarded graph and paid-call recovery fence; live verification/merge open.

- [2026-10-18_durable-runs](sessions/2026-10-18_durable-runs.md) — in-review; completed: false.
- [2026-10-18_grpc-bootstrap](sessions/2026-10-18_grpc-bootstrap.md) — done; completed: true.

## Remaining work and next handoff

Recheck PR #52, then coordinate with messaging/Kafka for a Go dispatcher and result acceptance; do not substitute a smoke CLI for the business worker.

## Atlas ownership correction — 2026-10-20

Python no longer applies SQL at startup. Explicit Atlas migrations/ai and the migrate-ai job provision/adopt ai_runtime before readiness/worker start. Existing compatible runs retained, incompatible schemas rejected; 27 host/Docker AI tests passed. [Primary EPIC-003 session](../EPIC-003-local-docker/sessions/2026-10-20_atlas-all-services.md) records the implementation once. No checkpoint/provider or parent-epic completion; local/unmerged.

## Legacy Go boundary repair — 2026-10-20, local/unmerged

The dormant Go AI service now uses read-only repository and domain generation/event types; Python runtime behavior, providers and messaging scope are unchanged. Atlas-backed isolation/limits and Fx/transport tests pass. [Shared EPIC-001 session](../EPIC-001-system-design/sessions/2026-10-20_rule-compliance-fixes.md) records the implementation; no parent-epic completion claim.

## Provider extension — 2026-11-03, local/unmerged

Official Gemini/OpenAI/Anthropic adapters, additive context/usage protobuf and the
shared guarded graph are implemented; fake remains deterministic. The paid marker
prevents automatic replay of uncertain live work. [Session](sessions/2026-11-03_ai-providers.md)
records 70 isolated/offline tests and Go compile/vet checks; live access, node
checkpoints, business sending integration and merge remain open.

LangChain follow-up: direct SDK adapters above are superseded by one shared
LangChainProvider, as explicitly requested by the owner. [Session](sessions/2026-11-03_langchain-providers.md)
records 73 passing tests; live access and merge remain open.

Real consultant follow-up: [2026-11-11](sessions/2026-11-11_real-consultant.md), local/unmerged. Python consult endpoint and real-provider launch wiring implemented; live acceptance waits for a private OpenAI key.
