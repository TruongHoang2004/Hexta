---
epic: EPIC-009
title: Agent-based conversation handling
status: in-review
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

Mirrors the plan's phases. A phase is checked once its PRs are merged into `main`. Owner decision 2026-12-03: production
is a development environment, so exit checks that waited a release cycle on production are not required.

- [x] P0 — Decisions (Q1–Q7, 2026-12-03) and safety net (#137). The pre-migration baseline report was not recorded.
- [x] P1 — Health topic folded into outbound results (#135); background loops out of HTTP processes (#138).
- [x] P2 — Agents, teams, inboxes, bots (#136).
- [x] P3 — Assignment dual write (#139).
- [x] P4 — Inbox routing replaces tenant reply mode (#141).
- [x] P5 — Unified agent actions (#146).
- [x] P6 — Drafts replace proposals for review (#148, #149); proposals stay the bot's decision record (P9c decision).
- [x] P7 — `hexta.agent.events.v1` (#142); consumed by the bot worker since P8.
- [x] P7b — Multiple bots and per-inbox settings (#153, #154).
- [x] P8 — Bot Runtime: bot actions (#155), run callback (#156), bot worker (#157).
- [x] P9 — Legacy path decommissioned: routes (#159), single runtime (#160), contraction and docs (P9c PR).
- [x] P10 — HTTP / worker deployable split (#158).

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
- [2026-12-09 messaging write boundary](sessions/2026-12-09_messaging-write-boundary.md) — in-review: messaging-command is the only writer of conversation tables (gRPC write boundary, router and turn expiry moved, optional restricted DB role); not merged.
- [2026-12-03 P7 agent events](sessions/2026-12-03_p7-agent-events.md) — merged (#142): `agent.AgentEvent` contract;
  repository-level outbox emission on every turn/message write.
- [2026-12-04 channel routing](sessions/2026-12-04_channel-routing.md) — merged: Bot definition, bot kinds,
  any-kind inboxes, script bots, accountability, channel type registry (#168–#175).
- [2026-12-06 bot customization](sessions/2026-12-06_bot-customization-design.md) — in-progress: design
  (B1–B7 decided 2026-12-06), P1 per-bot playbook, P2 rules / customer intent / internal-ID guard and P3 playground / test cases / B7 gate P4 per-bot tools / decision trace / `bot.configure` and P5 tag-scoped knowledge per bot (persona/style) on `claude/bot-playbook` (PR #187).

## Remaining work and next handoff

Q1–Q7 and the `AGENTS.md` wording are decided (2026-12-03). Next: P7b (multiple bots, per-inbox settings), then P8. Record a pre-migration baseline report once the owner
decides where it may run. P1 and P2 proceed in parallel; P3 starts after P2 merges.
