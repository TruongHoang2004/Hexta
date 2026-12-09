-- Create "publish_jobs" table
CREATE TABLE "connector"."publish_jobs" (
  "attempt_id" uuid NOT NULL,
  "post_id" uuid NOT NULL,
  "channel_id" uuid NOT NULL,
  "intent" bytea NOT NULL,
  "stage" text NOT NULL,
  "provider_state" jsonb NOT NULL DEFAULT '{}',
  "external_post_id" text NOT NULL DEFAULT '',
  "status" text NULL,
  "fence" bigint NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL,
  "committed_at" timestamptz NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("attempt_id"),
  CONSTRAINT "publish_jobs_stage_check" CHECK (stage = ANY (ARRAY['queued'::text, 'preparing'::text, 'committing'::text, 'processing'::text, 'done'::text])),
  CONSTRAINT "publish_jobs_status_check" CHECK (status = ANY (ARRAY['published'::text, 'failed'::text, 'unknown'::text]))
);
-- Create index "connector_publish_jobs_ready" to table: "publish_jobs"
CREATE INDEX "connector_publish_jobs_ready" ON "connector"."publish_jobs" ("available_at") WHERE (stage <> 'done'::text);
