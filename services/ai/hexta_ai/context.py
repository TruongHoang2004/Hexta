"""Session context: the whole conversation session in a bounded prompt (design 2026-12-02_ai-session-context-cache).

Go sends every earlier message of the session (the turn). The prompt keeps the newest messages verbatim (the recent
window) and folds everything older into a rolling summary. Summaries are cached per session (L1): a cached summary
is reused only when the digest of the messages it covers matches the same prefix of the current request, and it is
extended incrementally with the messages that left the window since. Any cache or summarizer failure degrades to the
recent window alone; it never fails the run and never uses a summary that does not match.
"""

import hashlib
import logging
import os
from dataclasses import dataclass, field

from pydantic import BaseModel, Field, ValidationError

from hexta_ai.redaction import redact_pii

log = logging.getLogger(__name__)


class ContextConfig(BaseModel):
    recent_messages: int = Field(default=12, ge=1, le=100)
    recent_chars: int = Field(default=6000, ge=200, le=60000)
    summary_chars: int = Field(default=1500, ge=200, le=4000)


def context_config_from_env() -> ContextConfig:
    try:
        return ContextConfig(recent_messages=os.getenv("AI_CONTEXT_RECENT_MESSAGES", "12"),
                             recent_chars=os.getenv("AI_CONTEXT_RECENT_CHARS", "6000"),
                             summary_chars=os.getenv("AI_CONTEXT_SUMMARY_CHARS", "1500"))
    except ValidationError:
        raise RuntimeError("Invalid session context configuration (AI_CONTEXT_RECENT_MESSAGES, "
                           "AI_CONTEXT_RECENT_CHARS or AI_CONTEXT_SUMMARY_CHARS)") from None


@dataclass
class SessionContext:
    """What the prompt receives. summary covers history[:summarized]; recent is history[summarized:]."""

    recent: list[dict]
    summary: str = ""
    summarized: int = 0
    total: int = 0
    # "none" (everything fits the window), "hit", "extended", "rebuilt", "miss" (no cache), "degraded".
    cache: str = "none"
    steps: list[str] = field(default_factory=list)


def prefix_digest(history: list[dict], count: int) -> bytes:
    """SHA-256 over the ids and texts of the first count history items (length-prefixed, so no ambiguity)."""
    h = hashlib.sha256()
    for item in history[:count]:
        for part in (item.get("id", ""), item["role"], item["text"]):
            data = part.encode("utf-8")
            h.update(len(data).to_bytes(4, "big"))
            h.update(data)
    return h.digest()


def split_window(history: list[dict], config: ContextConfig) -> int:
    """Index of the first message of the recent window: the newest messages within both window limits."""
    start, chars = len(history), 0
    while start > 0 and len(history) - start < config.recent_messages:
        size = len(history[start - 1]["text"])
        if chars + size > config.recent_chars and start < len(history):
            break
        chars += size
        start -= 1
    return start


def deterministic_summary(previous: str, messages: list[dict], limit: int) -> str:
    """Offline summarizer (fake and disabled providers): an extractive digest, newest facts kept when trimming.

    It keeps each customer message and each shop reply as a short line; no model, no paid call. Real providers
    replace it with a model summary (StructuredProvider.summarize)."""
    lines = [line for line in previous.split("\n") if line] if previous else []
    for item in messages:
        who = "Khách" if item["role"] == "user" else "Shop"
        text = " ".join(item["text"].split())
        lines.append(f"{who}: {text[:160]}{'…' if len(text) > 160 else ''}")
    # Keep the newest lines within the limit; earlier lines are the oldest context.
    kept, size = [], 0
    for line in reversed(lines):
        if size + len(line) + 1 > limit:
            break
        kept.append(line)
        size += len(line) + 1
    return "\n".join(reversed(kept))


