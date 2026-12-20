# Thread, agent and session redesign (conversation entities)

Status: DECIDED, partly implemented (2026-12-20). Owner decisions D1–D14 (section 2) are DECIDED (owner, 2026-12-20,
design session on the whiteboard https://claude.ai/artifact/JSofkR57NNxP8Dm78ap4Sz, private). The engineer proposals
E1–E12 (section 10), which fill the gaps those decisions leave, are DECIDED too: the owner approved them as written
on 2026-12-20. The model, data model and contracts below are TARGET until the phase that implements them; the open
questions of section 11 stay OPEN. Plan phases R1–R3 implemented parts of it (2026-12-20); the rest ships as one refactor, R4. Phased plan:
[thread, agent and session migration](../plans/2026-12-20_thread-agent-session-migration_plan.md). Epic:
[EPIC-013](../epics/EPIC-013-thread-agent-session/README.md).

Replaces, once implemented: inbox routing and decisions Q4, Q5 and Q7 of the
[agent-based conversation design](2026-12-03_agent-based-conversation_design.md), and the person, script and team bot
kinds of the [channel routing plan](../plans/2026-12-04_channel-routing_plan.md). It keeps that design's core rule:
Go (Conversation) authorizes every action and owns sending; a bot acts through the same action contract as a person.

## 1. Design summary

### Problem (code at `main` 0072defe)

- A connection reaches its bot through three hops: connection → `inbox_connections` → `inboxes.first_agent_id` →
  `agents` → `bots`. The owner has to understand "inbox" to say which bot answers a channel, and the inbox's
  `fallback_team_id` is stored but never used: every non-bot turn goes to the default Sales team and a team transfer
  must target the default team (`turn_assignment.go`, `messaging_turn_actions.go` `resolveTransfer`).
- One turn (a session) changes hands in place. Bot handling, waiting for staff and staff handling are states of the
  same row (`control`, `assignee_id`, `needs_human`), fenced by `control_generation`. A session therefore has no
  single handler: statistics, the AI context and the audit trail all have to reconstruct who did what.
- A turn can sit open with nobody handling it (`WAITING_STAFF`), so "session" and "queue entry" are the same thing.
- Every message carries a `turn_id`, so a message cannot exist outside a session and a late or replayed message has
  to be attached to a closed turn.
- `agents` mixes two ideas: the responder a channel is routed to (a bot) and every staff member (a human agent row per
  member, never disabled when the member leaves).
- Four bot kinds exist (person, ai, script, team) although only the AI bot produces replies on its own.

### Target in one paragraph

A **connection** points to exactly one **agent**. An agent is either a **bot agent** (one AI bot, with a team behind
it) or a **team agent** (one team). A **thread** is the conversation between one customer on one connection and one
agent; the agent of a thread never changes. A **session** is a stretch of the thread handled by exactly one handler:
the agent's bot or one team member. Handing a conversation from the bot to a person closes the bot's session; the
thread then waits for a member of the agent's team, and the member who takes it opens a new session. **Messages**
belong to the thread and are numbered per thread (`thread_seq`); a session only records the range it covers. Inboxes,
script bots, team bots and human agent rows disappear.

```mermaid
erDiagram
  CONNECTION ||--|| CONNECTION_AGENT : "routes new threads to"
  CONNECTION_AGENT }o--|| AGENT : "names"
  AGENT }o--|| TEAM : "team_id (its team, or the bot's fallback team)"
  AGENT |o--o| BOT : "kind bot (1-1)"
  TEAM ||--o{ TEAM_MEMBER : "has"
  MEMBER ||--o{ TEAM_MEMBER : "joins"
  CONNECTION ||--o{ THREAD : "carries"
  AGENT ||--o{ THREAD : "fixed for the thread's life"
  THREAD ||--o{ SESSION : "at most one open"
  THREAD ||--o{ MESSAGE : "thread_seq"
  SESSION }o--o| MEMBER : "handler (member session)"
```

## 2. Owner decisions (DECIDED, owner, 2026-12-20)

| ID | Decision |
| --- | --- |
| D1 | The main entities are: **thread** (conversation between a customer and an agent), **agent**, **bot** (an AI bot) and **session** (a chat session with the customer, always attached to one person or one bot that handles it). |
| D2 | A connection is always attached to exactly one agent. |
| D3 | Inboxes are removed. |
| D4 | An agent has two kinds: **bot** and **team**. A team is not an agent; it is a concept of its own. For a bot agent the bot handles the sessions; for a team agent a member of the team handles them. |
| D5 | A team is created first; an agent is then created and linked to it. One team may be linked by many agents; an agent links to exactly one team at a time. |
| D6 | A person may belong to several teams. |
| D7 | A bot keeps a link to a team as its fallback: when the bot hands a conversation over, it goes to that team and a person has to come in and take it. Handing over is the bot agent's own logic; it does not change the thread's agent. |
| D8 | Going from the bot to a person closes the bot's session and opens a new session for the person. |
| D9 | Script bots and team bots are removed for now. |
| D10 | A message belongs to the thread, not to a session. A session stores only its first and last message, as per-thread sequence numbers (`thread_seq`), not global ids. |
| D11 | The agent of a thread never changes. Connection, customer and agent are the three key fields of a thread. |
| D12 | When a person's session ends and the customer writes again, the conversation goes back to the bot (the thread's agent): the next session of that thread is the bot's. |
| D13 | Changing the agent of a connection: new messages of an existing customer go to a new thread; the old thread keeps its history. |
| D14 | Changing the team of a team agent: that agent's threads follow the new team. |

