"""Staff review examples (owner decision 2026-12-04): masked at ingest, ranked by similarity and staff priority,
shown to the answer model as guidance only (never knowledge, never citable). Offline only."""

import asyncio

from hexta_ai.graph import PreviewRequest, build_graph
from hexta_ai.knowledge.models import KnowledgeInput
from hexta_ai.knowledge.service import KnowledgeService, RagConfig
from tests.fakes import MemoryKnowledge, fake_router, jev_response
from tests.test_live_tools import RUN, TENANT, ToolAnswerProvider, answer

SHIRT = {"id": "product:p1", "title": "Áo thun basic", "text": "Áo thun basic",
         "attributes": {"price": "150000", "stock": "7"}}


def test_review_sources_are_masked_at_ingest():
    document = KnowledgeInput(source_type="review", source_id="e1", source_revision=1, title="",
                              body="Khách hỏi: giao về 12 Lê Lợi, Quận 1 nhé, sđt 0987 654 321",
                              attributes={"outcome": "edited", "ai_reply": "Gửi về a.b@gmail.com ạ",
                                          "staff_reply": "Dạ shop gọi 0912345678 xác nhận ạ"})
    text = document.body + " ".join(document.attributes.values())
    assert all(leak not in text for leak in ("0987", "Lê Lợi", "a.b@gmail.com", "0912345678"))
    # Other sources keep their text (a shop hotline in a document is the shop's own data).
    product = KnowledgeInput(source_type="document", source_id="d1", source_revision=1, title="Liên hệ",
                             body="Hotline 0912345678")
    assert "0912345678" in product.body


class FakeStore:
    def __init__(self, rows):
        self.rows, self.calls = rows, []

    async def search(self, tenant, embedding, *, model, limit, reviews=False, tags=None):
        self.calls.append((tenant, reviews, limit))
        return self.rows if reviews else []


class FakeEmbeddings:
    model, simulated = "m", False

    async def embed_query(self, text):
        return [0.0]


def row(source_id, similarity, priority="normal", outcome="sent", staff=None):
    attributes = {"priority": priority, "outcome": outcome, "ai_reply": f"ai {source_id}"}
    if staff:
        attributes["staff_reply"] = staff
    return {"source_type": "review", "source_id": source_id, "content": f"Khách hỏi: câu {source_id}",
            "similarity": similarity, "attributes": attributes}


def test_examples_rank_by_similarity_and_staff_priority():
    store = FakeStore([row("a", 0.80), row("b", 0.74, "high", "edited", "Dạ chuẩn ạ"), row("c", 0.82, "low"),
                       row("d", 0.40, "high"), row("a", 0.70)])
    service = KnowledgeService(store, FakeEmbeddings(), RagConfig(min_similarity=0.55))
    found = asyncio.run(service.examples(TENANT, "áo còn size L không"))
    # b (0.74 + high) > a (0.80) > c (0.82 + low); d is below the similarity floor; a appears once.
    assert [e["question"] for e in found] == ["câu b", "câu a", "câu c"]
    assert found[0] == {"question": "câu b", "outcome": "edited", "ai_reply": "ai b", "staff_reply": "Dạ chuẩn ạ"}
    assert store.calls == [(TENANT, True, 12)]


class ExampleKnowledge(MemoryKnowledge):
    simulated = False

    def __init__(self, items, examples, error=None):
        super().__init__(items, tenant=TENANT)
        self.found, self.example_error, self.example_queries = examples, error, []

    async def examples(self, tenant, query):
        self.example_queries.append((tenant, query))
        if self.example_error:
            raise self.example_error
        return self.found


def run(model, knowledge, message="áo thun còn không, sđt 0987 654 321"):
    router, _ = fake_router(jev_response("answer", 0.9))
    graph = build_graph(model, router=router, knowledge=knowledge, simulated=False)
    request = PreviewRequest(message=message, tenant_id=TENANT, run_id=RUN, allow_knowledge_answer=True)
    return asyncio.run(graph.ainvoke({"request": request}))["result"]


EXAMPLE = {"question": "áo thun còn không", "outcome": "edited", "ai_reply": "Còn ạ",
           "staff_reply": "Dạ áo thun basic còn hàng ạ, giá 99000đ"}


def test_answer_context_carries_reviewed_examples_without_customer_data():
    knowledge = ExampleKnowledge([SHIRT], [EXAMPLE])
    model = ToolAnswerProvider(answer(text="Dạ áo thun basic còn 7 cái ạ.", cited_source_ids=["product:p1"]))
    result = run(model, knowledge)
    assert result.route == "generate" and result.reason == "knowledge_answer_review"
    assert model.contexts[0]["reviewed_examples"] == [EXAMPLE]
    assert knowledge.example_queries and "0987" not in knowledge.example_queries[0][1]


def test_examples_are_not_knowledge():
    # A number only an example holds cannot ground an answer, and examples have no citable id.
    model = ToolAnswerProvider(answer(text="Dạ áo thun basic giá 99000đ ạ.", cited_source_ids=["product:p1"]))
    assert run(model, ExampleKnowledge([SHIRT], [EXAMPLE])).reason == "ungrounded_number"
    assert all(not i["id"].startswith("review:") for i in model.contexts[0]["knowledge"])


def test_example_failure_never_blocks_an_answer():
    model = ToolAnswerProvider(answer(text="Dạ áo thun basic còn 7 cái ạ.", cited_source_ids=["product:p1"]))
    result = run(model, ExampleKnowledge([SHIRT], [], error=RuntimeError("down")))
    assert result.route == "generate" and "reviewed_examples" not in model.contexts[0]


def test_masked_contact_is_never_auto_sendable():
    model = ToolAnswerProvider(answer(text="Dạ áo thun basic còn 7 cái, gọi 0987654321 nhé.",
                                      cited_source_ids=["product:p1"]))
    result = run(model, ExampleKnowledge([SHIRT], []))
    assert result.reason == "knowledge_answer_masked" and "0987654321" not in result.text


def test_internal_ids_never_reach_the_customer_and_block_auto_send():
    # Owner decision B2: the reply may rely on product:p1 but must not show it to the customer.
    model = ToolAnswerProvider(answer(text="Dạ áo thun basic (product:p1) còn 7 cái ạ.", cited_source_ids=["product:p1"]))
    result = run(model, ExampleKnowledge([SHIRT], []))
    assert result.route == "generate" and "product:" not in result.text and "7 cái" in result.text
    assert result.reason == "knowledge_answer_id_removed" and result.requires_review
    assert result.cited_source_ids == ["product:p1"]
