-- Idempotent local-only role provisioning; works with existing demo volumes.
-- Messaging write boundary: the login role of the API processes other than messaging-command. The migration
-- 20261209100000_messaging_write_boundary revokes its write access to conversation tables, but only if the role
-- exists when it runs, so this file creates it first. The demo connects as it only when DEMO_APP_DB_USER is set.
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='hexta_api_app') THEN
        CREATE ROLE hexta_api_app LOGIN PASSWORD 'local-app-only';
    END IF;
END $$;
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='hexta_ai') THEN
        CREATE ROLE hexta_ai LOGIN PASSWORD 'local-ai-only';
    END IF;
END $$;
-- AI owns a separate database that no other application login can reach (mirrors connector and media isolation).
-- Phase 1 of the DDD separation plan: ai_runtime no longer lives in the shared hexta_demo database.
SELECT 'CREATE DATABASE hexta_ai OWNER hexta_ai' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_ai')
\gexec
REVOKE CONNECT ON DATABASE hexta_ai FROM PUBLIC;
GRANT CONNECT ON DATABASE hexta_ai TO hexta_ai;
-- pgvector for the AI knowledge store. It is not a trusted extension, so the superuser creates it inside hexta_ai; the
-- non-superuser AI migration then finds it (CREATE EXTENSION IF NOT EXISTS is a no-op). The schemas below are the AI
-- owner's: ai_runtime for data and atlas_ai_revisions for Atlas metadata, separate from API revisions.
\connect hexta_ai
CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;
CREATE SCHEMA IF NOT EXISTS ai_runtime AUTHORIZATION hexta_ai;
CREATE SCHEMA IF NOT EXISTS atlas_ai_revisions AUTHORIZATION hexta_ai;
\connect hexta_demo
-- The shared API database is no longer reachable by the AI, connector or media logins: only the owner/superuser and
-- the restricted API app role keep CONNECT (the other service roles never held a grant of their own, only PUBLIC's).
DO $$ BEGIN
    EXECUTE format('REVOKE CONNECT ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO hexta_api_app', current_database());
END $$;
-- Disposable developer databases are never application databases.
SELECT 'CREATE DATABASE hexta_atlas_dev_api' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_atlas_dev_api')
\gexec
SELECT 'CREATE DATABASE hexta_atlas_dev_ai' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_atlas_dev_ai')
\gexec

-- Connector owns a separate database that the API login cannot reach (mirrors production isolation).
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='hexta_connector') THEN
        CREATE ROLE hexta_connector LOGIN PASSWORD 'local-connector-only';
    END IF;
END $$;
SELECT 'CREATE DATABASE hexta_connector OWNER hexta_connector' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_connector')
\gexec
REVOKE CONNECT ON DATABASE hexta_connector FROM PUBLIC;
GRANT CONNECT ON DATABASE hexta_connector TO hexta_connector;
SELECT 'CREATE DATABASE hexta_atlas_dev_connector' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_atlas_dev_connector')
\gexec

-- Publishing owns a separate database (DDD plan phase 3); its login cannot reach any other database.
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='hexta_publishing') THEN
        CREATE ROLE hexta_publishing LOGIN PASSWORD 'local-publishing-only';
    END IF;
END $$;
SELECT 'CREATE DATABASE hexta_publishing OWNER hexta_publishing' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_publishing')
\gexec
REVOKE CONNECT ON DATABASE hexta_publishing FROM PUBLIC;
GRANT CONNECT ON DATABASE hexta_publishing TO hexta_publishing;
SELECT 'CREATE DATABASE hexta_atlas_dev_publishing' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_atlas_dev_publishing')
\gexec

-- The bot runtime owns a separate database (DDD plan phase 4); its login cannot reach any other database.
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='hexta_bot') THEN
        CREATE ROLE hexta_bot LOGIN PASSWORD 'local-bot-only';
    END IF;
END $$;
SELECT 'CREATE DATABASE hexta_bot OWNER hexta_bot' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_bot')
\gexec
REVOKE CONNECT ON DATABASE hexta_bot FROM PUBLIC;
GRANT CONNECT ON DATABASE hexta_bot TO hexta_bot;
SELECT 'CREATE DATABASE hexta_atlas_dev_bot' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_atlas_dev_bot')
\gexec

-- Conversation owns a separate database (DDD plan phase 5); its login cannot reach any other database.
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='hexta_conversation') THEN
        CREATE ROLE hexta_conversation LOGIN PASSWORD 'local-conversation-only';
    END IF;
END $$;
SELECT 'CREATE DATABASE hexta_conversation OWNER hexta_conversation' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_conversation')
\gexec
REVOKE CONNECT ON DATABASE hexta_conversation FROM PUBLIC;
GRANT CONNECT ON DATABASE hexta_conversation TO hexta_conversation;
SELECT 'CREATE DATABASE hexta_atlas_dev_conversation' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_atlas_dev_conversation')
\gexec

-- Media owns a separate database as well (local only; the demo runs no media service yet).
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='hexta_media') THEN
        CREATE ROLE hexta_media LOGIN PASSWORD 'local-media-only';
    END IF;
END $$;
SELECT 'CREATE DATABASE hexta_media OWNER hexta_media' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_media')
\gexec
REVOKE CONNECT ON DATABASE hexta_media FROM PUBLIC;
GRANT CONNECT ON DATABASE hexta_media TO hexta_media;
SELECT 'CREATE DATABASE hexta_atlas_dev_media' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='hexta_atlas_dev_media')
\gexec
