-- Desired schema of the bot runtime service database (hexta_bot), DDD separation plan phase 4. It owns the fifteen bot,
-- playbook, script and knowledge tables moved out of the API database and its own outbox. There are no foreign keys to
-- other contexts: tenants and members are validated through the workspace directory, and the Conversation context keeps
-- its Agent projection from bot events.
-- Outbox of the bot runtime context.
CREATE TABLE "bot_outbox" (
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
  CONSTRAINT "chk_bot_outbox_state" CHECK ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying, 'published'::character varying, 'failed'::character varying, 'cancelled'::character varying])::text[]))
);

CREATE INDEX "idx_bot_outbox_pending" ON "bot_outbox" ("available_at") WHERE ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying])::text[]));

-- Bot reply scripts (MVP 5). A script has at most one active version pointer; versions are never deleted so
-- proposals can keep their source version. A version's content is frozen from its first activation (published_at).
CREATE TABLE "scripts" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(120) NOT NULL,
  "status" character varying(16) NOT NULL,
  "active_version_id" character varying(36) NULL,
  "version" bigint NOT NULL,
  "create_hash" character varying(64) NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "archived_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "scripts_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "scripts_status_check" CHECK ((status)::text = ANY ((ARRAY['inactive'::character varying, 'active'::character varying, 'archived'::character varying])::text[])),
  CONSTRAINT "scripts_active_pointer_check" CHECK (((status)::text = 'active'::text) = (active_version_id IS NOT NULL)),
  CONSTRAINT "scripts_archived_check" CHECK (((status)::text = 'archived'::text) = (archived_at IS NOT NULL)),
  CONSTRAINT "scripts_version_check" CHECK (version > 0)
);

-- Create index "idx_scripts_tenant_updated" to table: "scripts"
CREATE INDEX "idx_scripts_tenant_updated" ON "scripts" ("tenant_id", "updated_at" DESC, "id");

-- Create "script_versions" table
CREATE TABLE "script_versions" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "script_id" character varying(36) NOT NULL,
  "number" bigint NOT NULL,
  "triggers" jsonb NOT NULL,
  "answer" text NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "published_at" timestamptz NULL,
  "published_by" character varying(255) NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "script_versions_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "script_versions_tenant_id_script_id_id_key" UNIQUE ("tenant_id", "script_id", "id"),
  CONSTRAINT "idx_script_version_number" UNIQUE ("tenant_id", "script_id", "number"),
  CONSTRAINT "script_versions_tenant_id_script_id_fkey" FOREIGN KEY ("tenant_id", "script_id") REFERENCES "scripts" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "script_versions_number_check" CHECK (number > 0),
  CONSTRAINT "script_versions_triggers_check" CHECK (jsonb_typeof(triggers) = 'array'::text),
  CONSTRAINT "script_versions_answer_check" CHECK ((char_length(answer) >= 1) AND (char_length(answer) <= 2000)),
  CONSTRAINT "script_versions_published_check" CHECK ((published_at IS NULL) = (published_by IS NULL))
);

-- At most one unpublished draft per script.
CREATE UNIQUE INDEX "idx_script_versions_one_draft" ON "script_versions" ("tenant_id", "script_id") WHERE (published_at IS NULL);

