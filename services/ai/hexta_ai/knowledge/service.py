"""Idempotent knowledge ingest and tenant-isolated retrieval for grounded answers."""

import json
import logging
import os

from pydantic import BaseModel, Field, ValidationError

from hexta_ai.knowledge.models import KnowledgeInput, KnowledgeItem, document_chunks
from hexta_ai.knowledge.store import KnowledgeStore, Retry

log = logging.getLogger(__name__)


def estimate_tokens(text: str) -> int:
    """Same conservative UTF-8 byte estimate as the provider input budget; never billed usage."""
    return max(1, len(text.encode("utf-8")))


# Review examples (staff-reviewed replies): at most EXAMPLE_LIMIT per answer; staff priority shifts the ranking.
EXAMPLE_LIMIT = 3
PRIORITY_BOOST = {"high": 0.1, "normal": 0.0, "low": -0.1}
EXAMPLE_QUESTION_PREFIX = "Khách hỏi:"


class RagConfig(BaseModel):
    top_k: int = Field(default=6, ge=1, le=20)
    min_similarity: float = Field(default=0.55, ge=-1, le=1)
    max_context_tokens: int = Field(default=6000, ge=200, le=32000)
    # Tenants whose whole knowledge fits this estimated budget send all of it (stable order, prompt-cached) instead of
    # vector search; 0 always uses search. Estimated units are UTF-8 bytes, like the provider input budget.
    full_catalog_max_tokens: int = Field(default=120000, ge=0, le=400000)


def rag_config_from_env() -> RagConfig:
    """Strict: raises RuntimeError naming the settings (never their values) when any AI_RAG_* value is invalid."""
    try:
        return RagConfig(top_k=os.getenv("AI_RAG_TOP_K", "6"), min_similarity=os.getenv("AI_RAG_MIN_SIMILARITY", "0.55"),
                         max_context_tokens=os.getenv("AI_RAG_MAX_CONTEXT_TOKENS", "6000"),
                         full_catalog_max_tokens=os.getenv("AI_KNOWLEDGE_FULL_MAX_TOKENS", "120000"))
    except ValidationError:
        raise RuntimeError("Invalid retrieval configuration (AI_RAG_TOP_K, AI_RAG_MIN_SIMILARITY, "
                           "AI_RAG_MAX_CONTEXT_TOKENS or AI_KNOWLEDGE_FULL_MAX_TOKENS)") from None


def decide(row: dict | None, document: KnowledgeInput, model: str) -> str:
    """Pure ingest decision against the current source row (or tombstone)."""
    if row is None:
        return "created"
    stored = row["source_revision"]
    if document.source_revision < stored:
        return "stale"
    if row["deleted"]:
        return "created" if document.source_revision > stored else "stale"
    same_text = bytes(row["content_hash"]) == document.content_hash()
    # Tags, like attributes, are not embedded: a tag change updates the source without re-embedding.
    same_attributes = (row["attributes"] or {}) == document.attributes and sorted(row.get("tags") or []) == document.tags
    same_model = row["embedding_model"] == model
    if document.source_revision == stored:
        if not same_text:
            return "stale"  # Changed text must carry a newer revision.
        if not same_model:
            return "updated"
        # Same revision and text with other attributes: the sender now derives more of them (a re-sync after Go added
        # an attribute, such as a single variant's name), not a concurrent edit, which always carries a new revision.
        return "unchanged" if same_attributes else "attributes_updated"
    if not same_text or not same_model:
        return "updated"
    return "attributes_updated" if not same_attributes else "unchanged"


