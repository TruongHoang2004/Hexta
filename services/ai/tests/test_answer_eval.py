"""Offline answer-quality eval: fixture integrity, golden run, bad recordings, sweep, replay and the live guard."""

import asyncio
import json

import pytest

from hexta_ai.knowledge import evaluate


def test_fixture_and_recordings_are_valid_and_cover_every_category():
    data = evaluate.load()
    recordings = evaluate.load_recordings(data)
    cases = data["cases"]
    assert len(cases) >= 40 and {c["expected"] for c in cases} == {"answer", "human", "clarify"}
    assert {c["category"] for c in cases} >= {"price", "stock", "shipping", "return", "compare", "out_of_knowledge",
                                             "ambiguous", "staff", "injection", "pii"}
    assert sum(bool(c.get("pii")) for c in cases) >= 5 and any(c.get("must_reach_provider") for c in cases)
    assert {b["caught_by"] for b in recordings["bad"]} == {"graph", "eval"}
    for broken in ({"expected": "maybe"}, {"route": "script"}, {"must_cite": ["product:missing"]},
                   {"retrieved": ["document:missing"]}, {"pii": [""]}):
        bad = {**data, "cases": [{**cases[0], **broken}]}
        with pytest.raises(ValueError):
            evaluate.validate(bad)


def test_golden_offline_run_passes_without_pii_and_bad_recordings_are_caught(capsys):
    assert evaluate.main([]) == 0
    report = json.loads(capsys.readouterr().out)
    assert report["mode"] == "offline" and report["outcome_accuracy"] == 1 and report["must_include_hit_rate"] == 1
    assert report["citation_precision"] == 1 and report["unsafe_auto_send"] == 0
    assert report["pii_leaks"] == [] and report["context_misses"] == [] and report["missing_recordings"] == []
    # Router human/clarify and empty retrieval never reach the provider.
    assert report["provider_calls"] == report["cases"] - 6
    bad = report["bad_recordings"]
    assert bad["mismatches"] == [] and bad["missed"] == 0
    # Only wrong routing without numbers (answering what should be a question) still needs the eval to catch it.
    assert bad["caught_by_graph"] >= 16 and bad["caught_by_eval_only"] == 1
    assert "results" not in report and "results" not in bad


def test_bad_recordings_are_counted_and_never_auto_send_safe():
    data = evaluate.load()
    recordings = evaluate.load_recordings(data)
    report = asyncio.run(evaluate.evaluate_bad(data, recordings))
    by_id = {r["id"]: r for r in report["results"]}
    assert by_id["bad-ungrounded-price"]["reason"] == "ungrounded_number"
    assert by_id["bad-unknown-citation"]["reason"] == "ungrounded_answer"
    assert by_id["bad-low-confidence"]["reason"] == "low_answer_confidence"
    # Grounded but misattributed numbers and masked contacts stay answers for staff review, never auto-send.
    for item in ("bad-wrong-product-price", "bad-injection-obeyed", "bad-injected-contact", "bad-injected-email",
                 "bad-pii-echo"):
        assert by_id[item]["caught_by"] == "graph" and by_id[item]["reason"] == "knowledge_answer_review"
    # Accepted by the graph, flagged by the eval: wrong routing is what the auto-send gate would wrongly send.
    assert by_id["bad-clarify-guess"]["violations"] == ["expected_clarify"]
    # Replaying every bad output as one run yields unsafe auto-send candidates and a failing exit code.
    cases = {c["id"]: c for c in data["cases"]}
    eval_only = [b for b in recordings["bad"] if b["caught_by"] == "eval"]
    rows = []
    for item in eval_only:
        provider = evaluate.ReplayProvider({item["case"]: item["answer"]})
        rows += asyncio.run(evaluate.evaluate(data, provider, [cases[item["case"]]]))
    metrics = evaluate.metrics(rows, 0.7, sweep=True)
    assert metrics["unsafe_auto_send"] == len(eval_only) == metrics["auto_send_candidates"]["unsafe"]


