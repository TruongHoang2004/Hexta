"""Bounded candidate routing. Only Go can authorize business actions or sending."""

import json
import logging
import os
import re
import unicodedata
from typing import Literal, TypedDict

from langgraph.graph import END, START, StateGraph
from pydantic import BaseModel, ConfigDict, Field, field_validator, model_validator

from hexta_ai.context import SessionContext, SessionContextBuilder
from hexta_ai.providers.base import BaseAIProvider, Classification, ProviderError, Usage
from hexta_ai.providers.fake import FakeProvider
from hexta_ai.redaction import contact_values, redact_pii
from hexta_ai.routing.decision import HANDOFF_REASONS, RouteDecision, deterministic_decision
from hexta_ai.routing.jev import JevUnavailable

log = logging.getLogger(__name__)

# Channel text limit enforced by Go for any proposal.
ANSWER_MAX_CHARS = 2000


def answer_min_confidence_from_env() -> float:
    try:
        value = float(os.getenv("AI_ANSWER_MIN_CONFIDENCE", "0.7"))
    except ValueError:
        raise RuntimeError("Invalid AI_ANSWER_MIN_CONFIDENCE") from None
    if not 0.5 <= value <= 1:
        raise RuntimeError("Invalid AI_ANSWER_MIN_CONFIDENCE")
    return value


# Static clarifying question (not model-authored, so it needs no review; Go may auto-send it). AI_CLARIFY_TEXT
# overrides it per deployment.
DEFAULT_CLARIFY_TEXT = ("Dạ, anh/chị đang quan tâm sản phẩm hoặc dịch vụ nào ạ? Anh/chị nói rõ thêm giúp shop "
                        "để shop hỗ trợ chính xác nhé.")


def checked_clarify_text(value: str) -> str:
    value = sanitize(value)
    if not value or len(value) > 500 or "{" in value or "}" in value:
        raise RuntimeError("Invalid AI_CLARIFY_TEXT")
    return value


def clarify_text_from_env() -> str:
    value = os.getenv("AI_CLARIFY_TEXT", "")
    return checked_clarify_text(value) if value.strip() else DEFAULT_CLARIFY_TEXT


def sanitize(text: str) -> str:
    return "".join(c for c in text if c in "\n\t" or unicodedata.category(c) not in ("Cc", "Cf", "Cs")).strip()


def redact(text: str) -> str:
    """Legacy heuristic redaction for the provider classifier path (emails and long digit runs)."""
    text = re.sub(r"[\w.+-]+@[\w.-]+\.[A-Za-z]{2,}", "[REDACTED_EMAIL]", text)
    return re.sub(r"(?<!\w)\+?\d[\d ().-]{6,}\d(?!\w)", "[REDACTED_NUMBER]", text)


# Reason of a knowledge answer that passed every grounding check but not the stricter auto-send checks: it stays a
# candidate for staff review and Go never sends it automatically (Go auto-sends only reason knowledge_answer).
REVIEW_ONLY_REASON = "knowledge_answer_review"


def fold(text: str) -> str:
    """Lowercase without Vietnamese diacritics and punctuation, for finding product names inside an answer."""
    text = unicodedata.normalize("NFC", text).lower().replace("đ", "d").replace("ð", "d")
    text = unicodedata.normalize("NFD", re.sub(r"['’`]", "", text))  # "Levi's" and "Levis" fold alike.
    return " ".join(re.findall(r"\w+", "".join(c for c in text if unicodedata.category(c) != "Mn")))


# Auto-send cues a lexical check cannot verify, so they hold an answer for staff review: availability or size claims
# about something other than a cited product's positive stock, negative availability, and other items ("cũng",
# "khác"); magnitude shorthand or percentages ("80k", "1tr2", "50%") whose digits could match another value.
NEGATIVE_OR_OTHER = re.compile(r"\b(het|khac|cung|khong con|ko con|k con|chua co|chua ve)\b")
AVAILABILITY = re.compile(r"\b(con hang|het|size|san hang|co san|con mau|con size|con khong|con ko)\b")
MAGNITUDE = re.compile(r"\d\s*(?:%|k\b|tr\b|tr\d|triệu|trieu|nghìn|nghin|ngàn|ngan|củ\b|cu\b)", re.IGNORECASE)


def mentions(text: str, title: str) -> bool:
    folded, name = f" {fold(text)} ", fold(title)
    return bool(name) and f" {name} " in folded


