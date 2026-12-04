---
epic: EPIC-002
session: 2026-12-04_ai-live-tools
status: in-progress
completed: false
date: 2026-12-04
---

# Live read-only tools for the bot's answer model

## Scope

Implement the owner-approved [plan](../../../plans/2026-12-04_ai-live-tools_plan.md): the bot reads prices, stock and
order status live from Go through tools instead of waiting for knowledge sync. Touches EPIC-009 (bot decisions
authorize the calls).

## Starting evidence

Branch `claude/ai-live-tools` from `origin/main` at `b4d51f1` (agent conversation P0–P10 merged and released). The plan
was approved in the previous session but not implemented because the local repository was EPERM-blocked.

## Outcome and decisions

IMPLEMENTED on the branch (not merged):

- Contract `proto/hexta/ai/v1/tools.proto`: `AIToolService.ExecuteTool`, additive; Go and Python bindings regenerated
  with the documented pins (`proto/README.md`).
- Go: `BotToolService` (`internal/core/service/bot_tool_service.go`) with `search_products` (accent-folded word match
  over up to 500 active products, ≤5 results, ≤8 variants each: SKU, variant, price only when provided, available
  stock; never cost price), `get_stock` (by exact SKU) and `get_order_status` (the run's own conversation's orders,
  newest 3, optionally filtered by order number; status, payment status, total, date; no customer, address, notes or
  staff). Each call requires a waiting act-mode bot decision of the
  tenant (run id = decision id) and an active tenant; arguments are strict JSON (unknown fields rejected, sizes
  bounded). Read-only lookups `VariantStock`, `VariantBySKU`, `ThreadOrders` on `SalesRepository`. gRPC `ToolServer`
  shares the run callback's server and token in messaging-command; errors carry fixed messages only.
- Python: `hexta_ai/tools.py` (`ToolClient`, tool specs, `AI_TOOLS_ENABLED` default off, `AI_TOOL_ADDRESS` defaulting
  to `AI_RUN_CALLBACK_ADDRESS`, `AI_TOOL_MAX_ROUNDS` 1–5 default 3, fail-safe config). Provider port
  `BaseAIProvider.gather` with the LangChain loop (`bind_tools`, ≤4 calls per round, invalid arguments returned to
  the model, usage summed, input budget per round, refusals mapped) and a deterministic fake. The graph runs the tool
  phase inside `answer_candidate` for durable runs only (`run_id` now mapped from `StartRunRequest`), within a 15 s
  budget (keeps summary, answer and price confirmation inside the 65 s run); tool records (ids `tool:*` only) join knowledge, so citation and number-grounding checks apply; failures hand
  off as `ai_error` (`tool_unavailable`, `tool_timeout`, `tools_<code>`).
- Owner decision 2026-12-04: the AI never chooses which tenant or customer it reads, and customer personal data never
  reaches it. Go takes the tenant and the conversation thread from the bot decision; orders are those created from that
  thread's sessions (`orders.messaging_turn_id`). No lookup by phone. The tool phase context masks phones, emails and
  addresses. Orders not created from a conversation (web form, API) are therefore not visible to the bot.
- Decision kept from owner rules: tool-based answers are model text and stay review-only; the auto-send price
  template still needs a synced `product:` record.
- Self-review fixes (PR #163): Go's `safeCitations` dropped every `tool:*` citation, so reviewers saw no sources; it now
  accepts `tool:product:<id>` and `tool:order:<id>`, labelled from the tenant's own rows (product name, order number;
  web kind "Đơn hàng"/"Order"), and `get_stock` cites the product. The tool phase budget dropped from 25 s to 15 s.
  The tool gRPC channel opens on first use inside the serving loop.
- Compose (demo, prod): `AI_TOOLS_ENABLED` / `AI_TOOL_MAX_ROUNDS` passthrough (ai-worker inherits it).

## Verification and evidence

- PASS: `go vet ./...`; `go test -race -count=1` for `internal/core/service`, `internal/present/grpc`,
  `internal/bootstrap`, `internal/repository` (unit tests for isolation, authorization, argument validation, private
  field exclusion, gRPC auth/error mapping, Fx wiring).
- PASS (isolated DB): `TestBotToolsAgainstSalesRepositoryPostgres`, `TestRouterKnowledgeAnswerStaysPendingWithCitations`
  (tool citations labelled) and the `TestSales*` suite on a disposable
  pgvector pg17 container migrated by Atlas (container removed).
- PASS (offline): `uv run pytest` — 480 passed, 13 skipped (DB-backed, NOT_RUN); 23 new tests in
  `tests/test_live_tools.py` (in-process gRPC server for the client, scripted chat model for the loop, graph wiring).
- NOT_RUN: web typecheck locally (dependencies not installed in the worktree; CI runs it); live Claude tool use (Anthropic credit was exhausted on 2026-12-03); end-to-end run through Compose with
  messaging-command serving tools; production smoke.

## Remaining work and handoff

- Review and merge; then on production set `AI_TOOLS_ENABLED=true` (shared env, so every AI tenant), send test-console
  messages to a test tenant and check answers cite `tool:` sources and the per-answer cost.
- Open owner decision: whether a tool-backed price may use the auto-send template.
- Follow-up to confirm with the owner: the existing answer step (not the tool phase) still sees customer addresses
  for shipping questions (`redact_pii(..., addresses=False)`, earlier decision); phones and emails are masked.
