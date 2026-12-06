# Plan: the Bot concept and channel-generic routing (Channel → Inbox → Bot)

State: IMPLEMENTED (A1–A5, C, D merged 2026-12-06, #168–#175; see the EPIC-009 session for deviations). Written 2026-12-04 at the owner's request ("ok viết plan đi"), revised the same day: define the Bot
concept first; each kind of bot is designed later in its own plan. Nothing here is approved until the owner approves
it.

## 1. Goal

Today every customer message of a tenant ends in the same place. The owner wants each channel to be handled by the
responder chosen for it. Before routing, Hexta needs one clear concept of who responds: the **Bot**.

## 2. Concepts (owner terminology, 2026-12-04)

- **Channel**: a connection to an external platform through the connector service. Hexta (API, AI, web) knows only
  "channel"; which platform it is is a connector detail. A platform's own "bot account" is a channel credential.
- **Inbox**: a routing rule. It holds channels (each channel is in exactly one inbox of its tenant) and names the
  bot that takes their new conversations, and the team that takes handoffs.
- **Bot**: defined in section 3.
- **Team**: a group of staff with a queue; where conversations go when no bot holds them.

Flow: Channel → Inbox → Bot → (handoff) Team.

## 3. Definition of a Bot (DECIDED, owner 2026-12-06: "ok duyệt định nghĩa bot")

A **Bot** is a responder of one tenant that Hexta can put in charge of a conversation. What makes something a bot is
the contract below, not how it produces replies.

1. **Identity**: belongs to exactly one tenant; has an id, a name, a **kind** and a status (enabled / disabled).
2. **Kind**: how the bot produces its replies. Kinds are open-ended (owner, 2026-12-04): a person, an AI agent, a
   rule script, an external system (e.g. a webhook) are all kinds. A kind is a plug-in behind this contract; the
   conversation core never branches on the kind.
3. **Holding a conversation**: a conversation turn is held by at most one bot at a time. An inbox gives new turns to
   its bot; a transfer gives the turn to another bot or to a team. Only the holder acts on the turn.
4. **What a bot receives**: events of the turns it holds (customer message, turn assigned to it, turn closed), with
   the data of that turn only. A bot never chooses a tenant, customer or turn, and never reads another tenant's data.
5. **What a bot can do**: only the agent actions every responder has, each guarded by the turn version and
   authorized by Hexta (Go):
   - `send` a reply (text, attachments) to the customer on the turn's channel;
   - `transfer` the turn to another bot or to a team, with a reason;
   - `resolve` (close) the turn.
   No kind has extra authority (EPIC-009 Q2/Q3).
6. **Review policy**: per bot. `required`: its sends become drafts that staff approve; `none`: its sends go out
   directly. Kind-specific rules may only add restrictions (for example extra conditions before an AI bot sends
   alone), never remove them.
7. **Failure**: when a bot cannot act (disabled, removed, error, no answer in time), Hexta hands the turn to the
   inbox's team. Failure always ends with staff, never with silence.
8. **Accountability**: every action is recorded with the bot that took it (audit, statistics per bot).

What stays outside the Bot concept: channels (connector), routing (inbox), knowledge and learning data (tenant).

Mapping to today's model: the stored `agents` row is the bot (`agents.type` human/bot plus `bots.brain` express the
kind; to be unified as `kind`). An inbox's `first_agent_id` may name any bot of the tenant. Code keeps the word
`agent`; the UI says "Bot".

## 4. Current state

IMPLEMENTED (EPIC-009): agents, teams, inboxes, `inbox_connections`; `ThreadRouting` resolves a thread's inbox from
its connection; agent actions `send`/`transfer`/`resolve` with `TURN_VERSION_CONFLICT`; bot token and bot actions
(P8a); the Bots & inboxes settings screen. Tenant Test on production: one inbox "Default" with both channels.

Gaps against section 3:

1. An inbox can name only a bot agent (`bot_id`), not any bot kind; the person kind is not a bot.
2. Kind is split across `agents.type` and `bots.brain`, and `brain` is never read: every bot agent runs the same
   router (script, then AI).
3. Kind-specific settings live on the tenant (`tenant_reply_settings` mode and auto-send opt-ins), so two bots cannot
   differ; proposals do not record which bot made them (no statistics per bot).
4. Failure of a bot does not always end with the team (e.g. no AI candidate) — to verify per path.
5. Platform names leak outside the connector (API `types.ChannelPlatforms`, Telegram/Facebook connect services, the
   Telegram file limit check; web connect forms, icons, i18n "Bot Telegram").

## 5. Task breakdown

### A. Bot contract (this plan)

