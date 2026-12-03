"""Jev-routed graph: fallbacks, knowledge answers, structured answer validation and handoffs."""

import asyncio
import json
import re

import pytest

from hexta_ai.graph import PreviewRequest, build_graph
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
    assert list(context) == ["conversation_summary", "conversation", "knowledge", "customer_message", "constraints"]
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
    assert result.reason == "knowledge_answer" and result.text == POLO_TEMPLATE
    # The tenant hotline from the knowledge is kept and does not block auto-send.
    result, _ = run(AnswerProvider(good(text="Dạ áo Polo Dry-Fit giá 299.000đ, hotline 0912 345 678 ạ.")),
                    request(message="áo polo dry-fit giá bao nhiêu"))
    assert result.reason == "knowledge_answer" and result.text == POLO_TEMPLATE
    # A message that also carries the customer's phone is not a plain price question: staff answer it.
    result, _ = run(AnswerProvider(good(text="Dạ áo Polo Dry-Fit giá 299.000đ ạ.")))
    assert result.reason == "knowledge_answer_review"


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


def test_fake_provider_answers_offline_from_knowledge():
    result, _ = run(FakeProvider(), request(message="áo polo dry-fit giá bao nhiêu"))
    assert result.route == "generate" and result.cited_source_ids == ["product:polo"]
    # A price question naming the product gets the template filled from its data.
    assert result.text == POLO_TEMPLATE
    assert result.requires_review and result.candidate_kind == "generated" and result.reason == "knowledge_answer"


def test_small_catalog_is_sent_whole_first_without_search_and_can_auto_send():
    other = {"id": "product:jean", "title": "Quần Jean", "text": "Quần Jean slim fit.\nDanh mục: Thời trang nam",
             "attributes": {"price": "450.000đ", "stock": "3"}}
    knowledge = MemoryKnowledge([PRODUCT, other], full=True)
    provider = AnswerProvider(good())
    result, _ = run(provider, request(message="áo polo dry-fit giá bao nhiêu"), knowledge=knowledge)
    # Products the question is not about do not block the template.
    assert result.route == "generate" and result.reason == "knowledge_answer"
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
        async def retrieve(self, tenant, query, *, active_script_ids, context_query=None):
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
    assert result.reason == "knowledge_answer" and result.text == POLO_TEMPLATE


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
    answer = good(text=text, cited_source_ids=[cited])
    result, _ = run(AnswerProvider(answer), request(message=message, history=history),
                    knowledge=MemoryKnowledge(items, full=True))
    never_model_text(result, text)


def test_price_questions_get_the_template_and_stock_questions_go_to_staff():
    # Owner 2026-12-03: the template never claims availability; synced stock may not match the shop's inventory.
    for message, reason in (("Áo thun basic giá bao nhiêu shop?", "knowledge_answer"),
                            ("áo thun basic còn không", "knowledge_answer_review"),
                            ("ao thun basic con hang ko", "knowledge_answer_review"),
                            ("áo thun basic giá bao nhiêu, còn hàng không", "knowledge_answer_review")):
        result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=["product:tee"])),
                        request(message=message, history=[]), knowledge=MemoryKnowledge([TEE80, OXFORD, SHIP1], full=True))
        assert result.reason == reason, message
        if reason == "knowledge_answer":
            assert result.text == "Dạ Áo Thun Basic giá 150.000đ ạ."


@pytest.mark.parametrize("items,message,history,cited,expected", [
    # Price written as Go stores it, out of stock, unknown stock.
    ([product("tee", "Áo Thun Basic", "150000", "0"), OXFORD], "áo thun basic giá bao nhiêu", [], "product:tee",
     "Dạ Áo Thun Basic giá 150.000đ ạ."),
    ([product("tee", "Áo Thun Basic", "150000", ""), OXFORD], "áo thun basic giá bao nhiêu", [], "product:tee",
     "Dạ Áo Thun Basic giá 150.000đ ạ."),
    # A single variant keeps its name, so a pack is never read as a unit price.
    ([product("tat", "Tất Cổ Ngắn", "50000", "40", "Phân loại: Combo 5 đôi (SKU T5)", variant="Combo 5 đôi"), OXFORD],
     "tất cổ ngắn giá bao nhiêu shop", [], "product:tat", "Dạ Tất Cổ Ngắn (Combo 5 đôi) giá 50.000đ ạ."),
])
def test_template_fills_from_product_data(items, message, history, cited, expected):
    result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=[cited])),
                    request(message=message, history=history), knowledge=MemoryKnowledge(items, full=True))
    assert result.reason == "knowledge_answer" and result.text == expected


