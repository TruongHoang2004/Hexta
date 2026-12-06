-- Modify "knowledge_sync_jobs" table
ALTER TABLE "knowledge_sync_jobs" DROP CONSTRAINT "knowledge_sync_jobs_source_type_check", ADD CONSTRAINT "knowledge_sync_jobs_source_type_check" CHECK ((source_type)::text = ANY (ARRAY[('product'::character varying)::text, ('document'::character varying)::text, ('script'::character varying)::text, ('review'::character varying)::text]));
-- Modify "tenant_reply_settings" table
ALTER TABLE "tenant_reply_settings" ADD COLUMN "auto_send_written_answers" boolean NOT NULL DEFAULT false;
-- Create "reply_review_examples" table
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
  CONSTRAINT "reply_review_examples_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "reply_review_examples_ai_text_check" CHECK (char_length(ai_text) <= 4000),
  CONSTRAINT "reply_review_examples_final_text_check" CHECK (char_length(final_text) <= 4000),
  CONSTRAINT "reply_review_examples_outcome_check" CHECK ((outcome)::text = ANY (ARRAY[('sent'::character varying)::text, ('edited'::character varying)::text, ('discarded'::character varying)::text])),
  CONSTRAINT "reply_review_examples_priority_check" CHECK ((priority >= 0) AND (priority <= 2)),
  CONSTRAINT "reply_review_examples_question_check" CHECK ((char_length(question) >= 1) AND (char_length(question) <= 2000)),
  CONSTRAINT "reply_review_examples_revision_check" CHECK (revision > 0)
);
-- Create index "idx_reply_review_examples_list" to table: "reply_review_examples"
CREATE INDEX "idx_reply_review_examples_list" ON "reply_review_examples" ("tenant_id", "id") WHERE (deleted_at IS NULL);
-- Create index "uq_reply_review_examples_proposal" to table: "reply_review_examples"
CREATE UNIQUE INDEX "uq_reply_review_examples_proposal" ON "reply_review_examples" ("tenant_id", "proposal_id");
