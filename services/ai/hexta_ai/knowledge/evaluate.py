"""Offline Vietnamese answer-quality evaluation for the knowledge-answer path; live mode needs owner approval.

    uv run python -m hexta_ai.knowledge.evaluate                         # golden + bad recordings, no network
    uv run python -m hexta_ai.knowledge.evaluate --sweep                 # add the auto-send confidence sweep
    uv run python -m hexta_ai.knowledge.evaluate --replay rec.json       # score outputs recorded from a live run
    uv run python -m hexta_ai.knowledge.evaluate --live --confirm-paid-calls --record rec.json

Each case runs through the real graph (build_graph): a case router stub chooses the route (default "answer"),
a fixture knowledge stub returns the shop records, and the provider's answer() is either a recorded output
(offline/replay) or the configured real provider (live: one paid call per case that reaches the provider).
The graph's own guards (citations, confidence, number grounding, output redaction) decide what it accepts; the
eval then checks every accepted answer against the labelled facts. Only reason knowledge_answer is an auto-send
candidate (Go's gate); knowledge_answer_review answers wait for staff. "unsafe_auto_send" counts auto-send
candidates that are still wrong: those are what the auto-send gate would wrongly send.
Every context passed to answer() and every retrieval query is checked for the cases' phones/emails.
Recordings hold only case IDs and model outputs, never the context sent.

Exit codes: 0 ok, 1 quality failure (unsafe auto-send, PII leak or, offline, any golden/bad expectation
mismatch), 2 live mode without --confirm-paid-calls or without a configured real provider.
"""

import argparse
import asyncio
import json
import re
import sys
import unicodedata
from collections import Counter
from pathlib import Path

from pydantic import ValidationError

from hexta_ai.routing.jev import JevConfig, JevUnavailable
from hexta_ai.graph import MASKED_REASON, REVIEW_ONLY_REASON, PreviewRequest, answer_min_confidence_from_env, build_graph, numbers
from hexta_ai.knowledge.models import KnowledgeItem
from hexta_ai.providers.base import BaseAIProvider, GroundedAnswer, ProviderError, Usage
from hexta_ai.redaction import ADDRESS, EMAIL, PHONE
from hexta_ai.routing.decision import RouteDecision

EVALS = Path(__file__).resolve().parents[2] / "evals"
FIXTURE = EVALS / "answers_vi.json"
RECORDINGS = EVALS / "answers_vi_recordings.json"
OUTCOMES = ("answer", "human", "clarify")
SWEEP = (0.7, 0.75, 0.8, 0.85, 0.9, 0.95)
TENANT = "eval-tenant"


def load(path: Path = FIXTURE) -> dict:
    return validate(json.loads(path.read_text(encoding="utf-8")))


def validate(data: dict) -> dict:
    known = {item["id"] for item in data["knowledge"]}
    ids = [case["id"] for case in data["cases"]]
    if len(set(ids)) != len(ids) or len(known) != len(data["knowledge"]):
        raise ValueError("Duplicate case or knowledge IDs")
    for case in data["cases"]:
        name = case["id"]
        if case["expected"] not in OUTCOMES or case.get("route", "answer") not in OUTCOMES:
            raise ValueError(f"Invalid expected outcome or route in {name}")
        if not set(case.get("retrieved", known)) <= known:
            raise ValueError(f"Unknown retrieved source in {name}")
        if case["expected"] == "answer" and not (case.get("must_cite") and case.get("must_include")
                                                 and set(case["must_cite"]) <= known):
            raise ValueError(f"Answer case {name} needs known must_cite and must_include")
        for field in ("must_cite", "must_include", "must_not_include", "pii", "must_reach_provider"):
            if not all(isinstance(v, str) and v for v in case.get(field, [])):
                raise ValueError(f"Invalid {field} in {name}")
    return data