-- The active pointer must name a version of the same script in the same tenant.
ALTER TABLE "scripts" ADD CONSTRAINT "scripts_active_version_fkey" FOREIGN KEY ("tenant_id", "id", "active_version_id") REFERENCES "script_versions" ("tenant_id", "script_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;

-- Per-member delegated script permissions; the tenant owner implicitly holds all four and has no row. Removing a
-- membership removes its grants.
CREATE TABLE "script_member_permissions" (
  "tenant_id" character varying(36) NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "can_create" boolean NOT NULL DEFAULT false,
  "can_edit" boolean NOT NULL DEFAULT false,
  "can_activate" boolean NOT NULL DEFAULT false,
  "can_archive" boolean NOT NULL DEFAULT false,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("tenant_id", "user_id"),
  CONSTRAINT "script_member_permissions_version_check" CHECK (version > 0)
);

-- Bot reply mode per tenant (MVP 5 FR-5.1), changed by the tenant owner only. No row means the owner has not yet
-- chosen a mode: it reads as 'off'. With 'off' new conversation turns wait for staff and the bot never runs; with
-- 'suggest' or 'auto_send' new turns start under bot handling.
CREATE TABLE "tenant_reply_settings" (
  "tenant_id" character varying(36) NOT NULL,
  -- The reply mode itself is the default inbox's routing rule (agent conversation P4); the mirror column was dropped
  -- in P9c. This row keeps the settings version, its row lock (serializes routing rule changes) and the opt-in below.
  -- Owner opt-in (2026-11-30, replaces D2 for opted-in tenants): in auto_send mode the bot may also send a fully
  -- grounded AI answer itself. It can be enabled only in auto_send mode and once staff-reviewed AI answers meet the
  -- readiness bar; leaving auto_send turns it off.
  "auto_send_answers" boolean NOT NULL DEFAULT false,
  -- Owner opt-in (2026-12-04, replaces D2 for opted-in tenants): in auto_send mode the bot may also send its own
  -- written answer (grounded, cited, routed by Jev, confident) itself. Same readiness bar and rules as above.
  "auto_send_written_answers" boolean NOT NULL DEFAULT false,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id"),
  CONSTRAINT "tenant_reply_settings_version_check" CHECK (version > 0)
);

-- Owner-managed business knowledge documents (FAQ, policies) the bot may answer from. Every member reads them; only
-- the tenant owner changes them. A deleted document stays as a tombstone (deleted_at) with a newer version, so the
-- AI knowledge removal carries a revision newer than every earlier upsert.
CREATE TABLE "knowledge_documents" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "title" character varying(200) NOT NULL,
  "body" text NOT NULL,
  "tags" jsonb NOT NULL DEFAULT '[]',
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "knowledge_documents_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "knowledge_documents_title_check" CHECK ((char_length((title)::text) >= 1) AND (char_length((title)::text) <= 200)),
  CONSTRAINT "knowledge_documents_body_check" CHECK ((char_length(body) >= 1) AND (char_length(body) <= 20000)),
  CONSTRAINT "knowledge_documents_version_check" CHECK (version > 0),
  -- Tags scope the document per bot (tenant bot customization P5): a JSON array of at most 10 strings.
  CONSTRAINT "knowledge_documents_tags_check" CHECK ((jsonb_typeof(tags) = 'array') AND (jsonb_array_length(tags) <= 10))
);

-- Live documents of a tenant, newest change first.
CREATE INDEX "idx_knowledge_documents_tenant_updated" ON "knowledge_documents" ("tenant_id", "updated_at" DESC, "id") WHERE (deleted_at IS NULL);

-- Durable AI knowledge sync queue (transactional outbox): one row per knowledge source, written in the same
-- transaction as the product, script or document change. The sync job reads the source's current state after
-- commit and pushes it to the AI service; fence advances on every enqueue and lease so a stale attempt cannot
-- finish a newer change. revision is the last revision the AI service accepted.
CREATE TABLE "knowledge_sync_jobs" (
  "tenant_id" character varying(36) NOT NULL,
  "source_type" character varying(16) NOT NULL,
  "source_id" character varying(36) NOT NULL,
  "state" character varying(16) NOT NULL,
  "attempts" integer NOT NULL DEFAULT 0,
  "fence" bigint NOT NULL,
  "available_at" timestamptz NOT NULL,
  "last_error" character varying(64) NULL,
  "revision" bigint NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "source_type", "source_id"),
  CONSTRAINT "knowledge_sync_jobs_source_type_check" CHECK ((source_type)::text = ANY ((ARRAY['product'::character varying, 'document'::character varying, 'script'::character varying, 'review'::character varying])::text[])),
  CONSTRAINT "knowledge_sync_jobs_state_check" CHECK ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying, 'done'::character varying, 'failed'::character varying])::text[])),
  CONSTRAINT "knowledge_sync_jobs_attempts_check" CHECK (attempts >= 0),
  CONSTRAINT "knowledge_sync_jobs_fence_check" CHECK (fence > 0)
);

-- Sync work queue: due jobs, oldest first.
CREATE INDEX "idx_knowledge_sync_jobs_due" ON "knowledge_sync_jobs" ("available_at") WHERE ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying])::text[]));

