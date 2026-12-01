# AI session context benchmark (offline simulation, 2026-12-02)

Produced by `python -m hexta_ai.bench.context --runs 120 --workers 1 4 8 16 --database <disposable Atlas-migrated pgvector DB>`.
The provider is the offline fake with simulated latency: 0.4 s plus 0.02 s per KB of prompt for an answer, 0.2 s for a summary. Embeddings are the hashing model. The figures are simulations of cost shape, not live measurements. Raw data: [ai-context-bench.json](ai-context-bench.json).

## Prompt size per run versus session length

| Session messages | Full history (bytes) | Old 20-message cap (bytes / messages lost) | Window + summary (bytes) | Full history over the 16 KB budget |
|---|---|---|---|---|
| 5 | 794 | 794 / 0 | 822 | no |
| 10 | 1346 | 1346 / 0 | 1374 | no |
| 20 | 2429 | 2429 / 0 | 2123 | no |
| 40 | 4572 | 2404 / 20 | 3436 | no |
| 80 | 8902 | 2412 / 60 | 3455 | no |
| 160 | 17501 | 2410 / 140 | 3432 | yes |
| 320 | 34635 | 2373 / 300 | 3458 | yes |

## Summarizer work over one 200-message session (one run per message)

| | Summarizer calls | Messages summarized | Summarizer input (chars) |
|---|---|---|---|
| with l1 cache | 188 | 188 | 262811 |
| without cache | 188 | 17766 | 795084 |

## Query embedding cache (L2)

A Zipf-like question stream of 2000 queries over 200 distinct questions gives a hit rate of 90%. At a simulated 80 ms per embedding, that is 15.4 s of embedding time instead of 160.0 s.

## Go polling of AI runs

For runs taking 0.3–3.0 s, the mean wait after a run finishes is 1.077 s with fixed 2 s polling and 0.864 s with adaptive polling (0.25/0.5/1/2 s).

## Durable worker throughput (PostgreSQL, 120 runs = 60 sessions × 2 messages)

| Workers | Runs/s | p50 latency (s) | p95 latency (s) | Succeeded | L1 summary cache (rebuilt / extended) |
|---|---|---|---|---|---|
| 1 | 1.44 | 21.15 | 39.36 | 120/120 | 60 / 60 |
| 4 | 5.65 | 5.62 | 10.28 | 120/120 | 60 / 60 |
| 8 | 10.38 | 2.93 | 5.41 | 120/120 | 60 / 60 |
| 16 | 19.85 | 1.57 | 2.85 | 120/120 | 60 / 60 |

Latency is measured from submission to completion, with all runs of a wave submitted at once, so p50/p95 include queueing. The second message of each session extends its cached summary instead of rebuilding it.