class KnowledgeService:
    def __init__(self, store: KnowledgeStore, embeddings, config: RagConfig | None = None):
        self.store = store
        self.embeddings = embeddings
        self.config = config or RagConfig()

    @property
    def simulated(self) -> bool:
        return self.embeddings.simulated

    async def ping(self):
        await self.store.ping()

    async def upsert(self, tenant: str, document: KnowledgeInput) -> tuple[str, int]:
        model = self.embeddings.model
        for _ in range(3):
            row = await self.store.source(tenant, document.source_type, document.source_id)
            action = decide(row, document, model)
            chunks = None
            if action in ("created", "updated"):
                texts = document_chunks(document)
                vectors = await self.embeddings.embed_documents(texts)
                chunks = [(text, estimate_tokens(text), vector) for text, vector in zip(texts, vectors)]
            try:
                outcome = await self.store.write(tenant, document, model=model, chunks=chunks,
                                                 decide=lambda current: decide(current, document, model))
            except Retry:
                continue
            count = len(chunks) if chunks is not None else (row or {}).get("chunk_count", 0)
            return outcome, count if outcome != "stale" else 0
        raise Retry()

    async def delete(self, tenant: str, source_type: str, source_id: str, revision: int) -> str:
        for _ in range(3):
            try:
                return await self.store.delete(tenant, source_type, source_id, revision)
            except Retry:
                continue
        raise Retry()

    async def catalog(self, tenant: str, *, active_script_ids: set[str],
                      tags: list[str] | None = None) -> list[KnowledgeItem] | None:
        """All of the tenant's knowledge in a stable order (so the answer prompt prefix can be cached), or None when its
        rendered size exceeds full_catalog_max_tokens and the caller should search instead. Same script eligibility as
        retrieve. tags (the bot's knowledge scope) keep sources with one of them plus untagged ones; empty: all."""
        limit = self.config.full_catalog_max_tokens
        rows = await self.store.catalog(tenant, max_tokens=limit, tags=tags or []) if limit > 0 else None
        if rows is None:
            return None
        items: dict[str, KnowledgeItem] = {}
        for row in rows:
            attributes = row["attributes"] or {}
            if row["source_type"] == "script" and attributes.get("version_id") not in active_script_ids:
                continue
            key = f"{row['source_type']}:{row['source_id']}"
            if key in items:
                items[key].text += "\n" + row["content"]
            else:
                items[key] = KnowledgeItem(id=key, title=row["title"], text=row["content"], attributes=attributes)
        # The chunk sum above is only a lower bound: measure what the answer prompt will carry (ids, titles,
        # attributes and JSON escaping included), in the provider budget's units.
        rendered = json.dumps([i.model_dump(exclude={"similarity"}) for i in items.values()], ensure_ascii=False)
        if estimate_tokens(rendered) > limit:
            return None
        return list(items.values())

    async def retrieve(self, tenant: str, query: str, *, active_script_ids: set[str],
                       context_query: str | None = None, tags: list[str] | None = None) -> list[KnowledgeItem]:
        """Top-k tenant chunks above the similarity floor, merged per source, within the context budget.

        context_query (the message with the latest customer messages) is searched as well, so a follow-up that only
        refers to an earlier product still finds it; each chunk keeps its higher similarity of the two searches."""
        queries = [query] + ([context_query] if context_query and context_query != query else [])
        rows_by_chunk: dict[tuple, dict] = {}
        for text in queries:
            vector = await self.embeddings.embed_query(text)
            for row in await self.store.search(tenant, vector, model=self.embeddings.model, limit=self.config.top_k * 2,
                                               tags=tags or []):
                key = (row["source_type"], row["source_id"], row["content"])
                if key not in rows_by_chunk or row["similarity"] > rows_by_chunk[key]["similarity"]:
                    rows_by_chunk[key] = row
        rows = sorted(rows_by_chunk.values(), key=lambda r: r["similarity"], reverse=True)
        items: dict[str, KnowledgeItem] = {}
        order: list[str] = []
        budget = self.config.max_context_tokens
        selected = 0
        for row in rows:
            if row["similarity"] < self.config.min_similarity:
                continue
            attributes = row["attributes"] or {}
            # Only scripts whose currently active version Go authorized for this run may ground an answer.
            if row["source_type"] == "script" and attributes.get("version_id") not in active_script_ids:
                continue
            if selected >= self.config.top_k or row["token_estimate"] > budget:
                continue
            budget -= row["token_estimate"]
            selected += 1
            key = f"{row['source_type']}:{row['source_id']}"
            if key in items:
                items[key].text += "\n" + row["content"]
            else:
                items[key] = KnowledgeItem(id=key, title=row["title"], text=row["content"],
                                           attributes=attributes, similarity=float(row["similarity"]))
                order.append(key)
        return [items[key] for key in order]

    async def examples(self, tenant: str, query: str, *, limit: int = EXAMPLE_LIMIT) -> list[dict]:
        """Staff-reviewed replies to questions like this one (owner decision 2026-12-04), for the answer model's style
        and decisions only: never knowledge, never citable. Ranked by similarity plus the staff-set priority boost;
        only examples whose own similarity reaches the floor are used."""
        vector = await self.embeddings.embed_query(query)
        rows = await self.store.search(tenant, vector, model=self.embeddings.model, limit=limit * 4, reviews=True)
        best: dict[str, tuple[float, dict]] = {}
        for row in rows:
            if row["similarity"] < self.config.min_similarity:
                continue
            attributes = row["attributes"] or {}
            score = float(row["similarity"]) + PRIORITY_BOOST.get(attributes.get("priority", "normal"), 0.0)
            if row["source_id"] not in best or score > best[row["source_id"]][0]:
                question = row["content"].removeprefix(EXAMPLE_QUESTION_PREFIX).strip()
                example = {"question": question, "outcome": attributes.get("outcome", ""),
                           "ai_reply": attributes.get("ai_reply", "")}
                if attributes.get("staff_reply"):
                    example["staff_reply"] = attributes["staff_reply"]
                best[row["source_id"]] = (score, example)
        ranked = sorted(best.values(), key=lambda pair: pair[0], reverse=True)
        return [example for _, example in ranked[:limit]]

    async def close(self):
        await self.store.close()
        await self.embeddings.close()


