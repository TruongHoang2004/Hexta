"""Jev (TypeSafe System One) message router. Output is untrusted; Go keeps all business authority.

One System One call per routed message. Jev reads the conversation itself, never a model-written summary: the
newest messages verbatim within a character budget (shop replies clipped, customer messages whole) and, for longer
sessions, an extractive digest of the older customer messages. Everything is typed-redacted, script trigger/answer
excerpts included. Facts, knowledge, constraints and identifiers are not sent. Script IDs are replaced by local
option labels. The automatic price reply adds one more call (price_only) with the redacted title and variant
name of the single product being confirmed.
"""

import asyncio
import logging
import math
import os
from collections.abc import Mapping
from typing import Any, Protocol

from pydantic import BaseModel, Field, SecretStr, ValidationError, model_validator

from hexta_ai.redaction import redact_pii
from hexta_ai.routing.decision import CUSTOMER_INTENTS, RouteDecision, UncertainRoute

log = logging.getLogger(__name__)

INTENTS = ("script", "answer", "clarify", "human")
INTENT_CRITERIA = {
    "script": "One of the shop's prepared replies directly and completely answers the customer's message.",
    "answer": ("A question about the shop's products, prices, stock, sizes, colors, shipping or store policies "
               "that the shop's own product and policy information could answer."),
    "clarify": "The message is too vague or incomplete to know what the customer wants.",
    "human": ("Needs a staff member: asks for a person, complains, reports a problem with an order, payment, "
              "delivery or refund, negotiates a price, or raises anything sensitive."),
}
CONVERSATION_NOTE = ("Read the latest message in the context of the conversation: recent_messages (oldest first) "
                     "and, for longer chats, earlier_customer_messages (older customer messages, oldest first).")
INTENT_INSTRUCTIONS = ("Decide how an online shop's chat assistant should handle the customer's latest message. "
                       "Messages are usually Vietnamese, sometimes without diacritics or with abbreviations. "
                       + CONVERSATION_NOTE)
HUMAN_INSTRUCTIONS = ("The customer explicitly asks to talk to a human staff member, complains, or reports a "
                      "problem with an existing order, payment, delivery or refund, in the latest message or earlier "
                      "in the conversation and still unresolved. " + CONVERSATION_NOTE)
CUSTOMER_INTENT_CRITERIA = {
    "purchase": "Wants to buy: asks about a product to choose or order it, its price, stock, size or colour, or how "
                "to order, pay or have it delivered for a new purchase.",
    "after_sales": "Is about an order or product already bought: order status, delivery of an existing order, "
                   "exchange, return, warranty, a defect or a complaint about it.",
    "information": "Only wants information that is not about buying or an existing order: the shop's address, "
                   "opening hours, policies in general, or small talk.",
}
CUSTOMER_INTENT_INSTRUCTIONS = ("What does the customer want, judging from the latest message read with the "
                                "conversation? " + CONVERSATION_NOTE)
SCRIPT_INSTRUCTIONS = "Which prepared reply best answers the customer's latest message?"
SCRIPT_FITS_INSTRUCTIONS = "One of these prepared replies fully answers the customer's latest message: "
PRICE_ONLY_INSTRUCTIONS = ("Read in the context of the conversation, the customer's latest message asks only for the "
                           "price of this exact product, and nothing else (not stock, another size, colour, model or "
                           "unit, a quantity or total, a discount, a deposit, shipping, a complaint or another "
                           "product): ")


class JevConfig(BaseModel):
    enabled: bool = False
    api_key: SecretStr = Field(default=SecretStr(""), repr=False)
    model: str = Field(default="jev-1.14.0", pattern=r"^[A-Za-z0-9._-]{1,64}$")
    base_url: str = Field(default="https://api.typesafe.ai", pattern=r"^https://[A-Za-z0-9.-]+(:\d+)?$")
    timeout: float = Field(default=5, ge=1, le=20)
    total_timeout: float = Field(default=12, ge=1, le=30)
    max_retries: int = Field(default=2, ge=0, le=5)
    min_probability: float = Field(default=0.6, ge=0, le=1)
    script_min_probability: float = Field(default=0.6, ge=0, le=1)
    noul_yes: float = Field(default=0.7, ge=0, le=1)
    noul_no: float = Field(default=0.3, ge=0, le=1)
    # Independent confirmation needed before the automatic price reply (see graph.price_template).
    price_min_probability: float = Field(default=0.85, ge=0.5, le=1)
    # Conversation sent to Jev: at most history_messages verbatim within context_chars (measured after redaction,
    # shop replies clipped to shop_message_chars); older customer messages as an extractive digest in earlier_chars.
    history_messages: int = Field(default=30, ge=0, le=400)
    context_chars: int = Field(default=4000, ge=500, le=20000)
    shop_message_chars: int = Field(default=300, ge=50, le=2000)
    earlier_chars: int = Field(default=1500, ge=0, le=4000)
    script_excerpt_chars: int = Field(default=300, ge=0, le=1000)

    @model_validator(mode="after")
    def ordered_thresholds(self):
        if self.noul_no >= self.noul_yes:
            raise ValueError("AI_JEV_NOUL_NO must be below AI_JEV_NOUL_YES")
        if self.model in ("jev-latest", "latest"):
            raise ValueError("Pin an explicit Jev model version")
        return self

    @property
    def active(self) -> bool:
        return self.enabled and bool(self.api_key.get_secret_value().strip())


