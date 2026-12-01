---
status: delivered
epics: [EPIC-008, EPIC-002]
updated: 2026-12-02
---

# Overnight plan: verified media upload and AI auto-reply

State: delivered 2026-12-02; outcome, evidence and deviations in [the overnight report](../evidence/2026-12-02_overnight/REPORT.md). Deviation from the T3 proposal below: `main` already had AI answer auto-send (owner decision 2026-11-30, opt-in with a review bar), so no new mode was added; T3 became end-to-end verification. Original plan text follows.

The owner asked on 2026-12-02 for an unattended overnight run that implements, tests, screenshots and reports both features. The owner allowed merging. Morning deliverable: an evidence report with screenshots and test output.

## Ground rules for the run

- Tasks run one at a time, in order. Each task has its own branch from current `main`, its own git worktree and its own PR, and is merged with `gh pr merge --merge` once CI is green.
- The checkout at `Hexta/` (branch `feat/ai-answer-eval`, uncommitted P0 eval work) is never touched.
- No real Facebook or Telegram accounts. Every provider call goes to `test/mockplatform`, and every webhook is signed or authenticated exactly as production expects.
- No paid AI calls. The AI service runs with `AI_PROVIDER=fake`, `AI_FAKE_ROUTER=keyword` and `AI_EMBEDDING_PROVIDER=fake`, so every AI result in the evidence is labelled simulated.
- Release PRs (production deploys) are opened, not merged, unless the owner says otherwise.
- If a task is blocked, record the blocker in its session memory and move to the next task that does not depend on it.

## Verified starting point (2026-12-02)

- **Media:**
  - Phases 1–3 are merged (`cde92bb`). The `sha-cde92bb` release PR #114 is merged.
  - The local stack has no media service and no S3 store.
  - The media fetcher hard-codes provider hosts and https, so a local mock cannot serve inbound files.
  - `test/mockplatform` sends text only and has no `getFile`, `sendPhoto`/`sendVideo`/`sendDocument`, Graph profile or Telegram profile photos.
- **AI auto-reply:**
  - Routing, script auto-send, the fixed clarify auto-send and handoff are implemented.
  - Model-written answers are never auto-sent (`reply_router_service.go:348-354`, owner decision D2, 2026-11-26).
  - The plain provider classifier never routes to `generate` without Jev (`graph.py:197`).
- **Browser automation:** Playwright is not a dependency of `apps/web`. Chromium is cached locally.

## Tasks

### T1 — Local media stack and provider mock (infra/test only)

1. **`infrastructure/compose.media.local.yml` overlay**, enabled with `./scripts/local.sh --media`:
   - MinIO plus a bucket-init job with CORS for `http://localhost:3000`.
   - The media service and its migrate job.
   - `MEDIA_GRPC_ADDR` and `MEDIA_INTERNAL_TOKEN` for connector, ingress, api and messaging-command.
   - `MEDIA_S3_ENDPOINT` reachable from both the browser and the containers.
2. **Media fetch policy override for local/test only:**
   - `MEDIA_FETCH_EXTRA_HOSTS` and `MEDIA_FETCH_ALLOW_PRIVATE_HTTP`.
   - Both are rejected at startup unless `MEDIA_ENV` is `local` or `test`.
   - Production defaults are unchanged and covered by a test.
3. **`test/mockplatform` additions:**
   - **Telegram:** `getFile`, `/file/bot<token>/<path>`, `sendPhoto|sendVideo|sendDocument` and `getUserProfilePhotos`.
   - **Facebook:** Graph PSID profile and attachment sends.
   - **Fixtures:** served image, video and PDF files.
   - **Injection:** `POST /mock/customers/*` accepts `media: image|video|file`.
   - **Capture:** captured sends record the attachment type and URL, and the mock downloads the URL to prove it is reachable.
4. **Tests:** mockplatform unit tests; media fetch policy tests.

Done when `./scripts/local.sh --mock --media up --wait` is healthy and `make test` for the touched modules passes.

### T2 — End-to-end media scenario script and fixes

1. **`test/e2e/media` Go test** (build tag `e2e`), run against the local stack. It covers:
   - tenant bootstrap through the existing API and platform-operator command;
   - Facebook and Telegram connections against the mock;
   - inbound image, video and file from both platforms, each with an avatar;
   - assertions on the attachments and avatar URLs in the API and on downloadable presigned URLs;
   - a staff upload through `POST /turns/:id/attachments`, then a PUT to the presigned URL, then complete, then send;
   - assertions that the mock captured `sendPhoto`/`sendDocument` and the Graph attachment.
