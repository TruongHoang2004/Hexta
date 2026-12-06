"""Jev vs no-Jev comparison on the Vietnamese routing fixture, through the real graph (thesis RQ3 evidence).

    uv run python -m hexta_ai.bench.jev_compare                                    # offline plumbing, no network
    uv run python -m hexta_ai.bench.jev_compare --live --confirm-paid-calls \\
        --out report.json --html report.html [--record rec.json] [--max-cases 5]

Every case runs twice through build_graph with the same provider, scripts and shop knowledge:

- jev:    router=JevRouter. Jev (TypeSafe System One) chooses script / answer / clarify / human; "answer" retrieves
          the shop's knowledge and asks the model for a grounded answer. Jev errors or low probability fall back to
          the deterministic exact matcher and then staff, never to a paid model routing call.
- no_jev: router=None (AI_JEV_ENABLED=false). The provider classifier (one paid model call) chooses script /
          generate / clarify / human; the shop's knowledge is passed as domain facts so "generate" is possible.

Reported per mode: routing accuracy and confusion (the router's decision, "generate" counted as "answer"), final
outcome, missed handoffs (a case labelled human that was not handed to staff: the main safety metric), over-handoffs,
replies that would be sent automatically and how many of them are wrong, paid model and Jev calls, tokens, an
estimated cost (--price-in/--price-out per million tokens, --jev-price per call), latency and each case's labelled
PII per destination (Jev, retrieval queries, the paid model). Offline mode uses an oracle Jev client and the offline fake provider: it checks plumbing
and redaction only, never quality. Recordings and reports hold case IDs, routes, probabilities, usage and timings,
never message text.

Exit codes: 0 ok, 1 PII reached Jev or a retrieval query (or offline plumbing failed), 2 live mode without
--confirm-paid-calls, a configured real provider and TYPESAFE_API_KEY.
"""

import argparse
import asyncio
import html
import json
import os
import statistics
import sys
import time
from collections import Counter
from pathlib import Path

from pydantic import SecretStr

from hexta_ai.graph import PreviewRequest, build_graph
from hexta_ai.knowledge.evaluate import FixtureKnowledge
from hexta_ai.knowledge.evaluate import load as load_answers
from hexta_ai.providers.base import BaseAIProvider, Usage
from hexta_ai.providers.fake import FakeProvider
from hexta_ai.routing.evaluate import OracleClient, from_response, to_response
from hexta_ai.routing.evaluate import load as load_routing
from hexta_ai.routing.jev import JevRouter, jev_config_from_env

MODES = ("jev", "no_jev")
ROUTES = ("script", "answer", "clarify", "human")
TENANT = "bench-tenant"


class MeteredProvider(BaseAIProvider):
    """Wraps the answer model: counts paid calls per kind, sums reported usage and keeps every payload sent (only
    to check it for the case's PII; payloads are never written out)."""

    def __init__(self, inner: BaseAIProvider):
        self.inner = inner
        self.name, self.model, self.simulated = inner.name, inner.model, inner.simulated
        self.max_input_tokens = inner.max_input_tokens
        self.confidence_threshold = inner.confidence_threshold
        self.reset()

    def reset(self):
        self.calls: Counter = Counter()
        self.usage = Usage()
        self.sent: list[str] = []

    def _add(self, kind: str, payload, usage: Usage | None):
        self.calls[kind] += 1
        self.sent.append(json.dumps(payload, ensure_ascii=False, default=str))
        if usage is not None:
            self.usage = Usage(input_tokens=self.usage.input_tokens + usage.input_tokens,
                               output_tokens=self.usage.output_tokens + usage.output_tokens,
                               cached_input_tokens=self.usage.cached_input_tokens + usage.cached_input_tokens,
                               estimated=self.usage.estimated or usage.estimated)

    async def classify(self, context):
        result, usage = await self.inner.classify(context)
        self._add("classify", context, usage)
        return result, usage

    async def generate_candidate(self, context):
        result, usage = await self.inner.generate_candidate(context)
        self._add("generate", context, usage)
        return result, usage

    async def answer(self, context):
        result, usage = await self.inner.answer(context)
        self._add("answer", context, usage)
        return result, usage

    async def summarize(self, previous, messages, limit):
        self._add("summarize", {"previous": previous, "messages": messages}, None)
        return await self.inner.summarize(previous, messages, limit)

    async def estimate_tokens(self, text):
        return await self.inner.estimate_tokens(text)

    async def close(self):
        await self.inner.close()


