-- Modify "connections" table
ALTER TABLE "connector"."connections" DROP CONSTRAINT "connections_platform_check", ADD CONSTRAINT "connections_platform_check" CHECK (platform = ANY (ARRAY['facebook'::text, 'telegram'::text, 'testplatform'::text]));
