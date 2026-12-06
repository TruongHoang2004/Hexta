"""Whole-session context, the L1 summary cache, the L2 embedding cache and concurrent workers."""

import asyncio
import os
from uuid import uuid4

import pytest

from hexta_ai.context import (ContextConfig, MemorySummaryStore, SessionContextBuilder, SummaryStore,
                              deterministic_summary, prefix_digest, split_window)
from hexta_ai.graph import PreviewRequest, build_graph
from hexta_ai.knowledge.embeddings import CachedEmbeddings
from hexta_ai.knowledge.models import KnowledgeItem
from hexta_ai.providers.fake import FakeProvider
from hexta_ai.routing.decision import RouteDecision

DSN = os.getenv("AI_TEST_DATABASE_URL")


def session(n, prefix="m"):
    return [{"id": f"{prefix}{i:04d}", "role": "user" if i % 2 == 0 else "assistant",
             "text": f"tin nhắn số {i}" + (" áo polo xanh size L" if i == 0 else "")} for i in range(n)]


class CountingProvider(FakeProvider):
    def __init__(self, fail=False):
        self.calls = []
        self.fail = fail
        self.answered = []

    async def summarize(self, previous, messages, limit):
        if self.fail:
            raise RuntimeError("summarizer down")
        self.calls.append((previous, [m["text"] for m in messages]))
        return await super().summarize(previous, messages, limit)

    async def answer(self, context):
        self.answered.append(context)
        return await super().answer(context)


def test_split_window_keeps_newest_messages_within_both_limits():
    config = ContextConfig(recent_messages=5, recent_chars=200)
    history = session(30)
    assert split_window(history, config) == 25
    long = [{"id": str(i), "role": "user", "text": "x" * 150} for i in range(10)]
    # Only one 150-char message fits 200 chars; the newest message is always kept even when it alone is too long.
    assert split_window(long, config) == 9
    assert split_window([{"id": "1", "role": "user", "text": "y" * 500}], config) == 0
    assert split_window(session(3), config) == 0


def test_whole_session_reaches_the_answer_as_summary_plus_recent_window():
    provider = CountingProvider()
    builder = SessionContextBuilder(provider, MemorySummaryStore(), ContextConfig(recent_messages=12))

    class AnswerRouter:
        name, model, simulated = "test", "test", True

        async def route(self, message, scripts, history):
            # The router reads the whole session itself and bounds it; only the answer prompt uses the summary.
            assert len(history) == 60
            return RouteDecision(route="answer", probability=0.9, router="deterministic", router_model="test")

        async def close(self):
            pass

    class Knowledge:
        simulated = True

        def __init__(self):
            self.calls = []

        async def catalog(self, tenant, *, active_script_ids, tags=None):
            return None

        async def retrieve(self, tenant, query, *, active_script_ids, context_query=None, tags=None):
            self.calls.append((query, context_query))
            return [KnowledgeItem(id="product:polo", title="Áo polo", text="Áo polo xanh giá 250000.", attributes={})]

    knowledge = Knowledge()
    graph = build_graph(provider, router=AnswerRouter(), knowledge=knowledge, sessions=builder, retrieval_history=2)
    request = PreviewRequest(message="giá bao nhiêu vậy shop?", history=session(60), tenant_id="t1", session_id="s1",
                             allow_knowledge_answer=True)
    result = asyncio.run(graph.ainvoke({"request": request}))["result"]
    assert result.context_messages == 60 and result.context_summarized == 48 and result.context_cache == "rebuilt"
    sent = provider.answered[0]
    assert list(sent)[:2] == ["conversation_summary", "conversation"]
    assert len(sent["conversation"]) == 12 and "áo polo xanh size L" in sent["conversation_summary"]
    # The first message (the product) is 59 messages back: only the summary carries it to the model.
    assert all("áo polo" not in m["text"] for m in sent["conversation"])
    query, context_query = knowledge.calls[0]
    assert query == "giá bao nhiêu vậy shop?" and context_query.endswith(query) and context_query != query