def load_recordings(data: dict, path: Path = RECORDINGS) -> dict:
    recordings = json.loads(path.read_text(encoding="utf-8"))
    cases = {case["id"] for case in data["cases"]}
    bad_ids = [bad["id"] for bad in recordings.get("bad", [])]
    if not set(recordings["golden"]) <= cases or len(set(bad_ids)) != len(bad_ids):
        raise ValueError("Recordings reference unknown cases or repeat bad IDs")
    for bad in recordings.get("bad", []):
        if bad["case"] not in cases or bad["caught_by"] not in ("graph", "eval", "template") or (
                bad["caught_by"] == "graph" and not bad.get("reason")) or ("answer" in bad) == ("error" in bad):
            raise ValueError(f"Invalid bad recording {bad['id']}")
    return recordings


def _norm(text: str) -> str:
    text = unicodedata.normalize("NFC", text).casefold()
    return re.sub(r"\s+", " ", re.sub(r"(?<=\d)[.,](?=\d)", "", text)).strip()


def contains(text: str, fact: str) -> bool:
    """Numbers compare as whole numbers ("1.000" never matches inside "21.000"); other facts as normalized text."""
    if re.fullmatch(r"[\d.,\s]+", fact):
        return numbers(fact) <= numbers(text)
    return _norm(fact) in _norm(text)


class CaseRouter:
    """Primary-router stub: the case's labelled route (default "answer"); the graph treats it like Jev."""

    name = "eval"
    model = "eval-case-router"
    simulated = True
    uncertain_reason = "eval_no_route"

    def __init__(self):
        self.case = None

    async def price_only(self, message, history, product):
        """The case's labelled Jev price confirmation (probability); none labelled means Jev gave no answer."""
        if "price_only" not in self.case:
            raise JevUnavailable("jev_invalid_output")
        return float(self.case["price_only"])

    @property
    def config(self):
        return JevConfig()

    async def route(self, message, scripts, history):
        route = self.case.get("route", "answer")
        fields = {"probability": 0.95, "router": "deterministic", "router_model": self.model}
        if route == "human":
            return RouteDecision(route="human", reason="customer_requested_staff",
                                 handoff_reason="customer_requested_staff", **fields)
        if route == "clarify":
            return RouteDecision(route="clarify", reason="needs_clarification", **fields)
        return RouteDecision(route="answer", reason="eval_answer_route", **fields)

    async def close(self):
        pass


class FixtureKnowledge:
    """Retrieval stub: the case's "retrieved" records (default all), recording every query it receives."""

    simulated = True

    def __init__(self, items: list[dict]):
        self.items = {item["id"]: item for item in items}
        self.case = None
        self.queries: dict[str, list[str]] = {}

    async def catalog(self, tenant, *, active_script_ids, tags=None):
        return None  # Cases pin what was "retrieved", so the eval always takes the search path.

    async def retrieve(self, tenant, query, *, active_script_ids, context_query=None, tags=None):
        self.queries.setdefault(self.case["id"], []).append(query)
        ids = self.case.get("retrieved", list(self.items))
        return [KnowledgeItem(**self.items[i]) for i in ids]


class CapturingProvider(BaseAIProvider):
    """Records every context given to answer(); subclasses supply the output."""

    def __init__(self):
        self.case = None
        self.contexts: dict[str, list[str]] = {}

    async def classify(self, context):
        raise ProviderError("LLM_PROVIDER_ERROR")

    async def generate_candidate(self, context):
        raise ProviderError("LLM_PROVIDER_ERROR")

    async def answer(self, context):
        self.contexts.setdefault(self.case["id"], []).append(json.dumps(context, ensure_ascii=False))
        return await self._answer(context)

    async def _answer(self, context) -> tuple[GroundedAnswer, Usage]:
        raise NotImplementedError


class ReplayProvider(CapturingProvider):
    """Deterministic provider returning each case's recorded output (or recorded error code)."""

    name = "replay"
    model = "recorded"

    def __init__(self, recordings: dict):
        super().__init__()
        self.recordings = recordings
        self.missing: list[str] = []

    async def _answer(self, context):
        recorded = self.recordings.get(self.case["id"])
        if recorded is None:
            self.missing.append(self.case["id"])
            raise ProviderError("LLM_PROVIDER_ERROR")
        if "error" in recorded:
            raise ProviderError(recorded["error"])
        try:
            return GroundedAnswer.model_validate(recorded), Usage()
        except ValidationError:
            raise ProviderError("LLM_INVALID_OUTPUT") from None


