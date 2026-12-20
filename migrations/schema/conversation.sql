-- Desired schema of the conversation service database (hexta_conversation), DDD separation plan phase 5. It owns the
-- seventeen messaging, inbox, agent and team tables moved out of the API database and its own outbox. There are no
-- foreign keys to other contexts: workspaces, members and channels are validated through the workspace directory and
-- the channel registry feed, and bot agents follow the bot registry's bot.changed events.
-- Simulator messaging aggregate. Real channel bindings are a separate delivery.
CREATE TABLE "messaging_threads" (
 "id" uuid NOT NULL PRIMARY KEY,
 "tenant_id" character varying(36) NOT NULL,
 "external_key" character varying(120) NOT NULL,
 "display_name" character varying(120) NOT NULL,
 "created_at" timestamptz NOT NULL,
 "updated_at" timestamptz NOT NULL,
 -- Real-channel binding used for outbound delivery; NULL for simulator threads.
 "connection_id" uuid NULL,
 "recipient_id" text NULL CHECK (char_length("recipient_id") BETWEEN 1 AND 255),
 -- Customer avatar object owned by the media service (hexta_media); NULL until one is ingested.
 "avatar_media_id" uuid NULL,
 -- Last per-thread message number given out (EPIC-013 R1); every conversation message takes last_seq + 1.
 "last_seq" bigint NOT NULL DEFAULT 0 CHECK ("last_seq" >= 0),
 UNIQUE ("tenant_id", "id"),
 UNIQUE ("tenant_id", "external_key"),
 CHECK (("connection_id" IS NULL) = ("recipient_id" IS NULL))
);

CREATE INDEX "idx_messaging_threads_list" ON "messaging_threads" ("tenant_id", "id" DESC);

CREATE TABLE "messaging_turns" (
 "id" uuid NOT NULL PRIMARY KEY,
 "tenant_id" character varying(36) NOT NULL,
 "thread_id" uuid NOT NULL,
 "lifecycle" character varying(16) NOT NULL CHECK ("lifecycle" IN ('open', 'closed')),
 "assignee_id" character varying(255) NULL,
 "control" character varying(16) NOT NULL CHECK ("control" IN ('system', 'sales')),
 "needs_human" boolean NOT NULL DEFAULT false,
 "context_revision" bigint NOT NULL CHECK ("context_revision" > 0),
 "control_generation" bigint NOT NULL CHECK ("control_generation" > 0),
 "version" bigint NOT NULL CHECK ("version" > 0),
 "last_activity_at" timestamptz NOT NULL,
 -- Handoff reason that raised needs_human; NULL when the flag was set without one (new turn, owner unassignment).
-- bot_off: a customer wrote on a bot-handled turn after the owner turned the bot off.
 "needs_human_reason" character varying(32) NULL CHECK ("needs_human_reason" IN ('customer_requested_staff', 'insufficient_information', 'ai_error', 'business_review', 'staff_handoff', 'bot_off')),
 -- What the customer wants, as the bot's router read it (tenant bot customization P2, owner decision B1); a label only,
 -- written by the bot's send action without changing the turn version. NULL until a bot run reported one.
 "customer_intent" character varying(16) NULL CHECK ("customer_intent" IN ('purchase', 'after_sales', 'information')),
 -- Set when the turn closes (24-hour inactivity expiry or manual close); a closed turn is never reopened.
 "closed_at" timestamptz NULL,
 -- A bot-handled turn whose live bot proposal waits for staff review (suggest safety): it counts as waiting for
 -- staff and does not expire. Cleared when the proposal is sent, discarded or superseded, and on every control change.
 "review_pending" boolean NOT NULL DEFAULT false,
 -- Conversation sessions (a session is a turn): how it closed, who closed it manually, its outcome and note.
 -- Turns closed before close_cause existed were all expired (20261126900100 backfill).
 "close_cause" character varying(16) NULL CHECK ("close_cause" IN ('expired', 'closed_manually')),
 "closed_by" character varying(255) NULL,
 "outcome" character varying(32) NULL CHECK ("outcome" IN ('order_placed', 'consulted', 'price_inquiry', 'complaint', 'no_response', 'other')),
 "note" text NULL CHECK (char_length("note") <= 1000),
 -- Last staff member assigned to the turn; kept after return-to-bot/unassignment so a closed session has a handler.
 "last_handler_id" character varying(255) NULL,
 -- Agent-model assignment (agent conversation migration P3), derived from control/assignee_id/needs_human on every
 -- turn write (repository turnAssignmentColumns). Nothing reads it yet. Open turn: the default bot agent while the bot
 -- handles it, the assigned member's human agent while staff holds it, else NULL (in the team queue); team_id is the
 -- default Sales team unless the bot handles it. Closed turn: the agent of last_handler_id, no team. inbox_id is the
 -- inbox holding the thread's connection, else the tenant's default inbox. Foreign keys follow the agents tables below.
 "assignee_agent_id" uuid NULL,
 "team_id" uuid NULL,
 "inbox_id" uuid NULL,
 -- Session range (EPIC-013 R1): the thread's message numbers this session covers. first_seq is the thread's
 -- last_seq + 1 when the session opens; last_seq is the thread's last_seq when it closes (NULL while open), so an
 -- empty session has last_seq = first_seq - 1. opened_at is when the session opened.
 "first_seq" bigint NOT NULL CHECK ("first_seq" > 0),
 "last_seq" bigint NULL,
 "opened_at" timestamptz NOT NULL,
 CONSTRAINT "messaging_turns_closed_at_check" CHECK (("lifecycle" = 'closed') = ("closed_at" IS NOT NULL)),
 CONSTRAINT "messaging_turns_last_seq_check" CHECK (("lifecycle" = 'closed') = ("last_seq" IS NOT NULL)),
 CONSTRAINT "messaging_turns_range_check" CHECK ("last_seq" IS NULL OR "last_seq" >= "first_seq" - 1),
 CONSTRAINT "messaging_turns_review_pending_check" CHECK (NOT "review_pending" OR ("lifecycle" = 'open' AND "control" = 'system' AND "assignee_id" IS NULL AND NOT "needs_human")),
 CONSTRAINT "messaging_turns_close_lifecycle_check" CHECK (("lifecycle" = 'closed') = ("close_cause" IS NOT NULL)),
 CONSTRAINT "messaging_turns_manual_close_check" CHECK ("close_cause" IS DISTINCT FROM 'closed_manually' OR ("closed_by" IS NOT NULL AND "outcome" IS NOT NULL)),
 UNIQUE ("tenant_id", "id"),
 UNIQUE ("tenant_id", "thread_id", "id"),
 FOREIGN KEY ("tenant_id", "thread_id") REFERENCES "messaging_threads" ("tenant_id", "id")
);

