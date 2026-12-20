# Epic index

Updated 2026-12-20. Navigation/status only: read the relevant epic and latest relevant session, not all epic history. Rules are selected through [root rules](../../rules/README.md); contracts through the [system index](../designs/2026-10-18_system-design_design.md).

| Epic | Scope | Status | Completed |
| --- | --- | --- | --- |
| [EPIC-001](EPIC-001-system-design/README.md) | Architecture, rule catalog, [instruction migration](EPIC-001-system-design/sessions/2026-11-03_ai-instructions.md), thesis direction and code audit | in-progress | false |
| [EPIC-002](EPIC-002-ai-runtime/README.md) | Python provider routing, durable gRPC runs, [Jev routing + RAG answers](EPIC-002-ai-runtime/sessions/2026-11-26_ai-jev-rag.md) (in review), [Go knowledge integration](EPIC-002-ai-runtime/sessions/2026-11-26_ai-knowledge-integration.md) (in review) | in-progress | false |
| [EPIC-003](EPIC-003-local-docker/README.md) | Local Docker and Atlas migration ownership | in-review | false |
| [EPIC-004](EPIC-004-messaging/README.md) | Conversation domain, scripts and send policy; modular inbox preview in review | in-progress | false |
| [EPIC-005](EPIC-005-kafka/README.md) | Kafka event backbone | in-progress | false |
| [EPIC-006](EPIC-006-provider-observability/README.md) | Real providers, checkpoints and self-host traces | in-progress | false |
| [EPIC-007](EPIC-007-orders-workflows/README.md) | Sales, configurable work and owner overview | in-progress | false |
| [EPIC-008](EPIC-008-integrations-deployment/README.md) | Direct Facebook/Telegram connector and eventual VPS deployment | in-progress | false |
| [EPIC-009](EPIC-009-agent-conversation/README.md) | Agent-based conversation migration (P0–P10 merged 2026-12-03; P9c contraction in review) | in-review | false |
| [EPIC-010](EPIC-010-publishing/README.md) | Publishing (from PostPilot) and platform plugin framework — removed 2026-12-20 | removed | false |
| [EPIC-011](EPIC-011-ddd-separation/README.md) | DDD bounded-context, service and database separation | in-progress | false |
| [EPIC-012](EPIC-012-tenant-statistics/README.md) | Tenant statistics: hourly rollup, AI token use, statistics API and page | in-progress | false |
| [EPIC-013](EPIC-013-thread-agent-session/README.md) | Thread, agent and session redesign: connection → agent (bot or team), single-handler sessions, per-thread message sequence; replaces inbox routing (design decided 2026-12-20; R0 merged, R1 in review, R2 in progress, R3–R8 not started) | in-progress | false |

Dated delivery/PR status and active slices: [status log](STATUS.md) — read only when continuing that work. State/completion semantics and session protocol live in [project memory](../README.md); new sessions use [the template](_SESSION_TEMPLATE.md). Removed-file lookup: [archive ledger](../ARCHIVE_INDEX.md).