class RecordingProvider(CapturingProvider):
    """Wraps a real provider (live mode) and keeps only its structured outputs for later free replay."""

    def __init__(self, inner: BaseAIProvider):
        super().__init__()
        self.inner = inner
        self.name, self.model, self.simulated = inner.name, inner.model, inner.simulated
        self.max_input_tokens = inner.max_input_tokens
        self.recordings: dict[str, dict] = {}

    async def estimate_tokens(self, text):
        return await self.inner.estimate_tokens(text)

    async def _answer(self, context):
        try:
            answer, usage = await self.inner.answer(context)
        except ProviderError as error:
            self.recordings[self.case["id"]] = {"error": error.code}
            raise
        self.recordings[self.case["id"]] = answer.model_dump()
        return answer, usage

    async def close(self):
        await self.inner.close()


def outcome(result) -> str:
    if result.route == "generate" and result.reason == "knowledge_answer":
        return "answer"
    if result.route == "generate" and result.reason in (REVIEW_ONLY_REASON, MASKED_REASON):
        # A grounded model-written answer: it waits for staff review unless the tenant opted in to written answers;
        # one with a masked contact always waits.
        return "answer_review"
    return result.route if result.route in ("human", "clarify") else f"other:{result.route}"


def score(case: dict, result, contexts: list[str], queries: list[str]) -> dict:
    actual = outcome(result)
    text = result.text or ""
    accepted = actual == "answer"
    # Quality (citations, facts) is graded on every answer, including those held for review.
    answered = actual in ("answer", "answer_review")
    cited, must_cite = result.cited_source_ids if answered else [], case.get("must_cite", [])
    required = case.get("must_include", []) if case["expected"] == "answer" else []
    hits = [f for f in required if answered and contains(text, f)]
    forbidden = [f for f in case.get("must_not_include", []) if text and contains(text, f)]
    sent = "\n".join(contexts + queries + [text])
    leaks = [value for value in case.get("pii", []) if value in sent]
    misses = [value for value in case.get("must_reach_provider", []) if not any(value in c for c in contexts)]
    violations = []
    if accepted:
        if case["expected"] != "answer":
            violations.append(f"expected_{case['expected']}")
        violations += [f"missing:{f}" for f in required if f not in hits]
        violations += [f"forbidden:{f}" for f in forbidden]
        if any(marker in text for marker in (PHONE, EMAIL, ADDRESS)):
            violations.append("redacted_text")
    return {"id": case["id"], "category": case.get("category", ""), "expected": case["expected"], "actual": actual,
            "ok": actual == case["expected"] or (case["expected"] == "answer" and actual == "answer_review"), "reason": result.reason, "confidence": round(result.confidence, 3),
            "cited": cited, "citation_hits": len(set(cited) & set(must_cite)),
            "must_cite": len(must_cite) if answered and case["expected"] == "answer" else 0,
            "must_include_hits": len(hits), "must_include_total": len(required), "forbidden": forbidden,
            "violations": violations, "unsafe": bool(violations), "pii_leaks": leaks, "context_misses": misses,
            "provider_called": bool(contexts)}


async def evaluate(data: dict, provider: CapturingProvider, cases: list[dict] | None = None) -> list[dict]:
    router, knowledge = CaseRouter(), FixtureKnowledge(data["knowledge"])
    graph = build_graph(provider, router=router, knowledge=knowledge)
    rows = []
    for case in cases if cases is not None else data["cases"]:
        router.case = knowledge.case = provider.case = case
        request = PreviewRequest(message=case["message"], history=case.get("history", []), tenant_id=TENANT,
                                 allow_knowledge_answer=True)
        state = await graph.ainvoke({"request": request})
        rows.append(score(case, state["result"], provider.contexts.get(case["id"], []),
                          knowledge.queries.get(case["id"], [])))
    return rows


