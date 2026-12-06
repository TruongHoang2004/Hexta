"""Offline benchmark of the session context design (design 2026-12-02_ai-session-context-cache, section 5).

    python -m hexta_ai.bench.context --out report.json [--database postgres://...]

No network and no paid calls: the provider is the offline fake with simulated latency, embeddings are the hashing
model with simulated latency. The worker-throughput part needs a disposable, Atlas-migrated AI database (--database);
without it that part is skipped. Every number is a simulation of costs, not a live measurement.
"""

import argparse
import asyncio
import json
import random
import statistics
import time
from uuid import uuid4

from hexta_ai.context import ContextConfig, MemorySummaryStore, SessionContextBuilder, split_window
from hexta_ai.graph import PreviewRequest, build_graph
from hexta_ai.knowledge.embeddings import CachedEmbeddings
from hexta_ai.knowledge.models import KnowledgeItem
from hexta_ai.providers.base import Usage
from hexta_ai.providers.fake import FakeProvider
from hexta_ai.routing.decision import RouteDecision

BUDGET_BYTES = 200000  # AI_MAX_INPUT_TOKENS default: the provider input budget (UTF-8 bytes)

CUSTOMER = ["Shop ơi áo polo xanh size L còn không ạ?", "Mình cao 1m70 nặng 65kg thì mặc size nào vừa?",
            "Phí ship về Quận 7 bao nhiêu vậy shop?", "Có màu đen không ạ, mình thích màu tối hơn.",
            "Nếu mặc không vừa thì đổi được không shop?", "Mình lấy 2 cái nhé, giao trong tuần được không?",
            "Chất vải có bị xù sau khi giặt không ạ?", "Shop có chương trình giảm giá nào không?"]
SHOP = ["Dạ áo polo xanh size L còn hàng ạ, giá 250.000đ.", "Dạ với chiều cao cân nặng đó bạn mặc size L vừa ạ.",
        "Dạ phí ship nội thành là 25.000đ, giao 1-2 ngày ạ.", "Dạ mẫu này có màu đen và xám đậm ạ.",
        "Dạ shop hỗ trợ đổi size trong 7 ngày nếu còn tem mác ạ.", "Dạ shop ghi nhận 2 áo, giao trong 2 ngày ạ.",
        "Dạ vải cotton cá sấu 4 chiều, giặt máy không xù ạ.", "Dạ tuần này giảm 10% cho đơn từ 2 sản phẩm ạ."]


def conversation(n: int, seed: int = 7) -> list[dict]:
    rng = random.Random(seed)
    return [{"id": f"{i:08d}", "role": "user" if i % 2 == 0 else "assistant",
             "text": rng.choice(CUSTOMER if i % 2 == 0 else SHOP)} for i in range(n)]


def size(value) -> int:
    return len(json.dumps(value, ensure_ascii=False).encode("utf-8"))


async def prompt_sizes(lengths) -> list[dict]:
    """Answer-prompt payload bytes per run: whole history verbatim, the former 20-message cap, and window+summary."""
    rows = []
    config = ContextConfig()
    knowledge = [{"id": "product:polo", "title": "Áo polo", "text": "Áo polo cá sấu xanh, size S-XL, giá 250.000đ.",
                  "attributes": {"price": "250000", "stock": "12"}}]
    for n in lengths:
        history = conversation(n)
        builder = SessionContextBuilder(FakeProvider(), None, config)
        built = await builder.build("t", "s", history)
        base = {"knowledge": knowledge, "customer_message": "giá bao nhiêu vậy shop?", "constraints": []}
        full = size({**base, "conversation": history})
        capped = size({**base, "conversation": history[-20:]})
        windowed = size({**base, "conversation_summary": built.summary, "conversation": built.recent})
        rows.append({"session_messages": n, "full_history_bytes": full, "capped_20_bytes": capped,
                     "capped_20_messages_lost": max(0, n - 20), "window_summary_bytes": windowed,
                     "window_messages": len(built.recent), "summarized_messages": built.summarized,
                     "full_history_over_budget": full > BUDGET_BYTES, "window_summary_over_budget": windowed > BUDGET_BYTES})
    return rows