CREATE UNIQUE INDEX "idx_messaging_one_open_turn" ON "messaging_turns" ("tenant_id", "thread_id") WHERE "lifecycle" = 'open';

CREATE INDEX "idx_messaging_turn_assignment" ON "messaging_turns" ("tenant_id", "assignee_id", "thread_id") WHERE "lifecycle" = 'open';

-- Turn expiry scan: open turns that are not flagged for a person, oldest activity first. The scan also skips turns
-- whose bot proposal waits for review (review_pending); the predicate still covers it.
CREATE INDEX "idx_messaging_turn_expiry" ON "messaging_turns" ("last_activity_at") WHERE "lifecycle" = 'open' AND "needs_human" = false;

-- Conversation read model (CQRS). Projected from messaging.conversation.changed events; never written by commands.
-- One row per thread with its latest turn (open, or the most recently closed). Rebuildable from messaging_threads and messaging_turns.
CREATE TABLE "messaging_conversation_views" (
 "tenant_id" character varying(36) NOT NULL,
 "thread_id" uuid NOT NULL,
 "external_key" character varying(120) NOT NULL,
 "display_name" character varying(120) NOT NULL,
 "thread_created_at" timestamptz NOT NULL,
 "thread_updated_at" timestamptz NOT NULL,
 "connection_id" uuid NULL,
 "recipient_id" text NULL,
 "turn_id" uuid NOT NULL,
 "lifecycle" character varying(16) NOT NULL CHECK ("lifecycle" IN ('open', 'closed')),
 "control" character varying(16) NOT NULL CHECK ("control" IN ('system', 'sales')),
 "assignee_id" character varying(255) NULL,
 "needs_human" boolean NOT NULL DEFAULT false,
 "context_revision" bigint NOT NULL,
 "control_generation" bigint NOT NULL,
 "turn_version" bigint NOT NULL,
 "last_activity_at" timestamptz NOT NULL,
 "needs_human_reason" character varying(32) NULL,
 "review_pending" boolean NOT NULL DEFAULT false,
 "closed_at" timestamptz NULL,
 "close_cause" character varying(16) NULL,
 "outcome" character varying(32) NULL,
 "avatar_media_id" uuid NULL,
 PRIMARY KEY ("tenant_id", "thread_id")
);

CREATE INDEX "idx_messaging_conversation_views_list" ON "messaging_conversation_views" ("tenant_id", "thread_id" DESC);

CREATE INDEX "idx_messaging_conversation_views_assignee" ON "messaging_conversation_views" ("tenant_id", "assignee_id", "thread_id" DESC);

-- Desk waiting-for-staff count and filter: unassigned staff-control turns plus bot turns whose proposal waits for review.
CREATE INDEX "idx_messaging_conversation_views_waiting" ON "messaging_conversation_views" ("tenant_id", "thread_id" DESC) WHERE "lifecycle" = 'open' AND "assignee_id" IS NULL AND ("control" = 'sales' OR "review_pending");

