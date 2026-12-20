-- Per-thread message sequence (EPIC-013 R1), mirrored from the API history (thread_seq_columns, thread_seq_backfill,
-- thread_seq_constraints). hexta_conversation is applied nowhere and holds no rows, so no backfill is needed here.
-- Modify "messaging_messages" table
ALTER TABLE "public"."messaging_messages" ADD CONSTRAINT "messaging_messages_thread_seq_check" CHECK (thread_seq > 0), ADD CONSTRAINT "messaging_messages_thread_seq_draft_check" CHECK ((thread_seq IS NULL) = ((draft_state)::text <> 'none'::text)), ADD COLUMN "thread_seq" bigint NULL;
-- Create index "idx_messaging_messages_thread_seq" to table: "messaging_messages"
CREATE UNIQUE INDEX "idx_messaging_messages_thread_seq" ON "public"."messaging_messages" ("tenant_id", "thread_id", "thread_seq");
-- Modify "messaging_threads" table
ALTER TABLE "public"."messaging_threads" ADD CONSTRAINT "messaging_threads_last_seq_check" CHECK (last_seq >= 0), ADD COLUMN "last_seq" bigint NOT NULL DEFAULT 0;
-- Modify "messaging_turns" table
ALTER TABLE "public"."messaging_turns" ADD CONSTRAINT "messaging_turns_first_seq_check" CHECK (first_seq > 0), ADD CONSTRAINT "messaging_turns_last_seq_check" CHECK (((lifecycle)::text = 'closed'::text) = (last_seq IS NOT NULL)), ADD CONSTRAINT "messaging_turns_range_check" CHECK ((last_seq IS NULL) OR (last_seq >= (first_seq - 1))), ADD COLUMN "first_seq" bigint NOT NULL, ADD COLUMN "last_seq" bigint NULL, ADD COLUMN "opened_at" timestamptz NOT NULL;
