# Hexta Architecture & Documentation Index

Welcome to the engineering and architectural documentation repository for **Hexta** — the AI-native, unified business operating platform for SMEs.

---

## Document Navigation Matrix

| Category | Document | Description |
| :--- | :--- | :--- |
| **Vision & Principles** | [`docs/vision.md`](file:///Users/truonghoang/Documents/dev/personal/Hexta/docs/vision.md) | Original Product Vision, Core Philosophies, 3-Year Roadmap, Thesis Scope. |
| **System Architecture** | [`docs/architecture/system-architecture.md`](file:///Users/truonghoang/Documents/dev/personal/Hexta/docs/architecture/system-architecture.md) | C4 Model (Context, Container, Component), Sequence flows, Tech stack rationale. |
| **Multi-Tenancy & Security** | [`docs/architecture/multi-tenancy-and-security.md`](file:///Users/truonghoang/Documents/dev/personal/Hexta/docs/architecture/multi-tenancy-and-security.md) | Pooled isolation model, PostgreSQL RLS, RBAC matrix, AI prompt injection guardrails, audit schema. |
| **AI Agent Engine** | [`docs/architecture/ai-agent-engine-design.md`](file:///Users/truonghoang/Documents/dev/personal/Hexta/docs/architecture/ai-agent-engine-design.md) | Tool manifest, schema-governed function calling, Human-in-the-Loop draft cards, NLQ streaming. |
| **Data Models & FSM** | [`docs/architecture/data-models-and-state-machines.md`](file:///Users/truonghoang/Documents/dev/personal/Hexta/docs/architecture/data-models-and-state-machines.md) | Relational ERD, GORM models, Order FSM, and 2-phase stock reservation concurrency controls. |
| **Functional Specs (PRD)**| [`docs/specs/prd/README.md`](specs/prd/README.md) | PRD index and six MVP slices: requirements, screens, user flows, business rules and acceptance criteria. |
| **Thesis Demo** | [`docs/demo/rq1-ui-demo.md`](demo/rq1-ui-demo.md) | RQ1 UI walkthrough: tenant isolation, session/invitation revocation, concurrent confirm, workflow version isolation. |
| **Developer Guide** | [`docs/local-development-guide.md`](file:///Users/truonghoang/Documents/dev/personal/Hexta/docs/local-development-guide.md) | Local environment bootstrap, Docker Compose services, Atlas migrations. |