## 3. Domain model

| Concept | Definition | Today |
| --- | --- | --- |
| Connection | One platform account connected to the tenant (a Facebook Page, a Telegram bot). Owned by the connector; mirrored in `messaging_connections`. | unchanged |
| Customer | The platform user on that connection, identified by the provider conversation key (`recipient_id`). Not a first-class entity in this design. | unchanged |
| Team | A named group of tenant members with a shared queue. A member may be in several teams (D6). The default team holds every member. | `teams` + `team_agents` (human agent rows) |
| Agent | The responder a connection is routed to. Kind `bot`: wraps one AI bot. Kind `team`: stands for one team. Every agent has exactly one team at a time (`team_id`): the team of a team agent, or the fallback team of a bot agent (D5, D7). | `agents` (human or bot, kinds person/ai/script/team) + `inboxes` |
| Bot | An AI bot: playbook, review policy, name. One bot has exactly one agent. | `bots` (brains ai/script/team) |
| Thread | The conversation between one customer on one connection and one agent. Key: connection + customer + agent (D11). | `messaging_threads`, key connection + customer |
| Session | A stretch of a thread handled by exactly one handler: the thread agent's bot, or one member of the agent's team (D1, D8). Open or closed; never reopened. | `messaging_turns` (changes hands in place) |
| Waiting | A thread with no open session whose customer needs a person: it waits for a member of the agent's team. A thread property, not a session. | open turn in `WAITING_STAFF` |
| Message | One inbound or outbound message of a thread, numbered by `thread_seq` (D10). | `messaging_messages` with `turn_id` |

The word **turn** stays in code, tables and routes (`messaging_turns`, `/turns/:id`) as the stored name of a session;
this design says "session" for the concept (E12).

## 4. Lifecycle

### 4.1 Thread state

`messaging_threads.state` is one of:

| State | Meaning | Open session |
| --- | --- | --- |
| `idle` | Nothing in progress. | none |
| `bot` | The agent's bot is handling the customer. | one, handler bot |
| `waiting` | The customer needs a person; a member of the agent's team has to take the thread. | none |
| `member` | A team member is handling the customer. | one, handler member |

At most one thread per connection and customer is not `idle` (the **engaged** thread, section 4.3).

### 4.2 Transitions

