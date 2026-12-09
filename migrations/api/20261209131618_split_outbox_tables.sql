-- Create "bot_outbox" table
CREATE TABLE "bot_outbox" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_type" character varying(64) NOT NULL,
  "aggregate_id" character varying(36) NOT NULL,
  "payload" jsonb NOT NULL,
  "state" character varying(20) NOT NULL DEFAULT 'pending',
  "attempts" integer NOT NULL DEFAULT 0,
  "fence" bigint NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "created_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "published_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "chk_bot_outbox_state" CHECK ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text, ('published'::character varying)::text, ('failed'::character varying)::text, ('cancelled'::character varying)::text]))
);
-- Create index "idx_bot_outbox_pending" to table: "bot_outbox"
CREATE INDEX "idx_bot_outbox_pending" ON "bot_outbox" ("available_at") WHERE ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text]));
-- Create "conversation_outbox" table
CREATE TABLE "conversation_outbox" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_type" character varying(64) NOT NULL,
  "aggregate_id" character varying(36) NOT NULL,
  "payload" jsonb NOT NULL,
  "state" character varying(20) NOT NULL DEFAULT 'pending',
  "attempts" integer NOT NULL DEFAULT 0,
  "fence" bigint NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "created_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "published_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "chk_conversation_outbox_state" CHECK ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text, ('published'::character varying)::text, ('failed'::character varying)::text, ('cancelled'::character varying)::text]))
);
-- Create index "idx_conversation_outbox_pending" to table: "conversation_outbox"
CREATE INDEX "idx_conversation_outbox_pending" ON "conversation_outbox" ("available_at") WHERE ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text]));
-- Create "core_outbox" table
CREATE TABLE "core_outbox" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_type" character varying(64) NOT NULL,
  "aggregate_id" character varying(36) NOT NULL,
  "payload" jsonb NOT NULL,
  "state" character varying(20) NOT NULL DEFAULT 'pending',
  "attempts" integer NOT NULL DEFAULT 0,
  "fence" bigint NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "created_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "published_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "chk_core_outbox_state" CHECK ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text, ('published'::character varying)::text, ('failed'::character varying)::text, ('cancelled'::character varying)::text]))
);
-- Create index "idx_core_outbox_pending" to table: "core_outbox"
CREATE INDEX "idx_core_outbox_pending" ON "core_outbox" ("available_at") WHERE ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text]));
-- Create "publishing_outbox" table
CREATE TABLE "publishing_outbox" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_type" character varying(64) NOT NULL,
  "aggregate_id" character varying(36) NOT NULL,
  "payload" jsonb NOT NULL,
  "state" character varying(20) NOT NULL DEFAULT 'pending',
  "attempts" integer NOT NULL DEFAULT 0,
  "fence" bigint NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "created_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "published_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "chk_publishing_outbox_state" CHECK ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text, ('published'::character varying)::text, ('failed'::character varying)::text, ('cancelled'::character varying)::text]))
);
-- Create index "idx_publishing_outbox_pending" to table: "publishing_outbox"
CREATE INDEX "idx_publishing_outbox_pending" ON "publishing_outbox" ("available_at") WHERE ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text]));
-- Carry over every event the shared outbox has not finished (pending or leased) to the outbox of the context that owns
-- its type, with attempts, fence and lease intact, so no committed business change loses its event. Terminal rows
-- (published, failed, cancelled) stay in the legacy table as history; the legacy table is dropped by a later contract
-- migration after a soak. Types without a dedicated mapping go to core_outbox, matching model.OutboxTable.
INSERT INTO "conversation_outbox" SELECT * FROM "domain_events" WHERE "state" IN ('pending', 'leased') AND "event_type" IN ('outbound.intent', 'messaging.conversation.changed', 'agent.event') ON CONFLICT ("id") DO NOTHING;
INSERT INTO "publishing_outbox" SELECT * FROM "domain_events" WHERE "state" IN ('pending', 'leased') AND "event_type" = 'publishing.intent' ON CONFLICT ("id") DO NOTHING;
INSERT INTO "core_outbox" SELECT * FROM "domain_events" WHERE "state" IN ('pending', 'leased') AND "event_type" NOT IN ('outbound.intent', 'messaging.conversation.changed', 'agent.event', 'publishing.intent') ON CONFLICT ("id") DO NOTHING;
