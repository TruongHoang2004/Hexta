-- Create "publishing_posts" table
CREATE TABLE "publishing_posts" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "channel_id" uuid NOT NULL,
  "batch_id" uuid NULL,
  "client_request_id" uuid NULL,
  "content" text NOT NULL DEFAULT '',
  "link_url" text NOT NULL DEFAULT '',
  "status" text NOT NULL,
  "scheduled_at" timestamptz NULL,
  "version" bigint NOT NULL,
  "content_revision" bigint NOT NULL,
  "approved_revision" bigint NOT NULL DEFAULT 0,
  "created_by" character varying(255) NOT NULL,
  "scheduled_by" character varying(255) NOT NULL DEFAULT '',
  "reviewed_by" character varying(255) NOT NULL DEFAULT '',
  "review_note" text NOT NULL DEFAULT '',
  "reviewed_at" timestamptz NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_posts_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "publishing_posts_channel_fkey" FOREIGN KEY ("tenant_id", "channel_id") REFERENCES "channels" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "publishing_posts_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "publishing_posts_check" CHECK ((status <> ALL (ARRAY['pending_approval'::text, 'scheduled'::text, 'publishing'::text, 'processing'::text, 'published'::text])) OR (scheduled_at IS NOT NULL)),
  CONSTRAINT "publishing_posts_content_revision_check" CHECK (content_revision > 0),
  CONSTRAINT "publishing_posts_status_check" CHECK (status = ANY (ARRAY['draft'::text, 'pending_approval'::text, 'rejected'::text, 'scheduled'::text, 'publishing'::text, 'processing'::text, 'published'::text, 'failed'::text, 'unknown'::text, 'cancelled'::text])),
  CONSTRAINT "publishing_posts_version_check" CHECK (version > 0)
);
-- Create index "idx_publishing_posts_calendar" to table: "publishing_posts"
CREATE INDEX "idx_publishing_posts_calendar" ON "publishing_posts" ("tenant_id", "scheduled_at");
-- Create index "idx_publishing_posts_due" to table: "publishing_posts"
CREATE INDEX "idx_publishing_posts_due" ON "publishing_posts" ("scheduled_at") WHERE (status = 'scheduled'::text);
-- Create index "uq_publishing_posts_request" to table: "publishing_posts"
CREATE UNIQUE INDEX "uq_publishing_posts_request" ON "publishing_posts" ("tenant_id", "created_by", "client_request_id", "channel_id") WHERE (client_request_id IS NOT NULL);
-- Create "publishing_reviews" table
CREATE TABLE "publishing_reviews" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "post_id" uuid NOT NULL,
  "reviewer_id" character varying(255) NOT NULL,
  "decision" text NOT NULL,
  "note" text NOT NULL DEFAULT '',
  "revision" bigint NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_reviews_post_fkey" FOREIGN KEY ("tenant_id", "post_id") REFERENCES "publishing_posts" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "publishing_reviews_decision_check" CHECK (decision = ANY (ARRAY['approved'::text, 'rejected'::text]))
);