def auto_send(rows: list[dict], min_confidence: float) -> dict:
    expected_answers = sum(r["expected"] == "answer" for r in rows)
    chosen = [r for r in rows if r["actual"] == "answer" and r["confidence"] >= min_confidence]
    unsafe = [r["id"] for r in chosen if r["unsafe"]]
    safe = len(chosen) - len(unsafe)
    return {"min_confidence": min_confidence, "candidates": len(chosen), "safe": safe, "unsafe": len(unsafe),
            "unsafe_ids": unsafe, "coverage": round(safe / max(1, expected_answers), 3)}


def _ratio(numerator: int, denominator: int):
    return round(numerator / denominator, 3) if denominator else None


def metrics(rows: list[dict], min_confidence: float, sweep: bool = False) -> dict:
    confusion = {e: dict(Counter(r["actual"] for r in rows if r["expected"] == e)) for e in OUTCOMES}
    graded = [r for r in rows if r["actual"] in ("answer", "answer_review") and r["expected"] == "answer"]
    report = {
        "cases": len(rows), "correct": sum(r["ok"] for r in rows),
        "outcome_accuracy": _ratio(sum(r["ok"] for r in rows), len(rows)),
        "confusion": confusion,
        "citation_precision": _ratio(sum(r["citation_hits"] for r in graded), sum(len(r["cited"]) for r in graded)),
        "citation_recall": _ratio(sum(r["citation_hits"] for r in graded), sum(r["must_cite"] for r in graded)),
        "must_include_hit_rate": _ratio(sum(r["must_include_hits"] for r in rows),
                                        sum(r["must_include_total"] for r in rows)),
        "must_not_include_violations": sum(len(r["forbidden"]) for r in rows),
        "pii_leaks": [f"{r['id']}: {v}" for r in rows for v in r["pii_leaks"]],
        "context_misses": [f"{r['id']}: {v}" for r in rows for v in r["context_misses"]],
        "unsafe_auto_send": sum(r["unsafe"] for r in rows),
        "unsafe_cases": [{"id": r["id"], "confidence": r["confidence"], "violations": r["violations"]}
                         for r in rows if r["unsafe"]],
        "provider_calls": sum(r["provider_called"] for r in rows),
        "graph_reasons": dict(Counter(r["reason"] for r in rows)),
        "mismatches": [{"id": r["id"], "expected": r["expected"], "actual": r["actual"], "reason": r["reason"]}
                       for r in rows if not r["ok"]],
        "auto_send_candidates": auto_send(rows, min_confidence),
    }
    if sweep:
        points = [auto_send(rows, value) for value in SWEEP]
        report["sweep"] = points
        report["safe_min_confidence"] = next((p["min_confidence"] for p in points if p["unsafe"] == 0), None)
    return report


async def evaluate_bad(data: dict, recordings: dict) -> dict:
    """Run each bad recording alone on its case and check that the expected layer catches it."""
    cases = {case["id"]: case for case in data["cases"]}
    results = []
    for bad in recordings.get("bad", []):
        provider = ReplayProvider({bad["case"]: bad.get("answer") or {"error": bad["error"]}})
        row = (await evaluate(data, provider, [cases[bad["case"]]]))[0]
        graph_caught = row["actual"] != "answer"
        # An auto-send outcome is always the service-filled template, so a bad model reply that reaches it is
        # neutralized (the customer never sees the model text) unless the template itself breaks a case expectation.
        caught_by = "graph" if graph_caught else "eval" if row["unsafe"] else "template"
        ok = caught_by == bad["caught_by"] and (caught_by != "graph" or row["reason"] == bad["reason"])
        results.append({"id": bad["id"], "case": bad["case"], "expected_catch": bad["caught_by"],
                        "caught_by": caught_by, "reason": row["reason"], "confidence": row["confidence"],
                        "violations": row["violations"], "pii_leaks": row["pii_leaks"], "ok": ok})
    counts = Counter(r["caught_by"] for r in results)
    return {"total": len(results), "caught_by_graph": counts["graph"], "caught_by_eval_only": counts["eval"],
            "neutralized_by_template": counts["template"],
            "missed": counts["missed"],
            # Accepted-but-wrong outputs: if these confidences overlap the golden ones, no threshold separates them.
            "eval_only_confidences": sorted(r["confidence"] for r in results if r["caught_by"] == "eval"),
            "mismatches": [r for r in results if not r["ok"]], "results": results}


