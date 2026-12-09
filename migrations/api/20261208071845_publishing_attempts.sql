-- Drop index "idx_publishing_posts_due" from table: "publishing_posts"
DROP INDEX "idx_publishing_posts_due";
-- Modify "publishing_posts" table
ALTER TABLE "publishing_posts" ADD COLUMN "attempt_id" uuid NULL, ADD COLUMN "external_post_id" text NOT NULL DEFAULT '', ADD COLUMN "error_category" text NOT NULL DEFAULT '', ADD COLUMN "error_code" text NOT NULL DEFAULT '', ADD COLUMN "retry_count" integer NOT NULL DEFAULT 0, ADD COLUMN "retry_at" timestamptz NULL;
-- Create index "idx_publishing_posts_due" to table: "publishing_posts"
CREATE INDEX "idx_publishing_posts_due" ON "publishing_posts" ((COALESCE(retry_at, scheduled_at))) WHERE (status = 'scheduled'::text);
-- Create "publishing_attempts" table
CREATE TABLE "publishing_attempts" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "post_id" uuid NOT NULL,
  "status" text NOT NULL,
  "error_category" text NOT NULL DEFAULT '',
  "error_code" text NOT NULL DEFAULT '',
  "external_post_id" text NOT NULL DEFAULT '',
  "expires_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL,
  "completed_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_attempts_post_fkey" FOREIGN KEY ("tenant_id", "post_id") REFERENCES "publishing_posts" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "publishing_attempts_status_check" CHECK (status = ANY (ARRAY['sent'::text, 'processing'::text, 'published'::text, 'failed'::text, 'unknown'::text]))
);
-- Create index "idx_publishing_attempts_open" to table: "publishing_attempts"
CREATE INDEX "idx_publishing_attempts_open" ON "publishing_attempts" ("expires_at") WHERE (status = ANY (ARRAY['sent'::text, 'processing'::text]));
-- Create index "idx_publishing_attempts_post" to table: "publishing_attempts"
CREATE INDEX "idx_publishing_attempts_post" ON "publishing_attempts" ("tenant_id", "post_id");