CREATE TABLE "messaging_messages" (
 "id" uuid NOT NULL PRIMARY KEY,
 "tenant_id" character varying(36) NOT NULL,
 "thread_id" uuid NOT NULL,
 "turn_id" uuid NOT NULL,
 "direction" character varying(16) NOT NULL CHECK ("direction" IN ('inbound', 'outbound')),
 "actor_id" character varying(255) NOT NULL,
 "body" text NOT NULL CHECK (char_length("body") <= 4000),
 "request_key" uuid NOT NULL,
 "request_hash" character varying(64) NOT NULL,
 -- channel: a real outbound provider message whose progress is tracked by delivery_status. draft: a reply waiting for
 -- review (draft_state); it was never sent and is not part of the conversation history.
 "status" character varying(16) NOT NULL CHECK ("status" IN ('simulated', 'received', 'channel', 'draft')),
 "created_at" timestamptz NOT NULL,
 -- media: attachments stored by the media service (messaging_message_attachments); placeholder_meta still lists every kind.
 "content_type" text NOT NULL DEFAULT 'text' CHECK ("content_type" IN ('text', 'unsupported_media', 'media')),
 "placeholder_meta" jsonb NULL,
 "delivery_status" text NOT NULL DEFAULT 'received' CHECK ("delivery_status" IN ('received', 'sending', 'sent', 'failed', 'unknown')),
 "delivery_error_reason" text NULL,
 -- Drafts (agent conversation migration P6). author_agent_id is the agent that wrote an outbound message (NULL for
 -- customer messages and for a member without an agent); foreign key below the agents table. draft_state is none
 -- for every conversation message; a draft (status draft) is pending until approved (the reply is sent as a new
 -- message) or rejected (discarded or superseded). cited_source_ids are the knowledge sources of a bot draft.
 "author_agent_id" uuid NULL,
 "draft_state" character varying(16) NOT NULL DEFAULT 'none' CHECK ("draft_state" IN ('none', 'pending', 'approved', 'rejected')),
 "cited_source_ids" jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof("cited_source_ids") = 'array' AND jsonb_array_length("cited_source_ids") <= 20),
 -- Per-thread message number (EPIC-013 R1): dense from 1 in commit order per thread; NULL exactly for drafts.
 "thread_seq" bigint NULL CHECK ("thread_seq" > 0),
 CONSTRAINT "messaging_messages_draft_check" CHECK (("status" = 'draft') = ("draft_state" <> 'none')),
 CONSTRAINT "messaging_messages_thread_seq_draft_check" CHECK (("thread_seq" IS NULL) = ("draft_state" <> 'none')),
 CONSTRAINT "messaging_messages_body_content_check" CHECK ("content_type" IN ('unsupported_media', 'media') OR char_length("body") >= 1),
 UNIQUE ("tenant_id", "id"),
 UNIQUE ("tenant_id", "request_key"),
 FOREIGN KEY ("tenant_id", "thread_id", "turn_id") REFERENCES "messaging_turns" ("tenant_id", "thread_id", "id")
);

CREATE INDEX "idx_messaging_messages_history" ON "messaging_messages" ("tenant_id", "thread_id", "id" DESC);

-- History order and paging (EPIC-013 R1): one number per conversation message of a thread.
CREATE UNIQUE INDEX "idx_messaging_messages_thread_seq" ON "messaging_messages" ("tenant_id", "thread_id", "thread_seq");

-- Session list: message count and first message of each turn.
CREATE INDEX "idx_messaging_messages_turn" ON "messaging_messages" ("tenant_id", "turn_id", "id");

-- At most one pending draft per turn (P6): a newer customer message or regenerate rejects the older one.
CREATE UNIQUE INDEX "idx_messaging_messages_one_pending_draft" ON "messaging_messages" ("tenant_id", "turn_id") WHERE "draft_state" = 'pending';

-- Attachments of a media message, in the order the customer sent them. media_id names an object in the media
-- service's own database (hexta_media), so it has no foreign key; the API reads its status and URLs over gRPC.
CREATE TABLE "messaging_message_attachments" (
 "tenant_id" character varying(36) NOT NULL,
 "message_id" uuid NOT NULL,
 "position" smallint NOT NULL CHECK ("position" BETWEEN 0 AND 9),
 "media_id" uuid NOT NULL,
 "kind" character varying(16) NOT NULL CHECK ("kind" IN ('image', 'video', 'file')),
 "created_at" timestamptz NOT NULL,
 PRIMARY KEY ("tenant_id", "message_id", "position"),
 FOREIGN KEY ("tenant_id", "message_id") REFERENCES "messaging_messages" ("tenant_id", "id") ON DELETE CASCADE
);

CREATE INDEX "idx_messaging_message_attachments_media" ON "messaging_message_attachments" ("tenant_id", "media_id");