ENV = {"enabled": "AI_JEV_ENABLED", "api_key": "TYPESAFE_API_KEY", "model": "AI_JEV_MODEL",
       "base_url": "AI_JEV_BASE_URL", "timeout": "AI_JEV_TIMEOUT", "total_timeout": "AI_JEV_TOTAL_TIMEOUT",
       "max_retries": "AI_JEV_MAX_RETRIES", "min_probability": "AI_JEV_MIN_PROBABILITY",
       "script_min_probability": "AI_JEV_SCRIPT_MIN_PROBABILITY", "noul_yes": "AI_JEV_NOUL_YES",
       "noul_no": "AI_JEV_NOUL_NO", "history_messages": "AI_JEV_HISTORY_MESSAGES",
       "context_chars": "AI_JEV_CONTEXT_CHARS", "shop_message_chars": "AI_JEV_SHOP_MESSAGE_CHARS",
       "earlier_chars": "AI_JEV_EARLIER_CHARS",
       "price_min_probability": "AI_JEV_PRICE_MIN_PROBABILITY"}


def jev_config_from_env() -> JevConfig:
    values = {field: os.environ[name].strip() for field, name in ENV.items() if os.environ.get(name, "").strip()}
    if "enabled" in values:
        values["enabled"] = values["enabled"].lower() in ("1", "true", "yes")
    try:
        return JevConfig(**values)
    except ValidationError:
        raise RuntimeError("Invalid Jev router configuration") from None


class JevUnavailable(Exception):
    """Safe failure category; never carries response bodies or credentials."""

    CODES = {"jev_bad_request", "jev_auth", "jev_rate_limited", "jev_unavailable", "jev_timeout",
             "jev_invalid_output", "jev_error"}

    def __init__(self, code: str = "jev_error"):
        self.code = code if code in self.CODES else "jev_error"
        super().__init__(self.code)


class SystemOneClient(Protocol):
    async def system_one(self, state: Any, questions: Mapping[str, Any], *, model: str | None = None) -> Any: ...

    async def aclose(self) -> None: ...


class _SdkClient:
    """Adapter over the official async SDK; created lazily so the SDK loads only when Jev is enabled."""

    def __init__(self, config: JevConfig, transport=None):
        from typesafe_sdk import AsyncTypeSafeClient, RetryPolicy

        # The SDK logs request/response bodies at DEBUG; never let TYPESAFE_LOG_LEVEL enable that here.
        logging.getLogger("typesafe_sdk").setLevel(logging.WARNING)
        # Retry only rate limiting/overload: a timed-out or dropped request may already have been charged.
        retry = RetryPolicy(max_retries=config.max_retries, http_statuses={429, 529}, api_connection_error=False,
                            api_timeout_error=False, timeout=config.total_timeout)
        self.client = AsyncTypeSafeClient(api_key=config.api_key.get_secret_value(), model=config.model,
                                          base_url=config.base_url, timeout=config.timeout, retry=retry,
                                          transport=transport)

    async def system_one(self, state, questions, *, model=None):
        from typesafe_sdk import Choice, Noul

        built = {name: (Choice(**q) if q["type"] == "choice" else Noul(**q)) for name, q in questions.items()}
        return await self.client.system_one(state=state, questions=built, model=model)

    async def aclose(self):
        await self.client.aclose()


