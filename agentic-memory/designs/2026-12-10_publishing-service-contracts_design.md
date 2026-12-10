# Publishing service contracts (phase 3 of the DDD separation plan)

- **Status**: `DECIDED` — approved by the owner on 2026-12-10 ("Approve the proposal"); engineer's answers to the open questions of [the plan](../plans/2026-12-09_ddd-service-db-separation_plan.md). IMPLEMENTED so far: the channel event schema and its producer with backfill (section 2). The rest is TARGET.
- **Epic**: [EPIC-011](../epics/EPIC-011-ddd-separation/README.md)

## 1. Authentication and membership (PROPOSED)

- Identity: `publishing-http` validates the same access JWT as the API (shared signing key and claims) statelessly. It never calls core for authentication.
- Authorization: tenant membership and the owner flag come from a core-platform internal read endpoint, `GET /internal/v1/tenants/{tenant}/members/{user}`, called with the existing internal service token and cached per `(tenant, user)` for at most 30 s. A cache miss while core is down fails closed for writes and serves stale-but-recent entries (max 5 min) for reads, so publishing's own dispatch keeps working without core (plan gate 3). Group roles (`manager/approver/editor`) stay inside the publishing database.
- The worker needs no user authorization: it dispatches rows already approved and scheduled.

## 2. Events

- `hexta.channels.events.v1`, event type `channel.changed`, enveloped, one full snapshot per change keyed `tenant:channel`, strictly increasing per-channel `Version` (IMPLEMENTED in `packages/shared/events/channels`, registered in the catalog, topic provisioned in the demo compose). The publishing service upserts `publishing_channel_refs` only when `Version` is newer, so replays and reordering are harmless.
- **Producer IMPLEMENTED** (2026-12-10): the channel repository writes `channel.changed` to `core_outbox` in the same transaction as every registry change (connect, reconnect/rename, status change incl. disconnect, granted scopes), `Version` is the channel's `updated_at` in microseconds, and `cmd/channel-events-backfill` queues one snapshot per channel. DEPLOYMENT PRECONDITION: the topic must exist in every environment first (Hexta-infra), otherwise the relay parks the events as failed. Originally specified: the API channel registry must write `channel.changed` rows to `core_outbox` at connect, rename, rescope and disconnect, with `Version` from a per-channel counter, plus a backfill job that emits one event per existing channel. The topic must exist in every environment before the producer ships (the relay does not auto-create topics and would park events as failed).
- `hexta.tenant.events.v1` (member added/removed, workspace status) is only needed to invalidate the membership cache earlier than its TTL. PROPOSED: do not build it in phase 3; the 30 s TTL is the invalidation. Revisit if a revocation latency requirement appears.

## 3. Cutover (PROPOSED runbook, per plan section 6)

1. Expand: apply `migrations/publishing` to an empty `hexta_publishing` (IMPLEMENTED, phase 3.1).
2. Ship the channel producer and its backfill; verify `publishing_channel_refs` row count equals `channels` per tenant.
3. Maintenance window: stop `publishing-worker` and publishing HTTP routes, copy the ten tables and `publishing_outbox` (`pg_dump --data-only`, as `scripts/ai-db-split.sh` does for AI, with row-count verification), start `services/publishing`, switch the gateway route.
4. Contract after a 7-day soak and a verified backup: drop the tables from `hexta` by an Atlas migration.
Rollback before step 4: point the gateway back; rows written meanwhile must be copied back, so keep the window short and verify before reopening writes.

## 4. Remaining implementation

IMPLEMENTED 2026-12-10: the code moved to the `services/publishing` module (own image, `publishing-http` and `publishing-worker`). Originally planned: move code to `services/publishing` (about 22 source files, 4 k lines; today it depends on shared `core/types`, `repository` helpers, `dto`, `response` and middleware that must be shared or copied), add the membership client and cache, the channel consumer, Dockerfile, CI matrix, compose services and the Traefik route for `/api/v1/tenants/:id/publishing/*`.
