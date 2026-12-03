-- Modify "bots" table
ALTER TABLE "bots" ADD CONSTRAINT "bots_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80)), ADD COLUMN "name" character varying(80) NOT NULL DEFAULT 'Bot';
-- Modify "inboxes" table
ALTER TABLE "inboxes" ADD CONSTRAINT "inboxes_inactivity_check" CHECK ((turn_inactivity_minutes >= 60) AND (turn_inactivity_minutes <= 10080)), ADD COLUMN "turn_inactivity_minutes" integer NOT NULL DEFAULT 1440;
