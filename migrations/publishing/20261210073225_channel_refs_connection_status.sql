-- Modify "publishing_channel_refs" table
ALTER TABLE "public"."publishing_channel_refs" ADD COLUMN "connection_status" text NOT NULL DEFAULT '';