@pytest.mark.parametrize("items,message,history,cited", [
    # Stock question but unknown stock; several variants; a price that is not a whole VND amount.
    ([product("tee", "Áo Thun Basic", "150000", ""), OXFORD], "áo thun basic còn hàng không", [], "product:tee"),
    ([product("tee", "Áo Thun Basic", "150000", "5", price_2="160000", stock_2="3"), OXFORD],
     "áo thun basic giá bao nhiêu", [], "product:tee"),
    ([product("tee", "Áo Thun Basic", "150000.5", "5"), OXFORD], "áo thun basic giá bao nhiêu", [], "product:tee"),
    # Not a price or stock question, or one that also asks about something else.
    ([TEE80, OXFORD], "áo thun basic chất vải thế nào", [], "product:tee"),
    ([TEE80, OXFORD], "áo thun basic còn size L không", [], "product:tee"),
    ([TEE80, OXFORD], "áo thun basic giá bao nhiêu, ship hà nội mấy ngày", [], "product:tee"),
    # The customer named another product, no product, or two products equally.
    ([TEE80, OXFORD], "sơ mi oxford giá bao nhiêu", [], "product:tee"),
    ([TEE80, OXFORD], "mẫu này giá bao nhiêu", [], "product:tee"),
    ([TEE80, product("tee2", "Áo Thun Basic Đen", "160000", "4"), OXFORD], "áo thun basic giá bao nhiêu", [],
     "product:tee"),
    # The current message names another product than the earlier messages.
    ([TEE80, OXFORD], "còn sơ mi oxford giá sao", [{"role": "user", "text": "áo thun basic giá bao nhiêu"}],
     "product:tee"),
    # A document or two records cited.
    ([TEE80, SHIP1], "áo thun basic giá bao nhiêu", [], "document:ship1"),
])
def test_template_is_fail_closed(items, message, history, cited):
    result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=[cited])),
                    request(message=message, history=history), knowledge=MemoryKnowledge(items, full=True))
    assert result.reason != "knowledge_answer"


def test_two_cited_records_never_get_the_template():
    answer = good(text="Dạ vâng ạ.", cited_source_ids=["product:tee", "document:ship1"])
    result, _ = run(AnswerProvider(answer), request(message="áo thun basic giá bao nhiêu", history=[]),
                    knowledge=MemoryKnowledge([TEE80, SHIP1], full=True))
    assert result.reason == "knowledge_answer_review"


BASIC = product("basic", "Áo Thun Basic", "150000", "80", "Phân loại: Đen / Size M")
POLO_NAM = product("polonam", "Áo Polo Nam", "250000", "12")
JEAN_NAM = product("jean", "Quần Jean Nam", "350000", "8")


