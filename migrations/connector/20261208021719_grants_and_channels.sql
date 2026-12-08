-- Modify "connections" table
ALTER TABLE "connector"."connections" DROP CONSTRAINT "connections_platform_check";
-- Create "grants" table
CREATE TABLE "connector"."grants" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "platform" text NOT NULL,
  "access_ciphertext" bytea NOT NULL,
  "refresh_ciphertext" bytea NULL,
  "key_version" integer NOT NULL,
  "seal_context" text NOT NULL,
  "scopes" text[] NOT NULL DEFAULT '{}',
  "access_expires_at" timestamptz NULL,
  "refresh_expires_at" timestamptz NULL,
  "version" bigint NOT NULL DEFAULT 1,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "grants_version_check" CHECK (version > 0)
);
-- Create "channels" table
CREATE TABLE "connector"."channels" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "platform" text NOT NULL,
  "account_id" text NOT NULL,
  "grant_id" uuid NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "channels_tenant_id_platform_account_id_key" UNIQUE ("tenant_id", "platform", "account_id"),
  CONSTRAINT "channels_grant_id_fkey" FOREIGN KEY ("grant_id") REFERENCES "connector"."grants" ("id") ON UPDATE NO ACTION ON DELETE SET NULL
);
