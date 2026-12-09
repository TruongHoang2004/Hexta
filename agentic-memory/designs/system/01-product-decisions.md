# Product decisions and domain vocabulary

## Connector direction update — 2026-11-03

DECIDED: direct Facebook replaces Pancake; a separate machine-facing connector receives webhooks or fetches platform messages and normalizes them into Kafka, with abstraction before plugins. The owner REJECTED the first connector design. The [Omni Bridge-based redesign](../2026-11-03_connector-omni-bridge_design.md) is a discussion proposal, not approved implementation authority. Its base/plugin interfaces and direct Kafka ACK delivery choice require review; the rejected receipt/outbox architecture is not mandatory. Earlier Pancake diagrams are historical targets, not the selected integration. API retains business authority. No connector runtime is implemented or verified.

Status: DECIDED unless marked TARGET/OPEN. These requirements are durable session context, not evidence that the application already implements them.

## Purpose and scope

The immediate goal is a demo/MVP for experimentation. The demo will eventually run on a VPS; VPS capacity and domain have not been selected. Build and verify locally first. The owner supplies API keys later. No real provider key, live Pancake entitlement or customer sending is required to exercise the local fake flow.

Hexta must fit businesses with different operating steps. Packing/shipping are optional workflow capabilities, not universal requirements. Keep messaging independent of orders; closing a consultation never automatically creates, confirms, cancels or fulfills an order. An eventual Pancake replacement is a later direction, not the current MVP scope.

## Terminology

| Term | Meaning |
| --- | --- |
| Tenant / business | Isolated business workspace, identified server-side through authorized membership/connector mapping |
| Owner | Business owner; only actor allowed to grant/revoke employee permissions and change reply settings |
| Sale | Employee handling customers; coarse existing role names do not yet implement all sales permissions |
| Connector | Tenant/page binding to Pancake or a clearly separated simulator |
| Thread | Stable provider conversation identity |
| Consultation turn | One Hexta handling period inside a thread; a later message after closure begins a new turn |
| Control | System or sale owns the right to drive replies; distinct from assignment |
| Needs human | Escalation flag that blocks automation and ordinary expiry |
| Script | Managed response template with immutable versions and one eligible active version |
| Proposal | Generated/edited reply candidate; not a sent message and not a legacy order draft |
| AI run | Durable execution record in Python; successful execution is not authorization to send |
| Outbound intent / attempt | Authorized sending request versus one external transport attempt |
| Work item | A business process instance that may reference an order, with optional configurable steps |

## Conversation policy

- Every sale in a tenant can see that tenant's conversations. Only the assigned sale can manually send; self-claim an unassigned open turn atomically.
- The owner can reassign a turn to a current tenant member. Assignment/control changes invalidate obsolete permissions and pending automatic work.
- When a sale takes a turn, the system must stop automatic sending. This includes queued AI results, not just future incoming messages. Already-dispatched external requests may be impossible to retract; reconcile their outcomes.
- Returning to system handling is explicit. Do not silently resume automation on resolution, timeout, reconnect or generation completion. The 2026-11-09 Desk flow supersedes the former retain-assignee proposal: explicit return clears the staff assignment; a later takeover claims it again.
- A business owner controls the proposal setting. Proposal enabled => generate for sale review; proposal disabled => eligible automatic reply. Name the internal modes `suggest` and `auto_send`; explain the toggle in UI to avoid reversal.
- Not every message should invoke a generative model. Route among approved script, AI generation, clarification and human handoff. The owner asked for a model-based evaluation before deciding whether a script suffices; the current exact matcher is only a deterministic fake.
- Human handoff must stop automation. Unassigned items remain in the assignment queue; do not randomly choose a sale. Customer-facing fallback responses follow business configuration and channel authorization.

## Turn expiry

Use a single 24-hour inactivity period for MVP; do not require the business owner to close turns manually. Customer messages and confirmed successful sale/system messages reset activity from the relevant source event time. Drafts, failed sends, duplicates and unknown outcomes do not.

`needs_human=true` prevents automatic expiry. The assigned sale marks the issue resolved; resolution restarts the timer but does not return control to the system. At eligible expiry close the turn, cancel unstarted sends and retain history. A later genuinely new customer message opens a new unassigned turn using current business reply configuration. Delayed/replayed historical events must not manufacture a new turn or extend inactivity to processing time.

## Scripts and delegated permissions

Only the business owner grants/revokes permissions. Four independent grants:

| Permission | Enables | Does not imply |
| --- | --- | --- |
| `script.create` | Create an inactive script/draft | Edit other scripts, activate, archive, grant rights |
| `script.edit` | Create/edit draft content; active edits produce a new version | Activate or archive |
| `script.activate` | Activate a selected version / deactivate current version | Edit, archive or grant rights |
| `script.archive` | Archive script while retaining history | Physical deletion, edit or grant rights |

