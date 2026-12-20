-- Modify "bots" table
ALTER TABLE "bots" ADD COLUMN "agent_id" uuid NULL, ADD CONSTRAINT "bots_tenant_agent_key" UNIQUE ("tenant_id", "agent_id");
-- Existing bots learn their agent from the conversation context once; new bots carry it from creation. This is the only
-- time the bot registry reads the agents table.
UPDATE "bots" SET "agent_id" = "agents"."id" FROM "agents"
  WHERE "agents"."tenant_id" = "bots"."tenant_id" AND "agents"."bot_id" = "bots"."id" AND "bots"."agent_id" IS NULL;
