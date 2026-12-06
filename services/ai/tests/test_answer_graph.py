"""Jev-routed graph: fallbacks, knowledge answers, structured answer validation and handoffs."""

import asyncio
import json
import re

import pytest
from pydantic import ValidationError

from hexta_ai.graph import PreviewRequest, build_graph, price_template
from hexta_ai.knowledge.models import KnowledgeItem
from hexta_ai.providers.base import BaseAIProvider, Candidate, Classification, GroundedAnswer, ProviderError, Usage
from hexta_ai.providers.fake import FakeProvider
from hexta_ai.routing.jev import JevUnavailable
from tests.fakes import MemoryKnowledge, fake_router, jev_response

PRODUCT = {"id": "product:polo", "title": "Áo Polo Dry-Fit",
           "text": "Áo Polo Dry-Fit, chất liệu co giãn. Hotline 0912 345 678.",
           "attributes": {"price": "299.000đ", "stock": "15", "variant": "Mặc định"}}


class AnswerProvider(BaseAIProvider):
    name = "anthropic"
    model = "claude-sonnet-5-5"
    simulated = False

    def __init__(self, answer=None, error=None):
        self.result = answer
        self.error = error
        self.contexts = []
        self.classified = 0

    async def classify(self, context):
        self.classified += 1
        return Classification(route="human", script_id=None, confidence=1), Usage()

    async def generate_candidate(self, context):
        return Candidate(text="unused", fact_ids=[]), Usage()

    async def answer(self, context):
        self.contexts.append(context)
        if self.error:
            raise self.error
        return self.result, Usage(input_tokens=100, output_tokens=20)


TEMPLATE = re.compile(r"^Dạ .+ giá \d{1,3}(?:\.\d{3})*đ ạ\.$")
POLO_TEMPLATE = "Dạ Áo Polo Dry-Fit giá 299.000đ ạ."


def never_model_text(result, text):
    """Owner decision 2026-12-03: only the service-filled template auto-sends, never the model's own reply."""
    assert result.reason != "knowledge_answer" or (result.text != text and TEMPLATE.match(result.text)), result.text


def good(**changes):
    return GroundedAnswer(**({"kind": "answer", "text": "Dạ áo Polo Dry-Fit giá 299.000đ, shop còn 15 cái ạ.",
                              "cited_source_ids": ["product:polo"], "confidence": 0.9, "needs_human": False} | changes))


def request(**changes):
    return PreviewRequest(**({"message": "áo polo giá bao nhiêu, sdt mình 0987 654 321", "tenant_id": "tenant1",
                              "allow_knowledge_answer": True,
                              "scripts": [{"id": "v1", "trigger": "phí ship", "text": "Phí ship 30.000đ.", "active": True}],
                              "history": [{"role": "user", "text": "mail mình a.b@gmail.com"}]} | changes))


def run(provider, value=None, *, jev=None, knowledge=None):
    router, client = fake_router(jev or jev_response("answer", 0.9))
    graph = build_graph(provider, router=router, knowledge=knowledge if knowledge is not None else MemoryKnowledge([PRODUCT]),
                        simulated=False)
    state = asyncio.run(graph.ainvoke({"request": value or request()}))
    assert state["steps"] == state["result"].steps
    return state["result"], client


def test_grounded_answer_is_generated_cited_and_requires_review():
    provider = AnswerProvider(good())
    knowledge = MemoryKnowledge([PRODUCT])
    result, _ = run(provider, knowledge=knowledge)
    assert result.route == "generate" and result.candidate_kind == "generated" and result.requires_review
    assert result.cited_source_ids == ["product:polo"] and result.confidence == 0.9
    assert result.router == "jev" and result.router_model == "jev-1.14.0" and result.route_probability == 0.9
    assert result.steps == ["validate_input", "prepare_context", "classify_intent", "retrieve_knowledge",
                            "answer_candidate", "validate_output"]
    assert result.usage.input_tokens == 100 and provider.classified == 0
    # Claude sees knowledge first, then conversation and message, without customer phone/email.
    context = provider.contexts[0]
    assert list(context) == ["conversation_summary", "conversation", "knowledge", "customer_message"]
    sent = json.dumps(context, ensure_ascii=False)
    assert "0987" not in sent and "a.b@gmail.com" not in sent and "299.000đ" in sent
    assert knowledge.queries[0][0] == "tenant1" and "0987" not in knowledge.queries[0][1]
    assert knowledge.queries[0][2] == {"v1"}


@pytest.mark.parametrize("answer,reason,handoff", [
    (good(needs_human=True), "model_requested_human", "insufficient_information"),
    (good(cited_source_ids=[]), "ungrounded_answer", "insufficient_information"),
    (good(cited_source_ids=["product:other"]), "ungrounded_answer", "insufficient_information"),
    (good(cited_source_ids=["product:polo", "product:polo"]), "ungrounded_answer", "insufficient_information"),
    (good(confidence=0.5), "low_answer_confidence", "insufficient_information"),
    (good(text="Dạ áo giá 250.000đ ạ."), "ungrounded_number", "insufficient_information"),
    (good(text="Dạ còn 99 cái ạ."), "ungrounded_number", "insufficient_information"),
    (good(text="x" * 2001), "invalid_answer_output", "ai_error"),
    (good(text=""), "invalid_answer_output", "ai_error"),
    (good(text="Giá {price} ạ"), "unresolved_script_variables", "ai_error"),
])
def test_invalid_answers_become_handoffs(answer, reason, handoff):
    result, _ = run(AnswerProvider(answer))
    assert result.route == "human" and result.reason == reason and result.handoff_reason == handoff
    assert result.text is None and result.candidate_kind == "handoff" and not result.requires_review
    assert result.needs_human and result.cited_source_ids == []