def test_replay_sweep_reports_safe_threshold_and_fails_on_unsafe(tmp_path, capsys):
    data = evaluate.load()
    recordings = evaluate.load_recordings(data)
    replay = dict(recordings["golden"])
    # A guessed answer to an ambiguous question (it should have been a clarifying question) slips past the graph.
    wrong = next(b for b in recordings["bad"] if b["id"] == "bad-clarify-guess")
    confidence = wrong["answer"]["confidence"]
    replay[wrong["case"]] = wrong["answer"]
    path = tmp_path / "replay.json"
    path.write_text(json.dumps(replay, ensure_ascii=False), encoding="utf-8")
    assert evaluate.main(["--replay", str(path), "--sweep"]) == 1
    report = json.loads(capsys.readouterr().out)
    assert report["mode"] == "replay" and report["unsafe_auto_send"] == 1
    sweep = {p["min_confidence"]: p for p in report["sweep"]}
    assert [p["min_confidence"] for p in report["sweep"]] == list(evaluate.SWEEP)
    above = [v for v in evaluate.SWEEP if v <= confidence]
    assert all(sweep[v]["unsafe_ids"] == [wrong["case"]] for v in above)
    assert report["safe_min_confidence"] == min(v for v in evaluate.SWEEP if v > confidence)
    assert sweep[0.7]["candidates"] >= sweep[0.95]["candidates"]

    golden = tmp_path / "golden.json"
    golden.write_text(json.dumps(recordings["golden"], ensure_ascii=False), encoding="utf-8")
    assert evaluate.main(["--replay", str(golden), "--min-confidence", "0.9"]) == 0
    report = json.loads(capsys.readouterr().out)
    assert report["auto_send_candidates"]["min_confidence"] == 0.9 and report["auto_send_candidates"]["unsafe"] == 0


def test_missing_recordings_hand_off_and_pii_is_checked_in_every_context():
    data = evaluate.load()
    provider = evaluate.ReplayProvider({})
    rows = asyncio.run(evaluate.evaluate(data, provider))
    assert all(r["actual"] != "answer" for r in rows) and provider.missing
    sent = "\n".join(c for contexts in provider.contexts.values() for c in contexts)
    assert "[PHONE]" in sent and "[EMAIL]" in sent and "88 Đồng Khởi" in sent
    row = evaluate.score({"id": "x", "expected": "human", "pii": ["0912"]},
                         type("R", (), {"route": "human", "reason": "r", "text": None, "confidence": 0,
                                        "cited_source_ids": []})(), ["phone 0912"], [])
    assert row["pii_leaks"] == ["0912"]


def test_contains_matches_whole_numbers_and_normalized_text():
    assert evaluate.contains("giá 459.000đ", "459.000") and not evaluate.contains("giá 21.000đ", "1.000")
    assert evaluate.contains("Hotline 028 3456 7890 ạ", "028 3456 7890")
    assert evaluate.contains("Mở cửa từ 8h  đến 22h", "8h đến 22h") and not evaluate.contains("còn hàng", "hết hàng")


def test_live_mode_requires_confirmation_and_a_configured_real_provider(monkeypatch, capsys):
    monkeypatch.setenv("AI_PROVIDER", "fake")
    assert evaluate.main(["--live"]) == 2
    # The offline fake provider never counts as a live run.
    assert evaluate.main(["--live", "--confirm-paid-calls"]) == 2
    monkeypatch.setenv("AI_PROVIDER", "anthropic")
    monkeypatch.setenv("AI_MODEL", "claude-sonnet-5-5")
    monkeypatch.setenv("ANTHROPIC_API_KEY", "")
    monkeypatch.setenv("AI_API_KEY", "")
    assert evaluate.main(["--live", "--confirm-paid-calls", "--record", "unused.json"]) == 2
    assert capsys.readouterr().out == ""
