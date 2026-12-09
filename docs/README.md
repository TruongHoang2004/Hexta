# Documentation index

Engineering and product documentation for Hexta. For how to run the system, start with the [root README](../README.md).

| Document | What it covers |
| :--- | :--- |
| [`vision.md`](vision.md) | Product vision, principles, roadmap and thesis scope (Vietnamese) |
| [`local-development-guide.md`](local-development-guide.md) | Running and testing the system locally |
| [`specs/prd/README.md`](specs/prd/README.md) | Product requirements: six MVP slices with screens, flows, business rules and acceptance criteria |
| [`architecture/system-architecture.md`](architecture/system-architecture.md) | The original architecture baseline (C4 diagrams, workflows, technology choices). It is a design document and does not describe the inbox, bots, connector or AI service as built; see `agentic-memory/designs/` for the current designs |
| [`architecture/multi-tenancy-and-security.md`](architecture/multi-tenancy-and-security.md) | Tenant isolation model, roles and security design |
| [`architecture/ai-agent-engine-design.md`](architecture/ai-agent-engine-design.md) | Baseline design of the AI agent engine |
| [`architecture/data-models-and-state-machines.md`](architecture/data-models-and-state-machines.md) | Baseline data model and state machine design |
| [`architecture/ai-instructions.md`](architecture/ai-instructions.md) | How the instructions for coding agents are organized and validated |
| [`demo/rq1-ui-demo.md`](demo/rq1-ui-demo.md) | Walkthrough for the tenant isolation demo (RQ1) |
| [`testing/THESIS-TESTS.md`](testing/THESIS-TESTS.md) | How to rerun the tests behind thesis chapter 4 (K1–K4, RQ1–RQ3) and where the evidence is |
| [`testing/publishing-acceptance.md`](testing/publishing-acceptance.md) | Release checklist for publishing |
| [`meta-app-review.md`](meta-app-review.md) | Meta App Review submission kit |

Other places to look: `agentic-memory/` (designs, epics, session history, changelog), `rules/` (contributor rules), and the README of each service and package.
