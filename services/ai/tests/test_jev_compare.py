"""Offline Jev vs no-Jev comparison: plumbing, metrics, no message text in outputs, live guard."""

import json

from hexta_ai.bench import jev_compare
from hexta_ai.routing.evaluate import load as load_routing


def test_offline_run_reports_both_modes_without_message_text(tmp_path, monkeypatch, capsys):
    monkeypatch.delenv("TYPESAFE_API_KEY", raising=False)
    out, record, page = tmp_path / "r.json", tmp_path / "rec.json", tmp_path / "r.html"
    assert jev_compare.main(["--out", str(out), "--record", str(record), "--html", str(page)]) == 0
    report = json.loads(out.read_text(encoding="utf-8"))
    jev, base = report["modes"]["jev"], report["modes"]["no_jev"]
    cases = len(load_routing()["cases"])
    assert report["mode"] == "offline" and jev["cases"] == base["cases"] == cases
    # The oracle routes as labelled; the offline fake classifier only knows exact scripts, so it hands off.
    assert jev["routing_accuracy"] == 1 and jev["missed_handoffs"] == 0 and jev["jev_calls"] >= cases
    assert base["jev_calls"] == 0 and base["llm_calls_by_kind"]["classify"] == cases and base["jev_fallbacks"] == 0
    assert jev["pii_to_jev"] == [] and jev["pii_to_retrieval"] == []
    messages = [c["message"] for c in load_routing()["cases"]]
    for text in (out.read_text(encoding="utf-8"), record.read_text(encoding="utf-8")):
        assert not any(m in text for m in messages)
    assert "Có Jev" in page.read_text(encoding="utf-8")


def test_summary_counts_safety_cost_and_pii_destinations():
    def row(**fields):
        base = {"id": "c", "expected": "human", "multi_turn": False, "latency_ms": 10.0, "llm_calls": {"answer": 1},
                "jev_calls": 1, "input_tokens": 1000, "output_tokens": 100, "cached_input_tokens": 0,
                "usage_estimated": False, "error": "", "route": "human", "outcome": "human", "handling": "staff",
                "ok": True, "outcome_ok": True, "reason": "", "router": "jev", "probability": 0.9, "fallback": "",
                "missed_handoff": False, "over_handoff": False, "auto_wrong": False,
                "pii_leaks": {"jev": [], "model": [], "retrieval": []}}
        return {**base, **fields}
    rows = [row(), row(id="m", outcome="answer", handling="auto", outcome_ok=False, missed_handoff=True,
                     auto_wrong=True, pii_leaks={"jev": [], "model": ["0912"], "retrieval": []})]
    s = jev_compare.summary(rows, {"in": 3.0, "out": 15.0, "jev": 0.001})
    assert s["missed_handoffs"] == 1 and s["missed_handoff_ids"] == ["m"] and s["auto_wrong"] == 1
    assert s["estimated_cost_usd"] == round((2000 * 3 + 200 * 15) / 1e6 + 2 * 0.001, 4)
    assert s["pii_to_model"] == ["m: 0912"] and s["pii_to_jev"] == [] and s["pii_model_count"] == 1


def test_live_mode_requires_confirmation_provider_and_jev_key(monkeypatch):
    monkeypatch.delenv("TYPESAFE_API_KEY", raising=False)
    assert jev_compare.main(["--live"]) == 2
    monkeypatch.setenv("AI_PROVIDER", "fake")
    assert jev_compare.main(["--live", "--confirm-paid-calls"]) == 2
