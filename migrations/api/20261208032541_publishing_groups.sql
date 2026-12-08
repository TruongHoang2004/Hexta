-- Create "publishing_groups" table
CREATE TABLE "publishing_groups" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" text NOT NULL,
  "name_key" text NOT NULL,
  "require_approval" boolean NOT NULL DEFAULT false,
  "version" bigint NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_groups_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "publishing_groups_tenant_id_name_key_key" UNIQUE ("tenant_id", "name_key"),
  CONSTRAINT "publishing_groups_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "publishing_groups_version_check" CHECK (version > 0)
);
-- Create "publishing_group_channels" table
CREATE TABLE "publishing_group_channels" (
  "tenant_id" character varying(36) NOT NULL,
  "group_id" uuid NOT NULL,
  "channel_id" uuid NOT NULL,
  PRIMARY KEY ("group_id", "channel_id"),
  CONSTRAINT "publishing_group_channels_channel_fkey" FOREIGN KEY ("tenant_id", "channel_id") REFERENCES "channels" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "publishing_group_channels_group_fkey" FOREIGN KEY ("tenant_id", "group_id") REFERENCES "publishing_groups" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create "publishing_group_members" table
CREATE TABLE "publishing_group_members" (
  "tenant_id" character varying(36) NOT NULL,
  "group_id" uuid NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "role" text NOT NULL,
  PRIMARY KEY ("group_id", "user_id"),
  CONSTRAINT "publishing_group_members_group_fkey" FOREIGN KEY ("tenant_id", "group_id") REFERENCES "publishing_groups" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "publishing_group_members_role_check" CHECK (role = ANY (ARRAY['manager'::text, 'approver'::text, 'editor'::text, 'viewer'::text]))
);