def safe_embeddings_from_env(*, paid_allowed: bool = True):
    """Embeddings for the runtime, failing safe to the offline hashing model: while AI is disabled (no paid call) or
    when the real model is misconfigured (logged as an error). Chunks embedded with another model are ignored by
    retrieval until the knowledge re-sync command re-embeds them."""
    from hexta_ai.knowledge.embeddings import HashingEmbeddings, embeddings_from_env

    requested = os.getenv("AI_EMBEDDING_PROVIDER", "fake").strip().lower() or "fake"
    if requested != "fake" and not paid_allowed:
        log.warning("Knowledge embeddings use the offline hashing model: AI is disabled or offline (AI_PROVIDER is "
                    "not a real provider), so AI_EMBEDDING_PROVIDER is ignored")
        return HashingEmbeddings()
    try:
        return embeddings_from_env()
    except RuntimeError as error:
        log.error("Knowledge embeddings use the offline hashing model: %s (misconfiguration)", error)
        return HashingEmbeddings()


def knowledge_from_env(*, paid_embeddings: bool = True) -> KnowledgeService | None:
    """Knowledge needs the AI database; without AI_DATABASE_URL retrieval/ingest are unavailable. Invalid AI_RAG_*
    values disable knowledge (RAG off: no knowledge answers, ingest unavailable) with an error log instead of
    failing startup."""
    dsn = os.getenv("AI_DATABASE_URL", "").strip()
    if not dsn:
        return None
    try:
        config = rag_config_from_env()
    except RuntimeError as error:
        log.error("Knowledge retrieval disabled: %s (misconfiguration); answers hand off to staff", error)
        return None
    from hexta_ai.knowledge.embeddings import cached_embeddings_from_env

    try:
        embeddings = cached_embeddings_from_env(safe_embeddings_from_env(paid_allowed=paid_embeddings))
    except RuntimeError as error:
        log.error("Embedding cache disabled: %s (misconfiguration)", error)
        embeddings = safe_embeddings_from_env(paid_allowed=paid_embeddings)
    return KnowledgeService(KnowledgeStore(dsn), embeddings, config)
