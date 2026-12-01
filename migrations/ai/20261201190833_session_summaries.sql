-- Create "session_summaries" table
CREATE TABLE "ai_runtime"."session_summaries" (
  "tenant_id" text NOT NULL,
  "session_id" text NOT NULL,
  "covered_count" integer NOT NULL,
  "covered_digest" bytea NOT NULL,
  "summary" text NOT NULL,
  "summarizer" text NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "used_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY ("tenant_id", "session_id"),
  CONSTRAINT "session_summaries_count_check" CHECK (covered_count > 0),
  CONSTRAINT "session_summaries_digest_check" CHECK (octet_length(covered_digest) = 32),
  CONSTRAINT "session_summaries_summary_check" CHECK (char_length(summary) <= 4000)
);
-- Create index "session_summaries_used_at" to table: "session_summaries"
CREATE INDEX "session_summaries_used_at" ON "ai_runtime"."session_summaries" ("used_at");