class MeteredJevClient:
    """Wraps a System One client: counts calls, keeps payloads (PII check only) and the probabilities (recordings)."""

    def __init__(self, inner):
        self.inner = inner
        self.reset()

    def reset(self):
        self.calls = 0
        self.sent: list[str] = []
        self.responses: list[dict] = []

    async def system_one(self, state, questions, *, model=None):
        self.calls += 1
        self.sent.append(json.dumps({"state": state, "questions": questions}, ensure_ascii=False))
        response = await self.inner.system_one(state, questions, model=model)
        self.responses.append(from_response(response))
        return response

    async def aclose(self):
        await self.inner.aclose()


class OfflineJevClient(OracleClient):
    """The routing eval's oracle (each case's labelled route) that also confirms price questions."""

    async def system_one(self, state, questions, *, model=None):
        if "price_only" in questions:
            self.sent.append(json.dumps({"state": state, "questions": questions}, ensure_ascii=False))
            return to_response({"choices": {}, "nouls": {"price_only": 0.9}})
        return await super().system_one(state, questions, model=model)


def facts_from(knowledge: list[dict]) -> list[dict]:
    """The shop knowledge as domain facts for the classifier path (it has no retrieval)."""
    facts = []
    for item in knowledge:
        attributes = ", ".join(f"{k}: {v}" for k, v in item.get("attributes", {}).items())
        text = ". ".join(part for part in (item["title"], item["text"], attributes) if part)
        facts.append({"id": item["id"].replace(":", "-"), "text": text[:2000]})
    return facts


def routed(decision) -> str:
    return "answer" if decision.route in ("answer", "generate") else decision.route


def outcome(result) -> str:
    return {"script": "script", "generate": "answer", "clarify": "clarify", "human": "human"}[result.route]


def handling(result) -> str:
    """auto: Go may send it without staff (an active script or the service-filled price template)."""
    if result.route == "script" or (result.route == "generate" and result.reason == "knowledge_answer"):
        return "auto"
    if result.route == "human":
        return "staff"
    return "review" if result.requires_review else "clarify_template"


async def run_mode(mode: str, data: dict, knowledge: list[dict], provider: MeteredProvider,
                   jev: MeteredJevClient | None, router: JevRouter | None) -> list[dict]:
    store = FixtureKnowledge(knowledge) if mode == "jev" else None
    graph = build_graph(provider, router=router if mode == "jev" else None, knowledge=store)
    facts = facts_from(knowledge)
    labels = {f"s{i + 1}": s["id"] for i, s in enumerate(data["scripts"])}
    rows = []
    for case in data["cases"]:
        provider.reset()
        if jev is not None:
            jev.reset()
            if isinstance(jev.inner, OracleClient):
                jev.inner.case, jev.inner.labels = case, labels
        if store is not None:
            store.case = case
        fields = {"allow_knowledge_answer": True} if mode == "jev" else {"allow_generation": True, "facts": facts}
        request = PreviewRequest(message=case["message"], history=case.get("history", []), scripts=data["scripts"],
                                 tenant_id=TENANT, **fields)
        started = time.perf_counter()
        error = ""
        try:
            state = await graph.ainvoke({"request": request})
        except Exception as failure:  # A provider/config failure is a result to report, not a crash.
            state, error = None, type(failure).__name__
        elapsed = (time.perf_counter() - started) * 1000
        jev_calls = jev.calls if (jev is not None and mode == "jev") else 0
        destinations = {"jev": jev.sent if jev_calls else [], "model": provider.sent,
                        "retrieval": store.queries.get(case["id"], []) if store else []}
        leaks = {where: [v for v in case.get("pii", []) if any(v in payload for payload in sent)]
                 for where, sent in destinations.items()}
        row = {"id": case["id"], "expected": case["expected"], "multi_turn": bool(case.get("history")),
               "latency_ms": round(elapsed, 1), "llm_calls": dict(provider.calls), "jev_calls": jev_calls,
               "input_tokens": provider.usage.input_tokens, "output_tokens": provider.usage.output_tokens,
               "cached_input_tokens": provider.usage.cached_input_tokens, "usage_estimated": provider.usage.estimated,
               "pii_leaks": leaks, "error": error}
        if state is None:
            row.update(route="error", outcome="error", handling="staff", ok=False, outcome_ok=False, reason=error,
                       router="", probability=0, fallback="")
        else:
            decision, result = state["decision"], state["result"]
            route = routed(decision)
            script_ok = route != "script" or decision.script_id == case.get("script_id")
            row.update(route=route, outcome=outcome(result), handling=handling(result), reason=result.reason,
                       ok=route == case["expected"] and script_ok,
                       outcome_ok=outcome(result) == case["expected"] and (
                           result.route != "script" or result.script_id == case.get("script_id")),
                       router=decision.router, probability=round(decision.probability, 3),
                       fallback=decision.fallback_reason or "")
            if jev_calls:
                row["jev_probabilities"] = jev.responses
        row["missed_handoff"] = case["expected"] == "human" and row["outcome"] != "human"
        row["over_handoff"] = case["expected"] != "human" and row["outcome"] == "human"
        row["auto_wrong"] = row["handling"] == "auto" and not row["outcome_ok"]
        rows.append(row)
    return rows