-- Staff uploads: binds a media service upload to the member who created it and the turn it was created for, so only
-- that member can complete it, read its status and send it on that turn. media_id names an object in hexta_media.
CREATE TABLE "messaging_uploads" (
 "tenant_id" character varying(36) NOT NULL,
 "media_id" uuid NOT NULL,
 "turn_id" uuid NOT NULL,
 "actor_id" character varying(255) NOT NULL,
 "kind" character varying(16) NOT NULL CHECK ("kind" IN ('image', 'video', 'file')),
 "created_at" timestamptz NOT NULL,
 PRIMARY KEY ("tenant_id", "media_id"),
 FOREIGN KEY ("tenant_id", "turn_id") REFERENCES "messaging_turns" ("tenant_id", "id")
);

CREATE TABLE "messaging_connections" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 platform text NOT NULL,
 account_id text NOT NULL,
 enabled boolean NOT NULL,
 account_name text NOT NULL DEFAULT '',
 -- Telegram @bot_username; empty for Facebook.
 account_username text NOT NULL DEFAULT '',
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','paused','disconnected','auth_expired')),
 last_error_code text NULL,
 last_error_message text NULL,
 updated_at timestamptz NOT NULL DEFAULT now(),
 -- NULL only for rows written before channels existed.
 channel_id uuid NULL,
 UNIQUE(tenant_id,id)
);

CREATE UNIQUE INDEX "uq_messaging_connections_active_page" ON "messaging_connections" (platform, account_id) WHERE status <> 'disconnected';

CREATE INDEX "idx_messaging_connections_tenant" ON "messaging_connections" (tenant_id, platform);

ALTER TABLE "messaging_threads" ADD CONSTRAINT "messaging_threads_connection_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "messaging_connections" ("tenant_id", "id");

-- Authorized outbound delivery intents; each attempt is executed at most once by the connector.
CREATE TABLE "outbound_intents" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 connection_id uuid NOT NULL,
 message_id uuid NOT NULL,
 client_message_id text NOT NULL,
 request_hash varchar(64) NOT NULL,
 recipient_id text NOT NULL,
 status text NOT NULL CHECK(status IN ('pending','sent','failed','unknown','cancelled')),
 error_category text NULL,
 error_code text NULL,
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 UNIQUE(tenant_id,id),
 UNIQUE(tenant_id,client_message_id),
 FOREIGN KEY(tenant_id,connection_id) REFERENCES messaging_connections(tenant_id,id),
 FOREIGN KEY(tenant_id,message_id) REFERENCES messaging_messages(tenant_id,id)
);

CREATE INDEX "idx_outbound_intents_pending" ON "outbound_intents" (connection_id) WHERE status = 'pending';

CREATE TABLE "outbound_attempts" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 intent_id uuid NOT NULL,
 connection_version bigint NOT NULL CHECK(connection_version>0),
 status text NOT NULL CHECK(status IN ('pending','sent','failed','unknown','cancelled')),
 provider_message_id text NULL,
 created_at timestamptz NOT NULL,
 completed_at timestamptz NULL,
 FOREIGN KEY(tenant_id,intent_id) REFERENCES outbound_intents(tenant_id,id)
);

CREATE INDEX "idx_outbound_attempts_intent" ON "outbound_attempts" (tenant_id, intent_id);

CREATE TABLE "messaging_ingress" (
 identity text PRIMARY KEY,
 event_id uuid NOT NULL,
 tenant_id varchar(36) NOT NULL,
 connection_id uuid NOT NULL,
 message_id text NOT NULL,
 external_conversation_key text NOT NULL,
 source_identity text NOT NULL,
 source_revision text NOT NULL,
 reply_to text NOT NULL,
 source_timestamp timestamptz NOT NULL,
 acquisition text NOT NULL,
 purpose text NOT NULL,
 received_at timestamptz NOT NULL,
 outcome text NOT NULL,
 FOREIGN KEY(tenant_id,connection_id) REFERENCES messaging_connections(tenant_id,id)
);

CREATE TABLE "messaging_ingress_quarantine" (
 identity text PRIMARY KEY,
 reason text NOT NULL,
 received_at timestamptz NOT NULL
);

-- Outbox of the conversation context.
CREATE TABLE "conversation_outbox" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_type" character varying(64) NOT NULL,
  "aggregate_id" character varying(36) NOT NULL,
  "payload" jsonb NOT NULL,
  "state" character varying(20) NOT NULL DEFAULT 'pending',
  "attempts" integer NOT NULL DEFAULT 0,
  "fence" bigint NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "created_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "published_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "chk_conversation_outbox_state" CHECK ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying, 'published'::character varying, 'failed'::character varying, 'cancelled'::character varying])::text[]))
);

CREATE INDEX "idx_conversation_outbox_pending" ON "conversation_outbox" ("available_at") WHERE ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying])::text[]));

