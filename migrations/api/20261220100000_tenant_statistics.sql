-- Modify "messaging_reply_proposals" table: token use of the AI run behind a proposal (tenant statistics, EPIC-012)
ALTER TABLE "messaging_reply_proposals" ADD COLUMN "ai_input_tokens" bigint NOT NULL DEFAULT 0, ADD COLUMN "ai_output_tokens" bigint NOT NULL DEFAULT 0, ADD COLUMN "ai_cached_input_tokens" bigint NOT NULL DEFAULT 0, ADD CONSTRAINT "messaging_reply_proposals_tokens_check" CHECK ((ai_input_tokens >= 0) AND (ai_output_tokens >= 0) AND (ai_cached_input_tokens >= 0) AND (ai_cached_input_tokens <= ai_input_tokens));
-- Create "stats_hourly", "stats_active_customers" and "stats_rollup_state" tables: derived rollup, rebuilt by the stats worker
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
-- Create time indexes the rollup scans by (BRIN: negligible write cost on append-ordered columns)
CREATE INDEX "idx_messaging_messages_created_brin" ON "messaging_messages" USING brin ("created_at");
CREATE INDEX "idx_messaging_threads_created_brin" ON "messaging_threads" USING brin ("created_at");
CREATE INDEX "idx_messaging_reply_proposals_created_brin" ON "messaging_reply_proposals" USING brin ("created_at");
CREATE INDEX "idx_messaging_turns_closed_at" ON "messaging_turns" ("closed_at") WHERE "closed_at" IS NOT NULL;