def _map_sdk_error(error: BaseException) -> JevUnavailable:
    try:
        from typesafe_sdk import TypeSafeAPIError, TypeSafeAPIResponseValidationError, TypeSafeAPITimeoutError
    except ImportError:  # pragma: no cover - dependency is locked
        return JevUnavailable()
    if isinstance(error, (TimeoutError, TypeSafeAPITimeoutError)):
        return JevUnavailable("jev_timeout")
    if isinstance(error, TypeSafeAPIResponseValidationError):
        return JevUnavailable("jev_invalid_output")
    if isinstance(error, TypeSafeAPIError):
        status = error.status
        if status in (400, 413, 415, 422):
            return JevUnavailable("jev_bad_request")
        if status in (401, 403):
            return JevUnavailable("jev_auth")
        if status == 429:
            return JevUnavailable("jev_rate_limited")
        if status >= 500:
            return JevUnavailable("jev_unavailable")
    return JevUnavailable()


def _probability(value) -> float:
    if isinstance(value, bool) or not isinstance(value, (int, float)) or not math.isfinite(value):
        raise JevUnavailable("jev_invalid_output")
    if not -1e-6 <= value <= 1 + 1e-6:
        raise JevUnavailable("jev_invalid_output")
    return min(1.0, max(0.0, float(value)))


def _choice(response, name, labels) -> tuple[str, float]:
    answer = getattr(response, "choices", {}).get(name)
    if answer is None or answer.choice not in labels:
        raise JevUnavailable("jev_invalid_output")
    return answer.choice, _probability(answer.probabilities.get(answer.choice))


def _noul(response, name) -> float:
    answer = getattr(response, "nouls", {}).get(name)
    if answer is None:
        raise JevUnavailable("jev_invalid_output")
    return _probability(answer.noul)


