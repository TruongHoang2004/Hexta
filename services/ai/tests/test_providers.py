"""LangChain integrations exercised with local HTTP transports; no paid calls."""

import asyncio
import json
from types import SimpleNamespace
from unittest.mock import AsyncMock, Mock, patch

import httpx
import httpx2
import pytest
from langchain.chat_models import init_chat_model

from hexta_ai.providers import ProviderConfig, ProviderError, get_provider, provider_from_env
from hexta_ai.providers.langchain import LangChainProvider

DECISION = {"route": "script", "script_id": "s1", "confidence": 0.95}
CONFIG = ProviderConfig(api_key="test-only-not-a-real-key", model="test-model", timeout=1)
CONTEXT = {"message": "price", "scripts": [{"id": "s1", "trigger": "price", "text": "Select a product."}]}


def sdk_response(name, value):
    text = json.dumps(value)
    if name == "openai":
        return {"id": "resp-test", "object": "response", "created_at": 0, "status": "completed",
                "model": "test-model", "output": [{"id": "msg-test", "type": "message", "role": "assistant",
                "status": "completed", "content": [{"type": "output_text", "text": text, "annotations": []}]}],
                "usage": {"input_tokens": 11, "output_tokens": 7, "total_tokens": 18,
                          "input_tokens_details": {"cached_tokens": 0}, "output_tokens_details": {"reasoning_tokens": 0}}}
    if name == "anthropic":
        return {"id": "msg-test", "type": "message", "role": "assistant", "model": "test-model",
                "content": [{"type": "text", "text": text}], "stop_reason": "end_turn", "stop_sequence": None,
                "usage": {"input_tokens": 11, "output_tokens": 7}}
    return {"candidates": [{"content": {"role": "model", "parts": [{"text": text}]}, "finishReason": "STOP"}],
            "usageMetadata": {"promptTokenCount": 11, "candidatesTokenCount": 7, "totalTokenCount": 18}}


def make_provider(name, handler):
    options = {"api_key": "test-only", "max_tokens": 2048, "timeout": 1,
               "max_retries": 1 if name == "gemini" else 0}
    if name == "anthropic":
        def anthropic_handler(request):
            response = handler(request)
            return httpx2.Response(response.status_code, json=json.loads(response.content))
        client = httpx2.AsyncClient(transport=httpx2.MockTransport(anthropic_handler))
        model = init_chat_model("test-model", model_provider="anthropic", **options)
        with patch("langchain_anthropic.chat_models._get_default_async_httpx_client", return_value=client):
            # Materialize only the cached test client while transport is replaced.
            model._async_client
    elif name == "openai":
        options.update(use_responses_api=True, store=False,
                       http_async_client=httpx.AsyncClient(transport=httpx.MockTransport(handler)))
        model = init_chat_model("test-model", model_provider="openai", **options)
    else:
        options.update(vertexai=False, client_args={"transport": httpx.MockTransport(handler)})
        model = init_chat_model("test-model", model_provider="google_genai", **options)
    return LangChainProvider(name, CONFIG, chat_model=model)


@pytest.mark.parametrize("name", ["gemini", "openai", "anthropic"])
def test_langchain_structured_requests_usage_generation_and_buffered_stream(name):
    requests = []
    outputs = [DECISION, {"text": "Fact text.", "fact_ids": ["f1"]}, {"text": "Fact text.", "fact_ids": ["f1"]}]

    def handler(request):
        requests.append(json.loads(request.content))
        return httpx.Response(200, json=sdk_response(name, outputs[len(requests) - 1]))

    async def scenario():
        provider = make_provider(name, handler)
        try:
            decision, usage = await provider.classify(CONTEXT)
            assert decision.script_id == "s1" and decision.confidence == 0.95
            assert usage.input_tokens == 11 and usage.output_tokens == 7 and not usage.estimated
            candidate, _ = await provider.generate_candidate(CONTEXT)
            assert candidate.fact_ids == ["f1"]
            chunks = [c async for c in provider.stream_candidate(CONTEXT)]
            assert chunks == [candidate]
            assert await provider.estimate_tokens("hello") > 0
        finally:
            await provider.close()
    asyncio.run(scenario())

    assert len(requests) == 3
    body = requests[0]
    if name == "gemini":
        assert body["generationConfig"]["maxOutputTokens"] == 2048
        assert body["generationConfig"]["responseMimeType"] == "application/json"
    elif name == "openai":
        assert body["max_output_tokens"] == 2048 and body["store"] is False
        assert body["text"]["format"]["type"] == "json_schema"
    else:
        assert body["max_tokens"] == 2048
        assert body["output_config"]["format"]["type"] == "json_schema"


