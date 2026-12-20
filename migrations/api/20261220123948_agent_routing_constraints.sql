-- Modify "agents" table
ALTER TABLE "agents" ADD CONSTRAINT "agents_name_check" CHECK (((type)::text = 'human'::text) OR ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))), ADD CONSTRAINT "agents_team_kind_check" CHECK (((type)::text = 'team'::text) = ((kind)::text = 'team'::text)), ALTER COLUMN "team_id" SET NOT NULL;
-- Create index "uq_agents_tenant_default" to table: "agents"
CREATE UNIQUE INDEX "uq_agents_tenant_default" ON "agents" ("tenant_id") WHERE is_default;