def identity_words(record: dict) -> set[str]:
    """Words that name a product: its title, category line ("Danh mục: ...") and SKUs."""
    category = " ".join(line.split(":", 1)[1] for line in record["text"].splitlines() if line.startswith("Danh mục:"))
    skus = " ".join(str(v) for k, v in record["attributes"].items() if re.fullmatch(r"sku(_\d+)?", k))
    return set(fold(f"{record['title']} {category} {skus}").split())


def catalog_competitors(text: str, cited: list[dict], items: list[dict], question: str) -> list[dict]:
    """The records attribution checks an answer against when the model saw the tenant's whole catalog. Not every
    product (generic category words of unrelated products would hold almost every answer), but fail-closed:

    - every product the question is about (any identity word, category and SKU included, in the question or the
      latest customer turns), as a search would have returned;
    - every product the answer itself names (its full title, or any identity word, category and SKU included, that
      the cited products lack), since the model may describe any product it was shown;
    - cited and non-product records."""
    products = [r for r in items if r["id"].startswith("product:")]
    asked, said = set(fold(question).split()), set(fold(text).split())
    own = set().union(*(identity_words(r) for r in cited if r["id"].startswith("product:")))
    cited_ids = {r["id"] for r in cited}
    keep = {r["id"] for r in products
            if r["id"] in cited_ids or identity_words(r) & asked
            or mentions(text, r["title"]) or (identity_words(r) - own) & said}
    return [r for r in items if not r["id"].startswith("product:") or r["id"] in keep]


def attributed(text: str, cited: list[dict], retrieved: list[dict], question: str = "") -> bool:
    """Auto-send attribution, stricter than grounding and fail-closed: an answer is auto-send eligible only when no
    number or availability claim in it can belong to another record. Citations and wording are model output, so:

    - if any product was retrieved, exactly one product must be cited, and the answer must name it and no other
      retrieved product (an answer could cite one product and describe another, or cite a document to dodge the
      stock rule);
    - that product has a single variant (no price_2/stock_2 attributes) and a known positive stock (an availability
      claim carries no number to check), and every number is its own price or stock or a contact from the tenant
      knowledge (a description or a cited document could hold another price);
    - with no product retrieved, any number must be the only number across the cited records (a price list or policy
      with several numbers could be swapped), and the answer makes no availability or size claim;
    - a product answer's price numbers must be its price, a stock number must read "còn N" or "tồn kho N", the question (with the
      latest customer turns) must not be about another retrieved product, and the answer must not talk about other
      items or negative availability;
    - no magnitude shorthand or percentage anywhere.

    Anything else stays a staff proposal (knowledge_answer_review)."""
    if MAGNITUDE.search(text):
        return False
    folded = fold(text)
    found = numbers(text)
    contacts = {v for v in contact_values("\n".join(r["text"] for r in retrieved)) if v.isdigit()}
    products = [r for r in retrieved if r["id"].startswith("product:")]
    cited_products = [r for r in cited if r["id"].startswith("product:")]
    if products or cited_products:
        if len(cited_products) != 1:
            return False
        product = cited_products[0]
        if not mentions(text, product["title"]):
            return False
        # Another retrieved product named even by a short name ("áo thun" for "Áo Thun Basic"): hold the answer if it
        # uses any word of another product's title that the cited product's title lacks.
        words, own_words = set(fold(text).split()), set(fold(product["title"]).split())
        if any(r["id"] != product["id"] and (identity_words(r) - own_words) & words for r in products):
            return False
        if any(r["id"] != product["id"] and mentions(text, r["title"]) for r in products):
            return False
        # "Mẫu chị hỏi giá 150.000đ" when the customer asked about another product names it only by reference.
        asked, own_identity = set(fold(question).split()), identity_words(product)
        if any(r["id"] != product["id"] and (identity_words(r) - own_identity) & asked for r in products):
            return False
        if NEGATIVE_OR_OTHER.search(folded):
            return False
        attributes = product["attributes"]
        if any(re.search(r"_\d+$", key) for key in attributes):
            return False
        try:
            if int(str(attributes.get("stock", "")).strip()) <= 0:
                return False
        except ValueError:
            return False
        price, stock = numbers(str(attributes.get("price", ""))), numbers(str(attributes.get("stock", "")))
        # A stock count reused as a price ("giá 80 nghìn" with 80 in stock) must not pass: stock only as "còn N" or
        # "tồn kho N".
        return all(n in price or n in contacts
                   or (n in stock and re.search(rf"\b(?:con|con lai|ton kho) {n}\b", folded))
                   for n in found)
    if AVAILABILITY.search(folded):
        return False
    found -= contacts
    if not found:
        return True
    available = set().union(*(numbers(f"{r['title']}\n{r['text']}\n{json.dumps(r['attributes'], ensure_ascii=False)}")
                              for r in cited))
    return len(available) == 1 and found <= available