New scripts start inactive. Existing active content remains immutable; publishing switches an active-version pointer. Historical proposals retain their source versions. Coarse owner/admin/member roles in the current code do not prove these grants exist.

## Orders and flexible workflows

Orders have a separate UI/module. A draft may be incomplete. Explicit confirmation requires customer name and contact, at least one product, positive quantities, an explicitly supplied nonnegative unit price, assigned sale, and an address when delivery is selected. Do not treat missing price as free. These are approved requirements, not a description of today's CreateOrder DTO.

The assigned sale confirms an order. Assigned operational handlers update cancellation/return cases; the owner finalizes them. Preserve original order and case history. No payment collection or refund execution was approved. Existing payment flags, inventory reservation and `auto_confirm` code are legacy capabilities requiring scope audit before reuse.

Workflow definitions should be versioned; optional steps such as packing/delivery are chosen by each business. Instances retain the selected version. Returning unassigned work sends it to the assignment queue. Fine-grained exception transitions and templates beyond these decisions remain TARGET/OPEN.

## AI and infrastructure decisions

- Separate Python service for LangChain/LangGraph; simple graph for MVP, no multi-agent swarm or mandatory vector store.
- Go <-> Python internal gRPC selected; browser uses Go HTTP/SSE.
- Support OpenAI, Anthropic and Gemini via server-side API keys; one selected provider/model per run, no automatic cross-provider failover. The owner will supply keys. No per-tenant key-entry UI is required for MVP.
- Self-host flow observability; Langfuse is the proposed implementation. Self-hosting the application/traces does not mean running local model inference or needing a GPU.
- Kafka requested for high-volume events; detailed topics/reliability are TARGET in the Kafka module. Business states and drafts still belong in PostgreSQL.

## Still open

Provider/model choices, cost/concurrency budgets, deployment secret provisioning, real Pancake webhook/send capabilities, media processing/storage details, VPS/domain sizing, retention/backup policy, production broker topology and measurable SLOs. Ten-tree dataset task HEX-42 was still missing in the earlier planning context; verify Notion status before scheduling around it.

## Tenant commercial boundary and onboarding — owner correction 2026-10-19

DECIDED: tenant is the paying business customer and top-level customer-product boundary; orders, chat, products, customers, members and settings belong within it. Customers apply to register a tenant; Hexta reviews and approves before owner access is granted. Tenant owners invite employees by email; recipients sign in and accept before active membership. Account registration alone grants no tenant access. The initial owner's membership is provisioned by approval as the onboarding bootstrap interpretation. No unrestricted create-and-open workflow is approved by this correction.

