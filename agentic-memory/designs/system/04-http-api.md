# HTTP API design

## Connector direction update — 2026-11-03

DECIDED: direct Facebook replaces Pancake; a separate machine-facing connector receives webhooks or fetches platform messages and normalizes them into Kafka, with abstraction before plugins. The owner REJECTED the first connector design. The [Omni Bridge-based redesign](../2026-11-03_connector-omni-bridge_design.md) is a discussion proposal, not approved implementation authority. Its base/plugin interfaces and direct Kafka ACK delivery choice require review; the rejected receipt/outbox architecture is not mandatory. Earlier Pancake diagrams are historical targets, not the selected integration. API retains business authority. No connector runtime is implemented or verified.

## Implemented contract inventory

Base is `/api/v1`. Actual routing: [router.go](../../../services/api/internal/present/http/router/router.go); DTOs: [dto directory](../../../services/api/internal/present/http/dto). Current Swagger is generated under `services/api/docs`; verify annotations against controllers before relying on it. Swagger is registered at `/api/v1/swagger/index.html`, not at host-root `/swagger/index.html`.

| Method/path after base | Input | Status / scope |
| --- | --- | --- |
| GET /ping | none | IMPLEMENTED public liveness response |
| GET /health | none | IMPLEMENTED DB/Redis health; inspect returned data.status, not only HTTP connectivity |
| POST /auth/register | email, password | IMPLEMENTED account/session tokens; password min 6 in current DTO |
| POST /auth/login | email, password | IMPLEMENTED account/session tokens |
| POST /auth/refresh | HttpOnly refresh cookie; no JSON body | IMPLEMENTED token refresh |
| POST /auth/logout | optional session_id | IMPLEMENTED authenticated session logout; ownership checks apply |
| GET /auth/google/login | none | IMPLEMENTED OAuth redirect/state; local profile has no OAuth credentials |
| GET /auth/google/callback | provider code/state | IMPLEMENTED account linking; not configured in local smoke |
| GET /tenants | none | Current memberships only; account signup creates none |
| GET /tenants/{tenantID} | tenant ID | Current member query |
| PUT /tenants/{tenantID} | optional name | Owner update; supplied plan/status changes rejected |
| GET /tenants/{tenantID}/users | tenant ID | Current member list |
| GET/POST /tenant-requests | none / name, slug | Own applications / pending application |
| GET /platform/access | none | Caller operator flag; no privilege grant |
| GET /platform/tenant-requests | none | Explicit platform operator only |
| POST /platform/tenant-requests/{id}/review | decision, reason | Operator approval/rejection; approval atomically provisions owner |
| GET/POST /tenants/{tenantID}/invitations | none / email | Owner list/create; returns private token once, manual_link_not_emailed |
| POST /tenants/{tenantID}/invitations/{id}/revoke | none | Owner, same tenant, pending invitation |
| POST /invitations/preview | token | Signed-in matching recipient, no membership effect |
| POST /invitations/accept | token | Active tenant, current token/expiry/recipient; atomic member activation |
| POST /invitations/decline | token | Matching recipient declines |
| GET/POST /tenants/{tenantID}/customers | pagination / SalesCustomerRequest | Current member list/create |
| PUT/DELETE /tenants/{tenantID}/customers/{id} | fields / ID | Update/archive with retained references |
| GET/POST /tenants/{tenantID}/products | pagination / SalesProductRequest | Current member list/create |
| PUT/DELETE /tenants/{tenantID}/products/{id} | fields / ID | Primary variant edit / archive |
| GET/POST /tenants/{tenantID}/orders | pagination / SalesDraftRequest | Current member list/incomplete draft |
| GET/PUT /tenants/{tenantID}/orders/{id} | ID / draft + version | Tenant-qualified read / actor/version guarded edit |
| POST /tenants/{tenantID}/orders/{id}/confirm | version | Assigned-sale guarded confirmation; no stock/payment effects |
| GET /swagger/*any | none | IMPLEMENTED public reference under base |

Tenant identity comes from the path. A conflicting X-Tenant-ID is rejected on sales routes; current membership and references are checked transactionally. Direct POST /tenants, old /invites, global sales/status/payment and legacy Gemini HTTP routes are removed. Internal legacy services remain. SDK clients now use requestTenant/createEmailInvitation and nested sales paths. See generated Swagger and [onboarding design](../2026-10-19_tenant-onboarding_design.md).

## Existing DTO details and compatibility gaps

- Register/login: email required/valid, password required min 6; response data carries access_token, session_id, user_id. Refresh returns access_token only and reads the HttpOnly refresh cookie, without a JSON credential body. All browser auth paths set/reissue the refresh cookie with SameSite=Lax and Secure in production. This locally implemented contract supersedes the prior JSON token-pair contract; API and SDK must be released together.
- Application: name/slug required; service normalizes and validates slug. Review is approve/reject, with rejection reason. Invitation accepts email only and fixes role to member. Tenant owner update permits name; commercial plan/access changes are rejected.
- Sales draft requests allow empty items and absent customer/employee/price; supplied lines require a valid active tenant product and positive quantity. Missing unit_price sets price_provided=false while explicit zero sets true. Updates replace editable fields and require the current version. Draft assignment to another member or clearing an assignment requires owner; members may self-assign an unassigned draft. Another sale's draft is read-only to non-owners.
- Confirmation requires the assigned actor, customer name/contact, at least one item with explicit nonnegative prices, and an address only for delivery. Both edits and confirmation lock the current draft and increment version; stale/non-draft commands return 409. Confirmed records are read-only in the current UI.
- Sales responses expose version, requires_delivery, delivery_address and line price_provided. Empty order items remain an array. Lists wrap items,total,page,size (maximum 100); the API's decimal serialization can return numeric values, so the web client normalizes editable prices to strings. Old order DTO/service types remain internal legacy code, not the public HTTP command contract.
- Unregistered legacy AI request history entries are role/content. SSE events are token, draft_proposed, tool_call, error, done. Draft includes customer/contact/address/items/price/payment_method/expiry. This is not the future reply-proposal schema.
- Standard Go success wrapper is `response.Response[T]` with `data` and `meta`. Pagination DTOs differ by existing endpoint; keep compatibility until a migration plan standardizes them. Use typed shared errors from `packages/shared/pkg/errors`; do not invent one universal legacy error JSON shape.

## Target HTTP contract conventions

All routes below are TARGET, absent from the baseline router unless separately listed as implemented. Go owns authentication, tenant authorization and validation. Adopt transport DTOs and Swagger per AGENTS.md. Request IDs/correlation IDs are observability identifiers, not authorization.

Mutations that create work accept `Idempotency-Key`; persist `(tenant,actor/operation,key,request_hash,result_ref)` transactionally. Exact repeat returns the original semantic result; same key/different payload => 409. Mutable resources accept `expected_version`; stale state => 409 with current authorized metadata. Identity comes from auth, never request actor IDs. A resource belonging to another tenant is not disclosed.

Error meanings: malformed input 400, unauthenticated 401, authenticated but disallowed action 403, absent/inaccessible resource 404, version/idempotency/assignment conflict 409, typed field validation 422 where the new contract adopts it, quota 429, accepted async work 202, temporary dependency outage 503. Existing legacy handlers may differ; do not silently rewrite them. No new handler should leak raw SQL/provider/credential details.

Cursor pagination for conversations/messages/scripts must have a stable order and maximum page size. SSE is tenant-authorized, sends entity IDs/revisions for refetch, supports reconnect or snapshot fallback and must not expose connector secrets/raw model traces. New browser notification SSE is distinct from legacy token SSE.

## Target route catalog

| Method and route | Request | Result / guard |
|---|---|---|
| POST /integrations/pancake/{connector}/webhooks | provider payload | 200 after durable receipt; tenant resolved from connector |
| POST /simulation/{connector}/events | normalized fixture | development/demo credentials, simulated connector only |
| GET /tenants/{tenant}/conversations | cursor, assignee/unassigned/needs_human filters | paginated thread/current-turn summaries |
| GET /tenants/{tenant}/conversations/{id}/messages | cursor, turn | message and delivery states, no provider secrets |
| GET /tenants/{tenant}/conversations/stream | none | IMPLEMENTED SSE: `message` (whole stored message, API message shape), `delivery` (message id + new state), `changed` (list refresh trigger), `resync`, `ready`, `reconnect`; PostgreSQL stays authoritative and clients dedupe by message id; max 5 streams per user and tenant; closes after about 10 minutes |
| POST /tenants/{tenant}/turns/{id}/claim | expected_version | updated turn or 409; atomic self-claim |
| POST /tenants/{tenant}/turns/{id}/assign | assignee_id, expected_version | owner permission; current membership required |
| POST /tenants/{tenant}/turns/{id}/return-to-system | expected_version | assigned sale; does not replay old sends |
| POST /tenants/{tenant}/turns/{id}/resolve | expected_version | assigned sale, clears escalation and resets timer |
| POST /tenants/{tenant}/turns/{id}/proposals | context_revision | 202 routing job; assigned sale for manual regeneration |
| PATCH /tenants/{tenant}/proposals/{id} | body, media_ids, expected_version, reviewed_context_revision | save edits; preserve stale indication until reviewed |
| POST /tenants/{tenant}/turns/{id}/send | proposal_id or manual body/media, expected_version, context_revision | 202 outbound intent; assigned sale and current context |
| GET /tenants/{tenant}/outbound-intents/{id} | none | accepted/failed/unknown; no delivered/read inference |
| POST /tenants/{tenant}/outbound-intents/{id}/reconcile | expected_version | 202 read-only provider check; not resend |
| GET /tenants/{tenant}/events | last event ID | SSE updates or authorized snapshot refetch |
| GET /tenants/{tenant}/scripts | cursor, archive state | active/draft metadata |
| POST /tenants/{tenant}/scripts | name, applicability, template, variables, media | script.create, inactive version |
| POST /tenants/{tenant}/scripts/{id}/versions | content + expected_version | script.edit, immutable draft |
| POST /tenants/{tenant}/scripts/{id}/activate | version_id, expected_version | script.activate, same script+tenant |
| POST /tenants/{tenant}/scripts/{id}/deactivate | expected_version | script.activate; preserve version history |
| POST /tenants/{tenant}/scripts/{id}/archive | expected_version | script.archive; no physical delete |
| PATCH /tenants/{tenant}/reply-settings | mode, expected_version | owner only; invalidate obsolete automatic jobs |
| PUT /tenants/{tenant}/members/{user}/permissions | exact permission set + expected_version | business owner only; target must be a current tenant member; audit grants and revocations |
| POST /tenants/{tenant}/workflow-definitions/{id}/versions | ordered steps | owner; new immutable version for new work |
| POST /tenants/{tenant}/work-items/{id}/handoff | next recipient, expected_version | actor/recipient checks; direct or awaiting acceptance |
| POST /tenants/{tenant}/work-items/{id}/accept | expected_version | nominated recipient only |
| POST /tenants/{tenant}/work-items/{id}/assign | user_id, expected_version | owner; does not change workflow version |
| POST /tenants/{tenant}/orders, GET /tenants/{tenant}/orders, GET /tenants/{tenant}/orders/{id} | draft creation permits partial fields; paginated reads | review compatibility with existing stricter create DTO; never implicitly auto-confirm |
| PATCH /tenants/{tenant}/orders/{id} | partial draft fields, expected_version | permit incomplete business information while validating supplied values/types/tenant references |
| POST /tenants/{tenant}/orders/{id}/confirm | expected_version | assigned sale only; customer name + contact, at least one product with positive quantity and explicit nonnegative unit price, assigned sale, and address if delivery is required; scope audit stock coupling first |
| POST /tenants/{tenant}/orders/{id}/exception-cases | kind, reason, line quantities | operational case, not refund |
| POST /exception-cases/{id}/receive | line quantities/condition/version | employee assigned to the case updates progress; guard duplicate receipt and original line quantity |
| POST /exception-cases/{id}/resolve | result, expected_version | business owner confirms final cancellation/return outcome; progress update permission does not grant finalization |

## Command examples (TARGET)

Claim: `POST /api/v1/tenants/{tenant}/turns/{turn}/claim`, authenticated sale, `Idempotency-Key`, body `{"expected_version":12}`. Only one simultaneous claimant succeeds; return the incremented version, assignee and sales control. No owner manual close endpoint is required by the approved inactivity policy.

Send: `POST /api/v1/tenants/{tenant}/turns/{turn}/send`, body `{"proposal_id":"...","expected_version":13,"context_revision":8}`. Return 202 with intent ID/state. Assigned sale and current reviewed context are required. The dispatcher repeats the gate at initiation. If prior dispatch outcome is unknown, a reconcile action does not enqueue a new send.

Reply settings: `PATCH .../reply-settings`, body `{"mode":"suggest","expected_version":2}`; owner-only. `suggest` means proposals enabled; `auto_send` means proposal review disabled but all automatic-send gates still apply.

Permissions: `PUT .../members/{user}/permissions`, exact set drawn from script.create/edit/activate/archive plus expected_version. Only owner grants/revokes; target user must be a current member. Omitted grants under replace-set semantics are revoked, so UI must present the entire set explicitly.

Proposal edit: `PATCH .../proposals/{id}`, body with body/media_ids, expected_version and reviewed_context_revision. Compare draft_version independently of context revision; retain human edits when new customer input makes the basis stale. Regeneration creates/replaces only unedited eligible candidate state by an explicit policy.

Order PATCH allows partial draft updates; confirm is separate. Confirm must enforce the approved product rules even if the old CreateOrderRequest currently accepts auto_confirm. Exception receive is assigned-handler progress; exception resolve is owner finalization. Neither executes a financial refund.

## Webhook and simulator requirements

Real webhook provider payload/ack/authentication are OPEN pending entitlement and documented Pancake capability checks. Tenant comes from configured connector. Limit payload size, preserve source timestamps, record dedup identity/revision and commit receipt/outbox before acknowledgement. Unsupported/ambiguous payloads are quarantined without fabricating identities.

Simulator endpoints must require development credentials and an explicit simulated connector. Simulator data can exercise the full target event pipeline but cannot reach a real sender. A simulated send result must remain visibly marked, never presented as delivered to a customer.

Customer/product CRUD, metrics/dashboard definitions, media upload and richer workflow endpoints need their own compatible DTO specification. They are not registered public CRUD APIs simply because corresponding DB tables exist.

## Browser sales access (implemented local slice, 2026-10-19)

CORS permits the configured frontend origin and, outside production, localhost/127.0.0.1:3000; allowed request headers include Authorization and X-Tenant-ID. It does not use wildcard credentialed access. Email invitations require an active owner and explicit recipient acceptance. The first-demo flow is documented in the local runbook; messaging target routes below remain unimplemented. The sales slice is local/unmerged, not a production release.

## D4 workflow/work APIs — implemented locally 2026-10-20

Authenticated /api/v1/tenants/{tenantID} now adds GET/POST workflow-definitions; POST workflow-definitions/{id}/versions; GET/POST work-items; GET work-items/{id}; POST work-items/{id}/handoff, /accept, /assign and /complete. DTO validation, standard envelopes and generated Swagger cover ten routes. Current membership/active tenant required; owner publishes/creates/assigns, current responsible actor progresses, nominated recipient accepts. All transition commands use expected_version; publication uses expected_version, and creation uses an Idempotency-Key UUID with durable payload checking. Work detail includes pinned steps and latest 100 events. Same-origin policy additionally permits Idempotency-Key. This is local implementation, not merged delivery; see [design](../2026-10-20_order-workflows_design.md) and [session](../../epics/EPIC-007-orders-workflows/sessions/2026-10-20_order-workflows.md). Earlier workflow route rows were targets at their snapshot.

## Rule-compliance follow-up — 2026-10-20, local/unmerged

Auth cookie mutations reject untrusted browser origins; credentialed CORS uses explicit frontend origins. Session logout clears the server refresh cookie with matching attributes. SDK access-token storage cannot read or remove that cookie; local clearTokens is not server revocation. Missing/invalid distinct JWT signing keys fail before the API starts. Existing token-family replay semantics remain session-bound: reissued refresh JWTs do not individually revoke prior JWTs.

Auth/health Swagger now declares response.Response[T], including health dependency details and 503. Canonical Swagger basePath is / because paths already include /api/v1; host is inferred from the serving endpoint. Generated-contract tests compare health/auth paths to registered routes. [Implementation session](../../epics/EPIC-001-system-design/sessions/2026-10-20_rule-compliance-fixes.md) owns verification evidence. No new routes or migrations.

## Simulator inbox HTTP slice — local 2026-11-02

IMPLEMENTED locally/unmerged under `/api/v1/tenants/{tenantID}`: GET `/conversations` and `/conversations/{id}/messages`; POST `/simulator/messages`, `/turns/{id}/claim`, `/turns/{id}/assign`, `/turns/{id}/send-simulation`. All require current active tenant membership. Pagination is UUID cursor/limit (default 20, maximum 100), with all/unassigned/mine/needs_human conversation filters. Claim/assign compare expected_version; simulated reply additionally compares context_revision and requires current assignee/sales control. Owner administration does not bypass send authority. Simulator inputs and replies use durable body request_key/hash and return 200 saved simulated messages, not 202 real outbound intents. Target `/send`, SSE, proposal, script and resolution routes remain unimplemented. The local Desk extension below implements handoff and explicit bot return. [Design](../2026-11-02_messaging-inbox_design.md) specifies DTOs and error mappings; generated Swagger is authoritative for implemented transport shape. No application deployment/merge is claimed.

## Shopping consultant integration — local 2026-11-03

IMPLEMENTED locally: authenticated `POST /api/v1/ai/converse`, with tenant scope
from `X-Tenant-ID` (or existing `tenant_id` query fallback). Request retains
`prompt`, optional `conversation_id`, and at most 40 user/assistant history turns;
prompt/history content is limited to 4,000 characters and body to 256 KiB.
Native SSE emits named `message`, `products`, optional `draft_order`,
`quick_replies`, then `done`; each data frame is a JSON SSEEvent with matching
`type`. Failures before the first frame use the standard HTTP error envelope;
stream failures use `error`. The Python endpoint returns one JSON result, so
these are result events, not provider token deltas.

Go accepts either a base `AI_CONSULT_URL` or a complete URL ending in
`/internal/v1/consult`; it appends the endpoint only when absent and preserves
proxy path prefixes. Calls use server-only `AI_INTERNAL_TOKEN`; configure e.g. `AI_CONSULT_URL=http://localhost:58000` and
provide the token privately. Existing AI timeout defaults to 60 seconds for this
client and is capped at 120 seconds. Redirects and automatic retries are disabled;
response bodies are bounded to 1 MiB. Missing optional configuration disables
consultation, not unrelated API endpoints. Configure Python first, then deploy
Go and web; the previously dormant converse route had no production consumer.
No protobuf or database migration is needed. Rollback removes consultant access
without undoing orders created through existing sales APIs.

Go checks active tenant membership before and after the AI call and supplies a
bounded snapshot of the first 100 active catalog products (priced variants only).
Only catalog-resolved candidates survive; ambiguous multi-variant product IDs
require an explicit `variant_id`. Drafts carry actual `product_id` plus additive
`variant_id`, quantities 1–100, and recalculated decimal prices/totals. Product
display names include the current catalog variant label; additive `variant`
metadata also preserves that label in candidates and draft items. Duplicate
recommendations are removed by verified variant ID. AI-provided
prices/IDs cannot authorize an order. Optional HTTPS recommendation image URLs
are display metadata; absent images use a placeholder. Customer context currently
contains this product snapshot only, with no private customer records.

Web routes `/tenants/{tenantId}/storefront` and `/checkout` are member-only under
the existing workspace gate. Checkout refreshes catalog prices, requires a
customer with contact details, assigns the current actor, saves through the
existing sales API, displays server totals, then explicitly confirms with the
returned version. An uncertain create failure blocks immediate retry and links
to Orders; the sales create API still has no durable idempotency contract.
Checkout accepts canonical variant IDs, legacy variant-as-product IDs and a
product-only ID when exactly one variant exists. Missing/empty variant values
never choose among multiple variants; explicit invalid/cross-product variants
are rejected. Candidate checkout state is tab-local, untrusted session storage. No public
customer identity, payment gateway, stock reservation or direct Python business
write is added. The legacy cached draft handler remains unregistered.

OPEN: the checked-in Python source has no `/internal/v1/consult`; its deployment
must provide the owner-specified contract (including product IDs/variant metadata)
for live use. HTTP fixtures verify the integration boundary, not a live Python
provider or browser checkout. [Primary session](../../epics/EPIC-002-ai-runtime/sessions/2026-11-03_shopping-consultant.md).

2026-12-20 (PR #226, merged into `main` as `2a7d5e53`): the web routes
`/tenants/{tenantId}/storefront` and `/checkout` and the consultant widget are deleted
from `apps/web`, so no web screen calls `POST /api/v1/ai/converse`. The API
described above is unchanged. [Session](../../epics/EPIC-004-messaging/sessions/2026-12-20_compact-workspace-shell.md).

## Chatbot / Desk control extension — local 2026-11-10

IMPLEMENTED locally/unmerged, same tenant route and active-membership gate:

| Endpoint | Request | Authority and effect |
| --- | --- | --- |
| POST `/turns/{id}/handoff` | `expected_version`, `reason` | Active member for bot conversation; current assignee or owner for assigned work. Enter WAITING_STAFF, clear assignment, block bot advice. Already waiting conflicts. |
| POST `/turns/{id}/return-to-bot` | `expected_version` | Current assignee or owner; owner may return queued work. Enter BOT_ACTIVE, clear assignment/escalation. No message replay or model invocation. |

Reasons are the bounded codes `customer_requested_staff`, `insufficient_information`, `ai_error`, `business_review`, `staff_handoff`; free text is rejected. Both commands return the standard 200 envelope with MessagingTurn; stale/closed/duplicate-state mutations conflict (409). Malformed input is 400; missing/currently unauthorized actor is 401/403; tenant-qualified missing resource is 404. Version conflicts make uncertain retry safe without duplicate transitions; these commands do not promise idempotent result replay.

The additive `handling_state` response projects durable fields: system + no assignee + no escalation => BOT_ACTIVE; sales + no assignee => WAITING_STAFF; sales + assignee + no escalation => STAFF_ACTIVE; other combinations => UNKNOWN. Existing control/assignee/lifecycle/revision fields remain available. Simulator conversations start WAITING_STAFF because its AI is disconnected. Claim/assignment clears escalation for assigned work; unassignment enters the queue. `needs_human` filtering includes legacy sales-controlled unassigned rows even when their old flag is false.

Audit commits actor, time, reason, before/after handling state and previous/new assignee with generation/version changes in one transaction. Deploy API before the new web UI so commands and handling_state exist; the UI treats an absent state as unavailable. No physical schema change, application migration or new dependency. No existing automated intents exist to cancel; late-AI acceptance/final dispatch fencing, Page/Desk-specific entitlement and bot enablement settings remain separate work.


## Real consultant endpoint — local 2026-11-11

Authenticated POST `/internal/v1/consult` is served by the LangGraph shopping
consultant from main (#63); the branch-local single-inference module was dropped
at the 2026-11-13 merge by owner decision. Product data comes from the supplied
authorized catalog and is rechecked by Go after inference. Selecting a real
provider without its key fails startup, and the graph model adapter no longer
substitutes the fake model for a real provider; offline use must select fake. The optional real-inference Compose overlay and `scripts/ai-live.sh`
connect Go and Python with a shared private internal token. No public API contract
or schema migration changed. Desk automation, channel sends and durable consulting
jobs remain separate work.

## Unified channel connections — 2026-11-22 (owner decision, IMPLEMENTED in branch `feat/unified-connections`)

Each Facebook Page or Telegram bot is one connection with a type (`platform`); a tenant may hold any number of each. Listing and management use one resource; only creation differs per type:

| Method/path | Who | Purpose |
| --- | --- | --- |
| `GET /api/v1/tenants/{tenantID}/connections?platform=` | active member | Every non-disconnected connection (optional type filter), with `status` and `actions` (owner actions allowed in that state) |
| `PATCH /api/v1/tenants/{tenantID}/connections/{id}` | owner | `pause`, `resume`, `disconnect` for every type; `rotate_token` (+`bot_token`) only for types that rotate credentials (Telegram), else 400 |
| `POST …/channels/facebook/oauth/start`, `GET /api/v1/channels/facebook/oauth/callback`, `POST …/channels/facebook/connections` | owner | Facebook OAuth + Page selection (unchanged) |
| `POST …/channels/telegram/connections` | owner | Telegram Bot Token connect (unchanged) |

The per-platform `GET/PATCH …/channels/{facebook,telegram}/connections` routes were removed (pre-production; the web app was the only consumer). Type-specific copy and capabilities live in `types.ChannelPlatforms` (thread name, auth-expired message, credential rotation); `types.ChannelConnectionActions` derives the allowed actions. Adding a type means one registry entry, its connect flow and a connector plugin.

## Agent actions — 2026-12-03 (agent conversation migration P5, IMPLEMENTED in branch `claude/p5-agent-actions-4a14ee`)

One action contract for human agents on the messaging-command process, under `/api/v1/tenants/{tenantID}/turns/{id}/actions/`
([plan P5](../../plans/2026-12-03_agent-based-conversation-migration_plan.md), [design §5](../2026-12-03_agent-based-conversation_design.md)):

| Endpoint | Request | Authority and effect |
| --- | --- | --- |
| POST `send` | `expected_turn_version`, `client_message_id`, `text` and/or `attachments` | Caller's active human agent holds the turn under staff control (legacy assignee and stored `assignee_agent_id` both match). Same outbound pipeline and request hash as `/messages`; a known `client_message_id` replays before the version check. |
| POST `transfer` | `expected_turn_version`, exactly one of `to_agent_id` / `to_team_id` (+ `reason`, team only, default `staff_handoff`) | Own agent: claim (owner takes over a held turn). Other human agent: owner or current assignee. Inbox bot agent: assignee or owner, from staff control, bot on. Default team: assignee or owner when held, any member otherwise. Fences bot work (`control_generation`). |
| POST `resolve` | `expected_turn_version` | Assignee under staff control clears needs-human. |

A version that is not current returns 409 with code `TURN_VERSION_CONFLICT` and `data` = the current `MessagingTurn`
(shared `ErrorResponse.data`, additive); a closed turn and other business conflicts stay plain 409 `CONFLICT`. The
caller's member must have an active human agent (403 otherwise). There is no note concept yet, so `/note` is not
implemented. `MessagingTurn` gains read-only `assignee_agent_id` and `team_id`.

The legacy `/claim`, `/assign`, `/handoff`, `/return-to-bot`, `/resolve` and `/messages` routes are thin wrappers over
the same transitions (`authorizeTurnAction` / `applyTurnAction`): they keep their `expected_version` (and
`context_revision` for `/messages`), owner/membership checks, lock order, audit names and legacy conflict errors.
Close, outcome, simulator and proposal routes are unchanged. The web desk uses the action endpoints (rollback: build
with `NEXT_PUBLIC_CONVERSATION_ACTIONS=legacy`, or revert the web change).

## Message numbers and session ranges — 2026-12-20 (EPIC-013 R1, IMPLEMENTED in PR, not merged)

Additive response fields, no route change. `MessagingMessage` (conversation messages, send and draft-approve responses,
the stream's `message` event) gains `thread_seq`: the message's dense number in its conversation. `GET
/conversations/{id}` and `/conversations/{id}/messages` return history newest first by `thread_seq`; the cursor is
still the last message's ID and the next page holds the messages numbered below it (a cursor that names no message of
the thread returns an empty page). `MessagingSession` gains `first_seq` and `last_seq` (null while open);
`message_count` is the range length and `first_message_id` the message numbered `first_seq`; `opened_at` is the
session's stored open time (before R1: its earliest message time, which is the same instant for sessions opened by a
message). Design: [thread, agent and session redesign §4.4](../2026-12-20_thread-agent-session_design.md).

## Agents and connection routing — 2026-12-20 (EPIC-013 R3, IMPLEMENTED in PR, not merged)

Owner writes, every member reads. `GET /agents` items gain `name`, `team_id`, `session_inactivity_minutes`,
`is_default`, `connection_ids` (type `team` added). `POST /agents` (`kind` ai or team, `name`, `team_id`, `enabled`,
`review_required`, `session_inactivity_minutes`, `is_default`; kind ai creates the AI bot with its agent),
`PUT /agents/:id` (same without kind; the current default cannot be set false), `PUT /connections/:id/agent`
(`agent_id`: a bot or team agent of the tenant). Removed: `/inboxes`, `/inboxes/:id`,
`/inboxes/:id/connections/:connectionID`, `/settings/reply-mode`, `POST /bots`; `GET /bots` lists AI bots only and
`PUT /bots/:id` keeps the AI answer opt-ins. `GET /conversations/:id/messages` gains `agent` (id, type, team_id,
is_default, bot_agent_id, review_required): the conversation's agent. A team transfer (`to_team_id`) must name that
agent's team.

## Team members by user ID — 2026-12-20 (EPIC-013 R2, IMPLEMENTED in PR, not merged)

`GET /teams` items and the `POST /teams`, `PUT /teams/{id}` responses gain `member_ids` (the members' user IDs,
ordered) beside `agent_ids` (their human agent IDs, kept until R7). The request takes `member_ids` or the older
`agent_ids` (at least one list, 1–500 entries); when both are given they must name the same people (400 otherwise).
A member must be a current member of the tenant with an active human agent. Owner only, as before.

## Drafts — 2026-12-03 (agent conversation migration P6a, IMPLEMENTED, merged in #148)

A bot candidate waiting for review is a draft: a `messaging_messages` row with `status = draft` and `draft_state`
`pending → approved | rejected` ([plan P6](../../plans/2026-12-03_agent-based-conversation-migration_plan.md)). The
reply router still records its job and decision in `messaging_reply_proposals`; a pending proposal owns exactly one
draft (`draft_message_id`) and the draft state mirrors the proposal status in the same write. Staleness is still the
proposal's control generation. Drafts are never conversation history: thread messages, session counts, AI history
and the latest customer message exclude them. Outbound messages record `author_agent_id` (bot agent or the member's
human agent).

| Endpoint | Request | Authority and effect |
| --- | --- | --- |
| POST `/drafts/{draftID}/approve` | `expected_turn_version`, `client_message_id`, optional edited `text` | Caller's active human agent. Staff-handled turn: the assignee (stored agent assignee must match). Bot-handled turn: the approver claims it with the send (fences bot work). The reply is sent as a new message; the draft becomes approved and its proposal `sent`. A known `client_message_id` replays before the version check (also across the legacy proposal send). Stale or decided drafts and an inactive channel are plain 409. |
| POST `/drafts/{draftID}/reject` | `expected_turn_version` | Assignee, owner, or any member while unassigned; stale drafts can be rejected. Returns the turn. |
| POST `/turns/{id}/actions/ask-bot` | `expected_turn_version` | Regenerate: any member on a bot-handled turn, the assignee on a staff-handled one, bot on. Returns the routing job; the new draft supersedes (rejects) the live one. |

`TURN_VERSION_CONFLICT` works as for the agent actions. The proposal DTO gains `draft_message_id`. The legacy proposal
`send`, `discard` and `regenerate-proposal` routes wrap the same transitions with their old checks. Drafts emit no
`hexta.agent.events.v1` event yet (no `draft.*` event types in the contract).

## Bots and inbox settings — 2026-12-03 (agent conversation migration P7b, IMPLEMENTED in branch `claude/p7b-multi-bot`)

Owner decisions Q4/Q5/Q7: many bots per tenant, each inbox names the bot that replies on its channels (none: straight
to the fallback team), and the turn inactivity window is per inbox. Owner-only writes under the reply settings row lock;
reads for any active member.

| Endpoint | Request | Effect |
| --- | --- | --- |
| GET `/bots` | — | Bots (default first, at most 50) with `agent_id`, `enabled`, `review_required` (the bot agent's state) and `inbox_ids` it serves. |
| POST `/bots` | `name`, `brain` (`ai`/`script`), `enabled`, `review_required` | New bot + bot agent; replies nowhere until an inbox names it. 409 at 50 bots. |
| PUT `/bots/{id}` | `name`, `enabled`, `review_required` | Applies to every inbox the bot serves. |
| POST `/inboxes` | `name`, `bot_id` (empty: none), `fallback_team_id`, `turn_inactivity_minutes` (60–10080, default 1440) | New inbox without connections. |
| PUT `/inboxes/{id}` | same as POST | Replaces the P4 body (`bot_enabled`/`review_required` moved to the bot; no consumer used the P4 body). Any inbox. |
| PUT `/inboxes/{id}/connections/{connectionID}` | — | Moves a connected channel into the inbox; 404 when not in an inbox of the tenant. |

`Inbox` gains `turn_inactivity_minutes`. The reply-mode facade remains the default inbox: a bot or inbox change that
alters what the default inbox does bumps the settings version, updates the mirror and clears `auto_send_answers`
outside auto_send; reply mode `off` takes whichever bot off the default inbox. Bot-handled open turns of a changed inbox
(or moved connection) get their dual-written `assignee_agent_id`/`inbox_id` realigned with `conversation.transferred`
events; control and turn version are unchanged.

## Bot agent actions — 2026-12-03 (agent conversation migration P8a, IMPLEMENTED in branch `claude/p8a-bot-actions`)

Served by messaging-command only (not forwarded by the API gateway), under `/api/v1/bot/tenants/{tenantID}/turns/{id}/actions/`,
authenticated with a bot token: HS256, audience `hexta-bot-actions`, claims `tid` (tenant) and `aid` (bot agent),
lifetime ≤ 5 min, signed with `messaging.bot_token_secret` (`MESSAGING_BOT_TOKEN_SECRET`, ≥ 32 bytes, never a user JWT
key; empty → 503). A token for another tenant is 403; user sessions never pass.

| Endpoint | Body | Rule |
| --- | --- | --- |
| POST `send` | `expected_turn_version`, `request_id` (idempotency, becomes the proposal ID), `route` (`script`/`answer`/`clarify`/`handoff`), `source`, `script_version_id`, `ai_run_id`, `text`, `reason`, `handoff_reason`, `cited_source_ids`, `requires_review`, router metadata | The bot must hold the turn (BOT_ACTIVE, stored assignee = its agent, still the inbox's active bot). Go applies the router decision (`decideJob`): handoff → WAITING_STAFF; script → the active version's answer (bot text ignored; inactive → handoff); answers always reviewed unless the AI answer policy passes; review policy → draft. Response: `proposal_id`, `status`, `draft_message_id`, `sent_message_id`, `reason`, `turn`. |
| POST `transfer` | `expected_turn_version`, `reason` (AI handoff reasons) | Bot handoff to the team queue (fences bot work, cancels undispatched bot sends). |

Stale versions are 409 `TURN_VERSION_CONFLICT` (the bot drops its result).

## Threads, agents and sessions — 2026-12-21 (EPIC-013 R4, IMPLEMENTED in PR, not merged)

Design section 6.1 plus the engineer decisions of the
[R4 session record](../../epics/EPIC-013-thread-agent-session/sessions/2026-12-20_r4-target-model.md). Tenant routes
under `/api/v1/tenants/:tenantId`; every conversation write is served by messaging-command.

- Conversation items (`GET /conversations`, `…/messages`, action responses): `thread` gains `agent_id`, `state`
  (`idle|bot|waiting|member`), `version`, `waiting_since`, `waiting_reason`, `last_seq`; `turn` (the latest session) may
  be null and has `handler_kind`, `handler_member_id`, `handoff_reason`, `opened_at`, `first_seq`, `last_seq`. Removed:
  `control`, `handling_state`, `assignee_id`, `needs_human`, `control_generation`, `last_handler_id` and the message
  `turn_id`.
- Filters `all|mine|waiting|bot|review` plus `agent_id`; `GET /conversations/summary` returns `waiting_staff_count`
  and `review_pending_count`.
- Thread actions `POST /conversations/:id/actions/claim`, `/assign` (owner, `member_id`), `/return-to-bot` (owner for a
  waiting thread, else the handling member), each with `expected_thread_version`; a stale version is 409
  `THREAD_VERSION_CONFLICT` with the current conversation as data.
- Session actions keep `expected_turn_version`: `POST /turns/:id/actions/transfer` takes `{to: team|bot, reason?}`
  (`to_agent_id`, `to_team_id` removed) and returns the conversation; `/send`, `/close`, `PUT /turns/:id/outcome`,
  `/ask-bot` are authorized by the session's handler; `/resolve` is removed. `POST /drafts/:id/approve` returns
  `{message, conversation}` (after a takeover `conversation.turn` is the approver's new session).
- Agents: `kind` `bot|team` (no `type`, `member_id`); teams take and return `member_ids` only; bots have no `brain`,
  `kind` or `team_id`.
