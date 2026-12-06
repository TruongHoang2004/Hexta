"""Live read-only tools (plan 2026-12-04 ai-live-tools): Go client, provider tool loop and graph wiring. Offline only:
an in-process gRPC server and a scripted chat model stand in for Go and the provider."""

import asyncio
import json
from types import SimpleNamespace

import grpc
import pytest
from langchain_core.messages import AIMessage, ToolMessage

from hexta.ai.v1 import service_pb2 as pb
from hexta.ai.v1 import tools_pb2 as tpb
from hexta.ai.v1 import tools_pb2_grpc as tpb_grpc
from hexta_ai.graph import PreviewRequest, build_graph
from hexta_ai.providers.base import (BaseAIProvider, Candidate, Classification, GroundedAnswer, ProviderError,
                                     ToolCallError, Usage)
from hexta_ai.providers.fake import FakeProvider
from hexta_ai.providers.langchain import LangChainProvider
from hexta_ai.run_mapper import preview_request
from hexta_ai.tools import TOOL_SPECS, ToolClient, ToolConfig, tools_from_env
from tests.fakes import MemoryKnowledge, fake_router, jev_response

TOKEN = "internal-token-at-least-24-characters"
TENANT, RUN = "11111111-1111-1111-1111-111111111111", "33333333-3333-3333-3333-333333333333"
SHIRT = {"id": "tool:product:p1", "title": "Áo thun basic", "text": "Danh mục: Áo",
         "attributes": {"sku": "AT-M", "variant": "Size M", "price": "150000", "stock": "7"}}


# --- Go client over a real in-process gRPC server -------------------------------------------------------------------

class GoTools(tpb_grpc.AIToolServiceServicer):
    def __init__(self, code=None):
        self.code, self.requests = code, []

    async def ExecuteTool(self, request, context):
        self.requests.append((request, dict(context.invocation_metadata())))
        if self.code is not None:
            await context.abort(self.code, "refused")
        return tpb.ExecuteToolResponse(records=[tpb.ToolRecord(
            id=SHIRT["id"], title=SHIRT["title"], text=SHIRT["text"], attributes=SHIRT["attributes"])])


async def with_go(servicer, body):
    server = grpc.aio.server()
    tpb_grpc.add_AIToolServiceServicer_to_server(servicer, server)
    port = server.add_insecure_port("127.0.0.1:0")
    await server.start()
    client = ToolClient(f"127.0.0.1:{port}", TOKEN, ToolConfig(call_timeout=2))
    try:
        return await body(client)
    finally:
        await client.close()
        await server.stop(None)


def test_client_sends_run_identity_and_token_and_maps_records():
    go = GoTools()
    records = asyncio.run(with_go(go, lambda c: c.call(TENANT, RUN, "search_products", {"query": "áo thun"})))
    assert records == [SHIRT]
    request, metadata = go.requests[0]
    assert (request.tenant_id, request.run_id, request.tool) == (TENANT, RUN, "search_products")
    assert json.loads(request.arguments_json) == {"query": "áo thun"}
    assert metadata["authorization"] == "Bearer " + TOKEN


@pytest.mark.parametrize("code,expected", [(grpc.StatusCode.INVALID_ARGUMENT, "invalid"),
                                           (grpc.StatusCode.PERMISSION_DENIED, "unavailable"),
                                           (grpc.StatusCode.UNAUTHENTICATED, "unavailable"),
                                           (grpc.StatusCode.UNAVAILABLE, "unavailable")])
def test_client_error_categories(code, expected):
    async def body(client):
        with pytest.raises(ToolCallError) as error:
            await client.call(TENANT, RUN, "get_stock", {"sku": "AT-M"})
        return error.value.code
    assert asyncio.run(with_go(GoTools(code), body)) == expected


def test_client_rejects_unknown_tools_and_oversized_arguments_without_calling_go():
    go = GoTools()

    async def body(client):
        for name, args in [("send_message", {}), ("get_stock", "AT-M"), ("search_products", {"query": "a" * 3000})]:
            with pytest.raises(ToolCallError) as error:
                await client.call(TENANT, RUN, name, args)
            assert error.value.code == "invalid"
    asyncio.run(with_go(go, body))
    assert go.requests == []