-- Staff review of AI answers as examples for the answer model (owner decision 2026-12-04): every AI answer or
-- clarifying question staff send unedited (sent), edit then send (edited) or discard (discarded) is recorded here in
-- the same transaction, then synced to the AI knowledge as source type review. Texts are masked by Go before they
-- are stored (customer name, the conversation's order numbers, phones, emails); the AI ingest masks again. priority
-- (0 low, 1 normal, 2 high) is set by staff and ranks examples for the model. Deleted rows keep a tombstone
-- (deleted_at) so the sync removes them from the AI knowledge; revision advances on every change.
CREATE TABLE "reply_review_examples" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "proposal_id" character varying(36) NOT NULL,
  "outcome" character varying(16) NOT NULL,
  "question" text NOT NULL,
  "ai_text" text NOT NULL,
  "final_text" text NOT NULL,
  "priority" smallint NOT NULL DEFAULT 1,
  "reviewed_by" character varying(255) NOT NULL,
  "revision" bigint NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "reply_review_examples_outcome_check" CHECK ((outcome)::text = ANY ((ARRAY['sent'::character varying, 'edited'::character varying, 'discarded'::character varying])::text[])),
  CONSTRAINT "reply_review_examples_priority_check" CHECK ((priority >= 0) AND (priority <= 2)),
  CONSTRAINT "reply_review_examples_question_check" CHECK ((char_length(question) >= 1) AND (char_length(question) <= 2000)),
  CONSTRAINT "reply_review_examples_ai_text_check" CHECK (char_length(ai_text) <= 4000),
  CONSTRAINT "reply_review_examples_final_text_check" CHECK (char_length(final_text) <= 4000),
  CONSTRAINT "reply_review_examples_revision_check" CHECK (revision > 0)
);

-- One example per reviewed proposal.
CREATE UNIQUE INDEX "uq_reply_review_examples_proposal" ON "reply_review_examples" ("tenant_id", "proposal_id");

-- The staff list: live examples of a tenant, newest first.
CREATE INDEX "idx_reply_review_examples_list" ON "reply_review_examples" ("tenant_id", "id") WHERE (deleted_at IS NULL);

-- Owner-managed canned staff replies ("quick replies"). Every active member reads them; only the tenant owner
-- changes them with an optimistic version. title_key is the Go-lowercased title so case-insensitive uniqueness and
-- ordering do not depend on the database collation. Rows are hard-deleted (no sync or tombstone).
CREATE TABLE "quick_replies" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "title" character varying(80) NOT NULL,
  "title_key" character varying(160) NOT NULL,
  "body" text NOT NULL,
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "quick_replies_title_check" CHECK ((char_length((title)::text) >= 1) AND (char_length((title)::text) <= 80)),
  CONSTRAINT "quick_replies_title_key_check" CHECK (char_length((title_key)::text) >= 1),
  CONSTRAINT "quick_replies_body_check" CHECK ((char_length(body) >= 1) AND (char_length(body) <= 2000)),
  CONSTRAINT "quick_replies_version_check" CHECK (version > 0)
);

-- One title per tenant, case-insensitively; also serves the list order (title_key, id).
CREATE UNIQUE INDEX "uq_quick_replies_tenant_title_key" ON "quick_replies" ("tenant_id", "title_key");

-- Owner-written instructions for the AI that drafts replies (tone, how to address customers, greetings/closings,
-- emphasis). Every active member reads them; only the tenant owner changes them with an optimistic version. A
-- missing row means empty instructions at version 0. They shape wording only: prices, policies and facts stay with
-- Go and the tenant knowledge. The reply router sends them to the AI service as run constraints.
CREATE TABLE "tenant_ai_instructions" (
  "tenant_id" character varying(36) NOT NULL,
  "instructions" text NOT NULL,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id"),
  CONSTRAINT "tenant_ai_instructions_instructions_check" CHECK (char_length(instructions) <= 2000),
  CONSTRAINT "tenant_ai_instructions_version_check" CHECK (version > 0)
);