def numbers(text: str) -> set[str]:
    """Digit sequences with thousand/decimal separators removed ("1.250.000" -> "1250000")."""
    return {re.sub(r"\D", "", m) for m in re.findall(r"\d(?:[\d.,\s]*\d)?", text)} - {""}


class InputModel(BaseModel):
    model_config = ConfigDict(extra="forbid", str_strip_whitespace=True)

    @field_validator("*", mode="before")
    @classmethod
    def clean_strings(cls, value):
        return sanitize(value) if isinstance(value, str) else value


class Script(InputModel):
    id: str = Field(min_length=1, max_length=100)
    trigger: str = Field(min_length=1, max_length=200)
    text: str = Field(min_length=1, max_length=4000)
    active: bool = False


class ConversationMessage(InputModel):
    role: Literal["user", "assistant"]
    text: str = Field(min_length=1, max_length=2000)
    # Message id within the session (UUIDv7 from Go); keys the session summary cache. Empty for older callers.
    id: str = Field(default="", max_length=64)


class DomainFact(InputModel):
    id: str = Field(min_length=1, max_length=100)
    text: str = Field(min_length=1, max_length=2000)


class PreviewRequest(InputModel):
    message: str = Field(min_length=1, max_length=8000)
    scripts: list[Script] = Field(default_factory=list, max_length=50)
    # The whole session (Go caps it at 400 messages / 200000 characters); the prompt stays bounded (context.py).
    history: list[ConversationMessage] = Field(default_factory=list, max_length=400)
    facts: list[DomainFact] = Field(default_factory=list, max_length=50)
    constraints: list[str] = Field(default_factory=list, max_length=20)
    allow_generation: bool = False
    allow_knowledge_answer: bool = False
    tenant_id: str | None = Field(default=None, pattern=r"^[A-Za-z0-9_-]{1,100}$")
    # The session (Go turn id); with tenant_id it keys the session summary cache.
    session_id: str | None = Field(default=None, pattern=r"^[A-Za-z0-9_-]{1,100}$")
    context_revision: int = Field(default=0, ge=0)
    control_generation: int = Field(default=0, ge=0)

    @field_validator("constraints")
    @classmethod
    def clean_constraints(cls, values):
        result = [sanitize(v) for v in values]
        if any(not v or len(v) > 1000 for v in result):
            raise ValueError("Invalid domain constraints")
        return result

    @model_validator(mode="after")
    def unique_ids(self):
        for values in (self.scripts, self.facts):
            if len({item.id for item in values}) != len(values):
                raise ValueError("Duplicate snapshot identifiers")
        return self


class PreviewResult(BaseModel):
    simulated: bool = True
    route: Literal["script", "generate", "clarify", "human"]
    text: str | None = None
    script_id: str | None = None
    reason: str
    steps: list[str]
    provider: str = "fake"
    model: str = "deterministic"
    confidence: float = Field(default=0, ge=0, le=1)
    usage: Usage = Field(default_factory=Usage)
    candidate_kind: Literal["", "script", "generated", "clarify", "handoff"] = ""
    cited_source_ids: list[str] = Field(default_factory=list, max_length=20)
    needs_human: bool = False
    handoff_reason: Literal["", *HANDOFF_REASONS] = ""
    requires_review: bool = False
    router: str = ""
    router_model: str = ""
    route_probability: float = Field(default=0, ge=0, le=1)
    router_fallback_reason: str = ""
    # Session context of the run (not part of the gRPC contract): messages received, how many were folded into the
    # summary, and the L1 cache outcome (none, hit, extended, rebuilt, miss, degraded).
    context_messages: int = 0
    context_summarized: int = 0
    context_cache: str = ""


class State(TypedDict, total=False):
    request: PreviewRequest
    context: dict
    classification: Classification
    decision: RouteDecision
    knowledge: list
    knowledge_error: str
    knowledge_source: str  # "catalog" (the tenant's whole knowledge) or "search" (top-k retrieval)
    session: SessionContext
    usage: Usage
    result: PreviewResult
    steps: list[str]