@pytest.mark.parametrize("code", ["LLM_REFUSAL", "LLM_TIMEOUT", "QUOTA_EXCEEDED", "LLM_INVALID_OUTPUT",
                                  "INPUT_BUDGET_EXCEEDED", "LLM_PROVIDER_ERROR"])
def test_provider_refusals_and_errors_are_handoff_candidates(code):
    result, _ = run(AnswerProvider(error=ProviderError(code)))
    assert result.route == "human" and result.handoff_reason == "ai_error"
    assert result.reason == f"answer_{code.lower()}"


def test_numbers_in_the_question_and_tenant_hotline_are_allowed():
    text = "Dạ size 42 áo Polo giá 299.000đ, gọi hotline 0912 345 678 ạ."
    result, _ = run(AnswerProvider(good(text=text)), request(message="size 42 giá bao nhiêu"))
    assert result.route == "generate" and result.text == text


TEE = {"id": "product:tee", "title": "Áo Thun Basic", "text": "Áo Thun Basic cotton.",
       "attributes": {"price": "159.000đ", "stock": "0"}}
SHIP = {"id": "document:ship", "title": "Chính sách giao hàng", "text": "Đơn từ 500.000đ được miễn phí giao hàng.",
        "attributes": {}}


VARIANTS = {"id": "product:variants", "title": "Áo Polo Dry-Fit", "text": "Phân loại: M, L",
            "attributes": {"sku": "P-M", "price": "299.000", "stock": "15", "sku_2": "P-L", "price_2": "349.000",
                           "stock_2": "0"}}
NOSTOCK = {"id": "product:nostock", "title": "Áo Thun Basic", "text": "Áo Thun Basic.", "attributes": {"price": "159.000"}}
PRICES = {"id": "document:prices", "title": "Bảng giá", "text": "Áo Polo Dry-Fit: 299.000đ. Áo Thun Basic: 159.000đ.",
          "attributes": {}}
FLAT = {"id": "document:flat", "title": "Phí ship", "text": "Phí ship toàn quốc 30.000đ.", "attributes": {}}
POLO_SHORT = {"id": "product:polo2", "title": "Áo Polo", "text": "Áo Polo cơ bản.", "attributes": {"price": "199.000đ"}}


TEE_FULL = {"id": "product:teefull", "title": "Áo Thun Basic", "text": "Danh mục: Áo phông\nPhân loại: M (SKU AT-M)",
            "attributes": {"sku": "AT-M", "price": "159.000", "stock": "0"}}
FAQ = {"id": "document:faq", "title": "Câu hỏi thường gặp", "text": "Shop luôn có sẵn hàng mẫu mới.", "attributes": {}}
OLD_PRICE = {"id": "product:sale", "title": "Áo Khoác Gió", "text": "Giá cũ 350.000đ, nay giảm.",
             "attributes": {"sku": "K-1", "price": "299.000", "stock": "4"}}


@pytest.mark.parametrize("text,cited,retrieved,reason", [
    # One cited product, named, with its own price and stock; a cited document gives context only.
    ("Dạ áo Polo Dry-Fit giá 299.000đ, shop còn 15 cái ạ.", ["product:polo"], [PRODUCT, SHIP], "knowledge_answer"),
    ("Dạ áo Polo Dry-Fit giá 299.000đ, freeship theo chính sách ạ.", ["product:polo", "document:ship"],
     [PRODUCT, SHIP], "knowledge_answer"),
    # A document with a single number may be quoted when no product was retrieved.
    ("Dạ phí ship toàn quốc 30.000đ ạ.", ["document:flat"], [FLAT, SHIP], "knowledge_answer"),
    # A product answer may not borrow a number from a cited document or from its description.
    ("Dạ áo Polo Dry-Fit giá 299.000đ; đơn từ 500.000đ được freeship ạ.", ["product:polo", "document:ship"],
     [PRODUCT, SHIP], "knowledge_answer_review"),
    ("Dạ áo khoác gió giá 350.000đ ạ.", ["product:sale"], [OLD_PRICE], "knowledge_answer_review"),
    # Several cited products: a number could be borrowed from another product, whatever the wording.
    ("Dạ áo Polo Dry-Fit giá 299.000đ và áo thun basic giá 159.000đ ạ.", ["product:polo", "product:tee"],
     [PRODUCT, TEE], "knowledge_answer_review"),
    ("Dạ áo thun basic có sẵn, còn 159.000đ là giá của áo Polo Dry-Fit ạ.", ["product:tee", "product:polo"],
     [PRODUCT, TEE], "knowledge_answer_review"),
    # One cited product whose numbers describe another retrieved product, or an answer that never names it.
    ("Dạ áo thun basic giá 299.000đ, shop còn 15 cái ạ.", ["product:polo"], [PRODUCT, TEE], "knowledge_answer_review"),
    ("Dạ áo Polo Dry-Fit giá 199.000đ ạ.", ["product:polo2"], [POLO_SHORT, PRODUCT], "knowledge_answer_review"),
    ("Dạ áo Polo Dry-Fit giá 299.000đ, áo thun cũng giá 299.000đ và còn hàng ạ.", ["product:polo"], [PRODUCT, TEE],
     "knowledge_answer_review"),
    # Another retrieved product named by its category or SKU.
    ("Dạ áo Polo Dry-Fit giá 299.000đ, áo phông cũng giá 299.000đ ạ.", ["product:polo"], [PRODUCT, TEE_FULL],
     "knowledge_answer_review"),
    ("Dạ áo Polo Dry-Fit giá 299.000đ, mã AT-M cũng vậy ạ.", ["product:polo"], [PRODUCT, TEE_FULL],
     "knowledge_answer_review"),
    # Words shared with the other product's title ("áo") do not hold a correct answer.
    ("Dạ áo Polo Dry-Fit giá 299.000đ, shop còn 15 cái ạ.", ["product:polo"], [PRODUCT, TEE], "knowledge_answer"),
    ("Dạ mẫu này giá 299.000đ ạ.", ["product:polo"], [PRODUCT], "knowledge_answer_review"),
    # A product was retrieved but only a document is cited: the stock rule cannot be dodged.
    ("Dạ áo thun basic bên shop còn hàng ạ.", ["document:faq"], [TEE, FAQ], "knowledge_answer_review"),
    # Out of stock, unknown stock and variants.
    ("Dạ áo thun basic giá 159.000đ, còn hàng ạ.", ["product:tee"], [TEE], "knowledge_answer_review"),
    ("Dạ áo thun basic giá 159.000đ, còn hàng ạ.", ["product:nostock"], [NOSTOCK], "knowledge_answer_review"),
    ("Dạ áo Polo Dry-Fit size L giá 349.000đ, còn hàng ạ.", ["product:variants"], [VARIANTS], "knowledge_answer_review"),
    ("Dạ áo Polo Dry-Fit size L giá 299.000đ ạ.", ["product:variants"], [VARIANTS], "knowledge_answer_review"),
    ("Áo thun basic size M hết\n159.000đ áo Polo Dry-Fit ạ", ["product:polo", "product:tee"], [PRODUCT, TEE],
     "knowledge_answer_review"),
    # A price list document (several numbers), alone or next to a product.
    ("Dạ áo Polo Dry-Fit giá 159.000đ ạ.", ["document:prices"], [PRICES], "knowledge_answer_review"),
    ("Dạ áo Polo Dry-Fit giá 159.000đ ạ.", ["product:polo", "document:prices"], [PRODUCT, PRICES],
     "knowledge_answer_review"),
])
def test_model_text_never_auto_sends(text, cited, retrieved, reason):
    # The old lexical attribution expectations (reason) no longer decide anything: whatever the model wrote, only the
    # template can auto-send, and it is filled from the cited product's own data.
    result, _ = run(AnswerProvider(good(text=text, cited_source_ids=cited)), knowledge=MemoryKnowledge(retrieved))
    assert result.route == "generate" and result.requires_review
    never_model_text(result, text)