@pytest.mark.parametrize("items,message,history,cited", [
    # Attributes the template does not answer: colour, size, model number, capacity, unit, quantity, deposit.
    ([BASIC, POLO_NAM], "áo thun basic trắng còn hàng không", [], "product:basic"),
    ([BASIC, POLO_NAM], "áo thun basic XL còn không shop", [], "product:basic"),
    ([product("op13", "Ốp Lưng iPhone 13", "50000", "20"), product("cap", "Cáp Sạc Type-C 1m", "90000", "30")],
     "ốp lưng iphone 14 còn hàng không", [], "product:op13"),
    ([product("noi", "Nồi Cơm Điện 1.8L", "890000", "4"), product("cap", "Cáp Sạc Type-C 1m", "90000", "30")],
     "nồi cơm điện 1.2 lít giá bao nhiêu", [], "product:noi"),
    ([JEAN_NAM, POLO_NAM], "quần short nam còn hàng ko", [], "product:jean"),
    ([product("sua", "Sữa Tươi Tiệt Trùng 180ml", "8000", "240"), POLO_NAM],
     "sữa tươi tiệt trùng 180ml giá bao nhiêu 1 thùng", [], "product:sua"),
    ([BASIC, POLO_NAM], "lấy 3 cái áo thun basic thì hết bao nhiêu", [], "product:basic"),
    ([BASIC, POLO_NAM], "áo thun basic đặt cọc trước bao nhiêu", [], "product:basic"),
    ([BASIC, POLO_NAM], "lấy 300 cái áo thun basic đồng phục công ty thì giá bao nhiêu shop", [], "product:basic"),
    ([BASIC, POLO_NAM], "Is the ao thun basic in stock? I need 200 pieces for our company event", [], "product:basic"),
    # Complaints, cancellations, orders, refunds, defects, services, branches, disputes, shipping fees.
    ([BASIC, OXFORD], "Áo thun basic giá 150k mà mặc 1 lần đã rách, shop xử lý sao đây?", [], "product:basic"),
    ([BASIC, OXFORD], "áo thun basic hết hàng rồi thì thôi, mình hủy đơn nhé", [], "product:basic"),
    ([BASIC, OXFORD], "đơn áo thun basic của mình hết hàng hả shop? sao 5 hôm rồi chưa thấy gửi", [], "product:basic"),
    ([BASIC, OXFORD], "áo thun basic mua cho con không mặc được, shop hoàn tiền giúp mình", [], "product:basic"),
    ([BASIC, OXFORD], "bn ơi áo thun basic mình nhận bị lỗi đường may", [], "product:basic"),
    ([BASIC, OXFORD], "áo thun basic shop có nhận gia công in logo công ty không", [], "product:basic"),
    ([BASIC, OXFORD], "mình không hỏi giá, áo thun basic có hàng ở chi nhánh Đà Nẵng không", [], "product:basic"),
    ([BASIC, OXFORD], "hôm qua mình mua áo thun basic giá 150k, hôm nay thấy giá bao nhiêu mà bạn mình mua rẻ hơn?", [],
     "product:basic"),
    ([PRODUCT, OXFORD], "Áo Polo Dry-Fit phí vận chuyển bao nhiêu ạ?", [], "product:polo"),
    # Two products, generic words, or a follow-up whose latest earlier message is about another product.
    ([BASIC, OXFORD], "áo thun basic với sơ mi giá bao nhiêu", [], "product:basic"),
    ([BASIC, OXFORD], "còn hàng không shop",
     [{"role": "user", "text": "áo thun basic giá bao nhiêu"}, {"role": "user", "text": "thế còn sơ mi thì sao"}],
     "product:basic"),
    ([BASIC, product("thunnam", "Áo Thun Nam", "120000", "5")], "áo thun nam còn hàng không shop", [], "product:basic"),
    ([PRODUCT, OXFORD], "còn oxford thì giá bao nhiêu?", [{"role": "user", "text": "Áo Polo Dry-Fit giá bao nhiêu?"}],
     "product:polo"),
    ([POLO_NAM, JEAN_NAM, product("thun", "Áo Thun Nam", "120000", "5")], "áo nam giá bao nhiêu shop", [],
     "product:polonam"),
    # A zero price is not a price.
    ([product("free", "Móc Khoá", "0", "5"), BASIC], "móc khoá giá bao nhiêu", [], "product:free"),
])
def test_template_only_answers_plain_price_or_stock_questions(items, message, history, cited):
    result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=[cited])),
                    request(message=message, history=history), knowledge=MemoryKnowledge(items, full=True))
    assert result.reason != "knowledge_answer"


@pytest.mark.parametrize("message,history", [
    ("áo thun basic giá bao nhiêu shop", []),
    ("Áo Thun Basic giá bao nhiêu ạ", []),
    ("shop ơi áo thun basic giá sao", []),
])
def test_plain_questions_still_get_the_template(message, history):
    result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=["product:basic"])),
                    request(message=message, history=history), knowledge=MemoryKnowledge([BASIC, POLO_NAM, OXFORD], full=True))
    assert result.reason == "knowledge_answer" and result.text == "Dạ Áo Thun Basic giá 150.000đ ạ."