| Trigger | From | To | Effect |
| --- | --- | --- | --- |
| Live customer message, bot agent enabled | `idle` | `bot` | Open a bot session whose first message is this one. |
| Live customer message, team agent or bot agent disabled | `idle` | `waiting` | No session. Waiting reason `new_conversation` (team agent) or `bot_off`. |
| Live customer message | `bot`, `waiting`, `member` | same | Append. On a bot session whose bot is no longer enabled: as "bot hands over" with reason `bot_off`. |
| Bot hands over (`transfer`, with a reason), bot error, bot disabled | `bot` | `waiting` | Close the bot session (`handed_off`); record the reason on the session and on the thread. |
| Member takes the thread (`claim`) | `waiting` | `member` | Open a session for the member. |
| Member takes over from the bot (`claim`), or approves the bot's draft | `bot` | `member` | Close the bot session (`taken_over`); open a session for the member. An approved draft is sent as the first message of the new session (today approving already takes the conversation over). |
| Owner assigns a member | `waiting`, `bot`, `member` | `member` | Close the open session if any (`reassigned` / `taken_over`); open a session for that member. |
| Member (or owner) releases to the team (`transfer` to team, with a reason) | `member` | `waiting` | Close the member session (`released`). |
| Member (or owner) returns the conversation to the bot (`transfer` to bot) | `member`, `waiting` | `bot` | Bot agent threads only, bot enabled. Close the member session if any (`returned_to_bot`); open a bot session. |
| Member closes with an outcome; owner closes | `member`, `bot` | `idle` | Close (`closed_manually`). The next live customer message starts again from `idle` (D12). |
| Inactivity expiry | `bot`, `member` | `idle` | Close (`expired`). Window per agent (E5). A bot session whose draft waits for review, and a member session in which the member has not replied yet, do not expire (E6). |
| — | `waiting` | — | Never expires. |

Delayed or replayed customer messages (history placement, as today) are stored on the thread and change neither the
state nor any session.

### 4.3 Where a customer message goes

Inside the ingress transaction, with the connection row share-locked and the customer's threads locked:

1. If the customer has an engaged thread on this connection and it is `waiting` or `member`, the message goes there,
   whatever agent the connection points to now: a person is involved and must not lose the customer mid-conversation.
2. If the engaged thread is `bot` and its agent is still the connection's agent, the message goes there.
3. If the engaged thread is `bot` and the connection now points to another agent, its bot session is closed
   (`rerouted`) and the message goes to the thread of the connection's current agent.
4. Otherwise the message goes to the thread of connection + customer + the connection's current agent, created if it
   does not exist (D13).

Rule 1 is a refinement of D13 and is decided as E2. A simulator thread has no connection: its agent is the tenant's
default agent, and its key is its `external_key` plus that agent.

### 4.4 Messages and sequence numbers

- `messaging_threads.last_seq` is the last number given out. Every conversation message (inbound, sent, simulated)
  takes `last_seq + 1` under the thread row lock, which every write path already holds; numbers are dense and
  follow commit order per thread. A draft is not a conversation message and has no number (E7).
- A session stores `first_seq` (set when it opens: `last_seq + 1`) and `last_seq` (set when it closes: the thread's
  `last_seq`). An open session has no `last_seq`. Sessions of a thread cover disjoint, increasing ranges; a session
  that closes without a message is empty (`last_seq < first_seq`).
- A message belongs to the session whose range contains its number, and to none when it arrived while the thread
  was `waiting` or `idle`. The desk shows such messages as the "waiting for staff" stretch between two sessions.
- Message count of a closed session is `last_seq - first_seq + 1`; no per-session message index is needed.

### 4.5 Freshness and fencing

- Session actions (send, transfer, close, draft approve/reject, bot send, bot transfer) carry the session's
  `expected_turn_version`, as today.
- Thread actions (claim, assign) carry `expected_thread_version`; `messaging_threads.version` advances on every
  state change, not on every message.
- `control_generation` is no longer needed: control never changes inside a session, so a bot result for a session
  that was closed is stale by the session being closed. `context_revision` keeps fencing a bot answer against a
  newer customer message inside the same bot session.

### 4.6 Who may do what

| Action | Allowed for |
| --- | --- |
| Read threads, messages, sessions | Every active tenant member (unchanged). |
| Claim a `waiting` thread, take over a `bot` thread | An active member of the thread agent's team, or the owner (E8). |
| Assign a member | The owner; the member must be in the agent's team. |
| Send, close with outcome | The member who handles the open session; the owner may close. |
| Release to the team, return to the bot | The handling member or the owner. |
| Bot send, bot transfer | The bot agent of the thread, on its own open bot session, while the agent is active. |
| Change agents, teams, a connection's agent | The owner. |

Team membership is evaluated at action time against current tenant membership, so a removed member's team rows are
inert (the pattern of the bot configure grant).

## 5. Data model (TARGET)