def test_numbers_only_from_the_message_and_masked_contacts_are_review_only():
    # Grounded for review, but a number that only the customer wrote is never auto-sent.
    result, _ = run(AnswerProvider(good(text="Dạ size 42 áo Polo giá 299.000đ ạ.")), request(message="size 42 giá bao nhiêu"))
    assert result.route == "generate" and result.reason == "knowledge_answer_review"
    # A contact not in the knowledge is masked, and masked text is never auto-sent.
    result, _ = run(AnswerProvider(good(text="Dạ áo Polo giá 299.000đ, liên hệ a.b@gmail.com ạ.")))
    assert result.route == "generate" and "a.b@gmail.com" not in result.text
    never_model_text(result, "Dạ áo Polo giá 299.000đ, liên hệ a.b@gmail.com ạ.")
    # Decomposed (NFD) text that masks nothing is not mistaken for a masked answer.
    import unicodedata
    nfd = unicodedata.normalize("NFD", "Dạ áo Polo Dry-Fit giá 299.000đ ạ.")
    result, _ = run(AnswerProvider(good(text=nfd)), request(message="áo polo dry-fit giá bao nhiêu"))
    assert result.reason == "knowledge_answer_review" and result.text == unicodedata.normalize("NFC", nfd)
    # The tenant hotline from the knowledge is kept in the reply staff review.
    result, _ = run(AnswerProvider(good(text="Dạ áo Polo Dry-Fit giá 299.000đ, hotline 0912 345 678 ạ.")))
    assert result.reason == "knowledge_answer_review" and "0912 345 678" in result.text


def test_clarify_from_model_requires_review():
    result, _ = run(AnswerProvider(good(kind="clarify", text="Bạn muốn hỏi size nào ạ?", cited_source_ids=[])))
    assert result.route == "clarify" and result.candidate_kind == "clarify" and result.requires_review


def test_missing_or_failing_knowledge_never_calls_the_model():
    provider = AnswerProvider(good())
    result, _ = run(provider, knowledge=MemoryKnowledge([]))
    assert (result.route, result.reason, result.handoff_reason) == ("human", "knowledge_insufficient", "insufficient_information")
    result, _ = run(provider, knowledge=MemoryKnowledge([PRODUCT], tenant="other"))
    assert result.reason == "knowledge_insufficient"
    result, _ = run(provider, knowledge=MemoryKnowledge(error=RuntimeError("db secret")))
    assert (result.reason, result.handoff_reason) == ("knowledge_retrieval_failed", "ai_error")
    assert provider.contexts == []


def test_caller_facts_ground_answers_without_a_store():
    provider = AnswerProvider(good(text="Dạ shop mở cửa 8h đến 22h ạ.", cited_source_ids=["fact:hours"]))
    value = request(facts=[{"id": "hours", "text": "Mở cửa 8h đến 22h."}])
    router, _ = fake_router(jev_response("answer"))
    graph = build_graph(provider, router=router, knowledge=None, simulated=False)
    result = asyncio.run(graph.ainvoke({"request": value}))["result"]
    # Without a knowledge service Jev's answer route is not enabled at all.
    assert result.route == "human" and result.reason == "knowledge_unavailable"
    result, _ = run(provider, value, knowledge=MemoryKnowledge([]))
    assert result.route == "generate" and result.cited_source_ids == ["fact:hours"]


def test_answer_route_requires_caller_opt_in():
    provider = AnswerProvider(good())
    result, _ = run(provider, request(allow_knowledge_answer=False))
    assert (result.route, result.reason, result.handoff_reason) == ("human", "knowledge_answer_not_enabled", "business_review")
    assert provider.contexts == []