2. **Failure paths:**
   - an oversize upload is rejected;
   - an unavailable media service leads to `media_unavailable`;
   - a provider rejection leads to `media_rejected`.
3. Fix every product bug the scenario exposes, each with a unit test.

Done when the e2e test passes twice in a row on a fresh stack.

### T3 — AI auto-reply for model-written answers

Proposed policy; it replaces D2 only once the owner confirms it.

1. **New tenant mode `auto_send_ai`**, next to off | suggest | auto_send:
   - The migration widens the CHECK constraint. Existing modes keep their meaning.
   - Owner-only update and optimistic version are unchanged.
2. **Auto-send gate for a `generate` answer.** Every condition below must hold; otherwise the answer stays a pending proposal as today:
   - the mode is `auto_send_ai`;
   - the answer has at least one citation that resolves to retrieved knowledge;
   - the Python number check passed;
   - no handoff signal is present;
   - the text is at most 1000 characters;
   - the bot has auto-sent at most 3 AI answers in this turn;
   - the channel connection is active.
   The audit action is `messaging.bot_auto_send` with `route=generate`.
3. **Python:** the plain classifier can route to `generate` when retrieval returns sources above the similarity floor, so RAG answers work without Jev. Offline and keyword-router behaviour is unchanged.
4. **Web:** a fourth option on the reply-mode settings page with a plain-language warning; i18n in vi and en.
5. **Tests:**
   - Go DB tests for every gate condition, including the negative ones. They replace `TestAutoSendNeverSendsAIWrittenAnswers` with a mode-scoped version.
   - Python tests for the classifier change.
   - An e2e scenario: a knowledge document is added, a mock customer asks, an AI answer with a citation is captured by the mock, and an out-of-knowledge question goes to handoff.

Done when Go race and DB tests, Python tests and the e2e scenario pass.

### T3b — Whole-conversation context and context cache (owner request 2026-12-02)

The owner asked that the AI see the whole conversation session instead of the last few messages, with a cache designed for it, so the AI path scales with the same throughput goals as the split services.

1. Measure what the AI receives today on both sides (Go `aiRequest` and every Python node) and record the exact limits.
2. Design (`agentic-memory/designs/`) before code:
   - **Whole-session context.** Recent messages are kept verbatim. Older messages are folded into a rolling summary keyed by the conversation and its last summarized message, within a token budget.
   - **Cache layers.**
     - A session context cache in Redis, invalidated by message sequence.
     - Provider prompt caching for the stable prefix: instructions, shop style, knowledge.
     - An embedding cache for retrieval queries.
   - **Throughput.** Bounded concurrency, the cost per message, and how the cache hit rate turns into latency and cost.
3. Implement behind settings with safe defaults. Tests cover:
   - correctness: the full session is used, cache invalidation on a new message, tenant isolation of cache keys;
   - failure: a cache outage falls back to a direct build.
4. Benchmark offline with the fake provider: run with and without the cache, then record p50/p95 latency, messages per second and cache hit rate.
5. Write a recommendation of what to add to the thesis, based on the measured results.

### T4 — Screenshots and evidence

1. A Playwright script outside the app dependencies (`pnpm dlx`, using the cached Chromium) stores screenshots in `agentic-memory/evidence/2026-12-02_overnight/`. Planned screenshots:
   - inbox with inbound image, video, file and avatars (Facebook and Telegram);
   - composer with attachment chips, then the sent media message;
   - the error state for `media_rejected`;
   - reply-mode settings with `auto_send_ai`;
   - a conversation showing an AI auto-sent answer with citation, and one handed off.
2. Mock-captured provider requests are exported as JSON next to the screenshots.
3. The report `agentic-memory/evidence/2026-12-02_overnight/REPORT.md` lists, per task:
   - PR, merge commit and CI result;
   - test commands and results;
   - screenshots;
   - what was NOT_RUN (real providers, production) and why.
4. Session memory for EPIC-008 and EPIC-002; status log update.

## Out of scope tonight

- Real Facebook or Telegram traffic, and production deploys (release PRs stay open).
- The reply-style and retrieval roadmap P1–P6.
- Paid AI baseline runs.