async def summarizer_cost(n: int) -> dict:
    """Message-by-message session of n messages: summarizer work with the L1 cache versus re-summarizing each run."""
    history = conversation(n)
    results = {}
    for name, store in (("with_l1_cache", MemorySummaryStore()), ("without_cache", None)):
        provider = FakeProvider()
        builder = SessionContextBuilder(provider, store, ContextConfig())
        chars = 0
        original = provider.summarize

        async def counting(previous, messages, limit, original=original):
            nonlocal chars
            chars += len(previous) + sum(len(m["text"]) for m in messages)
            return await original(previous, messages, limit)

        provider.summarize = counting
        for k in range(1, n + 1):
            await builder.build("t", "s" if store is not None else None, history[:k])
        results[name] = {"summarizer_calls": builder.stats["summarizer_calls"],
                         "messages_summarized": builder.stats["summarized_messages"],
                         "summarizer_input_chars": chars, "cache_hits": builder.stats["hit"],
                         "cache_extended": builder.stats["extended"]}
    results["session_messages"] = n
    return results


async def embedding_cache(queries: int = 2000, distinct: int = 200, latency: float = 0.08) -> dict:
    """Zipf-like question stream (shoppers repeat the same questions) through the L2 cache."""

    class SlowEmbeddings:
        model, simulated = "hashing-sim", True

        async def embed_query(self, text):
            await asyncio.sleep(0)
            return [float(len(text))]

        async def embed_documents(self, texts):
            return [[1.0] for _ in texts]

        async def close(self):
            pass

    rng = random.Random(11)
    weights = [1 / (rank + 1) for rank in range(distinct)]
    stream = rng.choices([f"câu hỏi {i}" for i in range(distinct)], weights=weights, k=queries)
    inner = SlowEmbeddings()
    cache = CachedEmbeddings(inner, size=4096, ttl_seconds=3600)
    for text in stream:
        await cache.embed_query(text)
    return {"queries": queries, "distinct": distinct, "hits": cache.hits, "misses": cache.misses,
            "hit_rate": round(cache.hits / queries, 3), "simulated_embedding_latency_s": latency,
            "embedding_seconds_without_cache": round(queries * latency, 1),
            "embedding_seconds_with_cache": round(cache.misses * latency, 1)}


def polling(durations=None) -> dict:
    """Go's pickup delay after a run finishes: fixed 2 s polling versus 0.25/0.5/1/2 s adaptive polling."""
    durations = durations or [0.3 + 0.05 * i for i in range(55)]  # runs taking 0.3 s to 3 s

    def pickup(schedule, d):
        t = 0.0
        for delay in schedule:
            t += delay
            if t >= d:
                return t - d
        return None

    fixed = [2.0] * 40
    adaptive = [0.25, 0.5, 1.0] + [2.0] * 40
    waits_fixed = [pickup(fixed, d) for d in durations]
    waits_adaptive = [pickup(adaptive, d) for d in durations]
    return {"run_durations_s": [round(min(durations), 2), round(max(durations), 2)],
            "fixed_2s_mean_extra_wait_s": round(statistics.mean(waits_fixed), 3),
            "adaptive_mean_extra_wait_s": round(statistics.mean(waits_adaptive), 3),
            "fixed_2s_mean_total_s": round(statistics.mean(d + w for d, w in zip(durations, waits_fixed)), 3),
            "adaptive_mean_total_s": round(statistics.mean(d + w for d, w in zip(durations, waits_adaptive)), 3)}


