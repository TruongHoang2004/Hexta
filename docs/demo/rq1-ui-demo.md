# RQ1 UI demo: tenant isolation and transactional integrity

Walkthrough for the thesis defense. Each scenario names the action, the expected result and the invariant it shows. It runs on the businesses created by [`test/cmd/seed`](../../test/cmd/seed/main.go); every catalog, name and address there is simulated.

## Setup

1. Seed (or reuse) the three businesses. The production run of 2026-12-06 used run id `1206-1053`:

   ```bash
   cd test
   go run ./cmd/seed -api https://app.hexta.org -out ../../seed-accounts.json
   ```

   The `-out` file holds the shared password and every tenant, account and order id. Keep it outside the repository.

2. Accounts per business (`<key>` is `garden`, `phone` or `badminton`, `<run>` the run id):

   | Role | Email |
   | :--- | :--- |
   | Owner | `owner.<key>.<run>@example.test` |
   | Assigned sale | `staff1.<key>.<run>@example.test` |
   | Second staff (garden, phone only) | `staff2.<key>.<run>@example.test` |

3. Seeded orders per business, in the `-out` file order: **O1** confirmed with a work item, **O2** ready draft, **O3** incomplete draft (no customer, unpriced line). Products include a priced item, a free gift (price 0) and an unpriced item.

4. Use two browser profiles (or one normal and one private window) so two people can be signed in at once.

Scenarios 4 and 6 change seeded data. Run them last, or reseed one business with `-only <key>` before a rehearsal.

## Scenarios

### 1. Cross-tenant URL is refused

- Sign in as the garden owner and open `/tenants/<garden tenant>/orders`.
- Replace the tenant id in the URL with the phone tenant id: `/tenants/<phone tenant>/orders`, then `/tenants/<phone tenant>/products`.
- **Expected:** the garden data loads; the phone URLs show no phone data. The API answers `403 FORBIDDEN` with `workspace membership required` for both the product list and the order.
- **Invariant:** every tenant resource checks the caller's current membership of the tenant in the URL; knowing an id grants nothing.

### 2. Logout revokes the session

- Sign in as `staff1.garden` in both windows (two separate sessions).
- In window A, sign out. In window B, keep working.
- Optional, to show the server side: copy window A's access token from the browser's network tab before signing out, then call `GET /api/v1/tenants/<garden tenant>/orders` with it.
- **Expected:** window B keeps working; window A's old access token is rejected with `401` `Session is expired or revoked` even though the JWT itself has not expired.
- **Invariant:** each request checks the session row in PostgreSQL, so revocation takes effect immediately and only for that session. There is no member-removal endpoint, so revocation is shown with logout and invitation revoke.

### 3. A revoked invitation cannot be accepted

- As the garden owner, open **Settings → Members** (`/tenants/<garden tenant>/settings/members`) and invite a new address, e.g. `staff3.garden.<run>@example.test`. Copy the invitation link (the environment does not send email).
- Revoke that invitation.
- In the second window, register that address and open the copied link (`/invitations#<token>`).
- **Expected:** the page reports the invitation is no longer valid; accepting it returns `409` (`expired, revoked or already processed`). The user does not become a member, and the garden tenant does not appear in their workspace list.
- **Invariant:** acceptance rechecks the invitation's current state in the same transaction that creates the membership.

### 4. Concurrent confirmation: exactly one wins

- Sign in as `staff1.garden` in both windows and open order **O2** in each.
- Press confirm in window A, then in window B without reloading.
- **Expected:** A succeeds and O2 becomes `confirmed` (version 2). B gets `409` `changed or already confirmed; reload before confirming`. O2 is confirmed once and its audit log has one `order.confirmed` entry.
- **Invariant:** optimistic concurrency on the order version; a stale write never overwrites a newer state.
- Also shown here: signed in as the owner (not the assigned sale), confirm is refused with `403` `only the assigned sale can confirm this order`.

### 5. An incomplete draft cannot be confirmed

- As `staff1.garden`, open order **O3** and press confirm.
- **Expected:** `400` `customer_id: select a customer before confirmation`. Select a customer that has a phone number and confirm again: `400` `items.unit_price: review each line and explicitly enter a nonnegative price`, because the bonsai line has no price.
- Enter a price for the line, save, confirm: the order is confirmed.
- **Invariant:** confirmation validates customer contact, line prices and delivery address on the server; a price of 0 is valid only when entered explicitly (O1's free gift line), a missing price never is.

### 6. Return quantity is capped

- As `staff1.garden`, open the confirmed order **O1** (2 × cây giống bưởi Diễn plus a free gift) and open a return case.
- Enter a return quantity of 3 for the seedling line.
- **Expected:** `400` `return quantity cannot exceed the original quantity (2)`. A quantity of 1 or 2 is accepted.
- **Invariant:** after-sale cases are bounded by the confirmed order's lines.

### 7. Workflow handoff and version isolation

The garden workflow is "Chuẩn bị và giao cây": step 1 hand-off mode `acceptance`, step 2 `direct`. O1's work item is assigned to `staff1.garden`.

- As `staff1.garden`, open **Work** (`/tenants/<garden tenant>/work`) and hand the item off to `staff2.garden`.
- **Expected:** the item is `waiting`; it stays on step 1 until the recipient accepts. Only `staff2.garden` can accept (`403` `only the nominated recipient can accept a pending handoff` for anyone else). After acceptance it moves to step 2 with `staff2.garden` responsible.
- As the owner, open **Workflows** and publish a new version of the workflow with different steps.
- **Expected:** O1's work item still shows the two steps of the version it was created with; only work created afterwards uses the new version. `staff2.garden` completes it on step 2.
- **Invariant:** a work item pins its workflow version; publishing never rewrites work in progress. Stale commands on the item return `409` `changed or completed; reload before retrying`.

### 8. Concurrent claim of a conversation (needs a connected channel)

The seeded businesses have no channel. Use a tenant with a connected Page or bot (for example a test tenant on the provider mock):

- Two staff open the same handed-off conversation in the inbox and press claim at the same time.
- **Expected:** one claim succeeds; the other gets `409` and the conversation shows a single owner.
- **Invariant:** turn commands carry the expected version, like orders and work items.

## Evidence

The API-level checks of scenarios 1 and 5 and the seeded state were recorded on 2026-12-06 in the [seed session](../../agentic-memory/epics/EPIC-001-system-design/sessions/2026-12-06_rq1-demo-seed.md). The UI walkthrough itself has not been recorded yet.