class JevRouter:
    name = "jev"
    simulated = False
    # Fallback reason recorded when Jev answers below the configured thresholds.
    uncertain_reason = "jev_low_probability"

    def __init__(self, config: JevConfig, client: SystemOneClient | None = None):
        if not config.active:
            raise RuntimeError("Jev router requires AI_JEV_ENABLED=true and TYPESAFE_API_KEY")
        self.config = config
        self.model = config.model
        self.client = client if client is not None else _SdkClient(config)

    def conversation(self, history: list[dict]) -> tuple[list[dict], list[str]]:
        """The session as Jev reads it, oldest first: the newest messages verbatim, then a digest of older customer
        messages. Deterministic, no model call; each message is redacted before it is measured or clipped."""
        c = self.config
        recent, chars, start = [], 0, len(history)
        while start > 0 and len(recent) < c.history_messages:
            item = history[start - 1]
            customer = item["role"] == "user"
            text = " ".join(redact_pii(item["text"]).split())
            if not customer and len(text) > c.shop_message_chars:
                text = text[:c.shop_message_chars] + "…"
            if chars + len(text) > c.context_chars:
                break
            recent.append({"from": "customer" if customer else "shop", "text": text})
            chars += len(text)
            start -= 1
        earlier, size = [], 0
        for item in reversed(history[:start]):
            if item["role"] != "user":
                continue
            text = " ".join(redact_pii(item["text"]).split())
            line = text[:160] + ("…" if len(text) > 160 else "")
            if size + len(line) + 1 > c.earlier_chars:
                break
            earlier.append(line)
            size += len(line) + 1
        return recent[::-1], earlier[::-1]

    def state(self, message: str, history: list[dict]) -> dict:
        recent, earlier = self.conversation(history)
        state = {"customer_message": redact_pii(message), "recent_messages": recent}
        if earlier:
            state["earlier_customer_messages"] = earlier
        log.info("Jev context history=%d verbatim=%d earlier=%d", len(history), len(recent), len(earlier))
        return state

    async def _call(self, state, questions):
        try:
            async with asyncio.timeout(self.config.total_timeout + 1):
                return await self.client.system_one(state, questions, model=self.config.model)
        except JevUnavailable:
            raise
        except asyncio.CancelledError:
            raise
        except Exception as error:
            raise _map_sdk_error(error) from None

    async def price_only(self, message: str, history: list[dict], product: str) -> float:
        """Jev's probability that the customer only asks this product's price (the product's redacted title and
        variant name are sent, as script excerpts are). JevUnavailable on failure."""
        questions = {"price_only": {"type": "noul", "instructions": PRICE_ONLY_INSTRUCTIONS + redact_pii(product)}}
        return _noul(await self._call(self.state(message, history), questions), "price_only")

    def request(self, message: str, scripts: list[dict], history: list[dict]):
        """Build the redacted System One state and questions plus the local script label mapping."""
        state = self.state(message, history)
        labels = {f"s{i + 1}": s["id"] for i, s in enumerate(scripts)}
        options = {}
        for label, script in zip(labels, scripts):
            excerpt = script["text"][:self.config.script_excerpt_chars]
            options[label] = redact_pii(f"Customer phrases: {script['trigger']}. Prepared reply: {excerpt}")
        intents = {k: v for k, v in INTENT_CRITERIA.items() if k != "script" or options}
        questions = {
            "intent": {"type": "choice", "instructions": INTENT_INSTRUCTIONS, "criteria": intents},
            "wants_human": {"type": "noul", "instructions": HUMAN_INSTRUCTIONS},
            "customer_intent": {"type": "choice", "instructions": CUSTOMER_INTENT_INSTRUCTIONS,
                                "criteria": CUSTOMER_INTENT_CRITERIA},
        }
        if options:
            questions["script"] = {"type": "choice", "instructions": SCRIPT_INSTRUCTIONS, "criteria": options}
            listing = "; ".join(f"{label}: {text}" for label, text in options.items())
            questions["script_fits"] = {"type": "noul", "instructions": SCRIPT_FITS_INSTRUCTIONS + listing}
        return state, questions, labels

    async def route(self, message: str, scripts: list[dict], history: list[dict]) -> "RouteDecision | UncertainRoute | None":
        """A confident decision, None or UncertainRoute when uncertain (caller falls back), JevUnavailable on failure."""
        state, questions, labels = self.request(message, scripts, history)
        return self.decide(await self._call(state, questions), labels)

    def decide(self, response, labels: dict[str, str]) -> "RouteDecision | UncertainRoute | None":
        c = self.config
        allowed = tuple(k for k in INTENTS if k != "script" or labels)
        intent, probability = _choice(response, "intent", allowed)
        wants_human = _noul(response, "wants_human")
        decision = {"router": "jev", "router_model": self.model, "customer_intent": self.customer_intent(response)}
        if wants_human >= c.noul_yes:
            return RouteDecision(route="human", probability=wants_human, reason="jev_customer_requested_human",
                                 handoff_reason="customer_requested_staff", **decision)
        if probability < c.min_probability:
            return self.uncertain(decision["customer_intent"])
        if intent == "script":
            label, script_probability = _choice(response, "script", tuple(labels))
            if script_probability < c.script_min_probability or _noul(response, "script_fits") < c.noul_yes:
                return self.uncertain(decision["customer_intent"])
            return RouteDecision(route="script", script_id=labels[label], probability=min(probability, script_probability),
                                 reason="jev_script_match", **decision)
        if intent == "answer":
            if wants_human > c.noul_no:
                return self.uncertain(decision["customer_intent"])
            return RouteDecision(route="answer", probability=probability, reason="jev_knowledge_question", **decision)
        if intent == "clarify":
            return RouteDecision(route="clarify", probability=probability, reason="jev_needs_clarification", **decision)
        return RouteDecision(route="human", probability=probability, reason="jev_needs_staff",
                             handoff_reason="business_review", **decision)

    def customer_intent(self, response) -> str:
        """The customer's intent when Jev is confident enough, else "". A missing or invalid answer never fails the
        routing decision (the intent only labels the conversation)."""
        try:
            intent, probability = _choice(response, "customer_intent", CUSTOMER_INTENTS)
        except JevUnavailable:
            return ""
        return intent if probability >= self.config.min_probability else ""

    @staticmethod
    def uncertain(customer_intent: str):
        """Jev is unsure how to route: None (the caller falls back), or an UncertainRoute carrying the customer's
        intent when Jev knows it, so the fallback decision keeps it."""
        return UncertainRoute(customer_intent) if customer_intent else None

    async def close(self):
        closer = getattr(self.client, "aclose", None)
        if closer:
            await closer()


def jev_router_from_env(*, allowed: bool = True) -> JevRouter | None:
    """Jev only when enabled with a key and while AI is enabled (allowed). AI_JEV_ENABLED=true without
    TYPESAFE_API_KEY is a misconfiguration: it is logged as an error and Jev stays off (fail-safe, no crash)."""
    config = jev_config_from_env()
    if not config.enabled:
        return None
    if not config.active:
        log.error("Jev router off: AI_JEV_ENABLED=true but TYPESAFE_API_KEY is empty (misconfiguration)")
        return None
    if not allowed:
        log.warning("Jev router off: AI is disabled or offline (AI_PROVIDER is not a real provider), so no paid "
                    "routing call is made")
        return None
    return JevRouter(config)