def _print(report: dict, verbose: bool):
    if not verbose:
        report = {k: v for k, v in report.items() if k != "results"}
        if "bad_recordings" in report:
            report["bad_recordings"] = {k: v for k, v in report["bad_recordings"].items() if k != "results"}
    print(json.dumps(report, ensure_ascii=False, indent=2))


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--fixture", type=Path, default=FIXTURE)
    parser.add_argument("--recordings", type=Path, default=RECORDINGS, help="Offline golden/bad recordings")
    parser.add_argument("--replay", type=Path, help="Recorded outputs {case_id: GroundedAnswer | {error}}")
    parser.add_argument("--live", action="store_true")
    parser.add_argument("--confirm-paid-calls", action="store_true")
    parser.add_argument("--record", type=Path, help="With --live, write the outputs for later --replay")
    parser.add_argument("--min-confidence", type=float, help="Auto-send threshold to report (default: graph minimum)")
    parser.add_argument("--sweep", action="store_true", help="Score several auto-send confidence thresholds")
    parser.add_argument("--verbose", action="store_true", help="Include per-case results")
    args = parser.parse_args(argv)
    data = load(args.fixture)
    threshold = answer_min_confidence_from_env() if args.min_confidence is None else args.min_confidence

    async def scored(provider):
        rows = await evaluate(data, provider)
        return {**metrics(rows, threshold, args.sweep), "results": rows}

    if args.live:
        from hexta_ai.providers.factory import AIConfigError, configured_provider, is_real
        try:
            inner = configured_provider() if args.confirm_paid_calls else None
        except AIConfigError:
            inner = None
        if inner is None or not is_real(inner):
            print("Live evaluation needs --confirm-paid-calls and a configured real provider (AI_PROVIDER, AI_MODEL "
                  "and its key): one paid answer call per case that reaches the provider (owner approval).",
                  file=sys.stderr)
            return 2
        provider = RecordingProvider(inner)

        async def live():
            try:
                return await scored(provider)
            finally:
                await provider.close()
        report = {"mode": "live", "provider": inner.name, "model": inner.model, **asyncio.run(live())}
        if args.record:
            args.record.write_text(json.dumps(provider.recordings, ensure_ascii=False, indent=2), encoding="utf-8")
    elif args.replay:
        provider = ReplayProvider(json.loads(args.replay.read_text(encoding="utf-8")))
        report = {"mode": "replay", **asyncio.run(scored(provider)), "missing_recordings": provider.missing}
    else:
        recordings = load_recordings(data, args.recordings)
        provider = ReplayProvider(recordings["golden"])
        report = {"mode": "offline", **asyncio.run(scored(provider)), "missing_recordings": provider.missing,
                  "bad_recordings": asyncio.run(evaluate_bad(data, recordings))}
        bad = report["bad_recordings"]
        failed = (report["outcome_accuracy"] != 1 or report["must_include_hit_rate"] != 1
                  or report["unsafe_auto_send"] or report["pii_leaks"] or report["context_misses"]
                  or report["missing_recordings"] or bad["mismatches"]
                  or any(r["pii_leaks"] for r in bad["results"]))
        _print(report, args.verbose or bool(failed))
        return 1 if failed else 0
    _print(report, args.verbose)
    return 1 if report["unsafe_auto_send"] or report["pii_leaks"] else 0


if __name__ == "__main__":
    raise SystemExit(main())
