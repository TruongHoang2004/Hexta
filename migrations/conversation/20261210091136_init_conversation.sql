-- Create "conversation_outbox" table
CREATE TABLE "public"."conversation_outbox" (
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
  CONSTRAINT "chk_conversation_outbox_state" CHECK ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text, ('published'::character varying)::text, ('failed'::character varying)::text, ('cancelled'::character varying)::text]))
);
-- Create index "idx_conversation_outbox_pending" to table: "conversation_outbox"
CREATE INDEX "idx_conversation_outbox_pending" ON "public"."conversation_outbox" ("available_at") WHERE ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text]));
-- Create "messaging_connections" table
CREATE TABLE "public"."messaging_connections" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "version" bigint NOT NULL,
  "platform" text NOT NULL,
  "account_id" text NOT NULL,
  "enabled" boolean NOT NULL,
  "account_name" text NOT NULL DEFAULT '',
  "account_username" text NOT NULL DEFAULT '',
  "status" text NOT NULL DEFAULT 'active',
  "last_error_code" text NULL,
  "last_error_message" text NULL,
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "channel_id" uuid NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "messaging_connections_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "messaging_connections_status_check" CHECK (status = ANY (ARRAY['active'::text, 'paused'::text, 'disconnected'::text, 'auth_expired'::text])),
  CONSTRAINT "messaging_connections_version_check" CHECK (version > 0)
);
-- Create index "idx_messaging_connections_tenant" to table: "messaging_connections"
CREATE INDEX "idx_messaging_connections_tenant" ON "public"."messaging_connections" ("tenant_id", "platform");
-- Create index "uq_messaging_connections_active_page" to table: "messaging_connections"
CREATE UNIQUE INDEX "uq_messaging_connections_active_page" ON "public"."messaging_connections" ("platform", "account_id") WHERE (status <> 'disconnected'::text);
-- Create "messaging_conversation_views" table
CREATE TABLE "public"."messaging_conversation_views" (
  "tenant_id" character varying(36) NOT NULL,
  "thread_id" uuid NOT NULL,
  "external_key" character varying(120) NOT NULL,
  "display_name" character varying(120) NOT NULL,
  "thread_created_at" timestamptz NOT NULL,
  "thread_updated_at" timestamptz NOT NULL,
  "connection_id" uuid NULL,
  "recipient_id" text NULL,
  "turn_id" uuid NOT NULL,
  "lifecycle" character varying(16) NOT NULL,
  "control" character varying(16) NOT NULL,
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
  PRIMARY KEY ("tenant_id", "thread_id"),
  CONSTRAINT "messaging_conversation_views_control_check" CHECK ((control)::text = ANY ((ARRAY['system'::character varying, 'sales'::character varying])::text[])),
  CONSTRAINT "messaging_conversation_views_lifecycle_check" CHECK ((lifecycle)::text = ANY ((ARRAY['open'::character varying, 'closed'::character varying])::text[]))
);
-- Create index "idx_messaging_conversation_views_assignee" to table: "messaging_conversation_views"
CREATE INDEX "idx_messaging_conversation_views_assignee" ON "public"."messaging_conversation_views" ("tenant_id", "assignee_id", "thread_id" DESC);
-- Create index "idx_messaging_conversation_views_list" to table: "messaging_conversation_views"
CREATE INDEX "idx_messaging_conversation_views_list" ON "public"."messaging_conversation_views" ("tenant_id", "thread_id" DESC);
-- Create index "idx_messaging_conversation_views_waiting" to table: "messaging_conversation_views"
CREATE INDEX "idx_messaging_conversation_views_waiting" ON "public"."messaging_conversation_views" ("tenant_id", "thread_id" DESC) WHERE (((lifecycle)::text = 'open'::text) AND (assignee_id IS NULL) AND (((control)::text = 'sales'::text) OR review_pending));
-- Create "messaging_ingress_quarantine" table
CREATE TABLE "public"."messaging_ingress_quarantine" (
  "identity" text NOT NULL,
  "reason" text NOT NULL,
  "received_at" timestamptz NOT NULL,
  PRIMARY KEY ("identity")
);
-- Create "teams" table
CREATE TABLE "public"."teams" (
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
-- Create index "uq_teams_tenant_default" to table: "teams"
CREATE UNIQUE INDEX "uq_teams_tenant_default" ON "public"."teams" ("tenant_id") WHERE is_default;
-- Create "agents" table
CREATE TABLE "public"."agents" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "type" character varying(16) NOT NULL,
  "member_id" character varying(255) NULL,
  "bot_id" uuid NULL,
  "status" character varying(16) NOT NULL,
  "review_policy" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "kind" character varying(32) NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "agents_tenant_bot_key" UNIQUE ("tenant_id", "bot_id"),
  CONSTRAINT "agents_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "agents_tenant_member_key" UNIQUE ("tenant_id", "member_id"),
  CONSTRAINT "agents_kind_check" CHECK ((kind)::text = ANY (ARRAY[('person'::character varying)::text, ('ai'::character varying)::text, ('script'::character varying)::text, ('team'::character varying)::text])),
  CONSTRAINT "agents_kind_type_check" CHECK (((type)::text = 'human'::text) = ((kind)::text = 'person'::text)),
  CONSTRAINT "agents_link_check" CHECK ((((type)::text = 'human'::text) = (member_id IS NOT NULL)) AND (((type)::text = 'bot'::text) = (bot_id IS NOT NULL))),
  CONSTRAINT "agents_member_id_check" CHECK (char_length((member_id)::text) >= 1),
  CONSTRAINT "agents_review_policy_check" CHECK ((review_policy)::text = ANY (ARRAY[('none'::character varying)::text, ('required'::character varying)::text])),
  CONSTRAINT "agents_status_check" CHECK ((status)::text = ANY (ARRAY[('active'::character varying)::text, ('disabled'::character varying)::text])),
  CONSTRAINT "agents_type_check" CHECK ((type)::text = ANY (ARRAY[('human'::character varying)::text, ('bot'::character varying)::text]))
);
-- Create "inboxes" table
CREATE TABLE "public"."inboxes" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(80) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "first_agent_id" uuid NULL,
  "fallback_team_id" uuid NOT NULL,
  "turn_inactivity_minutes" integer NOT NULL DEFAULT 1440,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "inboxes_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "inboxes_fallback_team_fkey" FOREIGN KEY ("tenant_id", "fallback_team_id") REFERENCES "public"."teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "inboxes_first_agent_fkey" FOREIGN KEY ("tenant_id", "first_agent_id") REFERENCES "public"."agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "inboxes_inactivity_check" CHECK ((turn_inactivity_minutes >= 60) AND (turn_inactivity_minutes <= 10080)),
  CONSTRAINT "inboxes_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))
);
-- Create index "uq_inboxes_tenant_default" to table: "inboxes"
CREATE UNIQUE INDEX "uq_inboxes_tenant_default" ON "public"."inboxes" ("tenant_id") WHERE is_default;
-- Create "inbox_connections" table
CREATE TABLE "public"."inbox_connections" (
  "tenant_id" character varying(36) NOT NULL,
  "inbox_id" uuid NOT NULL,
  "connection_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("connection_id"),
  CONSTRAINT "inbox_connections_connection_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "public"."messaging_connections" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "inbox_connections_inbox_fkey" FOREIGN KEY ("tenant_id", "inbox_id") REFERENCES "public"."inboxes" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_inbox_connections_inbox" to table: "inbox_connections"
CREATE INDEX "idx_inbox_connections_inbox" ON "public"."inbox_connections" ("tenant_id", "inbox_id");
-- Create "messaging_ingress" table
CREATE TABLE "public"."messaging_ingress" (
  "identity" text NOT NULL,
  "event_id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "connection_id" uuid NOT NULL,
  "message_id" text NOT NULL,
  "external_conversation_key" text NOT NULL,
  "source_identity" text NOT NULL,
  "source_revision" text NOT NULL,
  "reply_to" text NOT NULL,
  "source_timestamp" timestamptz NOT NULL,
  "acquisition" text NOT NULL,
  "purpose" text NOT NULL,
  "received_at" timestamptz NOT NULL,
  "outcome" text NOT NULL,
  PRIMARY KEY ("identity"),
  CONSTRAINT "messaging_ingress_tenant_id_connection_id_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "public"."messaging_connections" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION
);
-- Create "messaging_threads" table
CREATE TABLE "public"."messaging_threads" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "external_key" character varying(120) NOT NULL,
  "display_name" character varying(120) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "connection_id" uuid NULL,
  "recipient_id" text NULL,
  "avatar_media_id" uuid NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "messaging_threads_tenant_id_external_key_key" UNIQUE ("tenant_id", "external_key"),
  CONSTRAINT "messaging_threads_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "messaging_threads_connection_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "public"."messaging_connections" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_threads_check" CHECK ((connection_id IS NULL) = (recipient_id IS NULL)),
  CONSTRAINT "messaging_threads_recipient_id_check" CHECK ((char_length(recipient_id) >= 1) AND (char_length(recipient_id) <= 255))
);
-- Create index "idx_messaging_threads_list" to table: "messaging_threads"
CREATE INDEX "idx_messaging_threads_list" ON "public"."messaging_threads" ("tenant_id", "id" DESC);
-- Create "messaging_turns" table
CREATE TABLE "public"."messaging_turns" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "thread_id" uuid NOT NULL,
  "lifecycle" character varying(16) NOT NULL,
  "assignee_id" character varying(255) NULL,
  "control" character varying(16) NOT NULL,
  "needs_human" boolean NOT NULL DEFAULT false,
  "context_revision" bigint NOT NULL,
  "control_generation" bigint NOT NULL,
  "version" bigint NOT NULL,
  "last_activity_at" timestamptz NOT NULL,
  "needs_human_reason" character varying(32) NULL,
  "customer_intent" character varying(16) NULL,
  "closed_at" timestamptz NULL,
  "review_pending" boolean NOT NULL DEFAULT false,
  "close_cause" character varying(16) NULL,
  "closed_by" character varying(255) NULL,
  "outcome" character varying(32) NULL,
  "note" text NULL,
  "last_handler_id" character varying(255) NULL,
  "assignee_agent_id" uuid NULL,
  "team_id" uuid NULL,
  "inbox_id" uuid NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "messaging_turns_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "messaging_turns_tenant_id_thread_id_id_key" UNIQUE ("tenant_id", "thread_id", "id"),
  CONSTRAINT "messaging_turns_assignee_agent_fkey" FOREIGN KEY ("tenant_id", "assignee_agent_id") REFERENCES "public"."agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_turns_inbox_fkey" FOREIGN KEY ("tenant_id", "inbox_id") REFERENCES "public"."inboxes" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_turns_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "public"."teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_turns_tenant_id_thread_id_fkey" FOREIGN KEY ("tenant_id", "thread_id") REFERENCES "public"."messaging_threads" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_turns_close_cause_check" CHECK ((close_cause)::text = ANY ((ARRAY['expired'::character varying, 'closed_manually'::character varying])::text[])),
  CONSTRAINT "messaging_turns_close_lifecycle_check" CHECK (((lifecycle)::text = 'closed'::text) = (close_cause IS NOT NULL)),
  CONSTRAINT "messaging_turns_closed_at_check" CHECK (((lifecycle)::text = 'closed'::text) = (closed_at IS NOT NULL)),
  CONSTRAINT "messaging_turns_context_revision_check" CHECK (context_revision > 0),
  CONSTRAINT "messaging_turns_control_check" CHECK ((control)::text = ANY ((ARRAY['system'::character varying, 'sales'::character varying])::text[])),
  CONSTRAINT "messaging_turns_control_generation_check" CHECK (control_generation > 0),
  CONSTRAINT "messaging_turns_customer_intent_check" CHECK ((customer_intent)::text = ANY ((ARRAY['purchase'::character varying, 'after_sales'::character varying, 'information'::character varying])::text[])),
  CONSTRAINT "messaging_turns_lifecycle_check" CHECK ((lifecycle)::text = ANY ((ARRAY['open'::character varying, 'closed'::character varying])::text[])),
  CONSTRAINT "messaging_turns_manual_close_check" CHECK (((close_cause)::text IS DISTINCT FROM 'closed_manually'::text) OR ((closed_by IS NOT NULL) AND (outcome IS NOT NULL))),
  CONSTRAINT "messaging_turns_needs_human_reason_check" CHECK ((needs_human_reason)::text = ANY ((ARRAY['customer_requested_staff'::character varying, 'insufficient_information'::character varying, 'ai_error'::character varying, 'business_review'::character varying, 'staff_handoff'::character varying, 'bot_off'::character varying])::text[])),
  CONSTRAINT "messaging_turns_note_check" CHECK (char_length(note) <= 1000),
  CONSTRAINT "messaging_turns_outcome_check" CHECK ((outcome)::text = ANY ((ARRAY['order_placed'::character varying, 'consulted'::character varying, 'price_inquiry'::character varying, 'complaint'::character varying, 'no_response'::character varying, 'other'::character varying])::text[])),
  CONSTRAINT "messaging_turns_review_pending_check" CHECK ((NOT review_pending) OR (((lifecycle)::text = 'open'::text) AND ((control)::text = 'system'::text) AND (assignee_id IS NULL) AND (NOT needs_human))),
  CONSTRAINT "messaging_turns_version_check" CHECK (version > 0)
);
-- Create index "idx_messaging_one_open_turn" to table: "messaging_turns"
CREATE UNIQUE INDEX "idx_messaging_one_open_turn" ON "public"."messaging_turns" ("tenant_id", "thread_id") WHERE ((lifecycle)::text = 'open'::text);
-- Create index "idx_messaging_turn_assignment" to table: "messaging_turns"
CREATE INDEX "idx_messaging_turn_assignment" ON "public"."messaging_turns" ("tenant_id", "assignee_id", "thread_id") WHERE ((lifecycle)::text = 'open'::text);
-- Create index "idx_messaging_turn_expiry" to table: "messaging_turns"
CREATE INDEX "idx_messaging_turn_expiry" ON "public"."messaging_turns" ("last_activity_at") WHERE (((lifecycle)::text = 'open'::text) AND (needs_human = false));
-- Create index "idx_messaging_turns_open_agent" to table: "messaging_turns"
CREATE INDEX "idx_messaging_turns_open_agent" ON "public"."messaging_turns" ("tenant_id", "assignee_agent_id") WHERE (((lifecycle)::text = 'open'::text) AND (assignee_agent_id IS NOT NULL));
-- Create index "idx_messaging_turns_open_team_queue" to table: "messaging_turns"
CREATE INDEX "idx_messaging_turns_open_team_queue" ON "public"."messaging_turns" ("tenant_id", "team_id") WHERE (((lifecycle)::text = 'open'::text) AND (assignee_agent_id IS NULL));
-- Create "messaging_messages" table
CREATE TABLE "public"."messaging_messages" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "thread_id" uuid NOT NULL,
  "turn_id" uuid NOT NULL,
  "direction" character varying(16) NOT NULL,
  "actor_id" character varying(255) NOT NULL,
  "body" text NOT NULL,
  "request_key" uuid NOT NULL,
  "request_hash" character varying(64) NOT NULL,
  "status" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "content_type" text NOT NULL DEFAULT 'text',
  "placeholder_meta" jsonb NULL,
  "delivery_status" text NOT NULL DEFAULT 'received',
  "delivery_error_reason" text NULL,
  "author_agent_id" uuid NULL,
  "draft_state" character varying(16) NOT NULL DEFAULT 'none',
  "cited_source_ids" jsonb NOT NULL DEFAULT '[]',
  PRIMARY KEY ("id"),
  CONSTRAINT "messaging_messages_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "messaging_messages_tenant_id_request_key_key" UNIQUE ("tenant_id", "request_key"),
  CONSTRAINT "messaging_messages_author_agent_fkey" FOREIGN KEY ("tenant_id", "author_agent_id") REFERENCES "public"."agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_messages_tenant_id_thread_id_turn_id_fkey" FOREIGN KEY ("tenant_id", "thread_id", "turn_id") REFERENCES "public"."messaging_turns" ("tenant_id", "thread_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_messages_body_check" CHECK (char_length(body) <= 4000),
  CONSTRAINT "messaging_messages_body_content_check" CHECK ((content_type = ANY (ARRAY['unsupported_media'::text, 'media'::text])) OR (char_length(body) >= 1)),
  CONSTRAINT "messaging_messages_cited_source_ids_check" CHECK ((jsonb_typeof(cited_source_ids) = 'array'::text) AND (jsonb_array_length(cited_source_ids) <= 20)),
  CONSTRAINT "messaging_messages_content_type_check" CHECK (content_type = ANY (ARRAY['text'::text, 'unsupported_media'::text, 'media'::text])),
  CONSTRAINT "messaging_messages_delivery_status_check" CHECK (delivery_status = ANY (ARRAY['received'::text, 'sending'::text, 'sent'::text, 'failed'::text, 'unknown'::text])),
  CONSTRAINT "messaging_messages_direction_check" CHECK ((direction)::text = ANY ((ARRAY['inbound'::character varying, 'outbound'::character varying])::text[])),
  CONSTRAINT "messaging_messages_draft_check" CHECK (((status)::text = 'draft'::text) = ((draft_state)::text <> 'none'::text)),
  CONSTRAINT "messaging_messages_draft_state_check" CHECK ((draft_state)::text = ANY ((ARRAY['none'::character varying, 'pending'::character varying, 'approved'::character varying, 'rejected'::character varying])::text[])),
  CONSTRAINT "messaging_messages_status_check" CHECK ((status)::text = ANY ((ARRAY['simulated'::character varying, 'received'::character varying, 'channel'::character varying, 'draft'::character varying])::text[]))
);
-- Create index "idx_messaging_messages_history" to table: "messaging_messages"
CREATE INDEX "idx_messaging_messages_history" ON "public"."messaging_messages" ("tenant_id", "thread_id", "id" DESC);
-- Create index "idx_messaging_messages_one_pending_draft" to table: "messaging_messages"
CREATE UNIQUE INDEX "idx_messaging_messages_one_pending_draft" ON "public"."messaging_messages" ("tenant_id", "turn_id") WHERE ((draft_state)::text = 'pending'::text);
-- Create index "idx_messaging_messages_turn" to table: "messaging_messages"
CREATE INDEX "idx_messaging_messages_turn" ON "public"."messaging_messages" ("tenant_id", "turn_id", "id");
-- Create "messaging_message_attachments" table
CREATE TABLE "public"."messaging_message_attachments" (
  "tenant_id" character varying(36) NOT NULL,
  "message_id" uuid NOT NULL,
  "position" smallint NOT NULL,
  "media_id" uuid NOT NULL,
  "kind" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "message_id", "position"),
  CONSTRAINT "messaging_message_attachments_tenant_id_message_id_fkey" FOREIGN KEY ("tenant_id", "message_id") REFERENCES "public"."messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "messaging_message_attachments_kind_check" CHECK ((kind)::text = ANY ((ARRAY['image'::character varying, 'video'::character varying, 'file'::character varying])::text[])),
  CONSTRAINT "messaging_message_attachments_position_check" CHECK (("position" >= 0) AND ("position" <= 9))
);
-- Create index "idx_messaging_message_attachments_media" to table: "messaging_message_attachments"
CREATE INDEX "idx_messaging_message_attachments_media" ON "public"."messaging_message_attachments" ("tenant_id", "media_id");
-- Create "messaging_reply_proposals" table
CREATE TABLE "public"."messaging_reply_proposals" (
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
  "requested_by" character varying(255) NULL,
  "decided_by" character varying(255) NULL,
  "sent_message_id" uuid NULL,
  "edited" boolean NULL,
  "cited_source_ids" jsonb NOT NULL DEFAULT '[]',
  "draft_message_id" uuid NULL,
  "version" bigint NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "bot_agent_id" uuid NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "messaging_reply_proposals_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "messaging_reply_proposals_bot_agent_fkey" FOREIGN KEY ("tenant_id", "bot_agent_id") REFERENCES "public"."agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_draft_fkey" FOREIGN KEY ("tenant_id", "draft_message_id") REFERENCES "public"."messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_sent_fkey" FOREIGN KEY ("tenant_id", "sent_message_id") REFERENCES "public"."messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_trigger_fkey" FOREIGN KEY ("tenant_id", "trigger_message_id") REFERENCES "public"."messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_turn_fkey" FOREIGN KEY ("tenant_id", "thread_id", "turn_id") REFERENCES "public"."messaging_turns" ("tenant_id", "thread_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_candidate_check" CHECK (((status)::text = ANY (ARRAY[('pending'::character varying)::text, ('sent'::character varying)::text, ('auto_sent'::character varying)::text, ('discarded'::character varying)::text])) <= ((source IS NOT NULL) AND (text IS NOT NULL))),
  CONSTRAINT "messaging_reply_proposals_citations_check" CHECK ((jsonb_typeof(cited_source_ids) = 'array'::text) AND (jsonb_array_length(cited_source_ids) <= 20)),
  CONSTRAINT "messaging_reply_proposals_generation_check" CHECK (control_generation > 0),
  CONSTRAINT "messaging_reply_proposals_revision_check" CHECK (context_revision > 0),
  CONSTRAINT "messaging_reply_proposals_route_check" CHECK ((route)::text = ANY (ARRAY[('script'::character varying)::text, ('answer'::character varying)::text, ('clarify'::character varying)::text, ('handoff'::character varying)::text])),
  CONSTRAINT "messaging_reply_proposals_script_source_check" CHECK (((source)::text = 'script'::text) = (script_version_id IS NOT NULL)),
  CONSTRAINT "messaging_reply_proposals_sent_check" CHECK (((status)::text = ANY (ARRAY[('sent'::character varying)::text, ('auto_sent'::character varying)::text])) = (sent_message_id IS NOT NULL)),
  CONSTRAINT "messaging_reply_proposals_source_check" CHECK ((source)::text = ANY (ARRAY[('script'::character varying)::text, ('ai'::character varying)::text])),
  CONSTRAINT "messaging_reply_proposals_status_check" CHECK ((status)::text = ANY (ARRAY[('routing'::character varying)::text, ('pending'::character varying)::text, ('sent'::character varying)::text, ('auto_sent'::character varying)::text, ('discarded'::character varying)::text, ('superseded'::character varying)::text, ('handed_off'::character varying)::text, ('no_candidate'::character varying)::text])),
  CONSTRAINT "messaging_reply_proposals_text_check" CHECK ((char_length(text) >= 1) AND (char_length(text) <= 2000)),
  CONSTRAINT "messaging_reply_proposals_version_check" CHECK (version > 0)
);
-- Create index "idx_messaging_reply_proposals_ai_answers" to table: "messaging_reply_proposals"
CREATE INDEX "idx_messaging_reply_proposals_ai_answers" ON "public"."messaging_reply_proposals" ("tenant_id", "updated_at") WHERE (((source)::text = 'ai'::text) AND ((route)::text = 'answer'::text) AND ((status)::text = ANY (ARRAY[('sent'::character varying)::text, ('auto_sent'::character varying)::text, ('discarded'::character varying)::text])));
-- Create index "idx_messaging_reply_proposals_draft" to table: "messaging_reply_proposals"
CREATE UNIQUE INDEX "idx_messaging_reply_proposals_draft" ON "public"."messaging_reply_proposals" ("tenant_id", "draft_message_id") WHERE (draft_message_id IS NOT NULL);
-- Create index "idx_messaging_reply_proposals_one_live" to table: "messaging_reply_proposals"
CREATE UNIQUE INDEX "idx_messaging_reply_proposals_one_live" ON "public"."messaging_reply_proposals" ("tenant_id", "turn_id") WHERE ((status)::text = ANY (ARRAY[('routing'::character varying)::text, ('pending'::character varying)::text]));
-- Create index "idx_messaging_reply_proposals_turn" to table: "messaging_reply_proposals"
CREATE INDEX "idx_messaging_reply_proposals_turn" ON "public"."messaging_reply_proposals" ("tenant_id", "turn_id", "id" DESC);
-- Create "messaging_uploads" table
CREATE TABLE "public"."messaging_uploads" (
  "tenant_id" character varying(36) NOT NULL,
  "media_id" uuid NOT NULL,
  "turn_id" uuid NOT NULL,
  "actor_id" character varying(255) NOT NULL,
  "kind" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "media_id"),
  CONSTRAINT "messaging_uploads_tenant_id_turn_id_fkey" FOREIGN KEY ("tenant_id", "turn_id") REFERENCES "public"."messaging_turns" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_uploads_kind_check" CHECK ((kind)::text = ANY ((ARRAY['image'::character varying, 'video'::character varying, 'file'::character varying])::text[]))
);
-- Create "outbound_intents" table
CREATE TABLE "public"."outbound_intents" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "connection_id" uuid NOT NULL,
  "message_id" uuid NOT NULL,
  "client_message_id" text NOT NULL,
  "request_hash" character varying(64) NOT NULL,
  "recipient_id" text NOT NULL,
  "status" text NOT NULL,
  "error_category" text NULL,
  "error_code" text NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "outbound_intents_tenant_id_client_message_id_key" UNIQUE ("tenant_id", "client_message_id"),
  CONSTRAINT "outbound_intents_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "outbound_intents_tenant_id_connection_id_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "public"."messaging_connections" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "outbound_intents_tenant_id_message_id_fkey" FOREIGN KEY ("tenant_id", "message_id") REFERENCES "public"."messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "outbound_intents_status_check" CHECK (status = ANY (ARRAY['pending'::text, 'sent'::text, 'failed'::text, 'unknown'::text, 'cancelled'::text]))
);
-- Create index "idx_outbound_intents_pending" to table: "outbound_intents"
CREATE INDEX "idx_outbound_intents_pending" ON "public"."outbound_intents" ("connection_id") WHERE (status = 'pending'::text);
-- Create "outbound_attempts" table
CREATE TABLE "public"."outbound_attempts" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "intent_id" uuid NOT NULL,
  "connection_version" bigint NOT NULL,
  "status" text NOT NULL,
  "provider_message_id" text NULL,
  "created_at" timestamptz NOT NULL,
  "completed_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "outbound_attempts_tenant_id_intent_id_fkey" FOREIGN KEY ("tenant_id", "intent_id") REFERENCES "public"."outbound_intents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "outbound_attempts_connection_version_check" CHECK (connection_version > 0),
  CONSTRAINT "outbound_attempts_status_check" CHECK (status = ANY (ARRAY['pending'::text, 'sent'::text, 'failed'::text, 'unknown'::text, 'cancelled'::text]))
);
-- Create index "idx_outbound_attempts_intent" to table: "outbound_attempts"
CREATE INDEX "idx_outbound_attempts_intent" ON "public"."outbound_attempts" ("tenant_id", "intent_id");
-- Create "team_agents" table
CREATE TABLE "public"."team_agents" (
  "tenant_id" character varying(36) NOT NULL,
  "team_id" uuid NOT NULL,
  "agent_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "team_id", "agent_id"),
  CONSTRAINT "team_agents_agent_fkey" FOREIGN KEY ("tenant_id", "agent_id") REFERENCES "public"."agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "team_agents_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "public"."teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_team_agents_agent" to table: "team_agents"
CREATE INDEX "idx_team_agents_agent" ON "public"."team_agents" ("tenant_id", "agent_id");