Tables stay in the context that owns them in the
[DDD separation plan](../plans/2026-12-09_ddd-service-db-separation_plan.md). They live physically in the `hexta`
database today (`migrations/schema/api.sql`); `migrations/schema/conversation.sql` and `bot.sql` describe the future
split databases and are changed in step (their histories are applied nowhere yet).

| Table | Context | Change |
| --- | --- | --- |
| `teams` | conversation | Unchanged. |
| `team_members` | conversation | New: `(tenant_id, team_id, member_id)`, primary key on all three, index `(tenant_id, member_id)`. Replaces `team_agents`. `member_id` is the user id; no foreign key into the core context. |
| `agents` | conversation | Becomes the routing agent: `kind` `bot` or `team`; `name`; `bot_id` (kind bot only, unique per tenant); `team_id` NOT NULL (E1); `status`; `review_policy` (bot agents); `session_inactivity_minutes` (60–10080, default 1440; E5); `is_default` (one per tenant: the agent of new connections and simulator threads). Removed: `type`, `member_id`, human rows, kinds `person`, `script`, `ai` (renamed `bot`). Bot agent ids do not change, so `author_agent_id`, `bot_agent_id` and statistics keep pointing at the same rows. An agent referenced by a thread or a connection is never deleted, only disabled; a team referenced by an agent is never deleted. |
| `bots` | bot | AI only: `brain`, `team_id` and `bots_team_check` are removed. `agent_id` stays. |
| `connection_agents` | conversation | New: `(connection_id` primary key, `tenant_id`, `agent_id`, timestamps). Replaces `inbox_connections`. A connection without a row resolves to the tenant's default agent; the row is kept on disconnect so a reconnect keeps its agent. Kept apart from `messaging_connections` because that table becomes a projection of the connector's data. |
| `messaging_threads` | conversation | Add `agent_id` NOT NULL, `state`, `version`, `last_seq`, `waiting_since`, `waiting_reason`. Unique `(tenant_id, external_key, agent_id)` replaces `(tenant_id, external_key)` (`external_key` already encodes connection + customer). Partial unique `(tenant_id, external_key) WHERE state <> 'idle'`: one engaged thread per customer. Check: `waiting_since` is set exactly when `state = 'waiting'`. |
| `messaging_turns` (sessions) | conversation | Add `handler_kind` (`bot`, `member`), `handler_member_id`, `opened_at`, `first_seq`, `last_seq`, `handoff_reason`. `close_cause` gains `handed_off`, `taken_over`, `reassigned`, `released`, `returned_to_bot`, `rerouted`. Checks: an open session has a handler; `handler_member_id` is set exactly for a member session; `last_seq` is set exactly when closed. Removed: `control`, `assignee_id`, `needs_human`, `needs_human_reason`, `control_generation`, `last_handler_id`, `assignee_agent_id`, `team_id`, `inbox_id`. Kept: `version`, `context_revision`, `last_activity_at`, `review_pending` (bot sessions), `customer_intent`, close and outcome fields. The one-open-session-per-thread index stays. |
| `messaging_messages` | conversation | Add `thread_seq`, unique `(tenant_id, thread_id, thread_seq)`, set exactly for non-draft rows. Remove `turn_id`, its foreign key and its two indexes; a draft finds its session through its proposal. |
| `messaging_reply_proposals`, `bot_runtime_decisions` | conversation / bot | Keep `turn_id`; drop `control_generation`. |
| `messaging_uploads`, `orders.messaging_turn_id` | conversation / core | Unchanged (a staff upload and an order belong to the session in which they were made). |
| `messaging_conversation_views` | conversation | One row per thread: thread fields plus `agent_id`, `state`, `thread_version`, `waiting_since`, `waiting_reason`, `last_seq`, and the latest session (nullable: a thread may have none) with `handler_kind`, `handler_member_id`. Legacy control columns removed. |
| `inboxes`, `inbox_connections`, `team_agents`, `tenant_reply_settings` | — | Dropped. |
| `stats_hourly` | conversation | Dimensions unchanged (connection, bot agent). First response time is per session by sequence range; "closed conversations" counts sessions closed by `expired` or `closed_manually` only. |

Settings data (agents, teams, connections, bots) was converted in plan phase R3. Conversation data is not converted: plan phase R4 deletes it and creates the shapes above directly (owner, 2026-12-20: Hexta has no production data and the database may be reset).

