"""Deterministic offline routing and answers, without network clients or paid inference."""

import re

from hexta_ai.providers.base import (BaseAIProvider, Candidate, Caption, Classification, GroundedAnswer,
                                     ProviderError, ToolCallError, Usage)
from hexta_ai.routing.decision import exact_script_match

# Upper bound for the quoted part of the best record; whole sentences only, so no number is ever cut in half.
EXCERPT_CHARS = 300


def excerpt(title: str, text: str) -> str:
    """Leading whole sentences of a record (without its repeated title), at most EXCERPT_CHARS long."""
    body = text.strip()
    if title and body.startswith(title + "\n"):
        # Stored chunks repeat the title on their first line.
        body = body[len(title) + 1:]
    body = re.sub(r"\s+", " ", body).strip()
    sentences = [s for s in re.split(r"(?<=[.!?])\s+", body) if s]
    chosen = ""
    for sentence in sentences:
        if len(chosen) + len(sentence) + 1 > EXCERPT_CHARS:
            break
        chosen = f"{chosen} {sentence}".strip()
    if not chosen and sentences:
        # One long sentence: keep whole words, dropping any trailing word with a digit (no truncated numbers).
        words = sentences[0][:EXCERPT_CHARS].split(" ")[:-1]
        while words and re.search(r"\d", words[-1]):
            words.pop()
        chosen = " ".join(words) + " …" if words else ""
    if chosen and chosen[-1] not in ".!?…":
        chosen += "."
    return chosen.replace("{", "(").replace("}", ")")


def compose_answer(item: dict) -> str:
    """Vietnamese shop reply quoting the record: title, excerpt, then price and stock from its attributes."""
    title = item.get("title", "").strip()
    attributes = item.get("attributes") or {}
    parts = [f"Dạ, về {title} ạ:" if title else "Dạ, theo thông tin của shop ạ:"]
    quoted = excerpt(title, item.get("text", ""))
    if quoted:
        parts.append(quoted)
    if attributes.get("price"):
        price = attributes["price"].strip()
        # Go stores whole VND amounts ("500000"); quote them grouped as a shop would ("500.000đ").
        grouped = f"{int(price):,}".replace(",", ".") + "đ" if price.isdigit() else None
        currency = "đ" if re.fullmatch(r"[\d.,]+", price) else ""
        parts.append(f"Giá: {grouped or price + currency}.")
    stock = attributes.get("stock", "").strip()
    if stock == "0":
        parts.append("Hiện sản phẩm đang hết hàng.")
    elif stock:
        parts.append(f"Tồn kho: {stock} sản phẩm.")
    parts.append("Anh/chị cần shop hỗ trợ thêm gì không ạ?")
    return " ".join(parts).replace("{", "(").replace("}", ")")[:2000]


class FakeProvider(BaseAIProvider):
    async def caption(self, context):
        # Offline stand-in: the person's own words, so nothing is invented.
        text = (context.get("draft") or context.get("brief") or "").strip()
        closing = "Inbox shop để được tư vấn nhé!" if context.get("language") == "vi" else "Message us for details!"
        return Caption(text=f"{text}\n\n{closing}"[:4000]), Usage()

    async def gather(self, context, tools, call_tool, max_rounds):
        # Deterministic stand-in for the model's tool use: one product search with the customer's message.
        if max_rounds < 1 or not any(t["name"] == "search_products" for t in tools):
            return [], Usage()
        query = " ".join(context.get("customer_message", "").split())[:200]
        if not query:
            return [], Usage()
        try:
            return await call_tool("search_products", {"query": query}), Usage()
        except ToolCallError as error:
            if error.code != "invalid":
                raise
            return [], Usage()

    async def classify(self, context):
        script_id = exact_script_match(context["message"], context["scripts"])
        return Classification(route="script" if script_id else "human", script_id=script_id,
                              confidence=1 if script_id else 0), Usage()

    async def generate_candidate(self, context):
        return Candidate(text="Please ask a team member for assistance.", fact_ids=[]), Usage()

    async def answer(self, context):
        # Extractive stand-in for a model: a reply built only from the best retrieved record, citing it.
        knowledge = context.get("knowledge") or []
        if not knowledge:
            return GroundedAnswer(kind="answer", text="", cited_source_ids=[], confidence=0, needs_human=True), Usage()
        best = knowledge[0]
        return GroundedAnswer(kind="answer", text=compose_answer(best), cited_source_ids=[best["id"]],
                              confidence=0.9, needs_human=False), Usage()


class DisabledProvider(BaseAIProvider):
    """AI switched off (the production default until the owner configures it): a unique exact match of an active
    script is still proposed, every other message is handed to staff. No model, no network, nothing billed; the
    runtime pairs it with no router, so the knowledge answer path is never reached."""

    name = "disabled"
    model = "none"

    def __init__(self, reason: str = "disabled"):
        # "disabled" when AI_PROVIDER=disabled, "misconfigured" when the factory fell back after a config error.
        self.reason = reason

    async def classify(self, context):
        script_id = exact_script_match(context["message"], context["scripts"])
        return Classification(route="script" if script_id else "human", script_id=script_id,
                              confidence=1 if script_id else 0), Usage()

    async def generate_candidate(self, context):
        raise ProviderError("LLM_PROVIDER_ERROR")
