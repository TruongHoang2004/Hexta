-- Create "tenant_ai_instructions" table
CREATE TABLE "tenant_ai_instructions" (
  "tenant_id" character varying(36) NOT NULL,
  "instructions" text NOT NULL,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id"),
  CONSTRAINT "tenant_ai_instructions_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "tenant_ai_instructions_instructions_check" CHECK (char_length(instructions) <= 2000),
  CONSTRAINT "tenant_ai_instructions_version_check" CHECK (version > 0)
);
