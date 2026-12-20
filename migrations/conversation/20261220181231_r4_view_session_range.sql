-- Modify "messaging_conversation_views" table
ALTER TABLE "public"."messaging_conversation_views" ADD COLUMN "handoff_reason" character varying(32) NULL, ADD COLUMN "opened_at" timestamptz NULL, ADD COLUMN "first_seq" bigint NULL, ADD COLUMN "turn_last_seq" bigint NULL;
