-- Modify "bot_playbooks" table
ALTER TABLE "bot_playbooks" ADD CONSTRAINT "bot_playbooks_tests_check" CHECK ((tests_content_hash IS NULL) = (tests_passed_at IS NULL)), ADD COLUMN "tests_content_hash" character varying(64) NULL, ADD COLUMN "tests_passed_at" timestamptz NULL;
-- Create "bot_test_cases" table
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
  CONSTRAINT "bot_test_cases_content_check" CHECK ((jsonb_typeof(content) = 'object'::text) AND (pg_column_size(content) <= 32768)),
  CONSTRAINT "bot_test_cases_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80)),
  CONSTRAINT "bot_test_cases_version_check" CHECK (version > 0)
);
-- Create index "idx_bot_test_cases_bot" to table: "bot_test_cases"
CREATE INDEX "idx_bot_test_cases_bot" ON "bot_test_cases" ("tenant_id", "bot_id", "created_at", "id");
-- Modify "bot_test_cases" table
ALTER TABLE "bot_test_cases" ADD CONSTRAINT "bot_test_cases_bot_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bots" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE;
