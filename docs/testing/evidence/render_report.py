#!/usr/bin/env python3
"""Render the test evidence logs of one run directory into a standalone HTML page (one section per suite), so each
section can be screenshotted for the thesis. Reads only the logs written by docs/testing/THESIS-TESTS.md commands.

    python3 docs/testing/evidence/render_report.py docs/testing/evidence/2026-12-06
"""
import html
import json
import sys
from collections import Counter
from pathlib import Path


def go_json(path):
    """Summarise a `go test -json` log: header lines, per-package results, top-level test counts, skips, failures."""
    header, pkgs, tests, skips, fails, slow = [], [], Counter(), [], [], []
    for line in path.read_text().splitlines():
        if not line.startswith("{"):
            if line.strip():
                header.append(line)
            continue
        e = json.loads(line)
        act, test, pkg = e.get("Action"), e.get("Test"), e.get("Package", "").split("Hexta/")[-1]
        if test and "/" not in test and act in ("pass", "fail", "skip"):
            tests[act] += 1
            if act == "skip":
                skips.append(f"{pkg} {test}")
            if act == "fail":
                fails.append(f"{pkg} {test}")
            if act == "pass" and (e.get("Elapsed") or 0) >= 1:
                slow.append((e["Elapsed"], pkg, test))
        if not test and act in ("pass", "fail"):
            pkgs.append((act, pkg, e.get("Elapsed")))
    return header, pkgs, tests, skips, fails, sorted(slow, reverse=True)


def pre(text, cls=""):
    return f'<pre class="{cls}">{html.escape(text)}</pre>'


def status(ok):
    return '<span class="pass">PASS</span>' if ok else '<span class="fail">FAIL</span>'


def section(sid, title, scope, ok, body, counts=""):
    return (f'<section id="{sid}"><h2>{html.escape(title)} {status(ok)}</h2><p class="scope">{html.escape(scope)}</p>'
            f'{f"<p class=counts>{counts}</p>" if counts else ""}{body}</section>')


