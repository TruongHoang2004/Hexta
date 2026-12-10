-- Create "bot_configure_grants" table
CREATE TABLE "public"."bot_configure_grants" (
  "tenant_id" character varying(36) NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "granted_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "user_id")
);
-- Create "bot_outbox" table
CREATE TABLE "public"."bot_outbox" (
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
  CONSTRAINT "chk_bot_outbox_state" CHECK ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text, ('published'::character varying)::text, ('failed'::character varying)::text, ('cancelled'::character varying)::text]))
);
-- Create index "idx_bot_outbox_pending" to table: "bot_outbox"
CREATE INDEX "idx_bot_outbox_pending" ON "public"."bot_outbox" ("available_at") WHERE ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text]));
-- Create "bot_playbook_versions" table
CREATE TABLE "public"."bot_playbook_versions" (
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
  CONSTRAINT "bot_playbook_versions_number_key" UNIQUE ("tenant_id", "bot_id", "number"),
  CONSTRAINT "bot_playbook_versions_tenant_bot_id_key" UNIQUE ("tenant_id", "bot_id", "id"),
  CONSTRAINT "bot_playbook_versions_content_check" CHECK ((jsonb_typeof(content) = 'object'::text) AND (pg_column_size(content) <= 262144)),
  CONSTRAINT "bot_playbook_versions_number_check" CHECK (number > 0),
  CONSTRAINT "bot_playbook_versions_published_check" CHECK ((published_at IS NULL) = (published_by IS NULL))
);
-- Create index "idx_bot_playbook_versions_one_draft" to table: "bot_playbook_versions"
CREATE UNIQUE INDEX "idx_bot_playbook_versions_one_draft" ON "public"."bot_playbook_versions" ("tenant_id", "bot_id") WHERE (published_at IS NULL);
-- Create "bot_playbooks" table
CREATE TABLE "public"."bot_playbooks" (
  "tenant_id" character varying(36) NOT NULL,
  "bot_id" uuid NOT NULL,
  "active_version_id" uuid NULL,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "tests_content_hash" character varying(64) NULL,
  "tests_passed_at" timestamptz NULL,
  PRIMARY KEY ("tenant_id", "bot_id"),
  CONSTRAINT "bot_playbooks_tests_check" CHECK ((tests_content_hash IS NULL) = (tests_passed_at IS NULL)),
  CONSTRAINT "bot_playbooks_version_check" CHECK (version > 0)
);
-- Create "bot_runtime_decisions" table
CREATE TABLE "public"."bot_runtime_decisions" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_id" uuid NOT NULL,
  "turn_id" uuid NOT NULL,
  "thread_id" uuid NOT NULL,
  "trigger_message_id" uuid NOT NULL,
  "bot_agent_id" uuid NOT NULL,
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
  CONSTRAINT "bot_runtime_decisions_mode_check" CHECK ((mode)::text = ANY ((ARRAY['shadow'::character varying, 'act'::character varying])::text[])),
  CONSTRAINT "bot_runtime_decisions_route_check" CHECK ((route IS NULL) OR ((route)::text = ANY ((ARRAY['script'::character varying, 'answer'::character varying, 'clarify'::character varying, 'handoff'::character varying, 'ai'::character varying])::text[]))),
  CONSTRAINT "bot_runtime_decisions_status_check" CHECK ((status)::text = ANY ((ARRAY['waiting'::character varying, 'done'::character varying])::text[]))
);
-- Create index "idx_bot_runtime_decisions_turn" to table: "bot_runtime_decisions"
CREATE INDEX "idx_bot_runtime_decisions_turn" ON "public"."bot_runtime_decisions" ("tenant_id", "turn_id") WHERE ((status)::text = 'waiting'::text);
-- Create index "idx_bot_runtime_decisions_waiting" to table: "bot_runtime_decisions"
CREATE INDEX "idx_bot_runtime_decisions_waiting" ON "public"."bot_runtime_decisions" ("available_at") WHERE ((status)::text = 'waiting'::text);
-- Create "bot_test_cases" table
CREATE TABLE "public"."bot_test_cases" (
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
  CONSTRAINT "bot_test_cases_content_check" CHECK ((jsonb_typeof(content) = 'object'::text) AND (pg_column_size(content) <= 32768)),
  CONSTRAINT "bot_test_cases_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80)),
  CONSTRAINT "bot_test_cases_version_check" CHECK (version > 0)
);
-- Create index "idx_bot_test_cases_bot" to table: "bot_test_cases"
CREATE INDEX "idx_bot_test_cases_bot" ON "public"."bot_test_cases" ("tenant_id", "bot_id", "created_at", "id");
-- Create "bots" table
CREATE TABLE "public"."bots" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "brain" character varying(16) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "settings" jsonb NOT NULL DEFAULT '{}',
  "name" character varying(80) NOT NULL DEFAULT 'Bot',
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "team_id" uuid NULL,
  "auto_send_answers" boolean NOT NULL DEFAULT false,
  "auto_send_written_answers" boolean NOT NULL DEFAULT false,
  PRIMARY KEY ("id"),
  CONSTRAINT "bots_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "bots_auto_answers_check" CHECK (((brain)::text = 'ai'::text) OR (NOT (auto_send_answers OR auto_send_written_answers))),
  CONSTRAINT "bots_brain_check" CHECK ((brain)::text = ANY (ARRAY[('script'::character varying)::text, ('ai'::character varying)::text, ('team'::character varying)::text])),
  CONSTRAINT "bots_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80)),
  CONSTRAINT "bots_settings_check" CHECK (jsonb_typeof(settings) = 'object'::text),
  CONSTRAINT "bots_team_check" CHECK (((brain)::text = 'team'::text) = (team_id IS NOT NULL))
);
-- Create index "uq_bots_tenant_default" to table: "bots"
CREATE UNIQUE INDEX "uq_bots_tenant_default" ON "public"."bots" ("tenant_id") WHERE is_default;
-- Create "knowledge_documents" table
CREATE TABLE "public"."knowledge_documents" (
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
  CONSTRAINT "knowledge_documents_body_check" CHECK ((char_length(body) >= 1) AND (char_length(body) <= 20000)),
  CONSTRAINT "knowledge_documents_tags_check" CHECK ((jsonb_typeof(tags) = 'array'::text) AND (jsonb_array_length(tags) <= 10)),
  CONSTRAINT "knowledge_documents_title_check" CHECK ((char_length((title)::text) >= 1) AND (char_length((title)::text) <= 200)),
  CONSTRAINT "knowledge_documents_version_check" CHECK (version > 0)
);
-- Create index "idx_knowledge_documents_tenant_updated" to table: "knowledge_documents"
CREATE INDEX "idx_knowledge_documents_tenant_updated" ON "public"."knowledge_documents" ("tenant_id", "updated_at" DESC, "id") WHERE (deleted_at IS NULL);
-- Create "knowledge_sync_jobs" table
CREATE TABLE "public"."knowledge_sync_jobs" (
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
  CONSTRAINT "knowledge_sync_jobs_attempts_check" CHECK (attempts >= 0),
  CONSTRAINT "knowledge_sync_jobs_fence_check" CHECK (fence > 0),
  CONSTRAINT "knowledge_sync_jobs_source_type_check" CHECK ((source_type)::text = ANY (ARRAY[('product'::character varying)::text, ('document'::character varying)::text, ('script'::character varying)::text, ('review'::character varying)::text])),
  CONSTRAINT "knowledge_sync_jobs_state_check" CHECK ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text, ('done'::character varying)::text, ('failed'::character varying)::text]))
);
-- Create index "idx_knowledge_sync_jobs_due" to table: "knowledge_sync_jobs"
CREATE INDEX "idx_knowledge_sync_jobs_due" ON "public"."knowledge_sync_jobs" ("available_at") WHERE ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text]));
-- Create "quick_replies" table
CREATE TABLE "public"."quick_replies" (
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
  CONSTRAINT "quick_replies_body_check" CHECK ((char_length(body) >= 1) AND (char_length(body) <= 2000)),
  CONSTRAINT "quick_replies_title_check" CHECK ((char_length((title)::text) >= 1) AND (char_length((title)::text) <= 80)),
  CONSTRAINT "quick_replies_title_key_check" CHECK (char_length((title_key)::text) >= 1),
  CONSTRAINT "quick_replies_version_check" CHECK (version > 0)
);
-- Create index "uq_quick_replies_tenant_title_key" to table: "quick_replies"
CREATE UNIQUE INDEX "uq_quick_replies_tenant_title_key" ON "public"."quick_replies" ("tenant_id", "title_key");
-- Create "reply_review_examples" table
CREATE TABLE "public"."reply_review_examples" (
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
  CONSTRAINT "reply_review_examples_ai_text_check" CHECK (char_length(ai_text) <= 4000),
  CONSTRAINT "reply_review_examples_final_text_check" CHECK (char_length(final_text) <= 4000),
  CONSTRAINT "reply_review_examples_outcome_check" CHECK ((outcome)::text = ANY (ARRAY[('sent'::character varying)::text, ('edited'::character varying)::text, ('discarded'::character varying)::text])),
  CONSTRAINT "reply_review_examples_priority_check" CHECK ((priority >= 0) AND (priority <= 2)),
  CONSTRAINT "reply_review_examples_question_check" CHECK ((char_length(question) >= 1) AND (char_length(question) <= 2000)),
  CONSTRAINT "reply_review_examples_revision_check" CHECK (revision > 0)
);
-- Create index "idx_reply_review_examples_list" to table: "reply_review_examples"
CREATE INDEX "idx_reply_review_examples_list" ON "public"."reply_review_examples" ("tenant_id", "id") WHERE (deleted_at IS NULL);
-- Create index "uq_reply_review_examples_proposal" to table: "reply_review_examples"
CREATE UNIQUE INDEX "uq_reply_review_examples_proposal" ON "public"."reply_review_examples" ("tenant_id", "proposal_id");
-- Create "script_member_permissions" table
CREATE TABLE "public"."script_member_permissions" (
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
-- Create "script_versions" table
CREATE TABLE "public"."script_versions" (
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
  CONSTRAINT "idx_script_version_number" UNIQUE ("tenant_id", "script_id", "number"),
  CONSTRAINT "script_versions_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "script_versions_tenant_id_script_id_id_key" UNIQUE ("tenant_id", "script_id", "id"),
  CONSTRAINT "script_versions_answer_check" CHECK ((char_length(answer) >= 1) AND (char_length(answer) <= 2000)),
  CONSTRAINT "script_versions_number_check" CHECK (number > 0),
  CONSTRAINT "script_versions_published_check" CHECK ((published_at IS NULL) = (published_by IS NULL)),
  CONSTRAINT "script_versions_triggers_check" CHECK (jsonb_typeof(triggers) = 'array'::text)
);
-- Create index "idx_script_versions_one_draft" to table: "script_versions"
CREATE UNIQUE INDEX "idx_script_versions_one_draft" ON "public"."script_versions" ("tenant_id", "script_id") WHERE (published_at IS NULL);
-- Create "scripts" table
CREATE TABLE "public"."scripts" (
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
  CONSTRAINT "scripts_active_pointer_check" CHECK (((status)::text = 'active'::text) = (active_version_id IS NOT NULL)),
  CONSTRAINT "scripts_archived_check" CHECK (((status)::text = 'archived'::text) = (archived_at IS NOT NULL)),
  CONSTRAINT "scripts_status_check" CHECK ((status)::text = ANY (ARRAY[('inactive'::character varying)::text, ('active'::character varying)::text, ('archived'::character varying)::text])),
  CONSTRAINT "scripts_version_check" CHECK (version > 0)
);
-- Create index "idx_scripts_tenant_updated" to table: "scripts"
CREATE INDEX "idx_scripts_tenant_updated" ON "public"."scripts" ("tenant_id", "updated_at" DESC, "id");
-- Create "tenant_ai_instructions" table
CREATE TABLE "public"."tenant_ai_instructions" (
  "tenant_id" character varying(36) NOT NULL,
  "instructions" text NOT NULL,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id"),
  CONSTRAINT "tenant_ai_instructions_instructions_check" CHECK (char_length(instructions) <= 2000),
  CONSTRAINT "tenant_ai_instructions_version_check" CHECK (version > 0)
);
-- Create "tenant_reply_settings" table
CREATE TABLE "public"."tenant_reply_settings" (
  "tenant_id" character varying(36) NOT NULL,
  "auto_send_answers" boolean NOT NULL DEFAULT false,
  "auto_send_written_answers" boolean NOT NULL DEFAULT false,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id"),
  CONSTRAINT "tenant_reply_settings_version_check" CHECK (version > 0)
);
-- Modify "bot_playbook_versions" table
ALTER TABLE "public"."bot_playbook_versions" ADD CONSTRAINT "bot_playbook_versions_playbook_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "public"."bot_playbooks" ("tenant_id", "bot_id") ON UPDATE NO ACTION ON DELETE CASCADE;
-- Modify "bot_playbooks" table
ALTER TABLE "public"."bot_playbooks" ADD CONSTRAINT "bot_playbooks_active_version_fkey" FOREIGN KEY ("tenant_id", "bot_id", "active_version_id") REFERENCES "public"."bot_playbook_versions" ("tenant_id", "bot_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION, ADD CONSTRAINT "bot_playbooks_bot_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "public"."bots" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE;
-- Modify "bot_test_cases" table
ALTER TABLE "public"."bot_test_cases" ADD CONSTRAINT "bot_test_cases_bot_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "public"."bots" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE;
-- Modify "script_versions" table
ALTER TABLE "public"."script_versions" ADD CONSTRAINT "script_versions_tenant_id_script_id_fkey" FOREIGN KEY ("tenant_id", "script_id") REFERENCES "public"."scripts" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- Modify "scripts" table
ALTER TABLE "public"."scripts" ADD CONSTRAINT "scripts_active_version_fkey" FOREIGN KEY ("tenant_id", "id", "active_version_id") REFERENCES "public"."script_versions" ("tenant_id", "script_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
