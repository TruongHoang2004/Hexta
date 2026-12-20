-- Modify "agents" table
ALTER TABLE "public"."agents" DROP CONSTRAINT "agents_type_check", ADD CONSTRAINT "agents_type_check" CHECK ((type)::text = ANY (ARRAY[('human'::character varying)::text, ('bot'::character varying)::text, ('team'::character varying)::text])), ADD CONSTRAINT "agents_inactivity_check" CHECK ((session_inactivity_minutes >= 60) AND (session_inactivity_minutes <= 10080)), ADD CONSTRAINT "agents_name_check" CHECK (((type)::text = 'human'::text) OR ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))), ADD CONSTRAINT "agents_team_kind_check" CHECK (((type)::text = 'team'::text) = ((kind)::text = 'team'::text)), ADD COLUMN "name" character varying(80) NOT NULL DEFAULT '', ADD COLUMN "team_id" uuid NOT NULL, ADD COLUMN "session_inactivity_minutes" integer NOT NULL DEFAULT 1440, ADD COLUMN "is_default" boolean NOT NULL DEFAULT false, ADD CONSTRAINT "agents_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "public"."teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- Create index "uq_agents_tenant_default" to table: "agents"
CREATE UNIQUE INDEX "uq_agents_tenant_default" ON "public"."agents" ("tenant_id") WHERE is_default;
-- Create "connection_agents" table
CREATE TABLE "public"."connection_agents" (
  "connection_id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "agent_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("connection_id"),
  CONSTRAINT "connection_agents_agent_fkey" FOREIGN KEY ("tenant_id", "agent_id") REFERENCES "public"."agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "connection_agents_connection_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "public"."messaging_connections" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_connection_agents_agent" to table: "connection_agents"
CREATE INDEX "idx_connection_agents_agent" ON "public"."connection_agents" ("tenant_id", "agent_id");