-- Bot reply proposals (MVP 5 FR-5.2/FR-5.3). A row starts as a durable routing job for one customer message and
-- becomes a proposal tied to its turn, control generation and source (immutable script version or AI run). A
-- proposal whose control generation no longer matches its turn is stale and can never be sent.
CREATE TABLE "messaging_reply_proposals" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "thread_id" uuid NOT NULL,
  "turn_id" uuid NOT NULL,
  "trigger_message_id" uuid NOT NULL,
  "control_generation" bigint NOT NULL,
  "context_revision" bigint NOT NULL,
  "status" character varying(16) NOT NULL,
  "route" character varying(16) NULL,
  "source" character varying(16) NULL,
  "script_version_id" character varying(36) NULL,
  "ai_run_id" character varying(100) NULL,
  "text" text NULL,
  "reason" character varying(64) NULL,
  -- Set when a person asked for this proposal (regenerate); such a proposal is never sent automatically.
  "requested_by" character varying(255) NULL,
  "decided_by" character varying(255) NULL,
  "sent_message_id" uuid NULL,
  -- Whether staff edited the text before sending (status sent only; NULL before this was recorded). Staff-reviewed AI
  -- answers sent unedited count as accepted for the auto-send readiness bar.
  "edited" boolean NULL,
  -- Knowledge sources an AI answer cites (product:<id>, document:<id>, script:<id>, fact:<id>), for staff review.
  "cited_source_ids" jsonb NOT NULL DEFAULT '[]',
  -- The draft message holding this proposal's candidate for review (P6); set while and after it is pending.
  "draft_message_id" uuid NULL,
  "version" bigint NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  -- The bot agent that made this decision (channel routing plan A4); NULL for records older than it.
  "bot_agent_id" uuid NULL,
  -- Token use of the AI run behind the proposal (tenant statistics, EPIC-012). 0 for scripts, handoffs without a run
  -- and rows older than the column; cached tokens are the part of the input the provider served from its prompt cache.
  "ai_input_tokens" bigint NOT NULL DEFAULT 0,
  "ai_output_tokens" bigint NOT NULL DEFAULT 0,
  "ai_cached_input_tokens" bigint NOT NULL DEFAULT 0,
  PRIMARY KEY ("id"),
  CONSTRAINT "messaging_reply_proposals_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "messaging_reply_proposals_turn_fkey" FOREIGN KEY ("tenant_id", "thread_id", "turn_id") REFERENCES "messaging_turns" ("tenant_id", "thread_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_trigger_fkey" FOREIGN KEY ("tenant_id", "trigger_message_id") REFERENCES "messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_draft_fkey" FOREIGN KEY ("tenant_id", "draft_message_id") REFERENCES "messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_sent_fkey" FOREIGN KEY ("tenant_id", "sent_message_id") REFERENCES "messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_status_check" CHECK ((status)::text = ANY ((ARRAY['routing'::character varying, 'pending'::character varying, 'sent'::character varying, 'auto_sent'::character varying, 'discarded'::character varying, 'superseded'::character varying, 'handed_off'::character varying, 'no_candidate'::character varying])::text[])),
  CONSTRAINT "messaging_reply_proposals_route_check" CHECK ((route)::text = ANY ((ARRAY['script'::character varying, 'answer'::character varying, 'clarify'::character varying, 'handoff'::character varying])::text[])),
  CONSTRAINT "messaging_reply_proposals_source_check" CHECK ((source)::text = ANY ((ARRAY['script'::character varying, 'ai'::character varying])::text[])),
  CONSTRAINT "messaging_reply_proposals_script_source_check" CHECK (((source)::text = 'script'::text) = (script_version_id IS NOT NULL)),
  CONSTRAINT "messaging_reply_proposals_candidate_check" CHECK (((status)::text = ANY ((ARRAY['pending'::character varying, 'sent'::character varying, 'auto_sent'::character varying, 'discarded'::character varying])::text[])) <= ((source IS NOT NULL) AND (text IS NOT NULL))),
  CONSTRAINT "messaging_reply_proposals_sent_check" CHECK (((status)::text = ANY ((ARRAY['sent'::character varying, 'auto_sent'::character varying])::text[])) = (sent_message_id IS NOT NULL)),
  CONSTRAINT "messaging_reply_proposals_text_check" CHECK ((char_length(text) >= 1) AND (char_length(text) <= 2000)),
  CONSTRAINT "messaging_reply_proposals_generation_check" CHECK (control_generation > 0),
  CONSTRAINT "messaging_reply_proposals_revision_check" CHECK (context_revision > 0),
  CONSTRAINT "messaging_reply_proposals_version_check" CHECK (version > 0),
  CONSTRAINT "messaging_reply_proposals_citations_check" CHECK ((jsonb_typeof(cited_source_ids) = 'array'::text) AND (jsonb_array_length(cited_source_ids) <= 20)),
  CONSTRAINT "messaging_reply_proposals_tokens_check" CHECK ((ai_input_tokens >= 0) AND (ai_output_tokens >= 0) AND (ai_cached_input_tokens >= 0) AND (ai_cached_input_tokens <= ai_input_tokens))
);

