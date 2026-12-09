---
epic: EPIC-011
title: DDD bounded-context, service and database separation
status: in-progress
completed: false
updated: 2026-12-09
---

# DDD bounded-context, service and database separation

## Scope

Execute [the separation plan](../../plans/2026-12-09_ddd-service-db-separation_plan.md): one database per service,
a modular monolith with no cross-BC SQL coupling, then physical extraction of publishing, bot runtime and conversation.
Decisions (owner, 2026-12-09): integration branch `feat/ddd-separation` from `main`, scope through Phase 6, Traefik as
the k3s gateway. Single-writer conversation fencing (`expected_turn_version`) and Go as the only sender are unchanged.

## Acceptance checklist

A phase is checked once its PR is merged into `main`.

- [ ] Phase 0 — baseline on `main` (verified 2026-12-09, see session)
- [ ] Phase 1 — `hexta_ai` database (implemented on `feat/ddd-separation`, not merged)
- [ ] Phase 2 — 2.1 drop cross-BC FKs (implemented, unmerged); 2.2 split outboxes (implemented, unmerged); 2.3/2.4 enforceable boundaries (partial, see session; module move deferred to phases 3-5)
- [ ] Phase 3 — publishing-service + `hexta_publishing`
- [ ] Phase 4 — bot-runtime-service + `hexta_bot`
- [ ] Phase 5 — conversation-service + `hexta_conversation`
- [ ] Phase 6 — core-platform, Traefik gateway, cleanup

## Open problems

- E2E `TestBotRepliesThroughTheReplyRouter` fails on `main` and on this branch (inbound events do not become threads in the local mock stack); investigate before relying on E2E as a gate.

## Sessions

- [2026-12-09 phase 0–1](sessions/2026-12-09_phase-0-1.md)
- [2026-12-09 phase 2.1](sessions/2026-12-09_phase-2-1.md)
- [2026-12-09 phase 2.2](sessions/2026-12-09_phase-2-2.md)
- [2026-12-09 phase 2.3/2.4](sessions/2026-12-09_phase-2-3-2-4.md)