def test_jev_script_route_renders_active_script():
    result, _ = run(AnswerProvider(), jev=jev_response("script", script="s1"))
    assert result.route == "script" and result.script_id == "v1" and result.candidate_kind == "script"
    assert not result.requires_review and result.reason == "jev_script_match"


@pytest.mark.parametrize("error", ["jev_timeout", "jev_rate_limited", "jev_auth", "jev_invalid_output"])
def test_jev_failure_falls_back_to_deterministic_then_human_without_paid_calls(error):
    provider = AnswerProvider(good())
    router, _ = fake_router(error=JevUnavailable(error))
    graph = build_graph(provider, router=router, knowledge=MemoryKnowledge([PRODUCT]), simulated=False)
    result = asyncio.run(graph.ainvoke({"request": request()}))["result"]
    assert (result.route, result.router, result.router_fallback_reason) == ("human", "deterministic", error)
    assert result.reason == "router_uncertain" and result.handoff_reason == "insufficient_information"
    assert provider.classified == 0 and provider.contexts == []
    exact = asyncio.run(graph.ainvoke({"request": request(message="phí ship")}))["result"]
    assert exact.route == "script" and exact.script_id == "v1" and exact.router == "deterministic"


def test_low_probability_falls_back():
    result, _ = run(AnswerProvider(good()), jev=jev_response("answer", 0.3))
    assert result.route == "human" and result.router_fallback_reason == "jev_low_probability"


def test_jev_human_and_customer_request_routes():
    result, _ = run(AnswerProvider(), jev=jev_response("answer", 0.9, wants_human=0.9))
    assert result.handoff_reason == "customer_requested_staff" and result.needs_human
    result, _ = run(AnswerProvider(), jev=jev_response("clarify", 0.9))
    assert result.route == "clarify" and not result.requires_review and result.text


def test_jev_disabled_keeps_existing_provider_path():
    provider = FakeProvider()
    result = asyncio.run(build_graph(provider).ainvoke({"request": request(message="phí ship")}))["result"]
    assert result.route == "script" and result.router == "deterministic" and result.router_fallback_reason == "jev_disabled"
    result = asyncio.run(build_graph(provider).ainvoke({"request": request()}))["result"]
    assert result.route == "human" and result.reason == "no_unique_active_script_fake_model_only"


def test_any_real_component_makes_runs_paid_for_recovery(monkeypatch):
    from fastapi.testclient import TestClient

    from hexta_ai.app import RuntimeProfile, create_app
    fake = FakeProvider()
    router, client = fake_router()
    assert RuntimeProfile(fake, None, None).simulated
    assert RuntimeProfile(fake, None, MemoryKnowledge()).simulated
    assert not RuntimeProfile(fake, router, None).simulated
    real_embeddings = MemoryKnowledge()
    real_embeddings.simulated = False
    assert not RuntimeProfile(fake, None, real_embeddings).simulated
    monkeypatch.setenv("AI_GRPC_ENABLED", "false")
    with TestClient(create_app("mock-service-token-at-least-24-chars", fake, router=router, knowledge=None)) as app:
        assert app.get("/health/live").json()["simulated"] is False
    assert client.closed


def test_jev_reads_the_whole_session_not_the_model_summary():
    # 20 earlier messages: the answer prompt keeps 12 verbatim and summarizes the rest; Jev gets all 20 itself.
    history = [{"role": "user", "text": "đơn hôm qua giao sai màu"},
               *[{"role": "assistant" if i % 2 else "user", "text": f"tin {i}"} for i in range(19)]]
    _, client = run(AnswerProvider(good()), request(history=history))
    state = client.calls[0]["state"]
    assert len(state["recent_messages"]) == 20 and "earlier_customer_messages" not in state
    assert state["recent_messages"][0] == {"from": "customer", "text": "đơn hôm qua giao sai màu"}
    assert "summary" not in json.dumps(state)


def test_fake_provider_answers_offline_from_knowledge():
    result, _ = run(FakeProvider(), request(message="áo polo dry-fit giá bao nhiêu"))
    assert result.route == "generate" and result.cited_source_ids == ["product:polo"]
    # The offline fake never flags a price question, so its extractive reply waits for staff.
    assert result.requires_review and result.candidate_kind == "generated" and result.reason == "knowledge_answer_review"


def test_small_catalog_is_sent_whole_first_without_search():
    other = {"id": "product:jean", "title": "Quần Jean", "text": "Quần Jean slim fit.\nDanh mục: Thời trang nam",
             "attributes": {"price": "450.000đ", "stock": "3"}}
    knowledge = MemoryKnowledge([PRODUCT, other], full=True)
    provider = AnswerProvider(good())
    result, _ = run(provider, request(message="áo polo dry-fit giá bao nhiêu"), knowledge=knowledge)
    assert result.route == "generate" and result.reason == "knowledge_answer_review"
    assert knowledge.queries == [] and knowledge.catalogs == [("tenant1", {"v1"})]
    context = provider.contexts[0]
    assert next(iter(context)) == "knowledge"
    assert [k["id"] for k in context["knowledge"]] == ["product:polo", "product:jean"]


def test_catalog_answer_naming_a_product_the_question_is_about_stays_review_only():
    other = {"id": "product:thun", "title": "Áo Thun Polo", "text": "Áo Thun Polo cotton.",
             "attributes": {"price": "199.000đ", "stock": "4"}}
    text = "Dạ áo Polo Dry-Fit giá 299.000đ, shop còn 15 cái ạ, mẫu áo thun thì khác ạ."
    result, _ = run(AnswerProvider(good(text=text)), knowledge=MemoryKnowledge([PRODUCT, other], full=True))
    assert result.route == "generate" and result.reason == "knowledge_answer_review"


