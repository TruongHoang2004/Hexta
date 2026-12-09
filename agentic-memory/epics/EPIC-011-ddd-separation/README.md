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
- [ ] Phase 3 — publishing-service + `hexta_publishing` (3.1 database layer implemented, unmerged; service move blocked on owner decisions)
- [ ] Phase 4 — bot-runtime-service + `hexta_bot`
- [ ] Phase 5 — conversation-service + `hexta_conversation`
- [ ] Phase 6 — core-platform, Traefik gateway, cleanup

## Open problems

- `test/e2e` is stale against the agent action API (404 on `/turns/:id/claim`, `/proposals/:id/send`) and the pre-#216 auto-send gate; update before using it as a gate. The messaging and bot-reply paths themselves pass (see phase 2.3/2.4 session).
- Publishing outbox relay has no automated E2E.

## Sessions

- [2026-12-09 phase 0–1](sessions/2026-12-09_phase-0-1.md)
- [2026-12-09 phase 2.1](sessions/2026-12-09_phase-2-1.md)
- [2026-12-09 phase 2.2](sessions/2026-12-09_phase-2-2.md)
- [2026-12-09 phase 2.3/2.4](sessions/2026-12-09_phase-2-3-2-4.md)
- [2026-12-10 phase 3.1](sessions/2026-12-10_phase-3-1.md)