@pytest.mark.parametrize("items,message,history,cited", [
    # Folding diacritics merged words: pink/không, vậy/váy, năm/Nam, bảy/bây; teencode and unaccented text go to staff.
    ([BASIC, POLO_NAM], "áo thun basic hồng giá bao nhiêu", [], "product:basic"),
    ([product("vay", "Váy Hoa Nhí", "320000", "6"), product("ao", "Áo Hoa Nhí", "180000", "0")],
     "hoa nhí giá bao nhiêu vậy shop", [], "product:vay"),
    ([POLO_NAM, product("jean", "Quần Jean Nữ", "350000", "8")], "áo polo nam năm cái hết bao nhiêu", [], "product:polonam"),
    ([BASIC, POLO_NAM], "bảy cái áo thun basic bao nhiêu tiền", [], "product:basic"),
    ([BASIC, POLO_NAM], "ao thun basic gia bao nhieu", [], "product:basic"),
    ([BASIC, POLO_NAM], "áo thun basic giá bn", [], "product:basic"),
    # Modifiers, units and brands the template does not answer.
    ([product("chuot", "Chuột Không Dây", "190000", "25"), BASIC], "chuột có dây giá bao nhiêu", [], "product:chuot"),
    ([product("sua", "Sữa Chua Có Đường", "35000", "40"), BASIC], "sữa chua không đường giá bao nhiêu", [], "product:sua"),
    ([product("hd", "Hạt Điều Rang Muối", "180000", "20", "Phân loại: Túi 500g (SKU HD500)"), BASIC],
     "hạt điều rang muối bao nhiêu tiền kg", [], "product:hd"),
    ([product("gao", "Gạo ST25", "180000", "40", "Phân loại: Túi 5kg (SKU G5)"), BASIC], "gạo st25 bao nhiêu kg vậy shop",
     [], "product:gao"),
    ([BASIC, POLO_NAM], "áo thun basic hãng nào vậy, giá bao nhiêu", [], "product:basic"),
    # Follow-ups never use earlier turns: a photo or a staff suggestion may have changed the product.
    ([BASIC, POLO_NAM, OXFORD], "cái này giá bn shop", [{"role": "user", "text": "áo thun basic còn không shop"}],
     "product:basic"),
    ([BASIC, POLO_NAM, OXFORD], "giá bao nhiêu vậy shop", [{"role": "user", "text": "áo thun basic giá bao nhiêu"}],
     "product:basic"),
    ([BASIC, OXFORD], "còn váy giá bao nhiêu vậy shop", [{"role": "user", "text": "áo thun basic giá bao nhiêu"}],
     "product:basic"),
    # A title that carries its own price or status.
    ([product("ao", "Áo Thun Basic Giá Sỉ 99K", "150000", "80"), OXFORD], "áo thun basic giá bao nhiêu", [], "product:ao"),
    ([product("ao", "Áo Thun Basic (Hết Hàng)", "150000", "80"), OXFORD], "áo thun basic giá bao nhiêu", [], "product:ao"),
])
def test_round_six_cases_go_to_staff(items, message, history, cited):
    result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=[cited])),
                    request(message=message, history=history), knowledge=MemoryKnowledge(items, full=True))
    assert result.reason != "knowledge_answer"


