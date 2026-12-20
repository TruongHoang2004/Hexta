---
epic: EPIC-010
title: Publishing and platform plugin framework
status: removed
completed: false
updated: 2026-12-20
---

# Publishing and platform plugin framework

> **Removed 2026-12-20 (owner decision).** Publishing is taken out of Hexta; PostPilot stays the publishing product. The
> code, the `publishing_*` tables (API database), `connector.publish_jobs`, the `hexta_publishing` database env, the
> Kafka topics `hexta.publishing.{intent,result}.v1` and the Facebook posting permissions are gone. The rest of this
> file is history. See [the removal session](sessions/2026-12-20_removal.md).

## Scope

Bring PostPilot's publishing (compose, schedule, publish, calendar, approvals, library, bulk, AI captions) into Hexta,
on a connection model of grant, channel and capability with a per-platform plugin framework. Facebook only for now.

- Design and phases 0–17: [publishing in Hexta](../../designs/2026-12-08_publishing-plugin-framework_design.md) — TARGET.
- UI reference (private canvas): https://claude.ai/artifact/NCiE9QmkC3598ZN7Zn4hBC
- Related: [EPIC-008 connector](../EPIC-008-integrations-deployment/README.md).

## Acceptance checklist

A phase is checked once its PR is merged into `main`.

- [ ] P0 — design record, connector in CI, Meta App Review started, video/reel behavior tested on a real Page
- [ ] P1–P4 — sidebar, plugin framework, grants and channels, publishing capability
- [ ] P5–P10 — groups, posts, events, publisher, worker, compose and calendar (first usable release)
- [ ] P11–P17 — media formats, approvals, library, bulk, AI captions, release acceptance

## Sessions

- [2026-12-08 phase 0](sessions/2026-12-08_phase-0.md)
- [2026-12-08 phase 1](sessions/2026-12-08_phase-1.md)
- [2026-12-08 phase 2](sessions/2026-12-08_phase-2.md)
- [2026-12-08 phase 3](sessions/2026-12-08_phase-3.md)
- [2026-12-08 phase 4](sessions/2026-12-08_phase-4.md)
- [2026-12-08 phase 5](sessions/2026-12-08_phase-5.md)
- [2026-12-08 phase 6](sessions/2026-12-08_phase-6.md)
- [2026-12-08 phase 7](sessions/2026-12-08_phase-7.md)
- [2026-12-08 phase 8](sessions/2026-12-08_phase-8.md)
- [2026-12-08 phase 9](sessions/2026-12-08_phase-9.md)
- [2026-12-08 phase 10](sessions/2026-12-08_phase-10.md)
- [2026-12-08 phase 11](sessions/2026-12-08_phase-11.md)
- [2026-12-08 phase 12](sessions/2026-12-08_phase-12.md)
- [2026-12-08 phase 13](sessions/2026-12-08_phase-13.md)
- [2026-12-08 phase 14](sessions/2026-12-08_phase-14.md)
- [2026-12-08 phase 15](sessions/2026-12-08_phase-15.md)
- [2026-12-08 phase 16](sessions/2026-12-08_phase-16.md)
- [2026-12-08 phase 17](sessions/2026-12-08_phase-17.md)
- [2026-12-20 removal](sessions/2026-12-20_removal.md)

## Next work

None: the epic is closed by removal. Historical note, superseded: Owner: start Meta App Review for `pages_manage_posts` and `pages_read_engagement`; provide a test Page for video/reel
checks (owner will set up the Meta app later). P0–P2 are in #195 (the repository bot squash-merged #196 into it),
P3–P9 in #201, #198, #199, #200, #202, #203, #204. Every PR of this epic belongs to GitHub stack #205 (owner
2026-12-08). P10 is #206 (compose) and #207 (calendar). P11 is #208, P12 is #209, P13 is #210, P14 is #211, P15 is #212, P16 is #213, P17 is the last PR of the stack. Next: merge, deploy and the live Page checks.
