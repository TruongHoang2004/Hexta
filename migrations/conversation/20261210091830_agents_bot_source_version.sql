-- Modify "agents" table
ALTER TABLE "public"."agents" ADD COLUMN "bot_source_version" bigint NOT NULL DEFAULT 0;
