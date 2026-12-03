---
epic: EPIC-009
title: Agent-based conversation handling
status: in-progress
completed: false
updated: 2026-12-03
---

# Agent-based conversation handling

## Scope

Move conversation handling from the current model (turn `control` system/sales + `needs_human` + reply router +
proposals, AI wired into the conversation core) to an agent model where the AI is one more agent: human and bot
agents share assignment, actions and authorization; inboxes route; drafts carry review policy; a Bot Runtime worker
replaces the reply router; deployables become HTTP-only or worker-only. Strangler migration, no big-bang cutover.

- Target design: [agent-based conversation](../../designs/2026-12-03_agent-based-conversation_design.md) — PROPOSAL.
- Phased plan: [migration plan P0–P10](../../plans/2026-12-03_agent-based-conversation-migration_plan.md) — PROPOSAL.
- Related epics: [EPIC-004 messaging](../EPIC-004-messaging/README.md) (current conversation domain),
  [EPIC-002 AI runtime](../EPIC-002-ai-runtime/README.md), [EPIC-005 Kafka](../EPIC-005-kafka/README.md).

## Decisions and context

- DECIDED (owner, 2026-12-03): start executing the plan, with P0, P1 and P2 in parallel sessions.
- DECIDED (owner, 2026-12-03): no Langfuse or other tracing service; baselines are JSON reports.
- DECIDED (owner, 2026-12-03) — design questions Q1–Q7 (design section 8): Q1 phased; Q2 bots call the same HTTP
  action contract as the UI with a bot credential; Q3 `AGENTS.md` restated ("Conversation authorizes every agent
  action; bots have no special authority", SEC-007, 06-kafka-events); Q4 many bots per tenant, each inbox names the
  bot that replies on its channels; Q5 an inbox without a bot routes straight to its team queue; Q6 `StartRun` plus a
  completion callback; Q7 the turn inactivity window is per inbox. Q4 and Q7 add phase P7b before P8.
- Safety invariants that must never regress (plan section 5): AI-written text is never auto-sent without review; a
  bot never acts on a turn a human holds; tenant isolation on every event and credential.

## Acceptance checklist

Mirrors the plan's phases and exit checks. A phase is checked only after its PR is merged into `main`.

- [ ] P0 — Decisions and safety net: owner answered Q1–Q7 and the `AGENTS.md` wording (2026-12-03); characterization
  suite and `reply-baseline` merged (#137). Open: a pre-migration baseline report (where it may run is an owner
  decision).
- [ ] P1 — Quick wins: `hexta.connector.health.v1` folded into `hexta.outbound.result.v1`; background workers out of
  HTTP processes; no behavior change.
- [ ] P2 — Agents, teams, inboxes, bots: additive schema + backfill; DB consistency test proves every tenant is
  consistent.
- [x] P3 — Assignment dual-write: merged in #139 (2026-12-03). Exit check still open: zero mismatches on prod for a
  release cycle (`cmd/turn-assignment-check`, not yet run on demo/prod).
- [x] P4 — Inbox routing replaces tenant reply mode: merged in #141 (2026-12-03); characterization tests for the three
  modes pass unchanged. Web still uses the reply-mode facade; the inbox settings screen is not built yet.
- [x] P5 — Unified agent actions (humans first): merged in #146 (2026-12-03); web uses only the action endpoints.
  Exit check still open: legacy wrappers unused in production logs for a release.
- [ ] P6 — Drafts replace proposals: all review flows on drafts. Split (owner, 2026-12-03): P6a backend/schema/
  endpoints merged in #148 and P6b web merged in #149 (2026-12-03); open: P6c retire the legacy proposal routes after a
  release without use. Proposal rows remain the router's job record until P8 (see the P6 session).
- [x] P7 — `hexta.agent.events.v1`: merged in #142 (2026-12-03); producer-only from the API outbox. Exit check still
  open: events flowing on prod and a consumer lag metric (no consumer yet).
- [ ] P7b — Multiple bots and per-inbox settings (Q4, Q7): bot per inbox via `first_agent_id` in every write path,
  bot management and inbox settings screen, per-inbox inactivity window. Backend in review (#153); web
  screen in review (`claude/p7b-web`).
- [ ] P8 — Bot Runtime shadow then per-tenant cutover (split P8a–P8d, owner 2026-12-03; P8a merged in #155; P8b merged in #156; P8c/P8d merged in
  #157; operator cutover pending): all tenants on v2 for a release cycle; handoff and latency
  metrics no worse than the P0 baseline.
- [ ] P9 — Decommission the legacy path. Owner 2026-12-03: production is a dev environment, so no release-cycle wait.
  P9a merged (#159); P9b (bot worker is the only runtime, router removed) in review; P9c open.
- [ ] P10 — HTTP / worker deployable split: every container HTTP-only or worker-only (push-gateway excepted). In
  review (`claude/p10-deployable-split`): router loop → ingress, connector and ai roles, compose workers.

## Evidence and verification boundary

- Characterization tests pin CURRENT behavior and must stay green through P8; a phase that changes one of those
  behaviors on purpose updates the test in the same PR and says so in its session. Behaviors already pinned by older
  tests are mapped in the [P0 session](sessions/2026-12-03_p0-safety-net.md).
- Baseline metrics: `go run ./services/api/cmd/reply-baseline` ([README](../../../services/api/cmd/reply-baseline/README.md)).
  Running it against production and storing production reports is an owner decision; no production baseline exists yet.

## Sessions

One session per phase (other parallel sessions add their own files here).

- [2026-12-03 P0 safety net](sessions/2026-12-03_p0-safety-net.md) — in-review: characterization tests, `reply-baseline`
  command, this epic.
- [2026-12-03 P4 inbox routing](sessions/2026-12-03_p4-inbox-routing.md) — merged (#141): decisions read the inbox
  routing rule; reply-mode facade; `PUT /inboxes/{id}`.
- [2026-12-03 P5 agent actions](sessions/2026-12-03_p5-agent-actions.md) — merged (#146): `/actions/{send,transfer,resolve}`
  with `TURN_VERSION_CONFLICT`; legacy turn routes are wrappers; web switched.
- [2026-12-03 P6 drafts](sessions/2026-12-03_p6-drafts.md) — merged (#148, #149): draft messages,
  approve/reject/ask-bot, backfill, web draft components.
- [2026-12-03 P7b multiple bots](sessions/2026-12-03_p7b-multi-bot.md) — in-review: bots per inbox, inbox settings,
  per-inbox inactivity window and the Settings › Bots & inboxes screen.
- [2026-12-03 P8a bot actions](sessions/2026-12-03_p8a-bot-actions.md) — in-review: bot token, bot send/transfer
  actions over the router's decision rules.
- [2026-12-03 P8b run callback](sessions/2026-12-03_p8b-run-callback.md) — in-review: Python → Go
  `NotifyRunCompleted`, served by messaging-command for the reply router (sparse fallback poll).
- [2026-12-03 P8c/P8d bot worker](sessions/2026-12-03_p8cd-bot-worker.md) — in-review: shadow decisions + report,
  per-tenant `bot_runtime` switch, act mode through the bot actions.
- [2026-12-03 P10 deployable split](sessions/2026-12-03_p10-deployable-split.md) — in-review.
- [2026-12-03 P9 decommission](sessions/2026-12-03_p9-decommission.md) — in-progress: P9a merged, P9b in review.
- [2026-12-03 P7 agent events](sessions/2026-12-03_p7-agent-events.md) — merged (#142): `agent.AgentEvent` contract;
  repository-level outbox emission on every turn/message write.

## Remaining work and next handoff

Q1–Q7 and the `AGENTS.md` wording are decided (2026-12-03). Next: P7b (multiple bots, per-inbox settings), then P8. Record a pre-migration baseline report once the owner
decides where it may run. P1 and P2 proceed in parallel; P3 starts after P2 merges.
