-- Create "publishing_audit_logs" table
CREATE TABLE "public"."publishing_audit_logs" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "action" character varying(64) NOT NULL,
  "entity_type" character varying(64) NOT NULL,
  "entity_id" character varying(36) NOT NULL,
  "after_state" jsonb NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY ("id")
);
-- Create index "idx_publishing_audit_logs_entity" to table: "publishing_audit_logs"
CREATE INDEX "idx_publishing_audit_logs_entity" ON "public"."publishing_audit_logs" ("tenant_id", "entity_type", "entity_id", "created_at" DESC);