@pytest.mark.parametrize("name", ["gemini", "openai", "anthropic"])
def test_truncation_never_publishes_a_partial_candidate(name):
    def handler(request):
        body = sdk_response(name, DECISION)
        if name == "gemini":
            body["candidates"][0]["finishReason"] = "MAX_TOKENS"
        elif name == "openai":
            body["status"] = "incomplete"
        else:
            body["stop_reason"] = "max_tokens"
        return httpx.Response(200, json=body)
    async def scenario():
        provider = make_provider(name, handler)
        try:
            with pytest.raises(ProviderError):
                await provider.classify(CONTEXT)
        finally:
            await provider.close()
    asyncio.run(scenario())


@pytest.mark.parametrize("name", ["gemini", "openai", "anthropic"])
@pytest.mark.parametrize("status,code", [(429, "QUOTA_EXCEEDED"), (500, "LLM_PROVIDER_ERROR")])
def test_errors_are_sanitized_and_not_retried(name, status, code, caplog):
    calls = []
    def handler(request):
        calls.append(request)
        return httpx.Response(status, json={"error": {"message": "secret-api-key and private prompt", "type": "api_error", "code": status}})
    async def scenario():
        provider = make_provider(name, handler)
        try:
            with pytest.raises(ProviderError) as error:
                await provider.classify(CONTEXT)
            assert str(error.value) == code
        finally:
            await provider.close()
    asyncio.run(scenario())
    assert len(calls) == 1
    assert "secret-api-key" not in caplog.text and "private prompt" not in caplog.text


@pytest.mark.parametrize("name", ["gemini", "openai", "anthropic"])
def test_malformed_structured_outputs_fail_closed(name):
    def handler(request):
        body = sdk_response(name, {**DECISION, "route": "send_customer_message"})
        return httpx.Response(200, json=body)
    async def scenario():
        provider = make_provider(name, handler)
        try:
            with pytest.raises(ProviderError):
                await provider.classify(CONTEXT)
        finally:
            await provider.close()
    asyncio.run(scenario())


def test_timeout_and_budget_do_not_retry():
    async def scenario():
        chain = SimpleNamespace(ainvoke=AsyncMock(side_effect=TimeoutError("secret")))
        model = SimpleNamespace(with_structured_output=Mock(return_value=chain))
        provider = LangChainProvider("openai", CONFIG, model)
        with pytest.raises(ProviderError, match="LLM_TIMEOUT"):
            await provider.classify(CONTEXT)
        assert chain.ainvoke.await_count == 1
        provider.max_input_tokens = 1
        with pytest.raises(ProviderError, match="INPUT_BUDGET_EXCEEDED"):
            await provider.classify(CONTEXT)
        assert chain.ainvoke.await_count == 1
    asyncio.run(scenario())


def test_factory_key_precedence_missing_key_and_safe_configuration(monkeypatch):
    with pytest.raises(RuntimeError, match="requires a server-side API key"):
        get_provider("gemini", ProviderConfig())
    monkeypatch.setenv("AI_PROVIDER", "gemini")
    monkeypatch.setenv("AI_API_KEY", "generic-test")
    monkeypatch.setenv("GEMINI_API_KEY", "specific-test")
    with patch("hexta_ai.providers.langchain.LangChainProvider") as constructor:
        provider_from_env()
        assert constructor.call_args.args[1].api_key.get_secret_value() == "specific-test"
        assert "specific-test" not in repr(constructor.call_args.args[1])
    from hexta_ai.providers.factory import AIConfigError, configured_provider
    monkeypatch.setenv("AI_TIMEOUT", "secret-invalid-value")
    with pytest.raises(AIConfigError, match="AI_TIMEOUT") as error:
        configured_provider()
    assert "secret-invalid-value" not in str(error.value)
    assert provider_from_env().name == "disabled"
    monkeypatch.setenv("AI_PROVIDER", "unknown")
    with pytest.raises(AIConfigError, match="AI_PROVIDER must be one of"):
        configured_provider()
    assert provider_from_env().name == "disabled"


@pytest.mark.parametrize("name", ["gemini", "openai", "anthropic"])
def test_factory_builds_langchain_models_with_bounded_calls_and_no_retry(name):
    from langchain_core.language_models.chat_models import BaseChatModel

    async def scenario():
        provider = get_provider(name, CONFIG)
        try:
            model = provider.chat_model
            assert isinstance(model, BaseChatModel)
            # Google's integration counts total attempts; the other two count retries.
            assert model.max_retries == (1 if name == "gemini" else 0)
            if name == "gemini":
                assert model.max_output_tokens == CONFIG.max_output_tokens
                assert model.timeout == CONFIG.timeout and model.vertexai is False
            elif name == "openai":
                assert model.max_tokens == CONFIG.max_output_tokens
                assert model.request_timeout == CONFIG.timeout and model.store is False
            else:
                assert model.max_tokens == CONFIG.max_output_tokens
                assert model.default_request_timeout == CONFIG.timeout
        finally:
            await provider.close()
    asyncio.run(scenario())


