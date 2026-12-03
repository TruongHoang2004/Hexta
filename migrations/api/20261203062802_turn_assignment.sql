-- Modify "messaging_turns" table
ALTER TABLE "messaging_turns" ADD COLUMN "assignee_agent_id" uuid NULL, ADD COLUMN "team_id" uuid NULL, ADD COLUMN "inbox_id" uuid NULL, ADD CONSTRAINT "messaging_turns_assignee_agent_fkey" FOREIGN KEY ("tenant_id", "assignee_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION, ADD CONSTRAINT "messaging_turns_inbox_fkey" FOREIGN KEY ("tenant_id", "inbox_id") REFERENCES "inboxes" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION, ADD CONSTRAINT "messaging_turns_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- Create index "idx_messaging_turns_open_agent" to table: "messaging_turns"
CREATE INDEX "idx_messaging_turns_open_agent" ON "messaging_turns" ("tenant_id", "assignee_agent_id") WHERE (((lifecycle)::text = 'open'::text) AND (assignee_agent_id IS NOT NULL));
-- Create index "idx_messaging_turns_open_team_queue" to table: "messaging_turns"
CREATE INDEX "idx_messaging_turns_open_team_queue" ON "messaging_turns" ("tenant_id", "team_id") WHERE (((lifecycle)::text = 'open'::text) AND (assignee_agent_id IS NULL));