-- Decided AI answers of a tenant, newest first: auto-send readiness and the daily auto-send cap.
CREATE INDEX "idx_messaging_reply_proposals_ai_answers" ON "messaging_reply_proposals" ("tenant_id", "updated_at") WHERE (((source)::text = 'ai'::text) AND ((route)::text = 'answer'::text) AND ((status)::text = ANY ((ARRAY['sent'::character varying, 'auto_sent'::character varying, 'discarded'::character varying])::text[])));

-- Proposals of one turn, newest first.
CREATE INDEX "idx_messaging_reply_proposals_turn" ON "messaging_reply_proposals" ("tenant_id", "turn_id", "id" DESC);

-- At most one live (routing or pending) proposal per turn; a newer customer message supersedes the older one.
-- One proposal per draft message, and the draft's proposal by draft ID.
CREATE UNIQUE INDEX "idx_messaging_reply_proposals_draft" ON "messaging_reply_proposals" ("tenant_id", "draft_message_id") WHERE "draft_message_id" IS NOT NULL;

CREATE UNIQUE INDEX "idx_messaging_reply_proposals_one_live" ON "messaging_reply_proposals" ("tenant_id", "turn_id") WHERE ((status)::text = ANY ((ARRAY['routing'::character varying, 'pending'::character varying])::text[]));

-- An agent is a tenant-scoped actor that can be assigned conversations. A human agent mirrors a tenant member:
-- member_id is the member's user ID (tenant_members.user_id). It has no foreign key on purpose: a removed member's
-- agent stays (disabled) so later assignment history keeps its author. A bot agent points at its bot.
-- review_policy required means the agent's replies wait for staff review (the current suggest mode).
CREATE TABLE "agents" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "type" character varying(16) NOT NULL,
  "member_id" character varying(255) NULL,
  "bot_id" uuid NULL,
  "status" character varying(16) NOT NULL,
  "review_policy" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  -- kind is how the bot produces replies (types.BotKinds): person (a member), ai, script.
  "kind" character varying(32) NOT NULL,
  -- Version of the last bot.changed event applied to a bot agent (0 for human agents and agents never fed by an event);
  -- an older or equal event is ignored, so replays and reordering cannot roll a bot agent back.
  "bot_source_version" bigint NOT NULL DEFAULT 0,
  PRIMARY KEY ("id"),
  CONSTRAINT "agents_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "agents_tenant_member_key" UNIQUE ("tenant_id", "member_id"),
  CONSTRAINT "agents_tenant_bot_key" UNIQUE ("tenant_id", "bot_id"),
  -- Routing agent (EPIC-013 R3): the name shown in settings (empty for human agents, which R7 removes), its team (a
  -- team agent's team, a bot agent's fallback team), the inactivity window of its sessions (E5) and whether it is the
  -- tenant's default agent (new connections and simulator threads).
  "name" character varying(80) NOT NULL DEFAULT '',
  "team_id" uuid NOT NULL,
  "session_inactivity_minutes" integer NOT NULL DEFAULT 1440,
  "is_default" boolean NOT NULL DEFAULT false,
  CONSTRAINT "agents_type_check" CHECK ((type)::text = ANY ((ARRAY['human'::character varying, 'bot'::character varying, 'team'::character varying])::text[])),
  CONSTRAINT "agents_inactivity_check" CHECK (("session_inactivity_minutes" >= 60) AND ("session_inactivity_minutes" <= 10080)),
  -- A team agent (neither member nor bot) has kind team; a routing agent has a name.
  CONSTRAINT "agents_team_kind_check" CHECK (("type" = 'team') = ("kind" = 'team')),
  CONSTRAINT "agents_name_check" CHECK ("type" = 'human' OR char_length("name") BETWEEN 1 AND 80),
  CONSTRAINT "agents_link_check" CHECK ((((type)::text = 'human'::text) = (member_id IS NOT NULL)) AND (((type)::text = 'bot'::text) = (bot_id IS NOT NULL))),
  CONSTRAINT "agents_member_id_check" CHECK (char_length((member_id)::text) >= 1),
  CONSTRAINT "agents_status_check" CHECK ((status)::text = ANY ((ARRAY['active'::character varying, 'disabled'::character varying])::text[])),
  CONSTRAINT "agents_review_policy_check" CHECK ((review_policy)::text = ANY ((ARRAY['none'::character varying, 'required'::character varying])::text[])),
  CONSTRAINT "agents_kind_check" CHECK ((kind)::text = ANY ((ARRAY['person'::character varying, 'ai'::character varying, 'script'::character varying, 'team'::character varying])::text[])),
  CONSTRAINT "agents_kind_type_check" CHECK ((((type)::text = 'human'::text) = ((kind)::text = 'person'::text)))
);

-- A team is a named group of agents with a shared queue. is_default marks the tenant's "Sales" team that every
-- member joins.
CREATE TABLE "teams" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(80) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "teams_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "teams_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))
);

