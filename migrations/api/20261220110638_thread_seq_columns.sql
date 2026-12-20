-- Modify "messaging_messages" table
ALTER TABLE "messaging_messages" ADD COLUMN "thread_seq" bigint NULL;
-- Modify "messaging_threads" table
ALTER TABLE "messaging_threads" ADD COLUMN "last_seq" bigint NOT NULL DEFAULT 0;
-- Modify "messaging_turns" table
ALTER TABLE "messaging_turns" ADD COLUMN "first_seq" bigint NULL, ADD COLUMN "last_seq" bigint NULL, ADD COLUMN "opened_at" timestamptz NULL;
