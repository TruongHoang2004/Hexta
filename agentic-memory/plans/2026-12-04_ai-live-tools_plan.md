# Plan: live read-only tools for the Hexta bot (replace knowledge-sync lag for facts)

Status: APPROVED by the owner (2026-12-03 session, written while the local repo was EPERM-blocked); IMPLEMENTED on branch
`claude/ai-live-tools` (2026-12-04, not merged). Session: [EPIC-002 2026-12-04_ai-live-tools](../epics/EPIC-002-ai-runtime/sessions/2026-12-04_ai-live-tools.md).

Implementation deviations from the plan below (2026-12-04):
- The tool phase is `BaseAIProvider.gather` inside the existing `answer_candidate` node (no separate graph node): the
  model calls tools over the conversation only, then the unchanged structured answer step sees knowledge plus tool
  records, so citation, number-grounding and review rules apply as before.
- Tool results are typed records (`ToolRecord`: id/title/text/attributes), not free JSON.
- Go authorizes a run as a waiting act-mode `bot_runtime_decisions` row of an active tenant (run id = decision id).
- Owner decision 2026-12-04 (replaces the phone-lookup open item below): the AI never chooses which tenant or which
  customer it reads, and customer personal data never goes to it. `get_order_status` takes no customer identity: Go
  returns the orders created from the run's own conversation thread (`orders.messaging_turn_id` → turns of the bot
  decision's thread), optionally filtered by an order number; no phone lookup. The tool phase masks phones, emails and
  addresses.
- Tool answers are review-only: the auto-send price template still requires a synced `product:` record.

## Context

The bot answers from knowledge that Go syncs into `ai_runtime.knowledge_sources` (`UpsertKnowledge`). Facts that change fast (price, stock, order status) are stale until a resync, and rows written outside the app (our SQL seed) never sync, which is why the bot handed off with `knowledge_insufficient`. The owner wants the bot to query the system live through tools instead.

Findings (read on the VPS checkout `/opt/hexta`; the local repo is currently EPERM-blocked):
- `services/ai/hexta_ai/graph.py` is a LangGraph `StateGraph`: `validate_input → prepare_context → classify_intent → {render_script | generate_candidate | retrieve_knowledge → answer_candidate | ask_clarification | request_human} → validate_output`. `answer_candidate` calls `provider.answer(...)` for a `GroundedAnswer` (structured output, cited ids, confidence, `needs_human`).
- `providers/langchain.py` (`LangChainProvider._request`) uses `init_chat_model(...).with_structured_output(schema, method="json_schema", include_raw=True)`, keeps Anthropic prompt-cache breakpoints, maps refusals/finish reasons to `ProviderError`. It has **no tool support yet**; tools need a new method, not a change to `_request`.
- A Python→Go gRPC path with the internal bearer token already exists: `callback.py` (`RunCallback`, `AI_RUN_CALLBACK_ADDRESS`, `AIRunCallbackService` in `proto/hexta/ai/v1/callback.proto`). Reuse its channel/auth pattern for tool calls.
- `services/ai/AGENTS.md`: Python only proposes; Go authorizes. Extend `providers/base.py` rather than calling provider SDKs from the graph. "Channel tools … require approved scope", so owner approval of this plan is the scope decision. Contract changes need `proto/AGENTS.md` and regenerated Go + Python bindings together.
- Separate blocker, independent of this work: the Anthropic account has no credit (`credit balance is too low`), so every AI answer currently ends in `answer_llm_provider_error`.

## Design

**Roles.** LangChain (provider layer) declares tools and parses `tool_calls`; LangGraph orchestrates the loop as a graph node; **Go executes** every tool.