A1. Kind: one `kind` per bot (migration: `agents.kind` from `type`/`brain`: `person`, `ai`, `script`); a registry
of kinds in Go (`types.BotKinds`) with, per kind, whether it runs in the bot worker. Unknown kind fails closed
(turn to team).
A2. Holding: `UpdateInbox` accepts `first_agent_id` of any enabled bot of the tenant (`bot_id` kept as alias one
release). A person bot holding a new turn = turn assigned to that member (STAFF_ACTIVE).
A3. Kind dispatch: the bot worker hands events to the kind's handler through one interface (`BotKind.Handle(turn
event) → actions`), executed through the existing bot actions. Today's router becomes the `ai` handler unchanged;
`script` and `person` handlers are minimal (script: script match else transfer to team; person: no worker run).
A4. Accountability: `messaging_reply_proposals.bot_agent_id` and the actor of every bot action recorded; review
policy read from the holding bot.
A5. Failure path: every handler error, timeout or "no reply" ends in transfer to the inbox's team with a reason;
tests per path.

### B. Routing per channel (web + API)

B1. Settings › Bots & inboxes: channels list with an inbox select; inbox form picks any bot (kind shown); bot list
shows kind, status, review policy.
B2. The Reply mode screen becomes a view of the default inbox's bot (kept until per-kind plans move its settings).

### C. Channel descriptors (no platform names outside the connector)

C1. Each connector plugin declares a descriptor (type key, display name, icon key, connect method oauth|credential,
credential label, rotates credential, auth-expired message, attachment limits); connector `GET /channel-types`.
C2. API and web read descriptors; one generic connect / rotate flow; attachment limits from the descriptor. Old
platform routes kept one release.

### D. Copy

D1. i18n: "Channel" for connections ("Channel @hexta", "Token kết nối"); "Bot" only for responders, with kind labels.

Order: A1 → A2 → A3 → A4/A5 → B; C and D in parallel.

### Later: one plan per kind (out of scope here)

- AI bot: auto-send opt-ins and readiness per bot — IMPLEMENTED 2026-12-06 (owner: "làm tiếp phần 2 đi", see
  "AI bot opt-ins" below); review examples remain.
- Script bot, person bot, team round-robin.
- External-system bots (webhook is the example the owner gave) and any further kinds.

### AI bot opt-ins (IMPLEMENTED 2026-12-06)

- `bots.auto_send_answers` / `auto_send_written_answers` (AI bots only, `bots_auto_answers_check`); migration
  `20261206180000_bot_auto_answers` copies the tenant opt-ins to the default AI bot and credits AI answers recorded
  without a bot to the default bot.
- Readiness is per bot: staff reviews of that bot's own AI answers (`messaging_reply_proposals.bot_agent_id`), same bar
  (`AutoAnswerMinReviewed`, accept rate). The daily automatic-answer cap stays per tenant (cost/safety ceiling).
- Gate (`autoAnswerAllowed`): still under the tenant settings row lock; reads the inbox bot's opt-ins from
  `ThreadRouting`.
- `PUT /bots/:id` takes `auto_send_answers` / `auto_send_written_answers` (omit = keep): 400 unless an AI bot enabled
  without review, 409 unless that bot is ready; disabling the bot or requiring review clears both. A new bot cannot
  opt in (never ready). Bot responses carry both flags and `ai_answers` readiness.
- The Reply mode facade reads/writes the opt-ins of the default inbox's AI bot (else the default bot);
  `tenant_reply_settings` columns remain a mirror for rollback only.
- Web: bot form shows the readiness and two opt-in checkboxes for an AI bot without review; list chip "AI tự gửi".

## 6. Risks and edge cases

- Safety invariant kept: AI-written text auto-sent only under today's opt-in and readiness rules; proposals without
  a bot are never auto-sent.
- Moving a channel or changing an inbox's bot mid-conversation: open turns are realigned (existing); a pending draft
  of the previous bot is superseded on the next customer message.
- A person bot who leaves the tenant or is disabled: new turns go to the team; turns they hold stay until reassigned.
- Tenant isolation: every new query filters `tenant_id`; inbox, bot and channel ids resolve inside the tenant.

## 7. Definition of done

- Go DB tests: two channels in two inboxes route to two different bots; person bot assignment; script bot never
  starts an AI run; unknown kind and handler failure end with the team; actions recorded with the bot.
- Connector tests for descriptors; web typecheck/lint; no platform name outside connector-provided data and icons.
- Production demo on tenant Test: each channel follows its own inbox and bot.

## Open questions (owner)

- OPEN-1: resolved 2026-12-06, section 3 approved; A1 started.
- OPEN-2: resolved 2026-12-06: a person bot is a whole team of one or more members (team bots).
