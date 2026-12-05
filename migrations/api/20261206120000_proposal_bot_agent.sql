-- Accountability (channel routing plan A4): every bot decision record names the bot agent that made it. Backfill from
-- the bot runtime decision with the same ID (decision ID = bot send request ID = proposal ID).
-- Modify "messaging_reply_proposals" table
ALTER TABLE "messaging_reply_proposals" ADD COLUMN "bot_agent_id" uuid NULL, ADD CONSTRAINT "messaging_reply_proposals_bot_agent_fkey" FOREIGN KEY ("tenant_id", "bot_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
UPDATE "messaging_reply_proposals" p SET "bot_agent_id" = d.bot_agent_id
  FROM "bot_runtime_decisions" d WHERE d.tenant_id = p.tenant_id AND d.id = p.id;
