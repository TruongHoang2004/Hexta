-- Team bots (owner decision 2026-12-06: a person bot is a whole team of one or more members). A bot of brain "team"
-- names the team whose active members take the inbox's new conversations; its agent is of kind "team".
-- Modify "bots" table
ALTER TABLE "bots" ADD COLUMN "team_id" uuid NULL, DROP CONSTRAINT "bots_brain_check", ADD CONSTRAINT "bots_brain_check" CHECK ((brain)::text = ANY ((ARRAY['script'::character varying, 'ai'::character varying, 'team'::character varying])::text[])), ADD CONSTRAINT "bots_team_check" CHECK ((((brain)::text = 'team'::text) = (team_id IS NOT NULL))), ADD CONSTRAINT "bots_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- Modify "agents" table
ALTER TABLE "agents" DROP CONSTRAINT "agents_kind_check", ADD CONSTRAINT "agents_kind_check" CHECK ((kind)::text = ANY ((ARRAY['person'::character varying, 'ai'::character varying, 'script'::character varying, 'team'::character varying])::text[]));