Locks. Every conversation write already locks the thread row; message numbering and session changes rely on it.
Ingress share-locks the connection row, so changing a connection's agent takes that row exclusively. Agent and team
settings changes are serialized per tenant on the default agent's row, replacing the `tenant_reply_settings` row lock
used today.

## 6. Contracts (TARGET)

### 6.1 HTTP (tenant routes under `/api/v1/tenants/:tenantId`)

| Route | Change |
| --- | --- |
| `POST /conversations/:id/actions/claim` | New. `expected_thread_version`. Takes a `waiting` thread or takes over a `bot` thread. |
| `POST /conversations/:id/actions/assign` | New. Owner; `expected_thread_version`, `member_id`. |
| `POST /turns/:id/actions/transfer` | Target becomes `to: "team"` (with `reason`) or `to: "bot"`; `to_agent_id` and `to_team_id` are removed. |
| `POST /turns/:id/actions/resolve` | Removed (no needs-human flag; closing or replying replaces it, E6). |
| `POST /turns/:id/actions/send`, `/close`, `PUT /turns/:id/outcome`, `/actions/ask-bot`, `/drafts/:id/approve`, `/reject` | Kept. Authorization by session handler. Approving a draft on a bot session answers with the new member session. |
| `GET /conversations`, `/conversations/:id/messages`, `/conversations/:id/sessions`, `/conversations/summary` | Kept. Items gain `agent_id`, `state`, `thread_version`, waiting fields; a message gains `thread_seq`; a session gains `handler_kind`, `handler_member_id`, `first_seq`, `last_seq`, `handoff_reason`. `handling_state`, `control` and the message `turn_id` are removed. |
| `GET/POST /agents`, `PUT /agents/:id` | Owner writes. Create with `kind`, `name`, `team_id`; kind bot also creates the AI bot. Update: name, team, enabled, review policy, inactivity window. |
| `GET/POST /teams`, `PUT /teams/:id` | Members are `member_ids`. |
| `PUT /connections/:id/agent` | New. Owner; `agent_id`. |
| `/inboxes*`, `/settings/reply-mode`, `/bots` create with `brain` | Removed. `/bots/:id/playbook`, `/playground`, `/tests` stay. |
| Bot routes `/bot/tenants/:tenantId/turns/:id/actions/send`, `/transfer` | Paths unchanged. Authorized on an open bot session of a thread whose agent is the caller's agent. |

All conversation writes stay in `messaging-command`.

### 6.2 Events

| Topic | Change |
| --- | --- |
| `hexta.agent.events.v1` | Payload keeps `turn_id`, `turn_version`, `thread_id`, `message_id`, `direction`; `assignee_agent_id` is the thread's bot agent when the session handler is the bot, else empty; `team_id` is removed. No event for a message that belongs to no session. Event types keep their names: `conversation.assigned` now means a session opened, `conversation.resolved` a session closed; `conversation.transferred` is retired. |
| `hexta.messaging.conversations.v1` | Snapshot per thread: adds the new thread fields; the session part becomes optional (a waiting thread that never had a session still projects). |
| `hexta.bot.events.v1` (`bot.changed`) | `brain` and `team_id` are removed; the conversation projection (`services/conversation`) updates name, enabled and review policy of the bot's agent and never its team. |
| `hexta.ingress.received.v1`, `hexta.outbound.intent.v1`, `hexta.outbound.result.v1`, `hexta.connections.events.v1` | Unchanged. |

Every payload change ships in the same release as its producers and consumers (plan R4); a consumer drops an event whose thread or session no longer exists.

### 6.3 gRPC and AI

- `MessagingWriteService.RealignTurns` is removed: sessions are never re-pointed.
- AI protos are unchanged: `turn_id` remains the session id and the key of the AI session summary. The history sent
  with a run becomes the thread's recent messages by sequence, across sessions (E9), so a bot that gets a
  conversation back still sees what the person wrote. `control_generation` is retired (field reserved) in the same release.

## 7. Settings and desk (web)

- **Settings › Channels**: every connection shows its agent and lets the owner change it.
- **Settings › Agents** (replaces "Bots & inboxes" and "Reply mode"): list of agents with kind, team and the
  connections using each. A bot agent's form holds what the bot form and the reply mode hold today (enabled, review,
  playbook link) plus its fallback team and inactivity window. A team agent's form holds its team.