def test_summary_cache_folds_incrementally_and_reuses_hits():
    provider = CountingProvider()
    store = MemorySummaryStore()
    builder = SessionContextBuilder(provider, store, ContextConfig(recent_messages=4, recent_chars=6000))
    history = session(10)

    async def scenario():
        first = await builder.build("t1", "s1", history[:8])  # older: 4 messages
        assert first.cache == "rebuilt" and first.summarized == 4 and len(provider.calls[-1][1]) == 4
        again = await builder.build("t1", "s1", history[:8])
        assert again.cache == "hit" and again.summary == first.summary and len(provider.calls) == 1
        grown = await builder.build("t1", "s1", history[:10])  # two more messages left the window
        assert grown.cache == "extended" and grown.summarized == 6
        assert provider.calls[-1] == (first.summary, [history[4]["text"], history[5]["text"]])
        # A different prefix (edited or foreign history) is never reused.
        changed = [dict(history[0], text="khác"), *history[1:10]]
        rebuilt = await builder.build("t1", "s1", changed)
        assert rebuilt.cache == "rebuilt" and len(provider.calls[-1][1]) == 6
        # Same session id in another tenant never sees this tenant's summary.
        other = await builder.build("t2", "s1", history[:10])
        assert other.cache == "rebuilt"
        assert store.rows[("t1", "s1")]["summary"] != "" and ("t2", "s1") in store.rows

    asyncio.run(scenario())
    assert builder.stats["summarizer_calls"] == 4 and builder.stats["hit"] == 1


def test_cache_and_summarizer_failures_degrade_without_failing():
    class BrokenStore:
        async def get(self, tenant, session):
            raise RuntimeError("db down")

        async def put(self, *args):
            raise RuntimeError("db down")

    async def scenario():
        broken = await SessionContextBuilder(CountingProvider(), BrokenStore(), ContextConfig(recent_messages=4)) \
            .build("t1", "s1", session(10))
        assert broken.cache == "miss" and broken.summary and len(broken.recent) == 4
        down = await SessionContextBuilder(CountingProvider(fail=True), MemorySummaryStore(),
                                           ContextConfig(recent_messages=4)).build("t1", "s1", session(10))
        assert down.cache == "degraded" and down.summary == "" and len(down.recent) == 4

    asyncio.run(scenario())


def test_summarizer_never_sees_contact_details_and_stays_bounded():
    provider = CountingProvider()
    builder = SessionContextBuilder(provider, None, ContextConfig(recent_messages=1, summary_chars=300))
    history = [{"id": "1", "role": "user", "text": "số mình 0912 345 678, mail a.b@gmail.com"},
               *[{"id": str(i), "role": "user", "text": "nội dung dài " * 20} for i in range(2, 40)],
               {"id": "99", "role": "user", "text": "mới nhất"}]
    built = asyncio.run(builder.build("t1", "s1", history))
    sent = " ".join(provider.calls[0][1])
    assert "0912" not in sent and "a.b@gmail.com" not in sent
    assert len(built.summary) <= 300 and built.cache == "miss"


def test_deterministic_summary_keeps_newest_lines_within_limit():
    text = deterministic_summary("Khách: hỏi áo", [{"role": "assistant", "text": "Dạ có ạ"}], 100)
    assert text.split("\n") == ["Khách: hỏi áo", "Shop: Dạ có ạ"]
    assert len(deterministic_summary("", session(200), 500)) <= 500


def test_prefix_digest_is_order_and_boundary_sensitive():
    a = [{"id": "1", "role": "user", "text": "ab"}, {"id": "2", "role": "user", "text": "c"}]
    b = [{"id": "1", "role": "user", "text": "a"}, {"id": "2", "role": "user", "text": "bc"}]
    assert prefix_digest(a, 2) != prefix_digest(b, 2) and prefix_digest(a, 1) != prefix_digest(a, 2)
    assert len(prefix_digest(a, 2)) == 32


def test_embedding_cache_hits_misses_ttl_and_model_keys():
    class Inner:
        model, simulated = "m1", True

        def __init__(self):
            self.calls = 0

        async def embed_query(self, text):
            self.calls += 1
            return [float(len(text))]

        async def embed_documents(self, texts):
            return [[1.0] for _ in texts]

        async def close(self):
            pass

    now = [0.0]
    inner = Inner()
    cache = CachedEmbeddings(inner, size=2, ttl_seconds=10, clock=lambda: now[0])

    async def scenario():
        assert await cache.embed_query("a") == [1.0]
        assert await cache.embed_query("a") == [1.0] and inner.calls == 1 and cache.hits == 1
        await cache.embed_query("bb")
        await cache.embed_query("ccc")  # evicts "a" (LRU size 2)
        await cache.embed_query("a")
        assert inner.calls == 4
        now[0] = 11  # TTL expired
        await cache.embed_query("ccc")
        assert inner.calls == 5
        inner.model = "m2"  # a model change never serves an old vector
        await cache.embed_query("ccc")
        assert inner.calls == 6 and cache.model == "m2"

    asyncio.run(scenario())