class SummaryStore:
    """L1 cache in ai_runtime.session_summaries. Tenant and session are the key; the digest guards reuse."""

    def __init__(self, pool):
        self.pool = pool

    async def get(self, tenant: str, session: str):
        async with self.pool.connect() as db:
            row = await (await db.execute(
                """UPDATE ai_runtime.session_summaries SET used_at=clock_timestamp()
                   WHERE tenant_id=%s AND session_id=%s
                   RETURNING covered_count, covered_digest, summary, summarizer""", (tenant, session))).fetchone()
            return row

    async def put(self, tenant: str, session: str, count: int, digest: bytes, summary: str, summarizer: str):
        # Concurrent runs of one session may both summarize: the row covering more messages wins.
        async with self.pool.connect() as db:
            await db.execute(
                """INSERT INTO ai_runtime.session_summaries
                   (tenant_id, session_id, covered_count, covered_digest, summary, summarizer)
                   VALUES (%s,%s,%s,%s,%s,%s)
                   ON CONFLICT (tenant_id, session_id) DO UPDATE SET covered_count=excluded.covered_count,
                     covered_digest=excluded.covered_digest, summary=excluded.summary,
                     summarizer=excluded.summarizer, used_at=clock_timestamp()
                   WHERE ai_runtime.session_summaries.covered_count < excluded.covered_count
                      OR ai_runtime.session_summaries.summarizer <> excluded.summarizer""",
                (tenant, session, count, digest, summary, summarizer))

    async def sweep(self, days: int = 30) -> int:
        async with self.pool.connect() as db:
            cursor = await db.execute("""DELETE FROM ai_runtime.session_summaries
                WHERE used_at < clock_timestamp() - (%s * interval '1 day')""", (days,))
            return cursor.rowcount


class MemorySummaryStore:
    """In-process L1 for tests and the HTTP preview path (no database)."""

    def __init__(self):
        self.rows = {}

    async def get(self, tenant, session):
        return self.rows.get((tenant, session))

    async def put(self, tenant, session, count, digest, summary, summarizer):
        current = self.rows.get((tenant, session))
        if current is None or current["covered_count"] < count or current["summarizer"] != summarizer:
            self.rows[(tenant, session)] = {"covered_count": count, "covered_digest": digest, "summary": summary,
                                            "summarizer": summarizer}

    async def sweep(self, days=30):
        return 0


class SessionContextBuilder:
    """Builds the bounded session context, using the provider's summarizer and the L1 store."""

    def __init__(self, provider, store=None, config: ContextConfig | None = None):
        self.provider = provider
        self.store = store
        self.config = config or ContextConfig()
        self.stats = {"hit": 0, "extended": 0, "rebuilt": 0, "miss": 0, "none": 0, "degraded": 0,
                      "summarized_messages": 0, "summarizer_calls": 0}

    @property
    def summarizer(self) -> str:
        return f"{self.provider.name}:{self.provider.model}:{self.config.summary_chars}"

    async def summarize(self, previous: str, messages: list[dict]) -> str:
        self.stats["summarizer_calls"] += 1
        self.stats["summarized_messages"] += len(messages)
        # Customer phones and emails never reach the summarizer; addresses stay for delivery questions.
        clean = [{"role": m["role"], "text": redact_pii(m["text"], addresses=False)} for m in messages]
        summary = await self.provider.summarize(previous, clean, self.config.summary_chars)
        return summary[:self.config.summary_chars]

    async def build(self, tenant: str | None, session: str | None, history: list[dict]) -> SessionContext:
        start = split_window(history, self.config)
        context = SessionContext(recent=history[start:], summarized=start, total=len(history))
        if start == 0:
            context.cache = "none"
            self.stats["none"] += 1
            return context
        older = history[:start]
        keyed = bool(tenant and session and self.store is not None)
        cached = None
        if keyed:
            try:
                cached = await self.store.get(tenant, session)
            except Exception:
                log.warning("Session summary cache read failed; summarizing without the cache")
                keyed = False
        try:
            if (cached and cached["summarizer"] == self.summarizer and 0 < cached["covered_count"] <= start
                    and bytes(cached["covered_digest"]) == prefix_digest(history, cached["covered_count"])):
                covered = cached["covered_count"]
                if covered == start:
                    context.summary, context.cache = cached["summary"], "hit"
                else:
                    context.summary = await self.summarize(cached["summary"], older[covered:])
                    context.cache = "extended"
            else:
                context.summary = await self.summarize("", older)
                context.cache = "rebuilt" if keyed else "miss"
        except Exception:
            # A summarizer failure must not fail the reply: answer from the recent window only.
            log.warning("Session summary unavailable; using the recent window only")
            context.summary, context.cache = "", "degraded"
            self.stats["degraded"] += 1
            return context
        self.stats[context.cache] += 1
        if keyed and context.cache != "hit" and context.summary:
            try:
                await self.store.put(tenant, session, start, prefix_digest(history, start), context.summary,
                                     self.summarizer)
            except Exception:
                log.warning("Session summary cache write failed; the next run summarizes again")
        log.info("Session context built messages=%d summarized=%d recent=%d cache=%s", context.total,
                 context.summarized, len(context.recent), context.cache)
        return context