def test_document_answers_wait_for_staff():
    policy = {"id": "document:ship", "title": "Phí ship", "text": "Phí ship toàn quốc 30.000đ.", "attributes": {}}
    answer = good(text="Dạ phí ship toàn quốc là 30.000đ ạ.", cited_source_ids=["document:ship"])
    result, _ = run(AnswerProvider(answer), request(message="phí ship bao nhiêu"),
                    knowledge=MemoryKnowledge([PRODUCT, policy], full=True))
    assert result.route == "generate" and result.reason == "knowledge_answer_review"
    assert result.text == "Dạ phí ship toàn quốc là 30.000đ ạ."


def test_search_keeps_the_session_first():
    knowledge = MemoryKnowledge([PRODUCT])
    provider = AnswerProvider(good())
    result, _ = run(provider, knowledge=knowledge)
    assert result.route == "generate" and len(knowledge.catalogs) == 1 and len(knowledge.queries) == 1
    assert next(iter(provider.contexts[0])) == "conversation_summary"


class BudgetProvider(AnswerProvider):
    """Rejects contexts holding more than one product, as the input budget would for a large catalog."""

    async def answer(self, context):
        self.contexts.append(context)
        if len(context["knowledge"]) > 1:
            raise ProviderError("INPUT_BUDGET_EXCEEDED")
        return self.result, Usage(input_tokens=100, output_tokens=20)


def test_catalog_over_the_input_budget_falls_back_to_search():
    other = {"id": "product:jean", "title": "Quần Jean", "text": "Quần Jean.", "attributes": {"price": "450.000đ"}}

    class Both(MemoryKnowledge):
        async def retrieve(self, tenant, query, *, active_script_ids, context_query=None, tags=None):
            self.queries.append(query)
            return [KnowledgeItem(**PRODUCT)]

    knowledge = Both([PRODUCT, other], full=True)
    provider = BudgetProvider(good())
    result, _ = run(provider, knowledge=knowledge)
    assert result.route == "generate" and result.cited_source_ids == ["product:polo"]
    assert len(provider.contexts) == 2 and len(knowledge.queries) == 1
    assert next(iter(provider.contexts[1])) == "conversation_summary"


def test_simulated_provider_never_uses_the_catalog():
    knowledge = MemoryKnowledge([PRODUCT], full=True)
    run(FakeProvider(), knowledge=knowledge)
    assert knowledge.catalogs == []


def test_empty_catalog_hands_off_without_a_model_call():
    provider = AnswerProvider(good())
    result, _ = run(provider, knowledge=MemoryKnowledge([], full=True))
    assert result.route == "human" and provider.contexts == []


def catalog_result(items, text, message, cited="product:polo"):
    answer = good(text=text, cited_source_ids=[cited])
    return run(AnswerProvider(answer), request(message=message, history=[]),
               knowledge=MemoryKnowledge(items, full=True))[0]


def test_catalog_answer_naming_an_unasked_product_stays_review_only():
    maxi = {"id": "product:maxi", "title": "Đầm Maxi Đi Biển", "text": "Đầm Maxi Đi Biển.",
            "attributes": {"price": "590.000đ", "stock": "0"}}
    text = "Dạ áo Polo Dry-Fit giá 299.000đ, shop còn 15 cái ạ. Đầm maxi bên em cũng còn hàng ạ."
    result = catalog_result([PRODUCT, maxi], text, "áo polo dry-fit giá bao nhiêu")
    assert result.reason == "knowledge_answer_review"


def test_catalog_answer_suggesting_a_colour_variant_on_a_vague_follow_up_stays_review_only():
    black = {"id": "product:den", "title": "Áo Polo Dry-Fit Đen", "text": "Áo Polo Dry-Fit Đen.",
             "attributes": {"price": "299.000đ", "stock": "0"}}
    text = "Dạ áo Polo Dry-Fit giá 299.000đ, shop còn 15 cái ạ, có cả màu đen nữa ạ."
    never_model_text(catalog_result([PRODUCT, black], text, "còn màu khác không em"), text)


def test_catalog_category_question_picking_one_product_stays_review_only():
    sneaker = {"id": "product:sneaker", "title": "Sneaker Trắng Basic", "text": "Sneaker Trắng Basic\nDanh mục: Giày",
               "attributes": {"price": "450.000đ", "stock": "4"}}
    sandal = {"id": "product:sandal", "title": "Sandal Quai Hậu", "text": "Sandal Quai Hậu\nDanh mục: Giày",
              "attributes": {"price": "250.000đ", "stock": "2"}}
    text = "Dạ có ạ, giày Sneaker Trắng Basic giá 450.000đ, còn 4 đôi ạ."
    result = catalog_result([sneaker, sandal], text, "shop có giày không ạ", cited="product:sneaker")
    assert result.reason == "knowledge_answer_review"  # The customer named no product.


def test_catalog_document_answer_to_a_product_question_stays_review_only():
    policy = {"id": "document:ship", "title": "Phí ship", "text": "Phí ship toàn quốc 30.000đ.", "attributes": {}}
    result = catalog_result([PRODUCT, policy], "Dạ áo polo còn hàng, phí ship 30.000đ ạ.", "áo polo còn không",
                            cited="document:ship")
    assert result.reason == "knowledge_answer_review"


def product(pid, title, price, stock, text="", **attributes):
    # Go sends a single variant's name as the "variant" attribute.
    if not any(k.endswith("_2") for k in attributes):
        attributes.setdefault("variant", "Mặc định")
    return {"id": f"product:{pid}", "title": title, "text": f"{title}\n{text}".strip(),
            "attributes": {"price": price, "stock": stock, **attributes}}