@pytest.mark.parametrize("catalog", [False, True])
def test_anthropic_answer_caches_stable_leading_parts_and_reports_cached_tokens(catalog):
    requests = []
    answer = {"kind": "answer", "text": "Dạ giá 250.000đ ạ.", "cited_source_ids": ["product:polo"],
              "confidence": 0.9, "needs_human": False}

    def handler(request):
        requests.append(json.loads(request.content))
        body = sdk_response("anthropic", answer)
        body["usage"].update(cache_read_input_tokens=640, cache_creation_input_tokens=0)
        return httpx.Response(200, json=body)

    knowledge = [{"id": "product:polo", "title": "Áo polo", "text": "Giá 250.000đ", "attributes": {}}]
    session = {"conversation_summary": "Khách: hỏi áo polo xanh size L",
               "conversation": [{"role": "user", "text": "còn màu đen không"}]}
    question = {"customer_message": "giá bao nhiêu", "constraints": []}
    # The graph puts a whole catalog first; searched knowledge follows the session.
    context = ({"knowledge": knowledge, **session, **question} if catalog
               else {**session, "knowledge": knowledge, **question})

    async def scenario():
        provider = make_provider("anthropic", handler)
        try:
            result, usage = await provider.answer(context)
        finally:
            await provider.close()
        return result, usage

    result, usage = asyncio.run(scenario())
    assert result.cited_source_ids == ["product:polo"] and usage.cached_input_tokens == 640
    blocks = requests[0]["messages"][0]["content"]
    parts = [json.loads(b["text"]) for b in blocks]
    assert all(b["cache_control"] == {"type": "ephemeral"} for b in blocks[:-1]) and "cache_control" not in blocks[-1]
    if catalog:
        assert parts == [{"knowledge": knowledge}, session, question]
    else:
        assert parts == [session, {"knowledge": knowledge, **question}]
    assert requests[0]["system"][0]["cache_control"] == {"type": "ephemeral"}


def test_session_split_applies_only_to_anthropic_and_only_with_a_session():
    provider = LangChainProvider("openai", CONFIG, chat_model=Mock())
    payload = json.dumps({"conversation": [{"role": "user", "text": "hi"}], "knowledge": []})
    assert provider.user_message(payload).content == payload
    anthropic = LangChainProvider("anthropic", CONFIG, chat_model=Mock())
    empty = json.dumps({"conversation_summary": "", "conversation": [], "knowledge": []})
    assert anthropic.user_message(empty).content == empty
    # Knowledge alone (first question of a chat) is still its own cached block.
    first = json.dumps({"knowledge": [{"id": "product:a"}], "conversation_summary": "", "conversation": [],
                        "customer_message": "giá?"})
    blocks = anthropic.user_message(first).content
    assert [json.loads(b["text"]) for b in blocks] == [
        {"knowledge": [{"id": "product:a"}]}, {"conversation_summary": "", "conversation": [], "customer_message": "giá?"}]
    assert "cache_control" in blocks[0] and "cache_control" not in blocks[1]


def test_anthropic_caches_shop_instructions_with_the_catalog_before_the_session():
    provider = LangChainProvider("anthropic", CONFIG, chat_model=Mock())
    payload = json.dumps({"shop_instructions": "Xưng em.", "knowledge": [{"id": "product:a"}],
                          "conversation_summary": "", "conversation": [{"role": "user", "text": "hi"}],
                          "customer_message": "giá?"})
    blocks = provider.user_message(payload).content
    assert [json.loads(b["text"]) for b in blocks] == [
        {"shop_instructions": "Xưng em.", "knowledge": [{"id": "product:a"}]},
        {"conversation_summary": "", "conversation": [{"role": "user", "text": "hi"}]},
        {"customer_message": "giá?"}]
    assert ["cache_control" in b for b in blocks] == [True, True, False]
    # Search path: instructions alone lead; searched knowledge stays with the question.
    payload = json.dumps({"shop_instructions": "Xưng em.", "conversation_summary": "",
                          "conversation": [{"role": "user", "text": "hi"}], "knowledge": [{"id": "product:a"}],
                          "customer_message": "giá?"})
    blocks = provider.user_message(payload).content
    assert json.loads(blocks[0]["text"]) == {"shop_instructions": "Xưng em."}
    assert json.loads(blocks[2]["text"]) == {"knowledge": [{"id": "product:a"}], "customer_message": "giá?"}
