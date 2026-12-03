-- The reply router is retired (agent conversation P9b): routing jobs it never decided are closed; the bot worker answers
-- the next customer message from the agent events.
UPDATE "messaging_reply_proposals" SET "status" = 'superseded', "reason" = 'router_retired', "version" = "version" + 1, "updated_at" = now() WHERE "status" = 'routing';
-- Drop index "idx_bot_runtime_decisions_trigger" from table: "bot_runtime_decisions"
DROP INDEX "idx_bot_runtime_decisions_trigger";
-- Modify "bot_runtime_decisions" table
ALTER TABLE "bot_runtime_decisions" ADD COLUMN "requested_by" character varying(255) NULL;
-- Create index "idx_bot_runtime_decisions_turn" to table: "bot_runtime_decisions"
CREATE INDEX "idx_bot_runtime_decisions_turn" ON "bot_runtime_decisions" ("tenant_id", "turn_id") WHERE ((status)::text = 'waiting'::text);
-- Modify "tenants" table
ALTER TABLE "tenants" DROP CONSTRAINT "tenants_bot_runtime_check", DROP COLUMN "bot_runtime";