1. **Contract (proto, Go-owned server).** New `proto/hexta/ai/v1/tools.proto`: `AIToolService.ExecuteTool(ExecuteToolRequest{tenant_id, run_id, tool, arguments_json}) returns {result_json, truncated}`. Served by the existing Go internal gRPC server that hosts the callback service, same bearer auth. Tenant comes from the run, never from model arguments; Go re-verifies that the run exists, belongs to the tenant and is active.
2. **Tools (Go, read-only, bounded).** First set: `search_products(query, limit≤5)` → name, category, variants (sku, price); `get_stock(sku)` → available qty only; `get_order_status(order_number | customer_phone)` → status, payment status, totals, last 3 orders. Reuse existing Go services/repositories for products, inventory and orders (no new SQL paths); cap result size and redact PII fields not needed for the answer; no writes, no sending.
3. **Provider (`providers/base.py` + `langchain.py`).** Add `BaseAIProvider.answer_with_tools(context, tools, call_tool)` to the port; fake provider gets a deterministic implementation for offline tests. `LangChainProvider` implements it with `chat_model.bind_tools(...)`, runs the bounded loop, then a final structured `GroundedAnswer`. Keep `ProviderError` categories, usage accounting (sum across turns), refusal handling, and cache breakpoints on the stable prefix.
4. **Graph (`graph.py`).** New node `answer_with_tools` used when tools are configured and the question needs live facts (route from `classify_intent`/Jev, or fall through from `answer_candidate` when knowledge is insufficient). Limits: max 3 tool rounds, existing input-token budget, per-call timeout; any tool/Go error → handoff `ai_error`, never a guessed answer. Tool results are untrusted data to the model and are added to citable sources (`tool:<name>:<id>`) so `validate_output` grounding checks still apply. Knowledge stays for policies/FAQ/scripts.
5. **Durability/safety.** Tool calls are idempotent reads, so worker-lease recovery may repeat them; paid-call recovery rules in `durable.py` stay unchanged. Tool arguments and results are never logged (redaction as for payloads). Auto-send gates (confidence ≥0.85, Jev ≥0.8, daily cap) apply unchanged.
6. **Config.** `AI_TOOLS_ENABLED` (default off), `AI_TOOL_ADDRESS` (default = `AI_RUN_CALLBACK_ADDRESS`), `AI_TOOL_MAX_ROUNDS`. Off keeps today's behavior.

## Critical files

- `proto/hexta/ai/v1/tools.proto` (new) + regenerated bindings in `services/api` and `services/ai/generated`
- Go: new tool service next to the callback server in `services/api` (reuse product/inventory/order services), registration where `AIRunCallbackService` is served
- `services/ai/hexta_ai/providers/base.py`, `providers/langchain.py`, fake provider, new `hexta_ai/tools.py` (tool specs + Go client modeled on `callback.py`)
- `services/ai/hexta_ai/graph.py` (new node + edges), `hexta_ai/app.py`/`durable.py` wiring
- `infrastructure/compose.prod.yml` (new env passthrough only)

## Verification

- AI: `uv run pytest` offline with the fake provider: tool loop success, max-rounds exceeded, tool error → handoff, malformed tool args, refusal, budget exceeded, cancellation, usage totals, grounding rejects uncited answers.
- Go: unit tests for each tool (tenant isolation, truncation, unknown sku/order, authorization of run/tenant), `go test` for the gRPC service; protobuf regeneration check per `proto/AGENTS.md`.
- Integration (isolated Compose AI profile): run a conversation asking price/stock of a seeded product with knowledge empty; expect a cited answer built from tool results. Report offline / isolated-DB / live-provider results separately; live-provider check is NOT_RUN until Anthropic credit is topped up.
- Prod smoke after merge: set `AI_TOOLS_ENABLED=true` on the test tenant only, send a few messages with the test console, confirm answers cite `tool:` sources and cost per answer.

## Open items for the owner

- Confirm the first tool set (`search_products`, `get_stock`, `get_order_status`) and that order lookup by customer phone is acceptable (PII exposure to the model for that customer's own orders only).
- Top up Anthropic credit before any live test.
- Local repo access (EPERM on `Documents`) must be restored before implementation; this plan should then also be saved to `agentic-memory/plans/` per the dev-plan skill.
