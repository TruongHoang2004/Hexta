# What to add to the thesis (assessment after the 2026-12-02 run)

The owner's goal is that the AI path reaches the same throughput as the services split out so far, and that the thesis shows it. This note lists what the code and measurements now support, what each section needs, and what is still missing before a throughput claim can be defended.

## 1. Sections the current work supports

### 1.1 AI as an asynchronous, durable service (architecture chapter)

- **Claim.** The AI never sits on the request path. A customer message is committed first (ingress → PostgreSQL). Then a reply job is queued as a proposal row, and a durable AI run is created with an idempotent run ID equal to the job ID. Go polls the run and decides whether to send it.
- **Show.**
  - A sequence diagram: connector → Kafka → ingress → reply router → AIService.StartRun / GetRun → outbox → connector.
  - The fencing: the context revision and control generation, and why a stale run cannot send.
- **Evidence.** The Go DB tests, and the e2e `TestBotRepliesThroughTheReplyRouter`.

### 1.2 Whole-session context with a bounded prompt (core contribution)

- **Problem statement.** The model saw at most 20 messages, the router saw 3, and a session past about 16 KB was refused.
- **Design.** The recent window is sent verbatim, and older messages are folded into a rolling summary. The summary is cached per session and validated by a prefix digest, so it is never reused across sessions or tenants.
- **Formalize it.** Let a session have *n* messages and a window of *w* messages.
  - **Prompt size:** O(w + s), where *s* is the summary cap, instead of O(n).
  - **Summarizer work per message:** O(1) amortized (fold the messages that left the window) instead of O(n).
  - **Total work over a session:** O(n) instead of O(n²).
- **Evidence** ([ai-context-bench.md](ai-context-bench.md)):
  - The prompt stays at about 3.4 KB from 40 to 320 messages. The full history reaches 34.6 KB.
  - Over a 200-message session, the summarizer folds 188 messages instead of 17,766.
  - On the live local stack, a 22-message session produced 9 summarized and 12 verbatim messages, and a cited draft.
- **Figures.**
  - Line chart: prompt bytes against session length, for the full history, the 20-message cap and window + summary.
  - Bar chart: summarizer input with and without the L1 cache.

### 1.3 Multi-level caching (L1 / L2 / L3)

- **Table.** For each layer: location, key, invalidation rule, consistency guarantee and what it saves (copy it from the design document, section 3.3).
- **Correctness argument.**
  - L1 is keyed by tenant and session and reused only on a digest match.
  - L2 is keyed by model and text hash.
  - L3 relies on prompt ordering: the stable prefix comes first.
- **Failure semantics.** A cache outage degrades the context; it never fails the reply.
- **Evidence.** 90% L2 hit rate on a Zipf question stream (simulated). The L3 cached-token counter is implemented, but the provider-side hit rate is NOT measured yet (see section 2).

### 1.4 Throughput and horizontal scaling of the AI worker

- **Claim.** Run claims use `FOR UPDATE SKIP LOCKED`. Workers and replicas therefore scale without coordination, and PostgreSQL holds all shared state: runs, leases and L1 summaries.
- **Evidence** (simulated model latency of 0.4 s plus 0.02 s per KB, 120 runs):

  | Workers | Runs/s | p95 latency |
  |---|---|---|
  | 1 | 1.44 | 39.4 s |
  | 4 | 5.65 | 10.3 s |
  | 8 | 10.38 | 5.4 s |
  | 16 | 19.85 | 2.85 s |

  Scaling is near-linear because the model call dominates.
- **Discussion: the real bottleneck is the provider's rate limit, not the worker.** Compute the required workers with Little's law: workers ≈ arrival rate × mean run time. For example, 20 messages/s × 1.5 s ≈ 30 concurrent runs, which is 2 replicas × 16 workers. Then check that the provider's quota (requests and tokens per minute) covers that rate.
- **Adaptive polling.** The pickup wait after a run finishes fell from 1.08 s to 0.86 s on average for runs taking 0.3–3 s. That is a small gain; the bigger win is that fast runs, such as scripts, are picked up within 0.25–0.75 s.

### 1.5 Media pipeline (integration chapter)

- **Claim.** Customer media is copied from provider CDNs into private object storage through an SSRF-hardened fetcher (host allowlist, connect-time address check, size caps), and is served only through presigned URLs. Staff uploads go straight from the browser to storage, and the API never streams the bytes.
- **Show.** The sequence for inbound media (webhook → connector → media.IngestRemote → worker → S3) and for outbound media (presigned PUT → complete → SendRequested → connector → provider fetches the presigned GET).
- **Evidence.** The e2e suite passes on both platforms, with SHA-256 equality between what was uploaded and what the provider fetched, and screenshots 06, 07, 11 and 02.

### 1.6 Testing methodology

- **Provider simulator.** A protocol-faithful mock of the Graph API and Bot API: signed webhooks, fault injection, and a fetch of every outbound URL.
- **Two testing tiers.**
  - Unit and DB tests against disposable, Atlas-migrated databases.
  - E2E tests on the whole Compose stack.
- **Bugs that only the e2e tier found** (good material for a "lessons learned" paragraph):
  - The production config file was missing the media section.
  - CORS headers were doubled behind the command proxy.
  - Meta media errors were misclassified.

## 2. What to add before claiming production-grade throughput

1. **A live benchmark** with one real provider (owner-approved budget).
   - Run the same `hexta_ai.bench.context` with the real model.
   - Record real latency, tokens, `cached_input_tokens` (L3 hit rate) and the provider's rate limits.
   - This turns the simulated numbers into measured ones. Report both.
2. **An end-to-end load test through Kafka.**
   - Run `test/cmd/loadgen` with the bot on, at 10, 20 and 50 msg/s.
   - Measure webhook → reply-sent latency (p50/p95) and the consumer lag of each Kafka consumer group.
   - This is the throughput number the thesis should headline, because it includes every service.
3. **Answer quality with versus without the session summary.**
   - Use the existing P0 answer-eval harness (`hexta_ai/knowledge/evaluate.py`) with follow-up cases: a product mentioned more than 12 messages back.
   - Without this, the thesis cannot claim that the summary improves answers, only that it bounds cost.
4. **Back-pressure and limits.**
   - A per-tenant concurrency cap and a provider token-bucket in the AI service.
   - Without them, one busy tenant can consume the whole provider quota. At least discuss this as a limitation.
5. **Observability.**
   - Export counters for L1, L2 and L3 hits, run queue depth and run age.
   - Today they are logs and an in-process `stats` dict. A dashboard screenshot under load would support the throughput chapter.

## 3. Threats to validity to state explicitly

- **Simulated latency.** The benchmark uses a fake model whose latency grows linearly with prompt size; real models are less predictable. The shape of the curves holds, but the absolute numbers do not.
- **Extractive summaries.** The offline summarizer is extractive; a real summary loses information differently. That makes the quality experiment (item 3 above) necessary.
- **Single machine.** All services ran on one Docker Desktop host, so the throughput reflects one machine's CPU, not a VPS cluster.
- **Auto-sending AI answers is gated by a review bar.** Auto-sending needs 30 staff-reviewed answers and an 85% accept rate. In the evaluation period most answers are therefore drafts. Present this as a deliberate safety design, not a gap.