def main(run_dir):
    d = Path(run_dir)
    out = []

    # 1. Backend unit + DB integration (CI job "Test & Lint Backend")
    h, pkgs, t, skips, fails, _ = go_json(d / "01-backend-go.jsonl")
    lines = [f"{'ok' if a == 'pass' else 'FAIL'}  {p:<70} {el:>7.2f}s" for a, p, el in pkgs]
    body = pre("\n".join(h[:1] + ["$ go test -race -count=1 -json ./services/api/... ./services/media/... ./packages/shared/..."] + lines))
    body += pre("Skipped (need Kafka/Redis; run in section 2):\n  " + "\n  ".join(skips)) if skips else ""
    out.append(section("s1", "1. Backend Go: unit + PostgreSQL integration (race detector)",
                       "K1, K2, K3, K4 (Go side): api, media, shared on an Atlas-migrated pgvector database, same as CI.",
                       not fails and h[-1:] == ["EXIT 0"],
                       body, f"{len(pkgs)} packages with tests; top-level tests: {t['pass']} passed, {t['fail']} failed, {t['skip']} skipped"))

    # 2. Connector / Kafka / Redis integration
    h, pkgs, t, skips, fails, slow = go_json(d / "02-integration-go.jsonl")
    lines = [f"{'ok' if a == 'pass' else 'FAIL'}  {p:<70} {el:>7.2f}s" for a, p, el in pkgs]
    lines += ["", "Longest end-to-end integration tests (all PASS):"] + [f"  --- PASS: {n} ({el:.2f}s)  [{p}]" for el, p, n in slow[:10]]
    body = pre("\n".join(h[:2] + lines))
    body += pre("NOT_RUN (need a SASL/TLS broker or Redis with AUTH; KAFKA_TEST_SECURE_BROKERS / live Redis settings):\n  "
                + "\n  ".join(skips)) if skips else ""
    out.append(section("s2", "2. Integration: connector, Kafka outbox, Redis realtime",
                       "K3: Facebook/Telegram via provider mocks, outbox → Kafka → inbox, duplicate/quarantine/fencing, "
                       "realtime stream through Redis. Serial (-p 1) on disposable PostgreSQL, Kafka, Redis.",
                       not fails and h[-1:] == ["EXIT 0"], body,
                       f"{len(pkgs)} packages; top-level tests: {t['pass']} passed, {t['fail']} failed, {t['skip']} skipped"))

    for sid, fname, title, scope in (
        ("s3", "03-go-schema-checks.log", "3. Go formatting, vet and schema integrity (Atlas)",
         "Contracts and data: gofmt, go vet, Atlas migration directory checksums for api/ai/connector/media, "
         "no AutoMigrate, desired schemas equal the versioned history."),
        ("s4", "04-ai-python.log", "4. Python AI runtime tests (pytest)",
         "K4: durable runs/leases, paid-call markers, routing, guardrails, tools, knowledge and caches, on an "
         "Atlas-migrated pgvector database (CI container ai-tests)."),
        ("s5", "05-frontend.log", "5. Frontend and SDK (CI: Frontend & Monorepo)",
         "Shared packages build, SDK strict types + regression tests, web lint, Next.js production build."),
        ("s6", "06-test-module.log", "6. Provider mock platform and test tools",
         "Meta/Telegram mock (signatures, webhook secrets, faults, bulk sender), vet + build of loadgen/seed."),
        ("s7", "07-deploy-packaging.log", "7. Deployment packaging (Hexta-infra)",
         "K3: helm lint + template of the six Hexta sub-charts and PostPilot with test values; data host Compose config."),
        ("s8", "08-ai-sim.log", "8. AI offline simulation (worker scaling, L1/L2 caches)",
         "K4 / thesis table ai-sim: simulated model latency on real PostgreSQL 17 + pgvector."),
    ):
        p = d / fname
        if not p.exists():
            continue
        text = p.read_text()
        ok = text.rstrip().endswith("EXIT 0")
        if fname.startswith("08") and (d / "08-ai-sim-report.json").exists():
            r = json.loads((d / "08-ai-sim-report.json").read_text())
            rows = [text.splitlines()[0], "", "Worker scaling (120 simulated runs, latency 0.4 s + 0.02 s/KB):",
                    "  workers  runs/s   p50 s   p95 s   completed"]
            rows += [f"  {t['workers']:>7}  {t['runs_per_second']:>6}  {t['p50_s']:>6}  {t['p95_s']:>6}   "
                     f"{t['completed']}/{t['runs']}" for t in r["throughput"]]
            s, e, p = r["summarizer"], r["embedding_cache"], r["polling"]
            big = max(r["prompt_size"], key=lambda x: x["session_messages"])
            rows += ["", f"L1 rolling summary ({s['session_messages']} messages): summarizer input "
                     f"{s['without_cache']['summarizer_input_chars']:,} -> {s['with_l1_cache']['summarizer_input_chars']:,} chars",
                     f"Prompt at {big['session_messages']} messages: full history {big['full_history_bytes']:,} B, "
                     f"window + summary {big['window_summary_bytes']:,} B, last-20 cap loses {big['capped_20_messages_lost']} messages",
                     f"L2 embedding cache: {e['queries']} queries / {e['distinct']} distinct, hit rate {e['hit_rate']:.1%}, "
                     f"embedding time {e['embedding_seconds_without_cache']} s -> {e['embedding_seconds_with_cache']} s",
                     f"Completion wait: fixed 2 s polling {p['fixed_2s_mean_extra_wait_s']} s -> adaptive {p['adaptive_mean_extra_wait_s']} s",
                     "", "EXIT 0" if ok else "EXIT ?"]
            text = "\n".join(rows)
        if fname.startswith("05"):
            text = "\n".join(l for l in text.splitlines() if not l.startswith(("  ", "│")) or "passed" in l or "Tests" in l)
        out.append(section(sid, title, scope, ok, pre(text[-9000:])))

    page = f"""<!doctype html><html lang="vi"><meta charset="utf-8"><title>Hexta test evidence {d.name}</title>
<style>
body{{font:14px/1.45 -apple-system,Segoe UI,Roboto,sans-serif;background:#f4f5f7;color:#1d2330;margin:0;padding:24px}}
section{{background:#fff;border:1px solid #d9dde5;border-radius:10px;padding:16px 18px;margin:0 auto 22px;max-width:1180px}}
h1{{max-width:1180px;margin:0 auto 6px;font-size:22px}} .meta{{max-width:1180px;margin:0 auto 18px;color:#5b6475}}
h2{{font-size:17px;margin:0 0 6px}} .scope{{margin:0 0 6px;color:#4a5263}} .counts{{margin:0 0 8px;font-weight:600}}
pre{{background:#0f1419;color:#d6dde6;padding:12px 14px;border-radius:8px;overflow:auto;font:12px/1.45 ui-monospace,Menlo,monospace;white-space:pre-wrap;margin:8px 0 0}}
.pass{{background:#1f8f4e;color:#fff;border-radius:5px;padding:1px 8px;font-size:12px;vertical-align:2px}}
.fail{{background:#c0392b;color:#fff;border-radius:5px;padding:1px 8px;font-size:12px;vertical-align:2px}}
</style>
<h1>Hexta — automated test evidence ({d.name})</h1>
<p class="meta">Isolated environment on the developer machine (Apple Silicon, Docker). Raw logs are next to this page.</p>
{''.join(out)}</html>"""
    (d / "report.html").write_text(page)
    print(d / "report.html")


if __name__ == "__main__":
    main(sys.argv[1])
