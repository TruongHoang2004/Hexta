-- Create "bot_playbook_versions" table
CREATE TABLE "bot_playbook_versions" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "bot_id" uuid NOT NULL,
  "number" bigint NOT NULL,
  "content" jsonb NOT NULL,
  "content_hash" character varying(64) NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "published_at" timestamptz NULL,
  "published_by" character varying(255) NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "bot_playbook_versions_number_key" UNIQUE ("tenant_id", "bot_id", "number"),
  CONSTRAINT "bot_playbook_versions_tenant_bot_id_key" UNIQUE ("tenant_id", "bot_id", "id"),
  CONSTRAINT "bot_playbook_versions_content_check" CHECK ((jsonb_typeof(content) = 'object'::text) AND (pg_column_size(content) <= 262144)),
  CONSTRAINT "bot_playbook_versions_number_check" CHECK (number > 0),
  CONSTRAINT "bot_playbook_versions_published_check" CHECK ((published_at IS NULL) = (published_by IS NULL))
);
-- Create index "idx_bot_playbook_versions_one_draft" to table: "bot_playbook_versions"
CREATE UNIQUE INDEX "idx_bot_playbook_versions_one_draft" ON "bot_playbook_versions" ("tenant_id", "bot_id") WHERE (published_at IS NULL);
-- Create "bot_playbooks" table
CREATE TABLE "bot_playbooks" (
  "tenant_id" character varying(36) NOT NULL,
  "bot_id" uuid NOT NULL,
  "active_version_id" uuid NULL,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "bot_id"),
  CONSTRAINT "bot_playbooks_version_check" CHECK (version > 0)
);
-- Modify "bot_playbook_versions" table
ALTER TABLE "bot_playbook_versions" ADD CONSTRAINT "bot_playbook_versions_playbook_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bot_playbooks" ("tenant_id", "bot_id") ON UPDATE NO ACTION ON DELETE CASCADE;
-- Modify "bot_playbooks" table
ALTER TABLE "bot_playbooks" ADD CONSTRAINT "bot_playbooks_active_version_fkey" FOREIGN KEY ("tenant_id", "bot_id", "active_version_id") REFERENCES "bot_playbook_versions" ("tenant_id", "bot_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION, ADD CONSTRAINT "bot_playbooks_bot_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bots" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE;