def test_tools_from_env_is_off_by_default_and_fail_safe(monkeypatch, caplog):
    for name in ("AI_TOOLS_ENABLED", "AI_TOOL_ADDRESS", "AI_RUN_CALLBACK_ADDRESS", "AI_TOOL_MAX_ROUNDS"):
        monkeypatch.delenv(name, raising=False)
    assert tools_from_env(TOKEN) is None
    monkeypatch.setenv("AI_TOOLS_ENABLED", "true")
    assert tools_from_env(TOKEN) is None and "AI tools disabled" in caplog.text
    monkeypatch.setenv("AI_RUN_CALLBACK_ADDRESS", "api:50052")
    assert tools_from_env("short") is None
    monkeypatch.setenv("AI_TOOL_MAX_ROUNDS", "9")
    assert tools_from_env(TOKEN) is None
    monkeypatch.setenv("AI_TOOL_MAX_ROUNDS", "2")

    async def check():
        client = tools_from_env(TOKEN)
        assert client.address == "api:50052" and client.config.max_rounds == 2
        await client.close()
    asyncio.run(check())


def test_run_mapper_carries_the_run_id():
    request = preview_request(pb.StartRunRequest(tenant_id=TENANT, run_id=RUN, turn_id="turn1", message="hi"))
    assert request.run_id == RUN and request.tenant_id == TENANT


# --- LangChain tool loop with a scripted chat model -----------------------------------------------------------------

class ScriptedModel:
    """Returns the scripted AIMessages in order and records what it was sent and which tools were bound."""

    def __init__(self, *responses):
        self.responses, self.sent, self.bound = list(responses), [], None

    def bind_tools(self, tools):
        self.bound = tools
        return self

    async def ainvoke(self, messages, config=None):
        self.sent.append(list(messages))
        return self.responses.pop(0)


def call(name, args, id_="c1"):
    return {"name": name, "args": args, "id": id_, "type": "tool_call"}


def reply(*calls, finish="tool_use", tokens=(50, 10)):
    return AIMessage(content="" if calls else "DONE", tool_calls=list(calls),
                     response_metadata={"stop_reason": finish},
                     usage_metadata={"input_tokens": tokens[0], "output_tokens": tokens[1], "total_tokens": sum(tokens)})


def provider(model, max_input_tokens=16000):
    config = SimpleNamespace(model="claude-test", max_input_tokens=max_input_tokens, confidence_threshold=0.8,
                             timeout=5)
    return LangChainProvider("anthropic", config, chat_model=model)


CONTEXT = {"conversation_summary": "", "conversation": [], "customer_message": "áo thun size M còn không?"}


def gather(model, call_tool, rounds=3, **kwargs):
    return asyncio.run(provider(model, **kwargs).gather(CONTEXT, TOOL_SPECS, call_tool, rounds))


def test_tool_loop_runs_calls_returns_records_and_sums_usage():
    model = ScriptedModel(reply(call("search_products", {"query": "áo thun"})), reply(finish="end_turn"))
    seen = []

    async def call_tool(name, args):
        seen.append((name, args))
        return [SHIRT]
    records, usage = gather(model, call_tool)
    assert records == [SHIRT] and seen == [("search_products", {"query": "áo thun"})]
    assert usage.input_tokens == 100 and usage.output_tokens == 20 and not usage.estimated
    assert [t["function"]["name"] for t in model.bound] == ["search_products", "get_stock", "get_order_status"]
    # The second round sees the model's call and Go's records as the tool result.
    result = model.sent[1][-1]
    assert isinstance(result, ToolMessage) and result.tool_call_id == "c1"
    assert json.loads(result.content) == {"records": [SHIRT]}


def test_tool_loop_stops_after_max_rounds():
    model = ScriptedModel(*[reply(call("search_products", {"query": f"q{i}"})) for i in range(5)])
    calls = []

    async def call_tool(name, args):
        calls.append(args)
        return []
    gather(model, call_tool, rounds=2)
    assert len(calls) == 2 and len(model.sent) == 3


