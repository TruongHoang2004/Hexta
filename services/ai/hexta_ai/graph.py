"""Bounded candidate routing. Only Go can authorize business actions or sending."""

import asyncio
import json
import logging
import os
import re
import unicodedata
from typing import Literal, TypedDict

from langgraph.graph import END, START, StateGraph
from pydantic import BaseModel, ConfigDict, Field, field_validator, model_validator

from hexta_ai.context import SessionContext, SessionContextBuilder
from hexta_ai.providers.base import BaseAIProvider, Classification, ProviderError, ToolCallError, Usage
from hexta_ai.providers.fake import FakeProvider
from hexta_ai.redaction import contact_values, redact_pii
from hexta_ai.routing.decision import CUSTOMER_INTENTS, HANDOFF_REASONS, RouteDecision, deterministic_decision
from hexta_ai.routing.jev import JevUnavailable
from hexta_ai.knowledge.models import tag_keys
from hexta_ai.tools import TOOL_NAMES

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


# Reason of a grounded model-written answer: a candidate for staff review, which Go sends automatically only for a
# tenant that opted in to written answers (owner decision 2026-12-04, replacing D2 for those tenants).
REVIEW_ONLY_REASON = "knowledge_answer_review"
# A written answer in which a contact was masked: always staff review (owner decision 2026-12-04 keeps it out of the
# written answer auto-send that opted-in tenants allow for REVIEW_ONLY_REASON).
MASKED_REASON = "knowledge_answer_masked"


# Owner 2026-12-03 ("Làm theo mẫu", then "tôi cần bạn phải tự hiểu được khách đang nhắc đến gì"): without the written
# answer opt-in (2026-12-04), model-written text never auto-sends; the only automatic AI reply is a price template filled from one product's data. Which product the
# customer means is understood by the answer model (price_question_product_id, so short names, missing accents and
# context work) and must be confirmed independently by Jev; the price itself never comes from a model.
# A title or variant name that itself carries a price, a promotion, a gift or an availability claim would be copied
# next to the real price.
TITLE_STATUS = re.compile(r"(?<!\w)(giá|sỉ|sale|giảm|khuyến|mãi|hết|còn|sẵn|giao|order|freeship|free|tặng|kèm|quà|mua|"
                          r"xả|thanh lý|deal|flash|hot)(?!\w)|\d\s*(k|đ|%|nghìn|ngàn|tr)(?!\w)")
# Seconds for Jev's price confirmation: summary, routing, the live tool phase (tools.ToolConfig.budget_seconds), the
# answer and this call stay under the 65 s run budget.
PRICE_CONFIRM_TIMEOUT = 5
# Variant names that only mean "the one default variant" (the web form's default is "Tiêu chuẩn" / "Standard").
DEFAULT_VARIANTS = {"mặc định", "default", "tiêu chuẩn", "standard"}


def vnd(value) -> str | None:
    """A whole VND amount as Go stores it ("150000") or as written ("150.000đ"), formatted "150.000đ"; else None."""
    text = str(value or "").strip().removesuffix("đ").strip()
    if re.fullmatch(r"\d{1,3}(?:\.\d{3})+", text):
        text = text.replace(".", "")
    elif not re.fullmatch(r"\d+", text):
        return None
    return f"{int(text):,}".replace(",", ".") + "đ"


# A whole VND amount written without thousand separators ("500000đ", "1250000 VND", "500000 đồng"); amounts already
# grouped ("500.000đ") and short numbers (sizes, quantities) never match.
VND_AMOUNT = re.compile(r"(?<![\d.,])(\d{4,})\s?(đồng|vnđ|vnd|đ|₫)(?!\w)", re.IGNORECASE)


def format_vnd_amounts(text: str) -> str:
    """Groups VND amounts in model-written text with dots for readability: "500000đ" -> "500.000đ". The digits are
    unchanged, so the number grounding check is unaffected."""
    return VND_AMOUNT.sub(lambda m: f"{int(m.group(1)):,}".replace(",", ".") + ("đ" if m.group(2) in ("đ", "₫") else " " + m.group(2)), text)


def price_template(product: dict | None) -> tuple[str, str] | None:
    """(reply, product label) for a price reply filled from the product's own data, or None when the data cannot back
    one: a product with a single variant whose name Go sends (so a pack such as "Combo 5 đôi" is never read as a unit
    price), a whole positive VND price, and a title and variant name with no price, promotion, gift or availability of
    their own. The template never states availability (owner 2026-12-03: synced stock may not match the shop's)."""
    if not product or not product["id"].startswith("product:"):
        return None
    title, attributes = product["title"].strip(), product["attributes"]
    variant = str(attributes.get("variant", "")).strip()
    price = vnd(attributes.get("price"))
    if (not title or not variant or price is None or price == "0đ"
            or any(re.search(r"_\d+$", key) for key in attributes)
            or any(TITLE_STATUS.search(v.lower()) or "{" in v or "}" in v for v in (title, variant))):
        return None
    name = title if variant.lower() in {title.lower(), *DEFAULT_VARIANTS} else f"{title} ({variant})"
    return f"Dạ {name} giá {price} ạ.", name