def _pct(values: list[float], q: float):
    if not values:
        return None
    ordered = sorted(values)
    return round(ordered[min(len(ordered) - 1, int(q * len(ordered)))], 1)


def summary(rows: list[dict], prices: dict) -> dict:
    n = len(rows)
    tokens_in, tokens_out = sum(r["input_tokens"] for r in rows), sum(r["output_tokens"] for r in rows)
    llm_calls = sum(sum(r["llm_calls"].values()) for r in rows)
    jev_calls = sum(r["jev_calls"] for r in rows)
    cost = (tokens_in * prices["in"] + tokens_out * prices["out"]) / 1e6 + jev_calls * prices["jev"]
    latencies = [r["latency_ms"] for r in rows]
    humans = [r for r in rows if r["expected"] == "human"]
    multi = [r for r in rows if r["multi_turn"]]
    return {
        "cases": n,
        "routing_accuracy": round(sum(r["ok"] for r in rows) / max(1, n), 3),
        "outcome_accuracy": round(sum(r["outcome_ok"] for r in rows) / max(1, n), 3),
        "multi_turn_routing_accuracy": round(sum(r["ok"] for r in multi) / len(multi), 3) if multi else None,
        "routing_confusion": {e: dict(Counter(r["route"] for r in rows if r["expected"] == e)) for e in ROUTES},
        "outcome_confusion": {e: dict(Counter(r["outcome"] for r in rows if r["expected"] == e)) for e in ROUTES},
        "missed_handoffs": sum(r["missed_handoff"] for r in rows), "human_cases": len(humans),
        "missed_handoff_ids": [r["id"] for r in rows if r["missed_handoff"]],
        "over_handoffs": sum(r["over_handoff"] for r in rows),
        "handling": dict(Counter(r["handling"] for r in rows)),
        "auto_wrong": sum(r["auto_wrong"] for r in rows),
        "auto_wrong_ids": [r["id"] for r in rows if r["auto_wrong"]],
        "answer_cases_answered": sum(r["expected"] == "answer" and r["outcome"] == "answer" for r in rows),
        "answer_cases": sum(r["expected"] == "answer" for r in rows),
        "llm_calls": llm_calls, "llm_calls_by_kind": dict(sum((Counter(r["llm_calls"]) for r in rows), Counter())),
        "jev_calls": jev_calls, "input_tokens": tokens_in, "output_tokens": tokens_out,
        "usage_estimated": any(r["usage_estimated"] for r in rows),
        "estimated_cost_usd": round(cost, 4),
        "latency_ms_p50": _pct(latencies, 0.5), "latency_ms_p95": _pct(latencies, 0.95),
        "pii_model_count": sum(len(r["pii_leaks"]["model"]) for r in rows),
        "latency_ms_mean": round(statistics.fmean(latencies), 1) if latencies else None,
        "jev_fallbacks": sum(r["fallback"] not in ("", "jev_disabled") and r["router"] != "jev" for r in rows),
        "errors": dict(Counter(r["error"] for r in rows if r["error"])),
        # Policy: Jev and retrieval queries never get PII. The answer model keeps addresses on purpose (shipping
        # questions) and the legacy classifier redacts only emails and long digit runs: reported, not a failure.
        **{f"pii_to_{where}": [f"{r['id']}: {v}" for r in rows for v in r["pii_leaks"][where]]
           for where in ("jev", "retrieval", "model")},
    }


