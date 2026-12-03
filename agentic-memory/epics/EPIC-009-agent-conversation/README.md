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
- OPEN — design questions Q1–Q7 (design section "Open questions"). Working defaults until the owner answers, not
  decisions: Q1 phased; Q2 bot uses the same HTTP action contract as the UI with a bot credential; Q4 one bot agent per
  tenant; Q5 an inbox without a bot routes straight to its team queue; Q6 Bot Runtime calls `StartRun` and Python
  calls back; Q7 the 24 h window stays a Conversation rule.
- OPEN — Q3 / plan P0 step 2: restating "Go owns business authorization and sending" in `AGENTS.md` (plus
  `rules/api-service/authorization.md` and 06-kafka-events) needs an owner decision; not changed.
- Safety invariants that must never regress (plan section 5): AI-written text is never auto-sent without review; a
  bot never acts on a turn a human holds; tenant isolation on every event and credential.

## Acceptance checklist

Mirrors the plan's phases and exit checks. A phase is checked only after its PR is merged into `main`.

- [ ] P0 — Decisions and safety net: owner answers Q1–Q7 and the `AGENTS.md` wording; characterization suite
  (`TestCharacterization*` in `services/api/internal/core/service`) and the `reply-baseline` report exist and pass on
  `main`. Tests and tooling in review; decisions open.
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
- [ ] P8 — Bot Runtime shadow then per-tenant cutover: all tenants on v2 for a release cycle; handoff and latency
  metrics no worse than the P0 baseline.
- [ ] P9 — Decommission the legacy path.
- [ ] P10 — HTTP / worker deployable split: every container HTTP-only or worker-only (push-gateway excepted).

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
- [2026-12-03 P7 agent events](sessions/2026-12-03_p7-agent-events.md) — merged (#142): `agent.AgentEvent` contract;
  repository-level outbox emission on every turn/message write.

## Remaining work and next handoff

Owner answers Q1–Q7 and the `AGENTS.md` wording (P0 exit). Record a pre-migration baseline report once the owner
decides where it may run. P1 and P2 proceed in parallel; P3 starts after P2 merges.