def test_invalid_arguments_go_back_to_the_model_and_extra_calls_get_an_error():
    many = [call("get_stock", {"sku": str(i)}, f"c{i}") for i in range(6)]
    model = ScriptedModel(reply(*many), reply(finish="end_turn"))
    calls = []

    async def call_tool(name, args):
        calls.append(args)
        raise ToolCallError("invalid")
    records, _ = gather(model, call_tool)
    assert records == [] and len(calls) == 4
    results = [json.loads(m.content) for m in model.sent[1] if isinstance(m, ToolMessage)]
    assert results == [{"error": "invalid_arguments"}] * 4 + [{"error": "too_many_calls"}] * 2


def test_unavailable_tool_refusal_and_budget_are_errors():
    async def down(name, args):
        raise ToolCallError("unavailable")
    with pytest.raises(ToolCallError):
        gather(ScriptedModel(reply(call("search_products", {"query": "x"}))), down)
    with pytest.raises(ProviderError) as error:
        gather(ScriptedModel(reply(finish="refusal")), down)
    assert error.value.code == "LLM_REFUSAL"
    with pytest.raises(ProviderError) as error:
        gather(ScriptedModel(reply()), down, max_input_tokens=100)
    assert error.value.code == "INPUT_BUDGET_EXCEEDED"


# --- Graph wiring ---------------------------------------------------------------------------------------------------

class FakeTools:
    specs = TOOL_SPECS
    config = ToolConfig(max_rounds=2)

    def __init__(self, records=None, error=None):
        self.records, self.error, self.calls = records if records is not None else [SHIRT], error, []

    async def call(self, tenant_id, run_id, name, arguments):
        self.calls.append((tenant_id, run_id, name, arguments))
        if self.error:
            raise self.error
        return self.records


class ToolAnswerProvider(BaseAIProvider):
    name, model, simulated = "anthropic", "claude-test", False

    def __init__(self, answer, gather_error=None):
        self.result, self.gather_error, self.contexts = answer, gather_error, []

    async def classify(self, context):
        return Classification(route="human", script_id=None, confidence=1), Usage()

    async def generate_candidate(self, context):
        return Candidate(text="unused", fact_ids=[]), Usage()

    async def gather(self, context, tools, call_tool, max_rounds):
        if self.gather_error:
            raise self.gather_error
        assert "knowledge" not in context and "0987" not in json.dumps(context, ensure_ascii=False)
        return await call_tool("search_products", {"query": "áo thun"}), Usage(input_tokens=40, output_tokens=5)

    async def answer(self, context):
        self.contexts.append(context)
        return self.result, Usage(input_tokens=100, output_tokens=20)


def answer(**changes):
    return GroundedAnswer(**({"kind": "answer", "text": "Dạ áo thun size M giá 150.000đ, shop còn 7 cái ạ.",
                              "cited_source_ids": ["tool:product:p1"], "confidence": 0.9, "needs_human": False}
                             | changes))


def run(provider_, tools, *, knowledge=None, **changes):
    router, _ = fake_router(jev_response("answer", 0.9))
    graph = build_graph(provider_, router=router, knowledge=knowledge, simulated=False, tools=tools)
    value = PreviewRequest(**({"message": "áo thun size M còn không, sdt 0987 654 321", "tenant_id": TENANT,
                               "run_id": RUN, "allow_knowledge_answer": True} | changes))
    return asyncio.run(graph.ainvoke({"request": value}))["result"]


def test_answer_cites_live_tool_records_without_any_knowledge_service():
    tools, model = FakeTools(), ToolAnswerProvider(answer())
    result = run(model, tools)
    assert result.route == "generate" and result.cited_source_ids == ["tool:product:p1"] and result.requires_review
    # Model-written text never auto-sends: tool answers stay review-only.
    assert result.reason == "knowledge_answer_review"
    assert result.usage.input_tokens == 140 and result.usage.output_tokens == 25
    assert tools.calls == [(TENANT, RUN, "search_products", {"query": "áo thun"})]
    assert [i["id"] for i in model.contexts[0]["knowledge"]] == ["tool:product:p1"]


def test_tool_records_join_knowledge_and_numbers_must_come_from_them():
    polo = {"id": "product:polo", "title": "Áo Polo", "text": "Áo Polo", "attributes": {"price": "299000"}}
    model = ToolAnswerProvider(answer(text="Dạ áo thun giá 199.000đ ạ."))
    result = run(model, FakeTools(), knowledge=MemoryKnowledge([polo], tenant=TENANT))
    assert {i["id"] for i in model.contexts[0]["knowledge"]} == {"product:polo", "tool:product:p1"}
    assert result.route == "human" and result.reason == "ungrounded_number"


