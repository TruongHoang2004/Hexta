-- Per-thread message sequence constraints (EPIC-013 R1), after thread_seq_backfill numbered the existing rows. The
-- previous image does not write the new columns: its message inserts and turn creates fail these checks (owner
-- decision 2026-12-20: the test environment carries no data that must survive, so no compatibility shim).
-- Modify "messaging_messages" table
ALTER TABLE "messaging_messages" ADD CONSTRAINT "messaging_messages_thread_seq_check" CHECK (thread_seq > 0), ADD CONSTRAINT "messaging_messages_thread_seq_draft_check" CHECK ((thread_seq IS NULL) = ((draft_state)::text <> 'none'::text));
-- Create index "idx_messaging_messages_thread_seq" to table: "messaging_messages"
CREATE UNIQUE INDEX "idx_messaging_messages_thread_seq" ON "messaging_messages" ("tenant_id", "thread_id", "thread_seq");
-- Modify "messaging_threads" table
ALTER TABLE "messaging_threads" ADD CONSTRAINT "messaging_threads_last_seq_check" CHECK (last_seq >= 0);
-- Modify "messaging_turns" table
ALTER TABLE "messaging_turns" ADD CONSTRAINT "messaging_turns_first_seq_check" CHECK (first_seq > 0), ADD CONSTRAINT "messaging_turns_last_seq_check" CHECK (((lifecycle)::text = 'closed'::text) = (last_seq IS NOT NULL)), ADD CONSTRAINT "messaging_turns_range_check" CHECK ((last_seq IS NULL) OR (last_seq >= (first_seq - 1))), ALTER COLUMN "first_seq" SET NOT NULL, ALTER COLUMN "opened_at" SET NOT NULL;
