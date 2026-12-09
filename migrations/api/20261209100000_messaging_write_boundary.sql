-- Messaging write boundary: only the messaging command process writes conversation tables.
--
-- The API-family processes other than messaging-command (public API, ingress worker, bot worker) connect as the
-- login role hexta_api_app. This migration lets that role read and write everything except the conversation tables,
-- which it may only read. messaging-command connects as the owner role and keeps full access. The role is created by
-- database provisioning (infrastructure/local/init.sql, prod/init-db.sh, shared-infra/provision-hexta.sh), never by
-- this migration; where it does not exist (tests, single-role setups) the migration changes nothing.
--
-- Rollout: create the role BEFORE this migration is applied, or re-apply the grants below once it exists. Verify with
--   SELECT has_table_privilege('hexta_api_app', 'messaging_messages', 'INSERT');   -- must be false
-- A new table that belongs to this boundary must REVOKE the same privileges in the migration that creates it.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'hexta_api_app') THEN
    GRANT USAGE ON SCHEMA public TO hexta_api_app;
    GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO hexta_api_app;
    GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO hexta_api_app;
    ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO hexta_api_app;
    ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO hexta_api_app;
    REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON
      messaging_threads, messaging_turns, messaging_messages, messaging_message_attachments, messaging_uploads,
      messaging_ingress, outbound_intents, outbound_attempts
    FROM hexta_api_app;
  END IF;
END
$$;
