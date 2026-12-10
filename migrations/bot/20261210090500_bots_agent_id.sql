-- Modify "bots" table
ALTER TABLE "public"."bots" ADD COLUMN "agent_id" uuid NULL, ADD CONSTRAINT "bots_tenant_agent_key" UNIQUE ("tenant_id", "agent_id");
