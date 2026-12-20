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
- [ ] Phase 3 — publishing-service + `hexta_publishing` (database, channel producer/consumer, directory ports, the `services/publishing` module with `publishing-http`/worker and the split stack implemented and verified locally, unmerged; production cutover and Hexta-infra wiring NOT done)
- [ ] Phase 4 — bot-runtime-service + `hexta_bot` (4.1 database layer and the `bot.changed` producer with backfill implemented and verified locally, unmerged; contracts otherwise PROPOSED, service move not started)
- [ ] Phase 5 — conversation-service + `hexta_conversation` (5.1 database layer implemented and verified locally, unmerged; service move not started)
- [ ] Phase 6 — core-platform, Traefik gateway, cleanup

## Open problems

- Publishing outbox relay has no automated E2E (needs a real Facebook Page, see `docs/testing/publishing-acceptance.md`).
- Phases 4-6 not started; Phase 3 cutover and production wiring pending (see the phase 3 session).

## Sessions

- [2026-12-09 phase 0–1](sessions/2026-12-09_phase-0-1.md)
- [2026-12-09 phase 2.1](sessions/2026-12-09_phase-2-1.md)
- [2026-12-09 phase 2.2](sessions/2026-12-09_phase-2-2.md)
- [2026-12-09 phase 2.3/2.4](sessions/2026-12-09_phase-2-3-2-4.md)
- [2026-12-10 phase 3.1](sessions/2026-12-10_phase-3-1.md)
- [2026-12-10 phase 4.1](sessions/2026-12-10_phase-4-1.md)
- [2026-12-10 phase 5.1](sessions/2026-12-10_phase-5-1.md)
