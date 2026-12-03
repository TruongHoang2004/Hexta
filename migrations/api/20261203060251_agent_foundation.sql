-- Create "bots" table
CREATE TABLE "bots" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "brain" character varying(16) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "settings" jsonb NOT NULL DEFAULT '{}',
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "bots_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "bots_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "bots_brain_check" CHECK ((brain)::text = ANY (ARRAY[('script'::character varying)::text, ('ai'::character varying)::text])),
  CONSTRAINT "bots_settings_check" CHECK (jsonb_typeof(settings) = 'object'::text)
);
-- Create index "uq_bots_tenant_default" to table: "bots"
CREATE UNIQUE INDEX "uq_bots_tenant_default" ON "bots" ("tenant_id") WHERE is_default;
-- Create "agents" table
CREATE TABLE "agents" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "type" character varying(16) NOT NULL,
  "member_id" character varying(255) NULL,
  "bot_id" uuid NULL,
  "status" character varying(16) NOT NULL,
  "review_policy" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "agents_tenant_bot_key" UNIQUE ("tenant_id", "bot_id"),
  CONSTRAINT "agents_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "agents_tenant_member_key" UNIQUE ("tenant_id", "member_id"),
  CONSTRAINT "agents_bot_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bots" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "agents_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "agents_link_check" CHECK ((((type)::text = 'human'::text) = (member_id IS NOT NULL)) AND (((type)::text = 'bot'::text) = (bot_id IS NOT NULL))),
  CONSTRAINT "agents_member_id_check" CHECK (char_length((member_id)::text) >= 1),
  CONSTRAINT "agents_review_policy_check" CHECK ((review_policy)::text = ANY (ARRAY[('none'::character varying)::text, ('required'::character varying)::text])),
  CONSTRAINT "agents_status_check" CHECK ((status)::text = ANY (ARRAY[('active'::character varying)::text, ('disabled'::character varying)::text])),
  CONSTRAINT "agents_type_check" CHECK ((type)::text = ANY (ARRAY[('human'::character varying)::text, ('bot'::character varying)::text]))
);
-- Create "teams" table
CREATE TABLE "teams" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(80) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "teams_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "teams_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "teams_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))
);
-- Create index "uq_teams_tenant_default" to table: "teams"
CREATE UNIQUE INDEX "uq_teams_tenant_default" ON "teams" ("tenant_id") WHERE is_default;
-- Create "inboxes" table
CREATE TABLE "inboxes" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(80) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "first_agent_id" uuid NULL,
  "fallback_team_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "inboxes_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "inboxes_fallback_team_fkey" FOREIGN KEY ("tenant_id", "fallback_team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "inboxes_first_agent_fkey" FOREIGN KEY ("tenant_id", "first_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "inboxes_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "inboxes_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))
);
-- Create index "uq_inboxes_tenant_default" to table: "inboxes"
CREATE UNIQUE INDEX "uq_inboxes_tenant_default" ON "inboxes" ("tenant_id") WHERE is_default;
-- Create "inbox_connections" table
CREATE TABLE "inbox_connections" (
  "tenant_id" character varying(36) NOT NULL,
  "inbox_id" uuid NOT NULL,
  "connection_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("connection_id"),
  CONSTRAINT "inbox_connections_connection_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "messaging_connections" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "inbox_connections_inbox_fkey" FOREIGN KEY ("tenant_id", "inbox_id") REFERENCES "inboxes" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_inbox_connections_inbox" to table: "inbox_connections"
CREATE INDEX "idx_inbox_connections_inbox" ON "inbox_connections" ("tenant_id", "inbox_id");
-- Create "team_agents" table
CREATE TABLE "team_agents" (
  "tenant_id" character varying(36) NOT NULL,
  "team_id" uuid NOT NULL,
  "agent_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "team_id", "agent_id"),
  CONSTRAINT "team_agents_agent_fkey" FOREIGN KEY ("tenant_id", "agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "team_agents_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_team_agents_agent" to table: "team_agents"
CREATE INDEX "idx_team_agents_agent" ON "team_agents" ("tenant_id", "agent_id");