# Internal identifiers never reach a customer (owner decision B2, 2026-12-06): citation labels (product:<id>,
# tool:order:<id>, ...) and UUIDs. Citations stay in cited_source_ids for staff.
INTERNAL_ID = re.compile(
    r"[\[(]?\b(?:tool:)?(?:product|document|script|fact|order):[A-Za-z0-9_-]+[\])]?"
    r"|[\[(]?\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b[\])]?")
# The reason of a candidate whose text had internal identifiers removed: like a masked contact, it is never sent
# automatically (Go's auto-send gates accept only knowledge_answer / knowledge_answer_review).
INTERNAL_ID_REASON = "knowledge_answer_id_removed"


def strip_internal_ids(text: str, ids: list[str]) -> str:
    """Removes citation labels, UUIDs and the cited records' own ids (8+ characters, so prices and sizes survive)."""
    cleaned = INTERNAL_ID.sub("", text)
    for value in ids:
        raw = value.rsplit(":", 1)[-1]
        if len(raw) >= 8:
            cleaned = cleaned.replace(raw, "")
    return re.sub(r"[ \t]{2,}", " ", re.sub(r"\s+([,.;:!?])", r"\1", cleaned)).strip()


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
    # Live tools the bot's playbook turns off for this run (tenant bot customization P4); unknown names are rejected.
    disabled_tools: list[str] = Field(default_factory=list, max_length=10)
    # Knowledge tag keys the bot's playbook limits knowledge to (tenant bot customization P5); empty: all knowledge.
    knowledge_tags: list[str] = Field(default_factory=list, max_length=20)
    allow_generation: bool = False
    allow_knowledge_answer: bool = False
    tenant_id: str | None = Field(default=None, pattern=r"^[A-Za-z0-9_-]{1,100}$")
    # The session (Go turn id); with tenant_id it keys the session summary cache.
    session_id: str | None = Field(default=None, pattern=r"^[A-Za-z0-9_-]{1,100}$")
    # The durable run (Go's bot decision id); with tenant_id it authorizes live tool calls in Go. Preview has none.
    run_id: str | None = Field(default=None, pattern=r"^[A-Za-z0-9_-]{1,100}$")
    context_revision: int = Field(default=0, ge=0)
    control_generation: int = Field(default=0, ge=0)

    @field_validator("knowledge_tags")
    @classmethod
    def clean_knowledge_tags(cls, values):
        return tag_keys(values, limit=20)

    @field_validator("disabled_tools")
    @classmethod
    def known_tools(cls, values):
        if any(value not in TOOL_NAMES for value in values):
            raise ValueError("Invalid disabled tool")
        return list(dict.fromkeys(values))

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
    # The router's reading of what the customer wants (owner decision B1); "" when unknown.
    customer_intent: Literal["", *CUSTOMER_INTENTS] = ""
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
    examples: list  # staff-reviewed replies to similar questions (guidance, never knowledge)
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
                retrieval_history: int | None = None, tools=None):
    """router: optional primary router (JevRouter or the offline KeywordRouter; None = provider classifier).
    knowledge: optional KnowledgeService. sessions: SessionContextBuilder (default: no L1 cache).
    tools: optional ToolClient (live read-only tools in Go, used by durable runs on the answer route)."""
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
        # The shop's own AI instructions (constraints) only shape the wording of knowledge answers: the routing classifier
        # and the verbatim candidate generator never see them.
        context = request.model_dump(exclude={"tenant_id", "session_id", "run_id", "allow_knowledge_answer",
                                              "constraints", "disabled_tools", "knowledge_tags"})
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
        if not isinstance(decision, RouteDecision):
            # Never fall back to a paid model call: unique exact match or human. An uncertain router may still know
            # the customer's intent (UncertainRoute), which the fallback keeps.
            intent = getattr(decision, "customer_intent", "")
            decision = deterministic_decision(request.message, scripts, reason)
            decision = decision.model_copy(update={"router_model": router.model, "customer_intent": intent})
        elif decision.route == "answer" and not (request.allow_knowledge_answer
                                                 and (knowledge is not None or tools is not None)):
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
                  "route_probability": decision.probability, "router_fallback_reason": decision.fallback_reason,
                  "customer_intent": decision.customer_intent}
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
            found = None if provider.simulated else await knowledge.catalog(
                request.tenant_id, active_script_ids=active, tags=request.knowledge_tags)
            source = "catalog" if found is not None else "search"
            if found is None:
                found = await search(state)
        except Exception:
            # Storage/embedding failure: no answer without grounding; bodies never leave this process.
            log.warning("Knowledge retrieval failed; handing off without logging payloads")
            return {"knowledge": [], "knowledge_error": "knowledge_retrieval_failed", "steps": steps}
        items = [{"id": i.id, "title": i.title, "text": i.text, "attributes": i.attributes} for i in found] + items
        return {"knowledge": items, "knowledge_error": "", "knowledge_source": source,
                "examples": await reviewed_examples(request), "steps": steps}

    async def reviewed_examples(request) -> list[dict]:
        """Staff-reviewed replies to similar questions (guidance only); [] when unavailable or on any failure, which
        never blocks an answer."""
        finder = getattr(knowledge, "examples", None)
        if finder is None or provider.simulated:
            return []
        try:
            return await finder(request.tenant_id, redact_pii(request.message))
        except Exception:
            log.warning("Review example retrieval failed; answering without examples")
            return []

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
                                        context_query=context_query, tags=request.knowledge_tags)

    async def live_tools(state):
        """Records from Go's live tools (search_products, get_stock, get_order_status) for this run; ([], Usage())
        without tools or outside a durable run. The tool phase sees the conversation and the question only, never the
        knowledge, so it stays cheap; the answer step then sees knowledge and tool records together."""
        request = state["request"]
        if tools is None or not (request.tenant_id and request.run_id):
            return [], Usage()
        # The playbook may turn tools off for this bot; with none left there is no tool phase (and no paid call).
        specs = [spec for spec in tools.specs if spec["name"] not in request.disabled_tools]
        if not specs:
            return [], Usage()
        session = state["session"]
        # Owner rule 2026-12-04: no customer personal data in the tool phase (phones, emails and addresses masked).
        context = {"conversation_summary": redact_pii(session.summary),
                   "conversation": [{"role": h["role"], "text": redact_pii(h["text"])} for h in session.recent],
                   "customer_message": redact_pii(request.message)}

        async def call_tool(name, arguments):
            found = await tools.call(request.tenant_id, request.run_id, name, arguments)
            # Only Go's tool namespace may be cited from a tool result.
            return [r for r in found if r["id"].startswith("tool:")]

        async with asyncio.timeout(tools.config.budget_seconds):
            return await provider.gather(context, specs, call_tool, tools.config.max_rounds)

    async def answer_candidate(state):
        steps = [*state["steps"], "answer_candidate"]
        items = state.get("knowledge") or []
        try:
            found, tool_usage = await live_tools(state)
        except ToolCallError:
            return {"result": handoff(state, "ai_error", "tool_unavailable"), "steps": steps}
        except TimeoutError:
            return {"result": handoff(state, "ai_error", "tool_timeout"), "steps": steps}
        except ProviderError as error:
            return {"result": handoff(state, "ai_error", f"tools_{error.code.lower()}"), "steps": steps}
        if found:
            known_ids = {i["id"] for i in items}
            items = [*items, *[r for r in found if r["id"] not in known_ids]]
        state = {**state, "usage": add_usage(state["usage"], tool_usage)}
        # Without a knowledge service, live tools that found nothing mean missing information, not an AI error.
        unavailable = ("knowledge_retrieval_failed",) if tools is not None else (
            "knowledge_retrieval_failed", "knowledge_unavailable")
        if state.get("knowledge_error") in unavailable and not items:
            return {"result": handoff(state, "ai_error", state["knowledge_error"]), "steps": steps}
        if not items:
            return {"result": handoff(state, "insufficient_information", "knowledge_insufficient"), "steps": steps}
        request = state["request"]
        # Claude needs the question (addresses kept for shipping questions) but not customer phones/emails.
        session = state["session"]
        catalog = state.get("knowledge_source") == "catalog"

        # The owner's instructions for the AI (Go sends them as constraints), stable for the tenant: they lead.
        shop = {"shop_instructions": "\n".join(request.constraints)} if request.constraints else {}

        def answer_context(items):
            # Stable parts first, so providers can cache the prefix: the shop's instructions, then a whole catalog
            # (identical across the tenant's questions); otherwise the session (stable across a chat's turns) leads
            # and searched knowledge, which changes with every question, follows it.
            session_part = {
                "conversation_summary": session.summary,
                "conversation": [{"role": h["role"], "text": redact_pii(h["text"], addresses=False)}
                                 for h in session.recent]}
            question = {"customer_message": redact_pii(request.message, addresses=False)}
            # Staff-reviewed replies (not knowledge: never citable, so no number can be grounded on them).
            examples = {"reviewed_examples": state["examples"]} if state.get("examples") else {}
            if catalog:
                return {**shop, "knowledge": items, **session_part, **examples, **question}
            return {**shop, **session_part, "knowledge": items, **examples, **question}

        try:
            try:
                answer, usage = await provider.answer(answer_context(items))
            except ProviderError as error:
                if not (catalog and error.code == "INPUT_BUDGET_EXCEEDED"):
                    raise
                # The catalog plus this session does not fit the input budget (checked before any paid call): answer
                # from a search instead.
                facts = [i for i in items if i["id"].startswith(("fact:", "tool:"))]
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
            elif not numbers(strip_internal_ids(text, cited)) <= numbers(sources) | numbers(request.message):
                # Every price, stock count or other number must come from the cited records (identifiers, which are
                # removed before sending, are not numbers the customer reads).
                output = handoff(state, "insufficient_information", "ungrounded_number")
            else:
                template = await confirmed_price_template(state, answer, cited, known) \
                    if "{" not in text and "}" not in text else None  # A malformed reply is handed off below.
                # Only the service-filled template may auto-send; the model's own reply waits for staff review.
                output = (result(state, "generate", "knowledge_answer", template, cited_source_ids=cited,
                                 confidence=answer.confidence) if template else
                          result(state, "generate", REVIEW_ONLY_REASON, text, cited_source_ids=cited,
                                 confidence=answer.confidence))
        return {"result": output.model_copy(update={"usage": total}), "usage": total, "steps": steps}

    async def confirmed_price_template(state, answer, cited, known) -> str | None:
        """The price template when the answer model says the customer asks only this product's price, the product's
        data can back a template, and Jev independently agrees with enough probability; None otherwise (fail-closed:
        no router able to confirm, a Jev error or a low probability)."""
        target = answer.price_question_product_id
        # A reply citing anything else besides the flagged product shows ambiguity or another question: staff.
        filled = price_template(known.get(target)) if target and cited == [target] else None
        confirm = getattr(router, "price_only", None)
        if filled is None or confirm is None:
            if target:
                log.info("AI price template not used: product=%s reason=%s", target,
                         "not_eligible" if filled is None else "no_confirming_router")
            return None
        # Jev reads the whole session itself (bounded and redacted by the router), as for routing.
        history = [{"role": h.role, "text": h.text} for h in state["request"].history]
        try:
            # Bounded well inside the durable run budget, so a slow confirmation degrades to staff review instead of
            # failing a run whose paid answer is already valid.
            async with asyncio.timeout(PRICE_CONFIRM_TIMEOUT):
                probability = await confirm(state["request"].message, history, filled[1])
        except (JevUnavailable, TimeoutError) as error:
            log.warning("AI price template not used: product=%s reason=%s", target,
                        getattr(error, "code", "jev_timeout"))
            return None
        threshold = router.config.price_min_probability
        # Identifiers and probabilities only (no text), so the threshold can be tuned from live runs.
        log.info("AI price confirmation: product=%s probability=%.3f threshold=%.2f sent=%s", target, probability,
                 threshold, probability >= threshold)
        return filled[0] if probability >= threshold else None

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
        if text and output.route in ("generate", "clarify"):
            # Script text is the shop's own (Go sends the stored version); model-written text is checked.
            ids = [*output.cited_source_ids, *(item.get("id", "") for item in state.get("knowledge") or [])]
            stripped = strip_internal_ids(text, ids)
            if stripped != text.strip():
                # Owner decision B2: identifiers are removed; the reply then always waits for staff review.
                text = stripped
                output = output.model_copy(update={"text": stripped or None, "requires_review": True,
                                                   "reason": INTERNAL_ID_REASON})
                if not stripped:
                    output = output.model_copy(update={**invalid, "reason": "invalid_candidate_output",
                                                       "handoff_reason": "ai_error"})
        if text and output.route in ("generate", "clarify"):
            formatted = format_vnd_amounts(text)
            if formatted != text:
                text = formatted
                output = output.model_copy(update={"text": formatted})
        if text and ("{" in text or "}" in text):
            output = output.model_copy(update={**invalid, "reason": "unresolved_script_variables",
                                               "handoff_reason": "ai_error"})
        elif text and output.requires_review:
            # Model text keeps tenant numbers (prices, hotline) but never contacts absent from the knowledge.
            allowed = contact_values("\n".join(i["text"] for i in state.get("knowledge") or []))
            clean = unicodedata.normalize("NFC", sanitize(text))
            redacted = redact_pii(clean, addresses=False, keep=allowed)
            update = {"text": redacted}
            if redacted != clean and output.reason in ("knowledge_answer", REVIEW_ONLY_REASON):
                # A contact the knowledge does not hold (injected or echoed from the customer) was masked: the
                # placeholder text is never sent automatically, not even for a tenant that auto-sends written answers.
                update["reason"] = MASKED_REASON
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