CREATE UNIQUE INDEX "uq_teams_tenant_default" ON "teams" ("tenant_id") WHERE is_default;

-- One default agent per tenant (EPIC-013 R3): the agent of new connections and simulator threads.
CREATE UNIQUE INDEX "uq_agents_tenant_default" ON "agents" ("tenant_id") WHERE "is_default";

ALTER TABLE "agents" ADD CONSTRAINT "agents_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;

CREATE TABLE "team_agents" (
  "tenant_id" character varying(36) NOT NULL,
  "team_id" uuid NOT NULL,
  "agent_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "team_id", "agent_id"),
  CONSTRAINT "team_agents_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "team_agents_agent_fkey" FOREIGN KEY ("tenant_id", "agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);

CREATE INDEX "idx_team_agents_agent" ON "team_agents" ("tenant_id", "agent_id");

-- A team's members (EPIC-013 R2, D7): tenant members by their user ID (tenant_members.user_id, another bounded
-- context, so no foreign key). A person may be in several teams; the default team holds every current member.
-- Written together with team_agents until R7 drops it.
CREATE TABLE "team_members" (
  "tenant_id" character varying(36) NOT NULL,
  "team_id" uuid NOT NULL,
  "member_id" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "team_id", "member_id"),
  CONSTRAINT "team_members_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);

CREATE INDEX "idx_team_members_member" ON "team_members" ("tenant_id", "member_id");

-- An inbox groups channel connections under one routing rule: a new conversation goes to first_agent_id (the bot
-- agent while the tenant reply mode is not off), otherwise straight to fallback_team_id's queue (assumed answer to
-- owner question Q5). is_default marks the inbox that receives every new connection of the tenant.
CREATE TABLE "inboxes" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(80) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "first_agent_id" uuid NULL,
  "fallback_team_id" uuid NOT NULL,
  -- Minutes without activity after which an open turn of this inbox closes (P7b, owner decision Q7; default 24 h).
  "turn_inactivity_minutes" integer NOT NULL DEFAULT 1440,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "inboxes_inactivity_check" CHECK (("turn_inactivity_minutes" >= 60) AND ("turn_inactivity_minutes" <= 10080)),
  CONSTRAINT "inboxes_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "inboxes_first_agent_fkey" FOREIGN KEY ("tenant_id", "first_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "inboxes_fallback_team_fkey" FOREIGN KEY ("tenant_id", "fallback_team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "inboxes_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))
);

CREATE UNIQUE INDEX "uq_inboxes_tenant_default" ON "inboxes" ("tenant_id") WHERE is_default;

