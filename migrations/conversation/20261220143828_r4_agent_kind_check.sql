-- Modify "agents" table
ALTER TABLE "public"."agents" DROP CONSTRAINT "agents_kind_check", ADD CONSTRAINT "agents_kind_check" CHECK ((kind)::text = ANY ((ARRAY['bot'::character varying, 'team'::character varying])::text[])), DROP CONSTRAINT "agents_link_check", ADD CONSTRAINT "agents_link_check" CHECK (((kind)::text = 'bot'::text) = (bot_id IS NOT NULL));