- **Settings › Teams**: teams and their members.
- **Desk**: the list shows one row per thread with the agent's name; a customer whose connection changed agent has
  two rows. The header actions follow section 4.2 (take, take over, release, return to bot, close). The session panel
  lists sessions with their handler; the history marks session boundaries and the waiting stretch between them.

## 8. Invariants

1. A bot acts only on its own open bot session; a session a member handles is never written by a bot.
2. A conversation never ends in silence: a bot that cannot act leaves the thread `waiting` for its team.
3. At most one open session per thread, and at most one engaged thread per connection and customer.
4. A session has one handler from open to close and is never reopened.
5. `thread_seq` is dense and increasing per thread; session ranges are disjoint and increasing.
6. AI-written text reaches a customer only through the bot agent's review policy, as today.
7. Every row and event carries `tenant_id`; every lookup is tenant-scoped.

## 9. What is removed

Inboxes and their routes, screen and realign job; the reply-mode facade and `tenant_reply_settings`; script bots,
team bots and person bots (`BotKinds`, team round-robin, `ReasonBotNoScript`); human agent rows and the "active human
agent" check; `control`, `needs_human`, `control_generation` and the turn assignment dual write with its checker
(`cmd/turn-assignment-check`); the `resolve` action. Scripts themselves stay: an AI bot still matches scripts before
calling the model and through playbook rules.

## 10. Engineer proposals (DECIDED: approved by the owner as written, 2026-12-20)

| ID | Proposal | Why |
| --- | --- | --- |
| E1 | The fallback team of a bot is stored on its agent (`agents.team_id`), the same column a team agent uses. | Teams belong to the conversation context; the bot context then needs no team. One rule for D5 and D14 covers both kinds. |
| E2 | A customer message follows the engaged thread while a person is involved (`waiting` or `member`), even after the connection's agent changed; D13 applies from the next conversation. A running bot session of the old agent is closed at the next message. | A member must not lose the customer's replies mid-conversation, and no bulk job is needed when the owner changes an agent. |
| E3 | `waiting` is a thread state, not a session, and never expires. | D1: a session always has a handler. |
| E4 | Approving a bot draft takes the conversation over (closes the bot session, opens the approver's session). | Same behavior as today's self-claim on approve. |
| E5 | The inactivity window moves from the inbox to the agent (`session_inactivity_minutes`). | The inbox is gone (D3); the agent is what a connection is configured with. |
| E6 | The `resolve` action and the needs-human flag go away. A member session does not expire until the member has replied in it. | The flag only kept an unanswered conversation from expiring; "claimed but unanswered never expires" keeps that guarantee without a second button. |
| E7 | Drafts take no `thread_seq`. | A draft is not part of the conversation; numbers stay dense. |
| E8 | Only members of the agent's team (and the owner) may claim; every member may still read. | Makes teams effective (today every transfer goes to the default team). The default team holds every member, so existing tenants see no change. |
| E9 | The AI history window is the thread's recent messages across sessions. | After "return to bot" or a new session the bot would otherwise start without context. |
| E10 | A new tenant gets the default team, a default **team agent** (the default agent) and a disabled default AI bot with its bot agent. | Equivalent to today's reply mode `off`: staff first, bot opt-in. |
| E11 | Existing script bots and person first-agents are mapped to a team agent of the inbox's fallback team; team bots to a team agent of their team (plan, section 5). | D9; no customer should start getting AI answers because of the migration. |
| E12 | `messaging_turns` and `/turns` keep their names. | A rename touches every layer, the AI proto and orders for no behavior; it can be done later on its own. |

## 11. Open questions

1. Should a `waiting` thread be dismissible without replying (spam, test messages)? Today only the owner can close
   such a turn. Not in the plan; a `dismiss` thread action can be added later.
2. Should a team agent's thread prefer the member who handled the customer last? Not in the plan.
3. The thesis text defines an inbox and shows the "Bots & inboxes" screen
   (`hexta-thesis/chapters/03-system-design.tex` lines 23 and 43, `04-implementation-evaluation.tex` figure
   `ui-ai-settings`); it needs a short edit and new screenshots once the settings screens change.