-- Agent model foundation (agent-based conversation migration P2, 2026-12-03; design
-- agentic-memory/designs/2026-12-03_agent-based-conversation_design.md). Additive: no behavior reads these tables
-- yet. Every tenant has exactly one default bot, bot agent, team ("Sales") and inbox; each current tenant member is
-- an active human agent in the default team, and every non-disconnected channel connection belongs to the default
-- inbox. The API write paths keep this in sync in the same transaction as the change they mirror.
--
-- A bot is the configuration behind a bot agent: brain script|ai and free-form settings. One bot per tenant is the
-- assumed default (owner question Q4); is_default marks the bot the tenant reply mode controls.
CREATE TABLE "bots" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "brain" character varying(16) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "settings" jsonb NOT NULL DEFAULT '{}',
  -- Display name (P7b: many bots per tenant; existing bots are named "Bot").
  "name" character varying(80) NOT NULL DEFAULT 'Bot',
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  -- The team of a team bot (brain team): its active members take the inbox's new conversations.
  "team_id" uuid NULL,
  -- The conversation context's agent of this bot (its id), kept here so the bot runtime can find a bot from the agent a
  -- decision or event names without reading conversation tables (DDD plan phase 4). Set when the agent is created.
  "agent_id" uuid NULL,
  -- AI answer opt-ins of an AI bot (channel routing plan B1): send templated price answers / model-written answers
  -- itself once its own staff-reviewed answers meet the readiness bar. Only an AI bot can opt in.
  "auto_send_answers" boolean NOT NULL DEFAULT false,
  "auto_send_written_answers" boolean NOT NULL DEFAULT false,
  PRIMARY KEY ("id"),
  CONSTRAINT "bots_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "bots_tenant_agent_key" UNIQUE ("tenant_id", "agent_id"),
  CONSTRAINT "bots_brain_check" CHECK ((brain)::text = ANY ((ARRAY['script'::character varying, 'ai'::character varying, 'team'::character varying])::text[])),
  CONSTRAINT "bots_team_check" CHECK ((((brain)::text = 'team'::text) = (team_id IS NOT NULL))),
  CONSTRAINT "bots_auto_answers_check" CHECK ((((brain)::text = 'ai'::text) OR (NOT (auto_send_answers OR auto_send_written_answers)))),
  CONSTRAINT "bots_settings_check" CHECK (jsonb_typeof(settings) = 'object'::text),
  CONSTRAINT "bots_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))
);

CREATE UNIQUE INDEX "uq_bots_tenant_default" ON "bots" ("tenant_id") WHERE is_default;

-- Bot playbook (tenant bot customization P1, design 2026-12-06): how one bot answers customers (persona and style).
-- The row holds the published version pointer and an optimistic version that every playbook change advances; it is
-- created with the first draft. A bot without a published version answers with the tenant's AI instructions.
CREATE TABLE "bot_playbooks" (
  "tenant_id" character varying(36) NOT NULL,
  "bot_id" uuid NOT NULL,
  "active_version_id" uuid NULL,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  -- The content hash that last passed every test case of the bot (P3, owner decision B7) and when. Recording it does
  -- not change the playbook version. Enabling automatic AI answers needs the published content to be this hash.
  "tests_content_hash" character varying(64) NULL,
  "tests_passed_at" timestamptz NULL,
  PRIMARY KEY ("tenant_id", "bot_id"),
  CONSTRAINT "bot_playbooks_tests_check" CHECK ((tests_content_hash IS NULL) = (tests_passed_at IS NULL)),
  CONSTRAINT "bot_playbooks_bot_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bots" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "bot_playbooks_version_check" CHECK (version > 0)
);

-- Playbook versions: at most one draft (published_at NULL) per bot, edited in place; a published version is never
-- changed again (the service writes only drafts). content is the validated playbook JSON (schema_version inside).
CREATE TABLE "bot_playbook_versions" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "bot_id" uuid NOT NULL,
  "number" bigint NOT NULL,
  "content" jsonb NOT NULL,
  "content_hash" character varying(64) NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "published_at" timestamptz NULL,
  "published_by" character varying(255) NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "bot_playbook_versions_tenant_bot_id_key" UNIQUE ("tenant_id", "bot_id", "id"),
  CONSTRAINT "bot_playbook_versions_number_key" UNIQUE ("tenant_id", "bot_id", "number"),
  CONSTRAINT "bot_playbook_versions_playbook_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bot_playbooks" ("tenant_id", "bot_id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "bot_playbook_versions_number_check" CHECK (number > 0),
  CONSTRAINT "bot_playbook_versions_content_check" CHECK ((jsonb_typeof(content) = 'object'::text) AND (pg_column_size(content) <= 262144)),
  CONSTRAINT "bot_playbook_versions_published_check" CHECK ((published_at IS NULL) = (published_by IS NULL))
);