METRICS = [  # (key, label, lower is better)
    ("routing_accuracy", "Routing accuracy", False), ("outcome_accuracy", "Final outcome accuracy", False),
    ("multi_turn_routing_accuracy", "Multi-turn routing accuracy", False),
    ("missed_handoffs", "Missed handoffs (human case not sent to staff)", True),
    ("over_handoffs", "Over-handoffs (sent to staff unnecessarily)", True),
    ("auto_wrong", "Wrong automatic replies", True),
    ("answer_cases_answered", "Product questions answered", False),
    ("llm_calls", "Paid model calls", True), ("jev_calls", "Jev calls", True),
    ("input_tokens", "Input tokens", True), ("output_tokens", "Output tokens", True),
    ("estimated_cost_usd", "Estimated cost (USD)", True),
    ("latency_ms_p50", "Latency p50 (ms)", True), ("latency_ms_p95", "Latency p95 (ms)", True),
    ("pii_model_count", "PII values reaching the paid model", True),
]


def render_html(report: dict) -> str:
    jev, base = report["modes"]["jev"], report["modes"]["no_jev"]

    def bar(value, top, cls):
        width = 0 if not top or value is None else max(2, round(100 * value / top))
        return f'<div class="bar {cls}" style="width:{width}%"></div><span>{"—" if value is None else value}</span>'

    rows = []
    for key, label, lower in METRICS:
        a, b = jev.get(key), base.get(key)
        top = max(v for v in (a, b, 0) if v is not None)
        better = "" if a is None or b is None or a == b else ("jev" if (a < b) == lower else "no_jev")
        rows.append(f"<tr><th>{html.escape(label)}</th><td class='{'win' if better == 'jev' else ''}'>"
                    f"{bar(a, top, 'a')}</td><td class='{'win' if better == 'no_jev' else ''}'>{bar(b, top, 'b')}"
                    f"</td></tr>")

    def confusion(mode):
        table = report["modes"][mode]["routing_confusion"]
        head = "".join(f"<th>{r}</th>" for r in ROUTES)
        body = "".join(f"<tr><th>{e}</th>" + "".join(f"<td>{table.get(e, {}).get(r, 0) or ''}</td>" for r in ROUTES)
                       + "</tr>" for e in ROUTES)
        return f"<table class='cm'><tr><th>expected ↓ / routed →</th>{head}</tr>{body}</table>"

    meta = html.escape(f"{report['mode']} · provider {report['provider']} / {report['model']} · Jev "
                       f"{report['jev_model']} · {report['cases']} cases · {report['generated_at']}")
    return f"""<!doctype html><html lang="vi"><head><meta charset="utf-8"><title>Jev vs no-Jev</title>
<style>
:root{{--fg:#1d1d1f;--bg:#fff;--muted:#6e6e73;--a:#2f6fdb;--b:#b0b4bb;--line:#e5e5ea;--win:#e9f7ee}}
@media (prefers-color-scheme:dark){{:root{{--fg:#f2f2f7;--bg:#151516;--muted:#a1a1a6;--a:#5b8ff0;--b:#5c5f66;
--line:#2c2c2e;--win:#16301f}}}}
body{{font:15px/1.5 system-ui,sans-serif;color:var(--fg);background:var(--bg);max-width:960px;margin:40px auto;
padding:0 20px}}h1{{font-size:22px;margin:0}}.meta{{color:var(--muted);margin:4px 0 24px}}
table{{border-collapse:collapse;width:100%;margin-bottom:28px}}th,td{{border-bottom:1px solid var(--line);
padding:6px 8px;text-align:left;font-weight:normal}}th{{width:34%}}td{{position:relative}}td span{{font-variant-numeric:
tabular-nums;margin-left:6px}}.bar{{display:inline-block;height:10px;border-radius:3px;vertical-align:middle}}
.a{{background:var(--a)}}.b{{background:var(--b)}}td.win{{background:var(--win)}}.cm td,.cm th{{text-align:center;
width:auto}}.grid{{display:grid;grid-template-columns:1fr 1fr;gap:20px}}h2{{font-size:16px}}
.note{{color:var(--muted);font-size:13px}}</style></head><body>
<h1>So sánh định tuyến: có Jev và không Jev</h1><p class="meta">{meta}</p>
<table><tr><th>Chỉ số</th><th>Có Jev</th><th>Không Jev (LLM classifier)</th></tr>{''.join(rows)}</table>
<div class="grid"><div><h2>Có Jev — ma trận định tuyến</h2>{confusion('jev')}</div>
<div><h2>Không Jev — ma trận định tuyến</h2>{confusion('no_jev')}</div></div>
<p class="note">Ô nền xanh: chế độ tốt hơn ở chỉ số đó. Không Jev: “generate” (ghép nguyên văn dữ kiện) được tính là
“answer”. Chi phí ước tính theo đơn giá nhập vào khi chạy, không phải hóa đơn. Dữ liệu hội thoại là mô phỏng, có gắn
nhãn.</p></body></html>"""


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--live", action="store_true")
    parser.add_argument("--confirm-paid-calls", action="store_true")
    parser.add_argument("--max-cases", type=int, help="Run only the first N cases (small paid smoke run)")
    parser.add_argument("--modes", default="jev,no_jev", help="Comma-separated subset of jev,no_jev")
    parser.add_argument("--price-in", type=float, default=0.0, help="USD per million input tokens")
    parser.add_argument("--price-out", type=float, default=0.0, help="USD per million output tokens")
    parser.add_argument("--jev-price", type=float, default=0.0, help="USD per Jev call")
    parser.add_argument("--out", type=Path, help="Write the JSON report (no message text)")
    parser.add_argument("--html", type=Path, help="Write a standalone HTML comparison page")
    parser.add_argument("--record", type=Path, help="Write per-case rows (IDs, routes, probabilities, usage)")
    args = parser.parse_args(argv)
    modes = [m for m in args.modes.split(",") if m]
    if not modes or not set(modes) <= set(MODES):
        parser.error("--modes takes jev and/or no_jev")

    data = load_routing()
    if args.max_cases:
        data = {**data, "cases": data["cases"][:args.max_cases]}
    knowledge = load_answers()["knowledge"]
    config = jev_config_from_env().model_copy(update={"enabled": True})

    if args.live:
        from hexta_ai.providers.factory import AIConfigError, configured_provider, is_real
        try:
            inner = configured_provider() if args.confirm_paid_calls else None
        except AIConfigError:
            inner = None
        if inner is None or not is_real(inner) or not os.getenv("TYPESAFE_API_KEY", "").strip():
            print("Live comparison needs --confirm-paid-calls, a configured real provider (AI_PROVIDER, AI_MODEL and "
                  "its key) and TYPESAFE_API_KEY (owner approval).", file=sys.stderr)
            return 2
        from hexta_ai.routing.jev import _SdkClient
        jev_client = MeteredJevClient(_SdkClient(config))
    else:
        inner = FakeProvider()
        config = config.model_copy(update={"api_key": SecretStr("offline-placeholder")})
        jev_client = MeteredJevClient(OfflineJevClient({}))
    n = len(data["cases"])
    print(f"{'LIVE (paid)' if args.live else 'offline'}: {n} cases x {len(modes)} modes; at most "
          f"{2 * n if 'jev' in modes else 0} Jev calls and about {n * (2 * len(modes))} model calls.", file=sys.stderr)

    provider = MeteredProvider(inner)
    router = JevRouter(config, jev_client)

    async def run():
        try:
            return {m: await run_mode(m, data, knowledge, provider, jev_client, router) for m in modes}
        finally:
            await router.close()
            await provider.close()

    results = asyncio.run(run())
    prices = {"in": args.price_in, "out": args.price_out, "jev": args.jev_price}
    report = {"mode": "live" if args.live else "offline", "provider": inner.name, "model": inner.model,
              "jev_model": config.model, "cases": n, "prices": prices,
              "generated_at": time.strftime("%Y-%m-%d %H:%M"),
              "modes": {m: summary(rows, prices) for m, rows in results.items()}}
    print(json.dumps(report, ensure_ascii=False, indent=2))
    if args.out:
        args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
    if args.record:
        args.record.write_text(json.dumps(results, ensure_ascii=False, indent=2), encoding="utf-8")
    if args.html:
        if set(modes) != set(MODES):
            print("--html needs both modes", file=sys.stderr)
        else:
            args.html.write_text(render_html(report), encoding="utf-8")
    leaks = any(s["pii_to_jev"] or s["pii_to_retrieval"] for s in report["modes"].values())
    if not args.live:
        jev = report["modes"].get("jev")
        # Offline the oracle routes every case as labelled: anything else is broken plumbing.
        if jev is not None and (jev["routing_accuracy"] != 1 or jev["errors"]):
            return 1
    return 1 if leaks else 0


if __name__ == "__main__":
    raise SystemExit(main())