def test_records_outside_the_tool_namespace_are_dropped():
    forged = dict(SHIRT, id="product:forged")
    result = run(ToolAnswerProvider(answer(cited_source_ids=["product:forged"])), FakeTools([forged]))
    assert result.route == "human" and result.reason == "knowledge_insufficient"


def test_no_tools_without_a_durable_run():
    tools = FakeTools()
    result = run(ToolAnswerProvider(answer()), tools, run_id=None)
    assert tools.calls == [] and result.route == "human" and result.reason == "knowledge_insufficient"


@pytest.mark.parametrize("error,reason", [(ToolCallError("unavailable"), "tool_unavailable"),
                                          (ProviderError("LLM_TIMEOUT"), "tools_llm_timeout"),
                                          (ProviderError("QUOTA_EXCEEDED"), "tools_quota_exceeded")])
def test_tool_phase_failures_hand_off_as_ai_errors(error, reason):
    model = ToolAnswerProvider(answer(), gather_error=error)
    result = run(model, FakeTools())
    assert result.route == "human" and result.handoff_reason == "ai_error" and result.reason == reason
    assert model.contexts == []


def test_slow_tool_phase_hands_off():
    class Slow(FakeTools):
        config = ToolConfig(max_rounds=1, budget_seconds=0.05)

        async def call(self, *args):
            await asyncio.sleep(1)
    result = run(ToolAnswerProvider(answer()), Slow())
    assert result.handoff_reason == "ai_error" and result.reason == "tool_timeout"


def test_offline_fake_provider_searches_with_the_customer_message():
    tools = FakeTools()
    result = run(FakeProvider(), tools)
    assert tools.calls and tools.calls[0][2] == "search_products"
    assert "0987" not in tools.calls[0][3]["query"]
    assert result.route == "generate" and result.cited_source_ids == ["tool:product:p1"]
    assert "150000" in result.text.replace(".", "")


def test_tool_phase_gets_no_customer_personal_data():
    seen = []

    class Capture(ToolAnswerProvider):
        async def gather(self, context, tools, call_tool, max_rounds):
            seen.append(json.dumps(context, ensure_ascii=False))
            return [], Usage()
    run(Capture(answer()), FakeTools(), message="đơn của mình sao rồi, giao về 12 Lê Lợi, Quận 1, sđt 0987 654 321",
        history=[{"role": "user", "text": "mail mình a.b@gmail.com"}])
    assert seen and all(value not in seen[0] for value in ("0987", "a.b@gmail.com", "12 Lê Lợi"))


def test_order_tool_takes_no_customer_identity():
    spec = next(s for s in TOOL_SPECS if s["name"] == "get_order_status")
    assert spec["parameters"]["required"] == [] and set(spec["parameters"]["properties"]) == {"order_number"}
    assert spec["parameters"]["additionalProperties"] is False


# --- Per-bot tool selection (tenant bot customization P4) ----------------------------------------------------------------

class RecordingProvider(ToolAnswerProvider):
    def __init__(self, answer):
        super().__init__(answer)
        self.offered = []

    async def gather(self, context, tools, call_tool, max_rounds):
        self.offered.append([spec["name"] for spec in tools])
        return await call_tool("search_products", {"query": "áo thun"}), Usage()


def test_disabled_tools_are_not_offered_to_the_model():
    model = RecordingProvider(answer())
    result = run(model, FakeTools(), disabled_tools=["get_stock"])
    assert model.offered == [["search_products", "get_order_status"]]
    assert result.route == "generate"


def test_with_every_tool_disabled_there_is_no_tool_phase():
    tools, model = FakeTools(), RecordingProvider(answer())
    result = run(model, tools, disabled_tools=["search_products", "get_stock", "get_order_status"])
    assert model.offered == [] and tools.calls == []
    assert result.route == "human" and result.reason == "knowledge_insufficient"


def test_unknown_disabled_tool_names_are_rejected():
    with pytest.raises(ValueError):
        PreviewRequest(message="hi", disabled_tools=["delete_everything"])
    assert PreviewRequest(message="hi", disabled_tools=["get_stock", "get_stock"]).disabled_tools == ["get_stock"]
