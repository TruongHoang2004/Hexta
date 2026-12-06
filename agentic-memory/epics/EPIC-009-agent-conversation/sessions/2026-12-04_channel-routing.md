---
session: 2026-12-04_channel-routing
epic: EPIC-009
status: merged
---

# Channel-generic routing (Channel → Inbox → Bot)

- Owner request 2026-12-04: route each channel separately; Hexta knows only "Channel" (platforms are a connector
  detail); Bot = Hexta responder (AI or agent).
- Plan (PROPOSAL, awaiting approval): [channel routing](../../../plans/2026-12-04_channel-routing_plan.md).
- DECIDED 2026-12-04: bot kinds are open-ended (person, AI, script, external e.g. webhook); define the Bot concept
  first, design each kind in its own plan later.
- DECIDED 2026-12-06: Bot definition (plan section 3) approved; start A1.
- A1 (bot kind): `agents.kind` (person | ai | script, backfilled from type/brain, `agents_kind_type_check`),
  `types.BotKinds` registry, routing reads the kind and fails closed to the team for a kind the worker does not run;
  `kind` on the agent and bot HTTP DTOs and the web `Bot` type. No behavior change for existing bots (script bots
  still run the shared router until A3).
- Verification: go build/vet, unit tests (`TestBotKinds`), web tsc + lint passed locally; DB test
  `TestMultipleBotsAnswerPerInbox` extended (kinds stored, routing carries the kind) runs in CI.
- A1 merged (#168).
- A2 (inbox names any bot kind): `first_agent_id` on inbox create/update (any agent of a known kind; a person must be
  active; `bot_id` kept as alias, not both). A person first agent assigns new turns to that member (STAFF_ACTIVE, as a
  claim); an inactive person fails closed to the team queue. Web: the inbox form lists bots and active members.
  Native `<select>` moved to `Picker` in #175.
- A2 merged (#169), released with A1 in #170 (deploy not verified: the `eztech` ssh alias is gone, owner to confirm
  the production host).
- A3 (kind dispatch): the bot worker re-reads the inbox routing at each step (a decision whose bot no longer holds the
  inbox is stale) and decides by kind: `ai` as before; `script` answers only with a matching script, otherwise hands
  off (`insufficient_information`, reason `bot_no_script`) without an AI run. Bot form explains both kinds.
- A4 (accountability): `messaging_reply_proposals.bot_agent_id` (FK to agents, backfilled from bot runtime decisions),
  set by the bot send action; the audit already named the bot agent.
- A5 (failure ends with staff): reviewed every bot worker path (AI unavailable/timeout/failed/basis mismatch, send
  retries exhausted, bot off, unknown kind → all hand off). Gap fixed: a refused bot send now also hands the turn to
  staff (`ai_error`) when the bot still holds it.
- A3 merged (#172); A4/A5 merged (#173).
- B1/B2: already covered by the existing Settings › Bots & inboxes screen (per-channel "move to inbox" control) and the
  Reply mode facade over the default inbox; no change needed.
- C/D merged (#174): the API registry `types.ChannelPlatforms` holds every per-type rule (display name, icon, connect
  method, credential label, connector app, messages, attachment limits); core code reads it instead of platform names;
  `GET /api/v1/channel-types`; the web add-channel dialog lists types from it and picks the flow by connect method.
  Copy says "channel" for connections and "Bot" for responders. DEVIATION: the plan wanted the connector to own the
  descriptors; the API registry mirrors the connector plugins instead (follow-up). Web labels and icons still come
  from `modules/settings/utils.ts` (the web's own registry); connect flows stay one per connect method.
- Picker refactor merged (#175).
- Released with the next `release/production` PR (see below).
- DECIDED 2026-12-06 (owner, OPEN-2): "bot mặc định là cả 1 đội, trong đội có thể có nhiều hoặc 1 thành viên" — a person
  bot is a whole team. Implemented as bot brain/kind `team` (`bots.team_id`): each new conversation of its inboxes is
  assigned to the team's active member with the fewest open conversations (CHOSEN default, owner may change it); a team
  without an active member leaves the conversation in the queue. Owner creates and edits teams (`POST/PUT /teams`,
  1–500 active members; the default team follows the members and is read-only). The inbox picker no longer offers
  single members (an inbox already naming one keeps it).
- Follow-ups: connector-owned descriptors; per-kind
  plans (AI bot opt-ins and readiness per bot, person/team round-robin, external-system bots).

## 2026-12-06 — Per-bot AI answer opt-ins

- Owner: "làm tiếp phần 2 đi, tôi cần xong phần này trước". Implemented on `claude/per-bot-ai` (plan section "AI bot
  opt-ins"). Decisions taken by the agent (owner may change): readiness per bot, daily cap per tenant, a new bot can
  never opt in at creation, the Reply mode facade targets the default inbox's AI bot.
- Verification: `go vet`, `go test ./internal/...` (unit) PASS locally; DB tests (`TestAIAnswerOptInsArePerBot` and
  existing auto-answer tests) run in CI (no local PostgreSQL); web eslint PASS.
