"""Customer intent from the routers (owner decision B1) and internal identifiers in customer text (owner decision B2)."""

import asyncio

import pytest

from hexta_ai.graph import INTERNAL_ID_REASON, strip_internal_ids
from hexta_ai.routing.decision import UncertainRoute
from hexta_ai.routing.keyword import KeywordRouter
from tests.fakes import fake_router, jev_response


def route(router, message="áo polo còn size L không"):
    return asyncio.run(router.route(message, [], []))


@pytest.mark.parametrize("intent", ["purchase", "after_sales", "information"])
def test_jev_reports_a_confident_customer_intent(intent):
    router, _ = fake_router(jev_response("answer", customer_intent=intent))
    assert route(router).customer_intent == intent


def test_jev_customer_intent_is_empty_when_unsure_missing_or_invalid():
    for response in (jev_response("answer", customer_intent="purchase", customer_intent_probability=0.4),
                     jev_response("answer"),
                     jev_response("answer", customer_intent="refund")):
        router, _ = fake_router(response)
        decision = route(router)
        assert decision.route == "answer" and decision.customer_intent == ""


def test_jev_handoff_keeps_the_intent_and_an_unsure_route_still_carries_it():
    router, _ = fake_router(jev_response("answer", wants_human=0.9, customer_intent="after_sales"))
    decision = route(router)
    assert decision.route == "human" and decision.customer_intent == "after_sales"
    router, _ = fake_router(jev_response("answer", 0.5, customer_intent="purchase"))
    assert route(router) == UncertainRoute("purchase")
    router, _ = fake_router(jev_response("answer", 0.5))
    assert route(router) is None


@pytest.mark.parametrize("message,intent", [
    ("đơn hàng của em bao giờ giao", "after_sales"),
    ("muốn đổi size áo đã mua", "after_sales"),
    ("áo này giá bao nhiêu", "purchase"),
    ("shop ở địa chỉ nào", "information"),
])
def test_keyword_router_customer_intent(message, intent):
    decision = route(KeywordRouter(), message)
    assert decision.customer_intent == intent


def test_internal_ids_are_removed_from_customer_text():
    product = "7f3c2a10-1b2c-4d5e-8f90-a1b2c3d4e5f6"
    text = f"Dạ áo polo [product:{product}] giá 199.000đ (tool:order:abc12345), mã {product}."
    cleaned = strip_internal_ids(text, [f"product:{product}"])
    assert product not in cleaned and "product:" not in cleaned and "tool:order" not in cleaned
    assert "199.000đ" in cleaned and cleaned.startswith("Dạ áo polo")
    # Short numbers (sizes, prices) are never treated as record ids.
    assert strip_internal_ids("Size 42 giá 350000", ["product:42"]) == "Size 42 giá 350000"
    assert INTERNAL_ID_REASON not in ("knowledge_answer", "knowledge_answer_review")
