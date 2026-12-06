---
epic: EPIC-001
session: 2026-12-06_rq1-demo-seed
status: in-progress
completed: false
date: 2026-12-06
---

# RQ1 demo seed: three simulated businesses

## Scope

RQ1 (multi-tenant isolation and transactional integrity) of the [thesis evidence suite plan](../../../plans/2026-12-06_thesis-evidence-suite_plan.md) is shown through the app UI. This session adds a URL-only seeder so the walkthrough has realistic tenants. Related domain: [EPIC-007 orders and workflows](../../EPIC-007-orders-workflows/README.md).

## Starting evidence

Worktree `Hexta-seed`, branch `claude/demo-seed` from `origin/main` at 12e3aa0. Contracts read from `services/api/internal/present/http/router/router.go`, the sales, onboarding, workflow, script and knowledge DTOs, `SalesService.Confirm` and `WorkflowService.Create`.

## Outcome and decisions

- IMPLEMENTED `test/cmd/seed/main.go` (standard library only): businesses `garden` (plant nursery), `phone` (phones and accessories), `badminton`. No public product data for the reference nursery was found, so every catalog, name, phone number and address is invented and tenant names carry "(mô phỏng)".
- Per business: owner registers and requests a tenant (environment must auto-approve); staff are invited by email, register and accept with the returned token; customers (one without contact details); five products: priced, unpriced (`price` omitted) and a free gift (`price` "0"); two knowledge documents; one script created and activated with `version_id` and `expected_version`; a workflow with one `acceptance` and one `direct` step.
- Orders are drafted by the first staff member with `employee_id` set to themselves, because `Confirm` allows only the assigned sale. Order 1 (priced line plus explicit 0-price gift) is confirmed and the owner creates a work item on it; order 2 is a ready draft; order 3 has no customer and an unpriced line, so confirmation is refused.
- Every write sends a fresh UUID `Idempotency-Key`. User-Agent defaults to `curl/8.7.1` because Cloudflare returns error 1010 for some client signatures. The per-run password goes only to the `-out` file (0600).
- No channel connection, reply-mode change or member removal (no endpoint exists).

## Verification and evidence

- `go vet ./cmd/seed` and `go build ./cmd/seed` in `test/`: PASS.
- Production run (owner approved), `-api https://app.hexta.org`, run id `1206-1053`: PASS. Tenants `e14dac3f-085b-4994-a3c8-c775445309ec` (garden), `03296c35-39ea-456b-9269-abe1c6d8fe01` (phone), `fdedae99-e005-42b2-841a-a1893489ee9b` (badminton); 8 accounts. Sign-ins are in a local file outside the repository, not recorded here.
- API spot check after the run, per tenant: owner and staff log in; order 1 `confirmed` v2 with 2 lines and a work item list returning 200; orders 2 and 3 `draft` v1; confirming order 3 as the assigned sale returns 400 `customer_id: select a customer before confirmation`; the owner reading another tenant's products or confirmed order returns 403 `workspace membership required`.
- UI walkthrough: NOT_RUN.

## Remaining work and handoff

- Check each tenant in the UI.
- Record the UI walkthrough in [docs/demo/rq1-ui-demo.md](../../../../docs/demo/rq1-ui-demo.md).

## Follow-up (2026-12-06)

- Seeder delivered in PR #188, merged into main as 3af1aa8 (CI green).
- Wrote [docs/demo/rq1-ui-demo.md](../../../../docs/demo/rq1-ui-demo.md): eight scenarios (cross-tenant URL, logout revocation, invitation revoke, concurrent confirm 409, incomplete draft blocked, return cap, workflow handoff and version isolation, concurrent claim on a channel tenant). Expected errors were taken from `SalesService.Confirm`, `WorkflowService.Command`, `AuthService.ValidateAccessToken`, the invitation accept path and the order-case return check; the UI steps themselves are NOT_RUN.