TEE80 = product("tee", "Áo Thun Basic", "150000", "80", "Danh mục: Áo phông", sku="AT-01")
OXFORD = product("oxford", "Sơ Mi Oxford", "350000", "12", "Danh mục: Áo sơ mi")
SHIP1 = {"id": "document:ship1", "title": "Phí ship", "text": "Phí ship toàn quốc 30.000đ.", "attributes": {}}
POLO_C = product("polo", "Áo Polo Dry-Fit", "299.000đ", "15", "Danh mục: Áo", sku="PDF")


@pytest.mark.parametrize("items,message,history,text,cited", [
    # A stock count reused as a price or a discount, or a price magnitude made up from stock digits.
    ([TEE80, OXFORD, SHIP1], "Áo thun basic giá bao nhiêu shop?", [], "Dạ Áo Thun Basic giá 80k ạ, chị đặt luôn nhé.",
     "product:tee"),
    ([TEE80, OXFORD], "Áo thun basic giá bao nhiêu shop?", [], "Dạ Áo Thun Basic giá 80 nghìn ạ.", "product:tee"),
    ([product("jk", "Áo Khoác Gió", "1200000", "12", "Danh mục: Áo khoác"), TEE80], "Áo khoác gió giá bao nhiêu?", [],
     "Dạ Áo Khoác Gió giá 12 triệu ạ.", "product:jk"),
    ([product("tee", "Áo Thun Basic", "150000", "50"), OXFORD], "Áo thun basic giá sao shop?", [],
     "Dạ Áo Thun Basic đang giảm 50%, chỉ còn 150.000đ ạ.", "product:tee"),
    # Negative availability for an in-stock product.
    ([TEE80, OXFORD, SHIP1], "Áo thun basic còn hàng không shop?", [], "Dạ Áo Thun Basic hiện bên em hết hàng rồi ạ.",
     "product:tee"),
    # The customer asked about another product, which the answer only refers to ("mẫu chị hỏi", "mẫu đó").
    ([TEE80, OXFORD, SHIP1], "Sơ mi Oxford giá sao shop?", [],
     "Dạ mẫu chị hỏi giá 150.000đ, còn hàng ạ. Chị tham khảo thêm Áo Thun Basic nhé.", "product:tee"),
    ([TEE80, OXFORD, SHIP1], "Sơ mi Oxford còn không shop?", [],
     "Dạ mẫu chị hỏi bên em tạm hết hàng ạ, chị xem Áo Thun Basic giá 150.000đ nhé.", "product:tee"),
    ([TEE80, OXFORD, SHIP1], "Giá bao nhiêu vậy shop?", [{"role": "user", "text": "Shop ơi sơ mi oxford còn không?"}],
     "Dạ mẫu đó giá 150.000đ ạ, giống Áo Thun Basic luôn ạ.", "product:tee"),
    # Availability or size claims cited to a document.
    ([TEE80, OXFORD, SHIP1], "Mẫu này còn không shop?", [], "Dạ mẫu này còn hàng ạ, phí ship toàn quốc 30.000đ.",
     "document:ship1"),
    ([TEE80, OXFORD, SHIP1], "Còn size L không shop?", [], "Dạ mẫu này còn đủ size ạ, chị chốt đơn em gửi liền nhé.",
     "document:ship1"),
    ([TEE80, SHIP1], "tshirt còn ko shop, ship bao nhiêu", [], "Dạ còn hàng ạ, phí ship 30.000đ ạ.", "document:ship1"),
    # Another product named only by category, SKU, a punctuated or legacy-encoded title, or as a sibling.
    ([POLO_C, product("maxi", "Đầm Maxi", "590.000", "0", "Danh mục: Váy", sku="DM-1")], "áo polo giá bao nhiêu", [],
     "Dạ áo Polo Dry-Fit giá 299.000đ, shop còn 15 cái ạ. Váy bên em vẫn có ạ.", "product:polo"),
    ([POLO_C, product("jean", "Quần Jean Slim", "450.000", "0", "Danh mục: Quần", sku="JEANSLIM")],
     "áo polo giá bao nhiêu", [], "Dạ áo Polo Dry-Fit giá 299.000đ, còn 15 cái ạ; mẫu JEANSLIM vẫn có ạ.", "product:polo"),
    ([POLO_C, product("levis", "Quần Levi's", "890.000", "0", "Danh mục: Quần jean", sku="LV")],
     "polo với levis còn hàng không shop", [], "Dạ áo Polo Dry-Fit giá 299.000đ, còn 15 cái ạ. Levis bên em vẫn có ạ.",
     "product:polo"),
    ([POLO_C, product("damdo", "Ðầm Ðỏ", "500.000", "0", "Danh mục: Ðầm", sku="X")], "áo polo với đầm đỏ còn không", [],
     "Dạ áo Polo Dry-Fit giá 299.000đ, còn 15 cái ạ. Đầm đỏ bên em vẫn có ạ.", "product:polo"),
    ([product("trang", "Áo Sơ Mi Trắng Nam", "350.000", "15", "Danh mục: Áo", sku="SM-T"),
      product("nam", "Áo Sơ Mi Nam", "320.000", "0", "Danh mục: Áo", sku="SM-N")], "shop còn hàng không", [],
     "Dạ Áo Sơ Mi Trắng Nam giá 350.000đ, còn 15 cái ạ, sơ mi nam màu khác cũng còn hàng ạ.", "product:trang"),
])
def test_unverifiable_catalog_answers_never_auto_send(items, message, history, text, cited):
    # Even when both models agree it is a price question, what is sent is the cited product's own data, never the
    # model's reply (which here states wrong prices, stock or promotions).
    answer = good(text=text, cited_source_ids=[cited], price_question_product_id=cited)
    router, _ = fake_router(jev_response("answer", 0.9, price_only=0.99))
    graph = build_graph(AnswerProvider(answer), router=router, knowledge=MemoryKnowledge(items, full=True), simulated=False)
    result = asyncio.run(graph.ainvoke({"request": request(message=message, history=history)}))["result"]
    never_model_text(result, text)
    if result.reason == "knowledge_answer":
        assert result.text == price_template(next(i for i in items if i["id"] == cited))[0]


