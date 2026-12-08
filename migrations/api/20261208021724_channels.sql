-- Modify "channel_oauth_states" table
ALTER TABLE "channel_oauth_states" DROP CONSTRAINT "channel_oauth_states_platform_check";
-- Create "channels" table
CREATE TABLE "channels" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "platform" text NOT NULL,
  "account_id" text NOT NULL,
  "account_name" text NOT NULL DEFAULT '',
  "account_username" text NOT NULL DEFAULT '',
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "channels_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "channels_tenant_id_platform_account_id_key" UNIQUE ("tenant_id", "platform", "account_id"),
  CONSTRAINT "channels_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION
);
-- Modify "messaging_connections" table
ALTER TABLE "messaging_connections" ADD COLUMN "channel_id" uuid NULL, ADD CONSTRAINT "messaging_connections_channel_fkey" FOREIGN KEY ("tenant_id", "channel_id") REFERENCES "channels" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
