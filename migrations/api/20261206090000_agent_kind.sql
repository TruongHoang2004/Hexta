-- Bot kind (channel routing plan A1, owner decision 2026-12-04): every agent row is a bot of one kind. Backfill from
-- the agent type and the bot brain, then require it.
ALTER TABLE "agents" ADD COLUMN "kind" character varying(32) NULL;
UPDATE "agents" a SET "kind" = CASE WHEN a.type = 'human' THEN 'person'
  ELSE (SELECT b.brain FROM "bots" b WHERE b.tenant_id = a.tenant_id AND b.id = a.bot_id) END;
-- Modify "agents" table
ALTER TABLE "agents" ALTER COLUMN "kind" SET NOT NULL, ADD CONSTRAINT "agents_kind_check" CHECK ((kind)::text = ANY ((ARRAY['person'::character varying, 'ai'::character varying, 'script'::character varying])::text[])), ADD CONSTRAINT "agents_kind_type_check" CHECK ((((type)::text = 'human'::text) = ((kind)::text = 'person'::text)));