TARGET route/data/authority changes and remaining OPEN delivery/billing details are recorded in [the tenant-first framework plan](../../ARCHIVE_INDEX.md#pruned-2026-10-19-tenant-first-framework-plan). Payment integration, pricing, email delivery/verification, operator bootstrap and suspension policy are not implemented or silently decided by this clarification.

IMPLEMENTED locally/unmerged: approval-first onboarding, route-qualified tenant resources, operator CLI authority and email-addressed manual invitations with explicit acceptance. Seven-day expiry is an implementation default. Email provider/mailbox verification, billing automation and broader suspension policy remain OPEN. Existing tenants are preserved. See [implementation design](../2026-10-19_tenant-onboarding_design.md).

## Chatbot and Desk — owner-approved flow 2026-11-09

DECIDED: BOT_ACTIVE routes eligible work to the bot; WAITING_STAFF queues work durably with bot advice blocked; STAFF_ACTIVE belongs to the assigned staff member. Handling is separate from open/closed lifecycle and staff presence. Offline staff or closing Desk never returns control to the bot. Human request, missing facts, AI failure or business review can trigger a reasoned handoff; a missing summary cannot block it. Claim is atomic; explicit authorized return never replays old messages. Control generations fence stale AI/output; pending-versus-dispatched sends remain distinct.

The 2026-11-10 implementation is the bounded simulator/control slice. Real routing, AI acceptance/dispatch, notifications, granular Desk/Page entitlements and live connector acceptance remain TARGET.

## Reply mode decisions — owner 2026-11-26

Owner decisions for MVP 5 bot replies (PRD `docs/specs/prd/mvp-5-bot-replies.md`, FR-5.1–FR-5.3). They supersede the earlier interim rule "bot configured = a saved reply-mode row, no on/off switch".

- **D1 — DECIDED: reply mode `off` is the default.** Modes are `off` | `suggest` | `auto_send`; every tenant starts at `off`, including tenants without a settings row (tenants that already saved a mode keep it). Only the owner changes it, with the existing optimistic version. With `off`, new turns start WAITING_STAFF with needs_human raised exactly as before the bot (no routing job, no AI call); with `suggest`/`auto_send` new turns start BOT_ACTIVE. Return-to-bot is refused (409) while the mode is `off`, and so is a staff regenerate request. Switching to `off` does not move existing BOT_ACTIVE turns: their pending proposals stay for staff to send or discard; a still-queued routing job is dropped when applied (mode rechecked under the thread lock) and its turn handed to staff; the next customer message on a BOT_ACTIVE turn hands it to WAITING_STAFF with needs_human reason `bot_off`.
- **D2 — DECIDED, SUPERSEDED 2026-12-06 (see "Auto-send gates removed"): auto_send eligibility.** In `auto_send` only script answers (a trigger match, or an AI-selected script whose version is still active) and AI clarifying questions are sent automatically. AI-written free-text answers always become a pending proposal for staff review, in every mode.
- **D3 — DECIDED: suggest-mode safety.** A BOT_ACTIVE turn whose live bot proposal is pending counts in the waiting-for-staff count, appears under the Desk `waiting` ("Chờ nhân viên") filter, and is not eligible for the 24-hour expiry while that proposal is pending. Once the proposal is sent, discarded or superseded (or control changes), normal rules resume.

IMPLEMENTED (unmerged, branch `integrate/mvp5-6`): migration `20261126800000_reply_mode_off_and_review_pending` (`off` mode, `bot_off` reason, `messaging_turns.review_pending` with a CHECK that it is only set on open BOT_ACTIVE turns, projected to `messaging_conversation_views.review_pending` through `messaging.conversation.changed`). See the EPIC-004 reply-mode session.

## Auto-send gates removed — owner 2026-12-06

DECIDED: the owner removed the auto-send gates. This supersedes D2, the 2026-11-30 section and the 2026-12-04 and 2026-12-06 per-bot opt-ins below. In `auto_send` mode the bot sends every real candidate itself: scripts, clarifying questions and AI-written answers.

- **Still held:** handoffs and simulated (shadow) candidates. The bot sends only on a `BOT_ACTIVE` turn, under the inbox's `auto_send` routing rule, with the control fence and an active script version.
- **Content holds kept (later owner decisions, not readiness gates):** a candidate whose text shows an internal identifier (B2, reason `internal_id_in_text`) and a reply a playbook rule marks `require_review` (reason `playbook_review` on an AI candidate; a script with `requires_review`) wait for staff.
- **Removed:** the per-answer gates (citation, Jev routing, confidence and probability bars), the readiness bar for the opt-ins and for creating or editing a bot's opt-ins, the playbook test gate on enabling the opt-ins, the daily cap, and the opt-in cards in the reply-mode screen and the bot form.
- **Kept for compatibility:** the `auto_send_answers` and `auto_send_written_answers` fields, the readiness stats, the playbook publish test gate and `PlaybookTestsGate` stay in the API and database. The opt-ins no longer affect routing; remove them in a later contract change.
- **Risk accepted:** an AI-written answer that staff never reviewed can reach the customer. Chapter 3 and 4 of the thesis (RQ3) must describe this decision.

## Automatic AI answers — owner 2026-11-30 (SUPERSEDED by 2026-12-06 above)

DECIDED: the owner chose "opt-in + gates + review data" to replace D2 for tenants that opt in. D2 stays the default: without the opt-in, AI-written answers wait for staff in every mode.

- **Opt-in.** The tenant owner turns on `auto_send_answers`. This works only in `auto_send` mode and only while staff review of AI answers meets the readiness bar. Any other mode clears the opt-in.
- **Readiness bar.** Over the last 30 days, staff must have reviewed (sent or discarded) at least 30 AI answers and sent at least 85% of them unedited. Edits are recorded per proposal (`messaging_reply_proposals.edited`). The router rechecks the bar before every automatic AI answer.
- **Per-answer gate (Go).** All of these must hold:
  - the run is real (not simulated);
  - the reason is `knowledge_answer`;
  - at least one valid citation;
  - Jev did the routing itself (no fallback router);
  - Jev route probability ≥ 0.8;
  - answer confidence ≥ 0.85;
  - fewer than 100 AI answers auto-sent by the tenant in the last 24 hours (a soft cap).
- **Per-answer gate (Python), owner 2026-12-03 ("Làm theo mẫu").** Model-written text never auto-sends. Three adversarial reviews showed that the earlier lexical attribution check could not verify free text: prices in words, teencode negations ("hong còn"), invented promotions and policies all passed it.

  `knowledge_answer` now goes only to a fixed price template that the AI service fills from one product's own data: "Dạ {title} giá {price} ạ." The owner later decided, the same day, that the template never claims availability: synced stock may not match a shop's real inventory, so any stock question goes to staff, and the count is never shown.

  Owner, same day: "yêu cầu khách phải gõ tên đầy đủ sản phẩm thì hơi tai hại… tôi cần bạn phải tự hiểu được khách đang nhắc đến gì". Lexical matching of the question was therefore replaced by model understanding with an independent second opinion. The template is used only when all of these hold:
  - the answer model's reply passed grounding, and it sets `price_question_product_id` to a product it cites. The model does this only when the customer's latest message, read with the conversation, asks only that product's price and it is sure which product is meant; short names, missing accents and earlier messages count;
  - Jev, independently, answers the `price_only` question for that product (redacted message, recent messages, and the product's title and variant name) with probability ≥ `AI_JEV_PRICE_MIN_PROBABILITY` (default 0.85). A Jev error, a missing answer or no Jev router means no template;
  - the product's data can back the template: a single variant whose name Go sends as the `variant` attribute (kept in the reply, so packs are never read as unit prices; default names such as "Tiêu chuẩn" are left out), a whole positive VND price, and no price, promotion, gift or availability wording in the title or variant name.

  The reply always names the product, so a wrong identification is visible to the customer and never comes with an invented price.

  Every other grounded reply, including documents, comparisons and policies, gets `knowledge_answer_review` with the model's own text and stays a staff proposal. Superseded: the 2026-11-30 lexical attribution check (`attributed()`), removed.

  Residual risks:
  - both models can agree on the wrong product, for example a short name that matches a model the shop does not carry. The reply then states that product's true price under its own name;
  - a price synced before the moment of sending can be out of date.

PROPOSAL (to tune from live data): every threshold above (constants `types.AutoAnswer*`, Python `AI_ANSWER_MIN_CONFIDENCE`, `AI_JEV_PRICE_MIN_PROBABILITY`). How well the two models identify the asked product is only measurable live: record a sample before relying on it.

OPEN (owner): what measures the quality of answers that were auto-sent. Readiness counts only staff-reviewed answers, so after opt-in the bar is fed by held answers. It can lapse when too few are reviewed in 30 days, and auto-sending then pauses: fail-safe, but it can switch on and off. Options: route a sample of eligible answers to staff review, or measure the eligible population. Discards made before the edit flag existed count as rejections, so the accept rate reads low for up to 30 days after deploy.

## Conversation sessions — owner 2026-11-26

DECIDED (owner-approved scope):

- **Session = turn.** A customer can have many chat sessions in one conversation; a session is the existing consultation turn (`messaging_turns`), not a parallel concept. It closes after the fixed 24-hour inactivity window (not configurable) and a genuinely new customer message opens a new unassigned turn under the current reply mode. This amends "Turn expiry": manual close is now allowed in addition to expiry.
- **Manual close.** The assigned sale under staff control, or the owner, can close the current open session before 24 hours. An outcome is required and a short note (at most 1000 characters) is optional; the request carries `expected_version`. Closing follows the expiry semantics: version and control generation bump (proposals become stale, queued router jobs are dropped), unstarted sends are cancelled, history is kept, `needs_human` and `review_pending` are cleared (the audit `messaging.turn_closed_manually` records whether the session was flagged). Other members, closed sessions, stale versions and unassigned bot-handled sessions (unless owner) are refused.
- **Session list.** The Desk shows a conversation's sessions newest first with time range, close cause (`expired` | `closed_manually`), handler, outcome, note, message count and linked orders; selecting one jumps the thread to its first message. Closed sessions are read-only apart from their outcome.
- **Per-session data.** Outcome and note per session; expired sessions start without an outcome, which the owner or the session's last handler may record afterwards (no time window). Orders created from Desk during a session are linked to it through a nullable `orders.messaging_turn_id` set only at draft creation; order business rules are unchanged.

PROPOSAL (owner to confirm): the outcome set `order_placed`, `consulted`, `price_inquiry`, `complaint`, `no_response`, `other`. Implementation choices also awaiting confirmation: a draft can link only to an open session; a customer message whose source time falls between the last activity and a manual close opens a new session (it is not folded into the closed one); "last handler" is the last staff assignee and survives return to the bot.

IMPLEMENTED (unmerged): migrations `20261126900000`–`20261126900200`, `GET /conversations/{id}/sessions`, `POST /turns/{id}/close`, `POST /turns/{id}/outcome`. See the EPIC-004 conversation-sessions session.

## Media service — owner 2026-12-01

DECIDED:
- **Separate service.** Customer media (images, videos, files, avatars) lives in a separate `media` service with an
  internal gRPC API and its own database, stored in a private Cloudflare R2 bucket.
- **Processing.** Images get thumbnails and an EXIF-free re-encode. Videos get a poster frame only; they are not
  transcoded.
- **Limits.** Images up to 10 MB, videos up to 100 MB, other files up to 100 MB.
- **Automatic deletion** after a retention period.

PROPOSAL:
- 180-day retention.
- Image originals are not kept.
- Daily avatar refresh.

Design: [media service](../2026-12-01_media-service_design.md).