@pytest.mark.parametrize("items,message,cited", [
    # Without the structured variant name (only parsed text, as after chunking a long description), no template.
    ([{**product("tat", "Tất Cổ Ngắn", "50000", "40", "Phân loại: Combo 5 đôi (SKU T5)"),
       "attributes": {"price": "50000", "stock": "40", "sku": "T5"}}, OXFORD], "tất cổ ngắn giá bao nhiêu shop", "product:tat"),
    # Titles or variant names that claim availability, a promotion or a gift.
    ([product("ao", "[Có Sẵn] Áo Thun Basic", "150000", "0"), OXFORD], "[có sẵn] áo thun basic giá bao nhiêu", "product:ao"),
    ([product("ao", "Áo Thun Basic Sẵn Hàng Giao Ngay", "150000", "0"), OXFORD],
     "áo thun basic sẵn hàng giao ngay giá bao nhiêu", "product:ao"),
    ([product("srm", "Sữa Rửa Mặt Cerave Tặng Kèm Bông Tẩy Trang", "350000", "5"), OXFORD],
     "sữa rửa mặt cerave tặng kèm bông tẩy trang giá bao nhiêu", "product:srm"),
    ([product("ao", "Áo Thun Basic Mua 1 Tặng 1", "150000", "5"), OXFORD], "áo thun basic mua 1 tặng 1 giá bao nhiêu",
     "product:ao"),
    ([product("ao", "Áo Thun Basic Xả Kho Thanh Lý", "150000", "5"), OXFORD], "áo thun basic xả kho thanh lý giá bao nhiêu",
     "product:ao"),
    ([product("ao", "Áo Thun Basic", "150000", "0", variant="Đen - hết hàng"), OXFORD], "áo thun basic giá bao nhiêu",
     "product:ao"),
    ([product("ao", "Áo Thun Basic", "150000", "5", variant="Sale 50% còn 99k"), OXFORD], "áo thun basic giá bao nhiêu",
     "product:ao"),
    # The gift, or a shortened model name, is not the whole title.
    ([product("srm", "Sữa Rửa Mặt Cerave", "350000", "5"), OXFORD], "bông tẩy trang giá bao nhiêu shop", "product:srm"),
    ([product("op", "Ốp Lưng iPhone 15 Pro Max", "120000", "5"), product("op14", "Ốp Lưng iPhone 14", "90000", "5")],
     "ốp lưng iphone 15 pro giá bao nhiêu", "product:op"),
    ([product("s24", "Điện Thoại Samsung Galaxy S24 Ultra 256GB", "25990000", "2"),
      product("a55", "Điện Thoại Samsung Galaxy A55 128GB", "8990000", "3")], "samsung galaxy s24 giá bao nhiêu ạ",
     "product:s24"),
])
def test_round_seven_cases_go_to_staff(items, message, cited):
    result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=[cited])),
                    request(message=message, history=[]), knowledge=MemoryKnowledge(items, full=True))
    assert result.reason != "knowledge_answer"


def test_whole_title_with_a_named_variant_gets_the_template():
    items = [product("s24", "Điện Thoại Samsung Galaxy S24 Ultra 256GB", "25990000", "2", variant="Titan Đen"), OXFORD]
    result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=["product:s24"])),
                    request(message="điện thoại samsung galaxy s24 ultra 256gb giá bao nhiêu ạ", history=[]),
                    knowledge=MemoryKnowledge(items, full=True))
    assert result.reason == "knowledge_answer"
    assert result.text == "Dạ Điện Thoại Samsung Galaxy S24 Ultra 256GB (Titan Đen) giá 25.990.000đ ạ."


@pytest.mark.parametrize("items,message,cited", [
    # "bao" alone is a bag or cover, not part of "bao nhiêu".
    ([product("gt", "Đàn Guitar Acoustic", "1500000", "4", variant="Gỗ hồng đào"),
      product("bag", "Bao Đàn Guitar 3 Lớp", "250000", "3", variant="Đen")], "bao đàn guitar acoustic giá bao nhiêu",
     "product:gt"),
    ([product("goi", "Gối Ôm", "250000", "3", variant="Gòn bi 35x100cm"), OXFORD], "bao gối ôm giá bao nhiêu shop",
     "product:goi"),
    # Two products named in one message.
    ([product("trang", "Áo Sơ Mi Trắng Nam", "350000", "5", variant="Size M"),
      product("nam", "Áo Sơ Mi Nam", "320000", "5", variant="Size M")], "áo sơ mi nam, áo sơ mi trắng nam giá bao nhiêu ạ",
     "product:trang"),
    # A legacy "Ð" title holds the asked title.
    ([product("do", "Đầm Đỏ", "300000", "3", variant="Size M"), product("dai", "Ðầm Ðỏ Dài", "550000", "2", variant="Size M")],
     "đầm đỏ giá bao nhiêu", "product:do"),
])
def test_round_eight_cases_go_to_staff(items, message, cited):
    result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=[cited])),
                    request(message=message, history=[]), knowledge=MemoryKnowledge(items, full=True))
    assert result.reason != "knowledge_answer"


@pytest.mark.parametrize("variant", ["Tiêu chuẩn", "Standard", "Mặc định", "default"])
def test_default_variant_names_are_left_out(variant):
    items = [product("ao", "Áo Thun Basic", "150000", "5", variant=variant), OXFORD]
    result, _ = run(AnswerProvider(good(text="Dạ vâng ạ.", cited_source_ids=["product:ao"])),
                    request(message="áo thun basic bao nhiêu tiền shop", history=[]),
                    knowledge=MemoryKnowledge(items, full=True))
    assert result.reason == "knowledge_answer" and result.text == "Dạ Áo Thun Basic giá 150.000đ ạ."