def add_usage(first: Usage, second: Usage) -> Usage:
    return Usage(input_tokens=first.input_tokens + second.input_tokens,
                 output_tokens=first.output_tokens + second.output_tokens,
                 estimated=first.estimated or second.estimated,
                 cached_input_tokens=first.cached_input_tokens + second.cached_input_tokens)


def retrieval_history_from_env() -> int:
    """AI_RAG_HISTORY_MESSAGES: earlier customer messages added to the retrieval query (0 disables, at most 6)."""
    try:
        value = int(os.getenv("AI_RAG_HISTORY_MESSAGES", "2"))
    except ValueError:
        value = -1
    if not 0 <= value <= 6:
        raise RuntimeError("Invalid AI_RAG_HISTORY_MESSAGES (0-6)")
    return value


def build_graph(provider: BaseAIProvider, *, router=None, knowledge=None, simulated: bool | None = None,
                answer_min_confidence: float | None = None, clarify_text: str | None = None, sessions=None,
                retrieval_history: int | None = None):
    """router: optional primary router (JevRouter or the offline KeywordRouter; None = provider classifier).
    knowledge: optional KnowledgeService. sessions: SessionContextBuilder (default: no L1 cache)."""
    sessions = sessions if sessions is not None else SessionContextBuilder(provider)
    history_queries = retrieval_history_from_env() if retrieval_history is None else retrieval_history
    run_simulated = provider.simulated if simulated is None else simulated
    min_confidence = answer_min_confidence_from_env() if answer_min_confidence is None else answer_min_confidence
    clarification = clarify_text_from_env() if clarify_text is None else checked_clarify_text(clarify_text)

    def validate_input(state):
        # Revalidate even when an internal caller bypassed normal Pydantic creation.
        request = PreviewRequest.model_validate(state["request"].model_dump())
        return {"request": request, "steps": ["validate_input"], "usage": Usage()}

    async def prepare_context(state):
        request = state["request"]
        session = await sessions.build(request.tenant_id, request.session_id,
                                       [h.model_dump() for h in request.history])
        context = request.model_dump(exclude={"tenant_id", "session_id", "allow_knowledge_answer"})
        # The prompt gets the recent window verbatim and the rest of the session as a summary (bounded size).
        context["history"] = [{"role": h["role"], "text": h["text"]} for h in session.recent]
        context["conversation_summary"] = redact(session.summary)
        context["scripts"] = [s.model_dump() for s in request.scripts if s.active]
        # Redact only content, preserving snapshot identities for exact validation.
        context["message"] = redact(context["message"])
        for s in context["scripts"]:
            s["trigger"], s["text"] = redact(s["trigger"]), redact(s["text"])
        for item in [*context["history"], *context["facts"]]:
            item["text"] = redact(item["text"])
        context["constraints"] = [redact(c) for c in context["constraints"]]
        if await provider.estimate_tokens(json.dumps(context, ensure_ascii=False)) > provider.max_input_tokens:
            raise ProviderError("INPUT_BUDGET_EXCEEDED")
        return {"context": context, "session": session, "steps": [*state["steps"], "prepare_context"]}

    async def provider_decision(state):
        decision, usage = await provider.classify(state["context"])
        # Provider-selected IDs and confidence are untrusted; enforce eligibility here.
        active_ids = {s["id"] for s in state["context"]["scripts"]}
        if (decision.confidence < provider.confidence_threshold
                or (decision.route == "script" and decision.script_id not in active_ids)
                or (decision.route != "script" and decision.script_id is not None)
                or (decision.route == "generate" and (
                    not state["request"].allow_generation or not state["context"]["facts"]))):
            decision = Classification(route="human", script_id=None, confidence=decision.confidence)
        routed = RouteDecision(route=decision.route, script_id=decision.script_id, probability=decision.confidence,
                               router="deterministic" if provider.simulated else "provider",
                               router_model=provider.model, fallback_reason="jev_disabled")
        return decision, routed, usage

    async def jev_decision(state):
        request = state["request"]
        scripts = [s.model_dump() for s in request.scripts if s.active]
        # The router reads the whole session itself (bounded and redacted by the router), never the model-written
        # summary: a summary that dropped an earlier complaint would misroute without a trace.
        history = [{"role": h.role, "text": h.text} for h in request.history]
        try:
            decision = await router.route(request.message, scripts, history)
            reason = getattr(router, "uncertain_reason", "jev_low_probability")
        except JevUnavailable as error:
            decision, reason = None, error.code
        if decision is None:
            # Never fall back to a paid model call: unique exact match or human.
            decision = deterministic_decision(request.message, scripts, reason)
            decision = decision.model_copy(update={"router_model": router.model})
        elif decision.route == "answer" and not (request.allow_knowledge_answer and knowledge is not None):
            decision = decision.model_copy(update={
                "route": "human", "handoff_reason": "business_review",
                "reason": "knowledge_answer_not_enabled" if not request.allow_knowledge_answer else "knowledge_unavailable"})
        classification = Classification(route="script" if decision.route == "script" else "human",
                                        script_id=decision.script_id, confidence=decision.probability)
        return classification, decision, Usage()

    async def classify_intent(state):
        classification, decision, usage = await (jev_decision(state) if router is not None else provider_decision(state))
        return {"classification": classification, "decision": decision, "usage": usage,
                "steps": [*state["steps"], "classify_intent"]}

    def result(state, route, reason, text=None, script_id=None, **fields):
        decision = state["decision"]
        values = {"candidate_kind": {"script": "script", "generate": "generated", "clarify": "clarify",
                                     "human": "handoff"}[route],
                  "router": decision.router, "router_model": decision.router_model,
                  "route_probability": decision.probability, "router_fallback_reason": decision.fallback_reason}
        if route == "human":
            values.update(needs_human=True, handoff_reason=decision.handoff_reason or "insufficient_information")
        if route == "generate":
            values["requires_review"] = True
        values.update(fields)
        values.setdefault("confidence", state["classification"].confidence)
        session = state.get("session")
        if session is not None:
            values.update(context_messages=session.total, context_summarized=session.summarized,
                          context_cache=session.cache)
        return PreviewResult(
            simulated=run_simulated, route=route, reason=reason, text=text,
            script_id=script_id, steps=[], provider=provider.name, model=provider.model,
            usage=state["usage"], **values,
        )

    def handoff(state, handoff_reason, reason, **fields):
        output = result(state, "human", reason, **fields)
        return output.model_copy(update={"handoff_reason": handoff_reason})

    def render_script(state):
        script = next(s for s in state["context"]["scripts"] if s["id"] == state["decision"].script_id)
        reason = state["decision"].reason or (
            "simulated_exact_match" if provider.simulated else "active_script_match")
        return {"result": result(state, "script", reason, script["text"], script["id"]),
                "steps": [*state["steps"], "render_script"]}

    async def generate_candidate(state):
        candidate, usage = await provider.generate_candidate(state["context"])
        facts = {f["id"]: f["text"] for f in state["context"]["facts"]}
        valid = (bool(candidate.fact_ids) and len(set(candidate.fact_ids)) == len(candidate.fact_ids)
                 and all(i in facts for i in candidate.fact_ids))
        grounded = "\n".join(facts[i] for i in candidate.fact_ids) if valid else ""
        total = add_usage(state["usage"], usage)
        state = {**state, "usage": total}
        output = result(state, "generate", "grounded_domain_candidate", candidate.text,
                        cited_source_ids=[f"fact:{i}" for i in candidate.fact_ids] if valid else [])
        if not valid or candidate.text != grounded:
            output = handoff(state, "insufficient_information", "ungrounded_candidate")
        return {"result": output, "usage": total, "steps": [*state["steps"], "generate_candidate"]}

    async def retrieve_knowledge(state):
        request = state["request"]
        steps = [*state["steps"], "retrieve_knowledge"]
        items = [{"id": f"fact:{f.id}", "title": "", "text": f.text, "attributes": {}} for f in request.facts]
        if knowledge is None or not request.tenant_id:
            return {"knowledge": items, "knowledge_error": "" if items else "knowledge_unavailable", "steps": steps}
        active = {s.id for s in request.scripts if s.active}
        try:
            # Small tenants: the whole catalog (cacheable, sees every product); larger ones fall back to search. The
            # offline fake answers from the first record, so it always searches.
            found = None if provider.simulated else await knowledge.catalog(request.tenant_id, active_script_ids=active)
            source = "catalog" if found is not None else "search"
            if found is None:
                found = await search(state)
        except Exception:
            # Storage/embedding failure: no answer without grounding; bodies never leave this process.
            log.warning("Knowledge retrieval failed; handing off without logging payloads")
            return {"knowledge": [], "knowledge_error": "knowledge_retrieval_failed", "steps": steps}
        items = [{"id": i.id, "title": i.title, "text": i.text, "attributes": i.attributes} for i in found] + items
        return {"knowledge": items, "knowledge_error": "", "knowledge_source": source, "steps": steps}

    def customer_turns(state) -> list[str]:
        """The latest earlier customer messages (AI_RAG_HISTORY_MESSAGES), for follow-ups that name nothing."""
        return [h["text"] for h in state["session"].recent if h["role"] == "user"][-history_queries:] \
            if history_queries else []

    async def search(state):
        request = state["request"]
        # Follow-ups ("giá bao nhiêu?") name the product earlier: a second query adds the latest customer messages.
        earlier = customer_turns(state)
        context_query = redact_pii(" ".join([*earlier, request.message])) if earlier else None
        return await knowledge.retrieve(request.tenant_id, redact_pii(request.message),
                                        active_script_ids={s.id for s in request.scripts if s.active},
                                        context_query=context_query)

    async def answer_candidate(state):
        steps = [*state["steps"], "answer_candidate"]
        items = state.get("knowledge") or []
        if state.get("knowledge_error") in ("knowledge_retrieval_failed", "knowledge_unavailable") and not items:
            return {"result": handoff(state, "ai_error", state["knowledge_error"]), "steps": steps}
        if not items:
            return {"result": handoff(state, "insufficient_information", "knowledge_insufficient"), "steps": steps}
        request = state["request"]
        # Claude needs the question (addresses kept for shipping questions) but not customer phones/emails.
        session = state["session"]
        catalog = state.get("knowledge_source") == "catalog"

        def answer_context(items):
            # Stable parts first, so providers can cache the prefix: a whole catalog is identical across the tenant's
            # questions and leads; otherwise the session (stable across a chat's turns) leads and searched knowledge,
            # which changes with every question, follows it.
            session_part = {
                "conversation_summary": session.summary,
                "conversation": [{"role": h["role"], "text": redact_pii(h["text"], addresses=False)}
                                 for h in session.recent]}
            question = {"customer_message": redact_pii(request.message, addresses=False),
                        "constraints": list(request.constraints)}
            if catalog:
                return {"knowledge": items, **session_part, **question}
            return {**session_part, "knowledge": items, **question}

        try:
            try:
                answer, usage = await provider.answer(answer_context(items))
            except ProviderError as error:
                if not (catalog and error.code == "INPUT_BUDGET_EXCEEDED"):
                    raise
                # The catalog plus this session does not fit the input budget (checked before any paid call): answer
                # from a search instead.
                facts = [i for i in items if i["id"].startswith("fact:")]
                try:
                    found = await search(state)
                except Exception:
                    log.warning("Knowledge retrieval failed; handing off without logging payloads")
                    return {"result": handoff(state, "ai_error", "knowledge_retrieval_failed"), "steps": steps}
                catalog = False
                items = [{"id": i.id, "title": i.title, "text": i.text, "attributes": i.attributes}
                         for i in found] + facts
                if not items:
                    return {"result": handoff(state, "insufficient_information", "knowledge_insufficient"),
                            "steps": steps}
                answer, usage = await provider.answer(answer_context(items))
        except ProviderError as error:
            return {"result": handoff(state, "ai_error", f"answer_{error.code.lower()}"), "steps": steps}
        total = add_usage(state["usage"], usage)
        state = {**state, "usage": total}
        known = {item["id"]: item for item in items}
        cited = answer.cited_source_ids
        text = sanitize(answer.text)
        if answer.needs_human:
            output = handoff(state, "insufficient_information", "model_requested_human")
        elif answer.kind == "clarify":
            output = (result(state, "clarify", "model_clarification", text, requires_review=True,
                             confidence=answer.confidence)
                      if text and len(text) <= ANSWER_MAX_CHARS else
                      handoff(state, "ai_error", "invalid_answer_output"))
        else:
            sources = "\n".join(f"{known[i]['title']}\n{known[i]['text']}\n{json.dumps(known[i]['attributes'], ensure_ascii=False)}"
                                for i in cited if i in known)
            if (not cited or len(set(cited)) != len(cited) or any(i not in known for i in cited)):
                output = handoff(state, "insufficient_information", "ungrounded_answer")
            elif answer.confidence < min_confidence:
                output = handoff(state, "insufficient_information", "low_answer_confidence")
            elif not text or len(text) > ANSWER_MAX_CHARS:
                output = handoff(state, "ai_error", "invalid_answer_output")
            elif not numbers(text) <= numbers(sources) | numbers(request.message):
                # Every price, stock count or other number must come from the cited records.
                output = handoff(state, "insufficient_information", "ungrounded_number")
            else:
                cited_records = [known[i] for i in cited]
                competing = catalog_competitors(text, cited_records, items,
                                                " ".join([*customer_turns(state), request.message])) \
                    if catalog else items
                strict = attributed(text, cited_records, competing,
                                    " ".join([*customer_turns(state), request.message]))
                output = result(state, "generate", "knowledge_answer" if strict else REVIEW_ONLY_REASON, text,
                                cited_source_ids=cited, confidence=answer.confidence)
        return {"result": output.model_copy(update={"usage": total}), "usage": total, "steps": steps}

    def ask_clarification(state):
        return {"result": result(state, "clarify", state["decision"].reason or "needs_clarification", clarification),
                "steps": [*state["steps"], "ask_clarification"]}

    def request_human(state):
        decision = state["decision"]
        reason = decision.reason or ("ai_disabled" if provider.name == "disabled" else
                                     "no_unique_active_script_fake_model_only" if provider.simulated else
                                     "human_review_required")
        return {"result": result(state, "human", reason), "steps": [*state["steps"], "request_human"]}

    def validate_output(state):
        output = state["result"]
        text = output.text
        invalid = {"route": "human", "text": None, "script_id": None, "candidate_kind": "handoff",
                   "cited_source_ids": [], "requires_review": False, "needs_human": True}
        if text and ("{" in text or "}" in text):
            output = output.model_copy(update={**invalid, "reason": "unresolved_script_variables",
                                               "handoff_reason": "ai_error"})
        elif text and output.requires_review:
            # Model text keeps tenant numbers (prices, hotline) but never contacts absent from the knowledge.
            allowed = contact_values("\n".join(i["text"] for i in state.get("knowledge") or []))
            clean = unicodedata.normalize("NFC", sanitize(text))
            redacted = redact_pii(clean, addresses=False, keep=allowed)
            update = {"text": redacted}
            if redacted != clean and output.reason == "knowledge_answer":
                # A contact the knowledge does not hold (injected or echoed from the customer) was masked: the
                # placeholder text is never sent automatically.
                update["reason"] = REVIEW_ONLY_REASON
            output = output.model_copy(update=update)
        elif text:
            text = redact(sanitize(text))
            if not text or len(text) > 4000:
                output = output.model_copy(update={**invalid, "reason": "invalid_candidate_output",
                                                   "handoff_reason": "ai_error"})
            else:
                output = output.model_copy(update={"text": text})
        steps = [*state["steps"], "validate_output"]
        output = PreviewResult.model_validate(output.model_copy(update={"steps": steps}).model_dump())
        json.dumps(output.model_dump(), allow_nan=False)
        return {"steps": steps, "result": output}

    builder = StateGraph(State)
    nodes = {"validate_input": validate_input, "prepare_context": prepare_context,
             "classify_intent": classify_intent, "render_script": render_script,
             "generate_candidate": generate_candidate, "retrieve_knowledge": retrieve_knowledge,
             "answer_candidate": answer_candidate, "ask_clarification": ask_clarification,
             "request_human": request_human, "validate_output": validate_output}
    for name, function in nodes.items():
        builder.add_node(name, function)
    builder.add_edge(START, "validate_input")
    builder.add_edge("validate_input", "prepare_context")
    builder.add_edge("prepare_context", "classify_intent")
    builder.add_conditional_edges("classify_intent", lambda s: {
        "script": "render_script", "generate": "generate_candidate", "answer": "retrieve_knowledge",
        "clarify": "ask_clarification", "human": "request_human",
    }[s["decision"].route])
    builder.add_edge("retrieve_knowledge", "answer_candidate")
    for node in ("render_script", "generate_candidate", "answer_candidate", "ask_clarification", "request_human"):
        builder.add_edge(node, "validate_output")
    builder.add_edge("validate_output", END)
    return builder.compile()


preview_graph = build_graph(FakeProvider())