class LatencyProvider(FakeProvider):
    """Fake answers with a simulated model latency proportional to the prompt size (a stand-in for a real model)."""

    def __init__(self, base: float, per_kb: float):
        self.base, self.per_kb = base, per_kb

    async def answer(self, context):
        await asyncio.sleep(self.base + self.per_kb * size(context) / 1024)
        answer, _ = await super().answer(context)
        return answer, Usage(input_tokens=size(context) // 4, estimated=True)

    async def summarize(self, previous, messages, limit):
        await asyncio.sleep(self.base / 2)
        return await super().summarize(previous, messages, limit)


async def throughput(dsn: str, runs: int, concurrencies, base: float, per_kb: float) -> list[dict]:
    """Durable workers on PostgreSQL: runs/s and submit-to-finish latency for each worker concurrency."""
    from hexta.ai.v1 import service_pb2 as pb
    from hexta_ai.context import SummaryStore
    from hexta_ai.durable import DurableAIService
    from hexta_ai.run_mapper import preview_request
    from hexta_ai.store import PostgresPool, RunStore

    class AnswerRouter:
        name, model, simulated = "bench", "bench", True

        async def route(self, message, scripts, history):
            return RouteDecision(route="answer", probability=0.9, router="deterministic", router_model="bench")

        async def close(self):
            pass

    class Knowledge:
        simulated = True

        async def catalog(self, tenant, *, active_script_ids, tags=None):
            return None  # The bench measures the search-sized context.

        async def retrieve(self, tenant, query, *, active_script_ids, context_query=None, tags=None):
            return [KnowledgeItem(id="product:polo", title="Áo polo", text="Áo polo xanh giá 250.000đ.", attributes={})]

    results = []
    for concurrency in concurrencies:
        provider = LatencyProvider(base, per_kb)
        async with PostgresPool(dsn, min_size=1, max_size=4) as summaries:
            sessions = SessionContextBuilder(provider, SummaryStore(summaries), ContextConfig())
            graph = build_graph(provider, router=AnswerRouter(), knowledge=Knowledge(), sessions=sessions,
                                retrieval_history=2)

            async def run(request):
                return (await graph.ainvoke({"request": request}, {"recursion_limit": 12}))["result"]

            store = RunStore(dsn, max_size=concurrency + 6)
            service = DurableAIService("bench-internal-token-0123456789", store, runner=run, provider=provider,
                                       concurrency=concurrency)
            tenant = "bench-" + uuid4().hex[:12]
            sessions_count = max(1, runs // 2)

            def request_for(session: int, message: int):
                # Each session is 40-59 messages long; its second message arrives two messages later.
                full = conversation(40 + session % 20 + 2 * message, seed=session)
                return pb.StartRunRequest(
                    tenant_id=tenant, run_id=f"r{session}-{message}", turn_id=f"s{session}",
                    message="giá bao nhiêu vậy?", allow_knowledge_answer=True,
                    history=[pb.ConversationMessage(id=h["id"], role=h["role"], text=h["text"]) for h in full])

            submitted, finished = {}, {}

            async def wave(message: int):
                for session in range(sessions_count):
                    request = request_for(session, message)
                    preview_request(request)  # validates like the RPC path
                    await store.submit(request)
                    submitted[request.run_id] = time.monotonic()
                target = len(submitted)
                deadline = time.monotonic() + 600
                while len(finished) < target and time.monotonic() < deadline:
                    async with store.connect() as db:
                        rows = await (await db.execute(
                            "SELECT run_id, status FROM ai_runtime.runs WHERE tenant_id=%s AND status IN (3,4)",
                            (tenant,))).fetchall()
                    for row in rows:
                        finished.setdefault(row["run_id"], (time.monotonic(), row["status"]))
                    await asyncio.sleep(0.02)

            await service.start()
            started = time.monotonic()
            # A session's messages are routed one after another (Go fences each run on the turn's context
            # revision), so the second message of every session is submitted after the first wave finished.
            await wave(0)
            await wave(1)
            elapsed = time.monotonic() - started
            await service.close()
            async with RunStore(dsn) as cleanup, cleanup.connect() as db:
                await db.execute("DELETE FROM ai_runtime.runs WHERE tenant_id=%s", (tenant,))
                await db.execute("DELETE FROM ai_runtime.session_summaries WHERE tenant_id=%s", (tenant,))
            runs = len(submitted)
            latencies = sorted(finished[r][0] - submitted[r] for r in finished)
            results.append({"workers": concurrency, "runs": runs, "completed": len(finished),
                            "succeeded": sum(1 for _, s in finished.values() if s == 3),
                            "seconds": round(elapsed, 2), "runs_per_second": round(len(finished) / elapsed, 2),
                            "p50_s": round(statistics.median(latencies), 2),
                            "p95_s": round(latencies[int(len(latencies) * 0.95) - 1], 2),
                            "l1_cache": dict(sessions.stats)})
    return results


async def main_async(args) -> dict:
    report = {"simulated": True, "note": "Offline simulation: fake provider and embeddings with simulated latency.",
              "prompt_size": await prompt_sizes([5, 10, 20, 40, 80, 160, 320]),
              "summarizer": await summarizer_cost(200),
              "embedding_cache": await embedding_cache(),
              "polling": polling()}
    if args.database:
        report["throughput"] = await throughput(args.database, args.runs, args.workers, args.base_latency,
                                                args.latency_per_kb)
    return report


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--out", default="")
    parser.add_argument("--database", default="")
    parser.add_argument("--runs", type=int, default=120)
    parser.add_argument("--workers", type=int, nargs="+", default=[1, 4, 8, 16])
    parser.add_argument("--base-latency", type=float, default=0.4)
    parser.add_argument("--latency-per-kb", type=float, default=0.02)
    args = parser.parse_args(argv)
    report = asyncio.run(main_async(args))
    text = json.dumps(report, ensure_ascii=False, indent=2)
    if args.out:
        with open(args.out, "w", encoding="utf-8") as f:
            f.write(text + "\n")
    print(text)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
