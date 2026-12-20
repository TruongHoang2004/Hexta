-- Modify "bot_runtime_decisions" table
ALTER TABLE "public"."bot_runtime_decisions" DROP COLUMN "control_generation";
-- Modify "bots" table
ALTER TABLE "public"."bots" DROP CONSTRAINT "bots_auto_answers_check", DROP CONSTRAINT "bots_brain_check", DROP CONSTRAINT "bots_team_check", DROP COLUMN "brain", DROP COLUMN "team_id";
-- Drop "tenant_reply_settings" table
DROP TABLE "public"."tenant_reply_settings";