-- A channel connection belongs to at most one inbox (primary key on connection_id). Disconnecting removes it.
CREATE TABLE "inbox_connections" (
  "tenant_id" character varying(36) NOT NULL,
  "inbox_id" uuid NOT NULL,
  "connection_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("connection_id"),
  CONSTRAINT "inbox_connections_inbox_fkey" FOREIGN KEY ("tenant_id", "inbox_id") REFERENCES "inboxes" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "inbox_connections_connection_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "messaging_connections" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);

CREATE INDEX "idx_inbox_connections_inbox" ON "inbox_connections" ("tenant_id", "inbox_id");

-- The agent a channel connection routes new threads to (EPIC-013 R3, D2). A connection without a row resolves to the
-- tenant's default agent; the row is kept when the connection is disconnected, so a reconnect keeps its agent.
CREATE TABLE "connection_agents" (
  "connection_id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "agent_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("connection_id"),
  CONSTRAINT "connection_agents_connection_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "messaging_connections" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "connection_agents_agent_fkey" FOREIGN KEY ("tenant_id", "agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION
);

CREATE INDEX "idx_connection_agents_agent" ON "connection_agents" ("tenant_id", "agent_id");

-- Turn assignment (P3): tenant-scoped references from messaging_turns into the agent model.
ALTER TABLE "messaging_turns" ADD CONSTRAINT "messaging_turns_assignee_agent_fkey" FOREIGN KEY ("tenant_id", "assignee_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;

ALTER TABLE "messaging_turns" ADD CONSTRAINT "messaging_turns_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;

ALTER TABLE "messaging_turns" ADD CONSTRAINT "messaging_turns_inbox_fkey" FOREIGN KEY ("tenant_id", "inbox_id") REFERENCES "inboxes" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;

-- Open turns by assigned agent (an agent's work list) and by team queue (unassigned open turns of a team).
CREATE INDEX "idx_messaging_turns_open_agent" ON "messaging_turns" ("tenant_id", "assignee_agent_id") WHERE "lifecycle" = 'open' AND "assignee_agent_id" IS NOT NULL;

CREATE INDEX "idx_messaging_turns_open_team_queue" ON "messaging_turns" ("tenant_id", "team_id") WHERE "lifecycle" = 'open' AND "assignee_agent_id" IS NULL;

-- Message author (P6): tenant-scoped reference into the agent model.
ALTER TABLE "messaging_messages" ADD CONSTRAINT "messaging_messages_author_agent_fkey" FOREIGN KEY ("tenant_id", "author_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;

ALTER TABLE "messaging_reply_proposals" ADD CONSTRAINT "messaging_reply_proposals_bot_agent_fkey" FOREIGN KEY ("tenant_id", "bot_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;

-- Tenant statistics rollup (EPIC-012). Derived data: the stats worker recomputes whole hours from the conversation tables
-- above and may rewrite these tables at any time; they are never a source of truth and nothing else writes them. A
-- dimension without a value (a simulator thread has no connection, an inbound message has no bot) uses the nil UUID so it
-- can sit in the primary key. bucket_hour is a UTC hour boundary.
CREATE TABLE "stats_hourly" (
  "tenant_id" character varying(36) NOT NULL,
  "bucket_hour" timestamptz NOT NULL,
  "connection_id" uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  "bot_agent_id" uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  -- Messages by creation hour; drafts are not messages. failed_messages are outbound with delivery_status failed.
  "inbound_messages" bigint NOT NULL DEFAULT 0,
  "outbound_messages" bigint NOT NULL DEFAULT 0,
  "failed_messages" bigint NOT NULL DEFAULT 0,
  -- Threads created in the hour (new customers) and turns (sessions) closed in the hour.
  "new_conversations" bigint NOT NULL DEFAULT 0,
  "closed_conversations" bigint NOT NULL DEFAULT 0,
  -- Reply proposals by creation hour: handed to staff, and AI answers sent (auto_sent included), sent without staff,
  -- discarded by staff, failed to run, or held for staff review by a guardrail (internal id in text, playbook rule).
  -- ai_held is an approximation: the AI service does not persist guardrail verdicts.
  "handoffs" bigint NOT NULL DEFAULT 0,
  "ai_sent" bigint NOT NULL DEFAULT 0,
  "ai_auto_sent" bigint NOT NULL DEFAULT 0,
  "ai_discarded" bigint NOT NULL DEFAULT 0,
  "ai_errors" bigint NOT NULL DEFAULT 0,
  "ai_held" bigint NOT NULL DEFAULT 0,
  -- First reply time: for each turn whose first staff or bot reply fell in the hour, the milliseconds from its first
  -- customer message; stored as sum and count so any range averages exactly.
  "first_response_ms_sum" bigint NOT NULL DEFAULT 0,
  "first_response_count" bigint NOT NULL DEFAULT 0,
  "ai_input_tokens" bigint NOT NULL DEFAULT 0,
  "ai_output_tokens" bigint NOT NULL DEFAULT 0,
  "ai_cached_input_tokens" bigint NOT NULL DEFAULT 0,
  PRIMARY KEY ("tenant_id", "bucket_hour", "connection_id", "bot_agent_id"),
  CONSTRAINT "stats_hourly_counts_check" CHECK ((inbound_messages >= 0) AND (outbound_messages >= 0) AND (failed_messages >= 0) AND (new_conversations >= 0) AND (closed_conversations >= 0) AND (handoffs >= 0) AND (ai_sent >= 0) AND (ai_auto_sent >= 0) AND (ai_discarded >= 0) AND (ai_errors >= 0) AND (ai_held >= 0) AND (first_response_ms_sum >= 0) AND (first_response_count >= 0) AND (ai_input_tokens >= 0) AND (ai_output_tokens >= 0) AND (ai_cached_input_tokens >= 0))
);

-- Customers (threads) that wrote at least one message in the hour, so any range counts distinct customers exactly.
CREATE TABLE "stats_active_customers" (
  "tenant_id" character varying(36) NOT NULL,
  "bucket_hour" timestamptz NOT NULL,
  "thread_id" uuid NOT NULL,
  "connection_id" uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  PRIMARY KEY ("tenant_id", "bucket_hour", "thread_id")
);

-- How far the stats worker has rolled up: hours before rolled_through are final apart from a lookback the next run
-- recomputes.
CREATE TABLE "stats_rollup_state" (
  "name" character varying(32) NOT NULL,
  "rolled_through" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("name")
);

-- The rollup scans a recent window of each source by time. BRIN keeps the write cost of these append-ordered columns
-- negligible; turns are scanned by closing time on a small partial index.
CREATE INDEX "idx_messaging_messages_created_brin" ON "messaging_messages" USING brin ("created_at");
CREATE INDEX "idx_messaging_threads_created_brin" ON "messaging_threads" USING brin ("created_at");
CREATE INDEX "idx_messaging_reply_proposals_created_brin" ON "messaging_reply_proposals" USING brin ("created_at");
CREATE INDEX "idx_messaging_turns_closed_at" ON "messaging_turns" ("closed_at") WHERE "closed_at" IS NOT NULL;