def test_concurrent_workers_start_and_stop_together():
    from hexta_ai.durable import DurableAIService

    class Store:
        lease_seconds = 60

        def __init__(self):
            self.claims = 0
            self.closed = False

        async def ping(self):
            pass

        async def claim(self):
            self.claims += 1
            await asyncio.sleep(0.01)
            return None

        async def close(self):
            self.closed = True

    async def scenario():
        store = Store()
        service = DurableAIService("test-startup-service-token", store, concurrency=4)
        await service.start()
        await asyncio.sleep(0.05)
        assert len(service.workers) == 4 and service.worker is service.workers[0]
        await service.ready()
        await service.close()
        assert store.closed and all(w.done() for w in service.workers) and store.claims >= 4

    asyncio.run(scenario())


def test_worker_concurrency_setting_is_validated(monkeypatch):
    from hexta_ai.durable import worker_concurrency_from_env

    monkeypatch.setenv("AI_WORKER_CONCURRENCY", "8")
    assert worker_concurrency_from_env() == 8
    for bad in ("0", "33", "x"):
        monkeypatch.setenv("AI_WORKER_CONCURRENCY", bad)
        with pytest.raises(RuntimeError):
            worker_concurrency_from_env()


@pytest.mark.skipif(not DSN, reason="AI_TEST_DATABASE_URL is required")
def test_postgres_summary_store_keeps_the_widest_summary_per_tenant_session():
    from hexta_ai.store import PostgresPool

    async def scenario():
        async with PostgresPool(DSN) as pool:
            store = SummaryStore(pool)
            tenant = "test-" + uuid4().hex
            digest = b"\x01" * 32
            await store.put(tenant, "s1", 10, digest, "mười tin", "fake:deterministic:1500")
            await store.put(tenant, "s1", 8, b"\x02" * 32, "tám tin", "fake:deterministic:1500")
            row = await store.get(tenant, "s1")
            assert row["covered_count"] == 10 and row["summary"] == "mười tin" and bytes(row["covered_digest"]) == digest
            await store.put(tenant, "s1", 12, b"\x03" * 32, "mười hai tin", "fake:deterministic:1500")
            assert (await store.get(tenant, "s1"))["covered_count"] == 12
            assert await store.get("other-" + tenant, "s1") is None
            # The builder works end to end on the durable store.
            builder = SessionContextBuilder(CountingProvider(), store, ContextConfig(recent_messages=4))
            history = session(20)
            first = await builder.build(tenant, "s2", history)
            second = await builder.build(tenant, "s2", history)
            assert first.cache == "rebuilt" and second.cache == "hit" and second.summary == first.summary
            async with pool.connect() as db:
                await db.execute("DELETE FROM ai_runtime.session_summaries WHERE tenant_id=%s", (tenant,))

    asyncio.run(scenario())


def test_retrieval_merges_the_history_query_keeping_the_higher_similarity():
    from hexta_ai.knowledge.service import KnowledgeService, RagConfig

    def row(source, similarity, content="c"):
        return {"source_type": "product", "source_id": source, "content": content, "title": source,
                "attributes": {}, "similarity": similarity, "token_estimate": 10}

    class Store:
        def __init__(self):
            self.vectors = []

        async def search(self, tenant, vector, *, model, limit, tags=None):
            self.vectors.append(vector)
            # The plain follow-up finds nothing useful; the history query finds the product named earlier.
            return [row("shirt", 0.6)] if vector == [1.0] else [row("polo", 0.9), row("shirt", 0.7)]

    class Embeddings:
        model, simulated = "m", True

        async def embed_query(self, text):
            return [1.0] if text == "giá bao nhiêu?" else [2.0]

    store = Store()
    service = KnowledgeService(store, Embeddings(), RagConfig(min_similarity=0.5, top_k=6))
    found = asyncio.run(service.retrieve("t1", "giá bao nhiêu?", active_script_ids=set(),
                                         context_query="áo polo xanh còn không giá bao nhiêu?"))
    assert [(i.id, i.similarity) for i in found] == [("product:polo", 0.9), ("product:shirt", 0.7)]
    assert len(store.vectors) == 2
    plain = asyncio.run(service.retrieve("t1", "giá bao nhiêu?", active_script_ids=set()))
    assert [i.id for i in plain] == ["product:shirt"] and len(store.vectors) == 3
