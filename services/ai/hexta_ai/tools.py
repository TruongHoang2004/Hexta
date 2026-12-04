"""Live read-only tools for the answer model (plan 2026-12-04 ai-live-tools).

Go executes every tool (AIToolService, next to the run completion callback, same internal bearer token) and authorizes
each call against the run: a waiting act-mode bot decision of the tenant. The tenant and run come from the durable
run, never from model-written arguments, and Go scopes customer data (orders) to the run's own conversation (owner
rule 2026-12-04: the AI never chooses whose data it reads, and customer personal data never reaches it). Results are bounded records shaped like knowledge records; the graph treats
them as untrusted, citable knowledge, so grounding and number checks still apply. Arguments and results are never
logged.
"""

import json
import logging
import os
from dataclasses import dataclass

import grpc

from hexta.ai.v1 import tools_pb2 as tpb
from hexta.ai.v1 import tools_pb2_grpc as tpb_grpc
from hexta_ai.providers.base import ToolCallError

log = logging.getLogger(__name__)

MAX_ARGUMENT_BYTES = 2048
MAX_RECORDS_PER_CALL = 10
MAX_TEXT_CHARS = 1000
MAX_ATTRIBUTES = 30

# Tool declarations shown to the model (JSON Schema parameters). Go validates the same shapes.
TOOL_SPECS = [
    {"name": "search_products",
     "description": "Search the shop's active products by name, category, variant or SKU. Returns each product's "
                    "variants with SKU, price (when the shop set one) and available stock.",
     "parameters": {"type": "object", "additionalProperties": False, "required": ["query"], "properties": {
         "query": {"type": "string", "maxLength": 200,
                   "description": "Product words from the customer's message, e.g. 'áo thun trắng size M'."},
         "limit": {"type": "integer", "minimum": 1, "maximum": 5}}}},
    {"name": "get_stock",
     "description": "Available stock and price of one product variant by its exact SKU (from search_products).",
     "parameters": {"type": "object", "additionalProperties": False, "required": ["sku"], "properties": {
         "sku": {"type": "string", "maxLength": 64}}}},
    {"name": "get_order_status",
     "description": "Status, payment status and total of the orders of the customer in this conversation (the shop "
                    "identifies the customer; never pass names, phones or other personal data). Optionally pass the "
                    "order number the customer gave to pick one of them.",
     "parameters": {"type": "object", "additionalProperties": False, "required": [], "properties": {
         "order_number": {"type": "string", "maxLength": 64}}}},
]
TOOL_NAMES = {spec["name"] for spec in TOOL_SPECS}


@dataclass(frozen=True)
class ToolConfig:
    max_rounds: int = 3
    call_timeout: float = 3.0
    # Whole gathering phase (model rounds and tool calls). The durable run has 65 s: summary (≤20), the answer (≤20),
    # the price confirmation (5) and this phase (15) stay under it, so a slow tool phase hands off instead of failing
    # the run.
    budget_seconds: float = 15.0


class ToolClient:
    """Calls Go's AIToolService for one run. Validation failures become ToolCallError("invalid"); anything else
    (auth, permission, transport, timeout) becomes ToolCallError("unavailable") and the run hands off."""

    specs = TOOL_SPECS

    def __init__(self, address: str, token: str, config: ToolConfig | None = None, channel=None):
        self.address = address
        self.config = config or ToolConfig()
        self._metadata = (("authorization", "Bearer " + token),)
        # The channel binds to the event loop that creates it, so it is opened on first use inside the serving loop
        # (the runtime may be built before that loop runs).
        self._channel = channel
        self._stub = tpb_grpc.AIToolServiceStub(channel) if channel is not None else None

    async def call(self, tenant_id: str, run_id: str, name: str, arguments) -> list[dict]:
        if name not in TOOL_NAMES or not isinstance(arguments, dict):
            raise ToolCallError("invalid")
        encoded = json.dumps(arguments, ensure_ascii=False, allow_nan=False)
        if len(encoded.encode("utf-8")) > MAX_ARGUMENT_BYTES:
            raise ToolCallError("invalid")
        if self._stub is None:
            self._channel = grpc.aio.insecure_channel(self.address)
            self._stub = tpb_grpc.AIToolServiceStub(self._channel)
        try:
            response = await self._stub.ExecuteTool(
                tpb.ExecuteToolRequest(tenant_id=tenant_id, run_id=run_id, tool=name, arguments_json=encoded),
                metadata=self._metadata, timeout=self.config.call_timeout)
        except grpc.aio.AioRpcError as error:
            if error.code() == grpc.StatusCode.INVALID_ARGUMENT:
                raise ToolCallError("invalid") from None
            log.warning("AI tool call failed: tool=%s code=%s", name, error.code().name)
            raise ToolCallError("unavailable") from None
        except Exception:  # noqa: BLE001 - never log identifiers or payloads
            log.warning("AI tool call failed: tool=%s", name)
            raise ToolCallError("unavailable") from None
        return [record_dict(r) for r in response.records[:MAX_RECORDS_PER_CALL]]

    async def close(self):
        if self._channel is not None:
            await self._channel.close()


def record_dict(record) -> dict:
    """A bounded knowledge-shaped record; ids outside the tool namespace are dropped by the caller."""
    attributes = dict(sorted(record.attributes.items())[:MAX_ATTRIBUTES])
    return {"id": record.id[:120], "title": record.title[:200], "text": record.text[:MAX_TEXT_CHARS],
            "attributes": {k[:40]: v[:200] for k, v in attributes.items()}}


def _int(name: str, default: int, low: int, high: int) -> int:
    try:
        value = int(os.getenv(name, str(default)))
    except ValueError:
        value = low - 1
    if not low <= value <= high:
        raise RuntimeError(f"Invalid {name} ({low}-{high})")
    return value


def tools_from_env(token: str | None = None) -> ToolClient | None:
    """AI_TOOLS_ENABLED=true turns the tools on (default off). AI_TOOL_ADDRESS (default AI_RUN_CALLBACK_ADDRESS) is
    Go's internal gRPC address; AI_TOOL_MAX_ROUNDS bounds model rounds (1-5, default 3). A missing address or token
    leaves tools off with an error log, never a startup failure (fail-safe like the other AI settings)."""
    if os.getenv("AI_TOOLS_ENABLED", "false").strip().lower() not in ("1", "true", "yes"):
        return None
    address = (os.getenv("AI_TOOL_ADDRESS", "").strip() or os.getenv("AI_RUN_CALLBACK_ADDRESS", "").strip())
    token = token if token is not None else os.getenv("AI_INTERNAL_TOKEN", "")
    try:
        rounds = _int("AI_TOOL_MAX_ROUNDS", 3, 1, 5)
    except RuntimeError as error:
        log.error("AI tools disabled: %s", error)
        return None
    if not address or len(token) < 24:
        log.error("AI tools disabled: AI_TOOL_ADDRESS (or AI_RUN_CALLBACK_ADDRESS) and AI_INTERNAL_TOKEN are required")
        return None
    return ToolClient(address, token, ToolConfig(max_rounds=rounds))