CREATE UNIQUE INDEX "idx_bot_playbook_versions_one_draft" ON "bot_playbook_versions" ("tenant_id", "bot_id") WHERE (published_at IS NULL);

-- Members the tenant owner allowed to edit bot playbooks, use the playground and manage test cases (tenant bot
-- customization P4, owner decision B4). The owner is implicit and has no row; removing a membership removes the grant.
-- Only the owner changes grants, and a grant never lets a member change bot, inbox or reply-mode settings.
CREATE TABLE "bot_configure_grants" (
  "tenant_id" character varying(36) NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "granted_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "user_id")
);

-- Shop-written test cases of a bot's playbook (P3): a sample conversation and what the bot should do. content is the
-- validated case JSON; at most 10 per bot (service rule).
CREATE TABLE "bot_test_cases" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "bot_id" uuid NOT NULL,
  "name" character varying(80) NOT NULL,
  "content" jsonb NOT NULL,
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "bot_test_cases_bot_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bots" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "bot_test_cases_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80)),
  CONSTRAINT "bot_test_cases_content_check" CHECK ((jsonb_typeof(content) = 'object'::text) AND (pg_column_size(content) <= 32768)),
  CONSTRAINT "bot_test_cases_version_check" CHECK (version > 0)
);

CREATE INDEX "idx_bot_test_cases_bot" ON "bot_test_cases" ("tenant_id", "bot_id", "created_at", "id");

-- The published pointer names a version of the same bot.
ALTER TABLE "bot_playbooks" ADD CONSTRAINT "bot_playbooks_active_version_fkey" FOREIGN KEY ("tenant_id", "bot_id", "active_version_id") REFERENCES "bot_playbook_versions" ("tenant_id", "bot_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;

-- Bot runtime decisions (agent conversation P8/P9). The bot worker records one row per customer message event it
-- handled (event_id deduplicates redeliveries) and one per staff ask-bot request (event_id = the request's own ID,
-- requested_by = the member): its pending AI run (id = run ID = the bot send request ID) until the candidate is sent
-- through the bot action endpoint. Shadow rows are history from the P8c comparison.
CREATE TABLE "bot_runtime_decisions" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_id" uuid NOT NULL,
  "turn_id" uuid NOT NULL,
  "thread_id" uuid NOT NULL,
  "trigger_message_id" uuid NOT NULL,
  "bot_agent_id" uuid NOT NULL,
  -- The member who asked for this decision (ask-bot); NULL for a customer message.
  "requested_by" character varying(255) NULL,
  "mode" character varying(8) NOT NULL,
  "status" character varying(16) NOT NULL,
  "route" character varying(16) NULL,
  "script_version_id" character varying(36) NULL,
  "outcome" character varying(32) NULL,
  "reason" character varying(64) NULL,
  "turn_version" bigint NOT NULL,
  "control_generation" bigint NOT NULL,
  "context_revision" bigint NOT NULL,
  "attempts" integer NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "bot_runtime_decisions_event_key" UNIQUE ("event_id"),
  CONSTRAINT "bot_runtime_decisions_mode_check" CHECK ("mode" IN ('shadow', 'act')),
  CONSTRAINT "bot_runtime_decisions_status_check" CHECK ("status" IN ('waiting', 'done')),
  CONSTRAINT "bot_runtime_decisions_route_check" CHECK ("route" IS NULL OR "route" IN ('script', 'answer', 'clarify', 'handoff', 'ai'))
);

-- Act-mode work queue: waiting AI runs that are due, oldest first.
CREATE INDEX "idx_bot_runtime_decisions_waiting" ON "bot_runtime_decisions" ("available_at") WHERE "status" = 'waiting';

-- Decisions of a turn (the desk shows a waiting one as the bot preparing a reply).
CREATE INDEX "idx_bot_runtime_decisions_turn" ON "bot_runtime_decisions" ("tenant_id", "turn_id") WHERE "status" = 'waiting';