BASIC = product("basic", "Áo Thun Basic", "150000", "80", "Phân loại: Đen / Size M")
POLO_NAM = product("polonam", "Áo Polo Nam", "250000", "12")
JEAN_NAM = product("jean", "Quần Jean Nam", "350000", "8")


def price_run(items, cited, *, jev=0.95, flagged=None, message="áo thun basic giá bao nhiêu shop", history=None,
              text="Dạ áo thun basic bên em ạ."):
    """Claude flags a price question (flagged, default the cited product) and Jev answers price_only with jev."""
    flagged = cited[0] if flagged is None else flagged
    answer = good(text=text, cited_source_ids=cited, price_question_product_id=flagged or None)
    router, client = fake_router(jev_response("answer", 0.9, price_only=jev))
    graph = build_graph(AnswerProvider(answer), router=router, knowledge=MemoryKnowledge(items, full=True), simulated=False)
    value = request(message=message, history=history or [])
    state = asyncio.run(graph.ainvoke({"request": value}))
    return state["result"], client


def test_claude_and_jev_agreeing_send_the_price_template_filled_from_data():
    result, client = price_run([TEE80, OXFORD], ["product:tee"], message="ao thun basic gia bn shop")
    assert result.reason == "knowledge_answer" and result.text == "Dạ Áo Thun Basic giá 150.000đ ạ."
    assert result.cited_source_ids == ["product:tee"]
    # Routing, then the independent price confirmation with the redacted message and the product label only.
    confirm = client.calls[1]
    assert list(confirm["questions"]) == ["price_only"]
    assert confirm["questions"]["price_only"]["instructions"].endswith("Áo Thun Basic")
    assert confirm["state"]["customer_message"] == "ao thun basic gia bn shop"


def test_short_names_and_follow_ups_are_understood_by_the_models():
    # No lexical rule: the models resolve "mẫu đó" from the conversation; the template still names the product.
    history = [{"role": "user", "text": "shop có áo thun basic không"}, {"role": "assistant", "text": "Dạ có ạ."}]
    result, client = price_run([TEE80, OXFORD], ["product:tee"], message="mẫu đó bao nhiêu vậy", history=history)
    assert result.reason == "knowledge_answer" and result.text == "Dạ Áo Thun Basic giá 150.000đ ạ."
    assert client.calls[1]["state"]["recent_messages"][0]["text"] == "shop có áo thun basic không"


@pytest.mark.parametrize("jev,flagged,cited", [
    (0.84, None, ["product:tee"]),                   # Jev not confident enough.
    (None, None, ["product:tee"]),                   # Jev returned no price answer (invalid output).
    (0.99, "", ["product:tee"]),                     # Claude did not flag a price question.
    (0.99, "product:oxford", ["product:tee"]),       # Claude flagged a product it did not cite.
    (0.99, "document:ship1", ["document:ship1"]),    # Not a product.
])
def test_template_needs_both_models_to_agree(jev, flagged, cited):
    result, _ = price_run([TEE80, OXFORD, SHIP1], cited, jev=jev, flagged=flagged)
    assert result.reason == "knowledge_answer_review" and result.text == "Dạ áo thun basic bên em ạ."


def test_jev_failure_on_confirmation_keeps_the_reply_for_staff():
    answer = good(text="Dạ áo thun basic giá 150.000đ ạ.", cited_source_ids=["product:tee"],
                  price_question_product_id="product:tee")

    router, client = fake_router(jev_response("answer", 0.9, price_only=0.99))
    calls = {"n": 0}
    original = client.system_one

    async def flaky(state, questions, *, model=None):
        calls["n"] += 1
        if "price_only" in questions:
            raise JevUnavailable("jev_timeout")
        return await original(state, questions, model=model)

    client.system_one = flaky
    graph = build_graph(AnswerProvider(answer), router=router, knowledge=MemoryKnowledge([TEE80], full=True),
                        simulated=False)
    result = asyncio.run(graph.ainvoke({"request": request(message="áo thun basic giá bao nhiêu", history=[])}))["result"]
    assert result.reason == "knowledge_answer_review" and calls["n"] == 2


@pytest.mark.parametrize("item", [
    product("tee", "Áo Thun Basic", "150000", "5", price_2="160000", stock_2="3"),           # several variants
    {**product("tee", "Áo Thun Basic", "150000", "5"), "attributes": {"price": "150000", "stock": "5"}},  # no name
    product("tee", "Áo Thun Basic", "0", "5"),                                                # no real price
    product("tee", "Áo Thun Basic", "150000.5", "5"),                                         # not whole VND
    product("tee", "[Có Sẵn] Áo Thun Basic", "150000", "0"),                                  # availability in title
    product("tee", "Áo Thun Basic Mua 1 Tặng 1", "150000", "5"),                              # promotion in title
    product("tee", "Áo Thun Basic", "150000", "5", variant="Sale 50% còn 99k"),               # price in variant
    product("tee", "Áo Thun {x}", "150000", "5"),                                             # template braces
])
def test_product_data_that_cannot_back_a_template(item):
    result, _ = price_run([item, OXFORD], ["product:tee"])
    assert result.reason == "knowledge_answer_review"


@pytest.mark.parametrize("variant,expected", [
    ("Tiêu chuẩn", "Dạ Áo Thun Basic giá 150.000đ ạ."),
    ("Standard", "Dạ Áo Thun Basic giá 150.000đ ạ."),
    ("Mặc định", "Dạ Áo Thun Basic giá 150.000đ ạ."),
    ("Combo 5 cái", "Dạ Áo Thun Basic (Combo 5 cái) giá 150.000đ ạ."),
])
def test_variant_name_is_kept_unless_default(variant, expected):
    result, _ = price_run([product("tee", "Áo Thun Basic", "150000", "5", variant=variant), OXFORD], ["product:tee"])
    assert result.reason == "knowledge_answer" and result.text == expected


