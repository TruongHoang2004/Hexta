-- Modify "tenants" table
ALTER TABLE "tenants" ADD CONSTRAINT "tenants_bot_runtime_check" CHECK ((bot_runtime)::text = ANY ((ARRAY['v1'::character varying, 'v2'::character varying])::text[])), ADD COLUMN "bot_runtime" character varying(8) NOT NULL DEFAULT 'v1';
-- Create "bot_runtime_decisions" table
CREATE TABLE "bot_runtime_decisions" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_id" uuid NOT NULL,
  "turn_id" uuid NOT NULL,
  "thread_id" uuid NOT NULL,
  "trigger_message_id" uuid NOT NULL,
  "bot_agent_id" uuid NOT NULL,
  "mode" character varying(8) NOT NULL,
  "status" character varying(16) NOT NULL,
  "route" character varying(16) NULL,
  "script_version_id" character varying(36) NULL,
  "outcome" character varying(32) NULL,
  "reason" character varying(64) NULL,
  "turn_version" bigint NOT NULL,
  "control_generation" bigint NOT NULL,
  "context_revision" bigint NOT NULL,
  "attempts" integer NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "bot_runtime_decisions_event_key" UNIQUE ("event_id"),
  CONSTRAINT "bot_runtime_decisions_tenant_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "bot_runtime_decisions_mode_check" CHECK ((mode)::text = ANY ((ARRAY['shadow'::character varying, 'act'::character varying])::text[])),
  CONSTRAINT "bot_runtime_decisions_route_check" CHECK ((route IS NULL) OR ((route)::text = ANY ((ARRAY['script'::character varying, 'answer'::character varying, 'clarify'::character varying, 'handoff'::character varying, 'ai'::character varying])::text[]))),
  CONSTRAINT "bot_runtime_decisions_status_check" CHECK ((status)::text = ANY ((ARRAY['waiting'::character varying, 'done'::character varying])::text[]))
);
-- Create index "idx_bot_runtime_decisions_trigger" to table: "bot_runtime_decisions"
CREATE INDEX "idx_bot_runtime_decisions_trigger" ON "bot_runtime_decisions" ("tenant_id", "trigger_message_id");
-- Create index "idx_bot_runtime_decisions_waiting" to table: "bot_runtime_decisions"
CREATE INDEX "idx_bot_runtime_decisions_waiting" ON "bot_runtime_decisions" ("available_at") WHERE ((status)::text = 'waiting'::text);