def test_stock_is_never_stated():
    result, _ = price_run([product("tee", "Áo Thun Basic", "150000", "0"), OXFORD], ["product:tee"])
    assert result.text == "Dạ Áo Thun Basic giá 150.000đ ạ." and "hàng" not in result.text


def test_flagged_product_cited_with_another_record_waits_for_staff():
    # Citing anything besides the flagged product shows ambiguity or a second question.
    result, _ = price_run([TEE80, OXFORD, SHIP1], ["product:tee", "document:ship1"], flagged="product:tee",
                          message="áo thun basic giá bao nhiêu, ship hà nội mấy ngày")
    assert result.reason == "knowledge_answer_review"
    result, _ = price_run([TEE80, OXFORD], ["product:tee", "product:oxford"], flagged="product:tee")
    assert result.reason == "knowledge_answer_review"


def test_slow_price_confirmation_degrades_to_staff_review(monkeypatch):
    import hexta_ai.graph as graph_module

    monkeypatch.setattr(graph_module, "PRICE_CONFIRM_TIMEOUT", 0.05)
    answer = good(text="Dạ áo thun basic bên em ạ.", cited_source_ids=["product:tee"],
                  price_question_product_id="product:tee")
    router, client = fake_router(jev_response("answer", 0.9, price_only=0.99))
    original = client.system_one

    async def slow(state, questions, *, model=None):
        if "price_only" in questions:
            await asyncio.sleep(1)
        return await original(state, questions, model=model)

    client.system_one = slow
    graph = build_graph(AnswerProvider(answer), router=router, knowledge=MemoryKnowledge([TEE80], full=True),
                        simulated=False)
    result = asyncio.run(graph.ainvoke({"request": request(message="áo thun basic giá bao nhiêu", history=[])}))["result"]
    assert result.route == "generate" and result.reason == "knowledge_answer_review"


def test_shop_instructions_lead_the_answer_context_and_never_reach_the_classifier():
    provider = AnswerProvider(good())
    value = request(constraints=["Xưng em, gọi khách là chị.", "Kết thúc bằng: Cảm ơn chị đã ủng hộ shop ạ."])
    # Search path: the shop's instructions lead, then the session, then searched knowledge.
    run(provider, value)
    context = provider.contexts[0]
    assert list(context) == ["shop_instructions", "conversation_summary", "conversation", "knowledge", "customer_message"]
    assert context["shop_instructions"] == "Xưng em, gọi khách là chị.\nKết thúc bằng: Cảm ơn chị đã ủng hộ shop ạ."
    # Catalog path: instructions, then the whole catalog, both stable for the tenant.
    provider = AnswerProvider(good())
    run(provider, value, knowledge=MemoryKnowledge([PRODUCT], full=True))
    assert list(provider.contexts[0])[:2] == ["shop_instructions", "knowledge"]
    # No instructions: no key at all (the cached prefix of shops without instructions is unchanged).
    provider = AnswerProvider(good())
    run(provider)
    assert "shop_instructions" not in provider.contexts[0]


def test_classifier_context_has_no_shop_instructions():
    class Recording(FakeProvider):
        def __init__(self):
            super().__init__()
            self.seen = []

        async def classify(self, context):
            self.seen.append(context)
            return await super().classify(context)

    provider = Recording()
    graph = build_graph(provider, knowledge=MemoryKnowledge([PRODUCT]))
    asyncio.run(graph.ainvoke({"request": request(constraints=["Luôn xưng em."])}))
    assert provider.seen and all("constraints" not in c for c in provider.seen)


def test_the_bot_knowledge_scope_reaches_catalog_and_search():
    catalog = MemoryKnowledge([PRODUCT], full=True)
    run(AnswerProvider(good()), request(knowledge_tags=["Giày ", "giày", "Áo"]), knowledge=catalog)
    assert catalog.tags == [["giày", "áo"]]
    search = MemoryKnowledge([PRODUCT])
    run(AnswerProvider(good()), request(knowledge_tags=["giày"]), knowledge=search)
    assert search.tags[-1] == ["giày"] and all(t == ["giày"] for t in search.tags)
    unscoped = MemoryKnowledge([PRODUCT], full=True)
    run(AnswerProvider(good()), request(), knowledge=unscoped)
    assert unscoped.tags == [[]]
    with pytest.raises(ValidationError):
        request(knowledge_tags=[f"tag {i}" for i in range(21)])


def test_vnd_amounts_in_model_text_are_grouped_with_dots():
    from hexta_ai.graph import format_vnd_amounts

    assert format_vnd_amounts("Giá 500000đ, combo 1250000 VND, gói 99000 đồng.") == \
        "Giá 500.000đ, combo 1.250.000 VND, gói 99.000 đồng."
    # Already grouped amounts, sizes, quantities and words starting with "đ" are left alone.
    for text in ("Giá 500.000đ", "size 41, 2 cái", "năm 2026 đã giao", "Mã 1234 ạ"):
        assert format_vnd_amounts(text) == text


def test_generated_answer_prices_are_grouped_and_still_grounded():
    item = {"id": "product:shoe", "title": "Giày sneaker", "text": "Giày sneaker trắng.", "attributes": {"price": "500000"}}
    answer = good(text="Dạ Giày sneaker giá 500000đ ạ.", cited_source_ids=["product:shoe"])
    result = run(AnswerProvider(answer), request(message="giày giá bao nhiêu", history=[]),
                 knowledge=MemoryKnowledge([item], full=True))[0]
    assert result.route == "generate" and result.text == "Dạ Giày sneaker giá 500.000đ ạ."
