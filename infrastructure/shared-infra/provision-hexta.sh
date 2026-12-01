#!/bin/sh
# Idempotently creates Hexta's roles, databases, schemas and the pgvector extension inside the shared Postgres
# (the shared-infra equivalent of prod/init-db.sh, which only runs on an empty bundled volume). Safe to re-run;
# it also re-syncs the role passwords from infrastructure/prod/.env. Run on the server as a user that can use Docker.
set -eu
cd "$(dirname "$0")/../.."
set -a
. infrastructure/prod/.env
set +a
c=${SHARED_POSTGRES_CONTAINER:-shared-postgres}
psqlx() { docker exec -i -e API_DB_PASSWORD -e AI_DB_PASSWORD -e CONNECTOR_DB_PASSWORD -e MEDIA_DB_PASSWORD "$c" psql -v ON_ERROR_STOP=1 -U postgres "$@"; }

psqlx -d postgres <<'SQL'
\getenv api_pw API_DB_PASSWORD
\getenv ai_pw AI_DB_PASSWORD
\getenv connector_pw CONNECTOR_DB_PASSWORD
SELECT format('CREATE ROLE %I LOGIN', r) FROM (VALUES ('hexta_api'), ('hexta_ai'), ('hexta_connector')) v(r)
  WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = r) \gexec
SELECT format('ALTER ROLE hexta_api PASSWORD %L', :'api_pw') \gexec
SELECT format('ALTER ROLE hexta_ai PASSWORD %L', :'ai_pw') \gexec
SELECT format('ALTER ROLE hexta_connector PASSWORD %L', :'connector_pw') \gexec
SELECT 'CREATE DATABASE hexta OWNER hexta_api' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'hexta') \gexec
SELECT 'CREATE DATABASE hexta_connector OWNER hexta_connector' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'hexta_connector') \gexec
REVOKE CONNECT ON DATABASE hexta FROM PUBLIC;
GRANT CONNECT ON DATABASE hexta TO hexta_api, hexta_ai;
REVOKE CONNECT ON DATABASE hexta_connector FROM PUBLIC;
GRANT CONNECT ON DATABASE hexta_connector TO hexta_connector;
SQL

# Media is optional (compose.prod.media.yml): provisioned only when MEDIA_DB_PASSWORD is set in .env.
if [ -n "${MEDIA_DB_PASSWORD:-}" ]; then
psqlx -d postgres <<'SQL'
\getenv media_pw MEDIA_DB_PASSWORD
SELECT 'CREATE ROLE hexta_media LOGIN' WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'hexta_media') \gexec
SELECT format('ALTER ROLE hexta_media PASSWORD %L', :'media_pw') \gexec
SELECT 'CREATE DATABASE hexta_media OWNER hexta_media' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'hexta_media') \gexec
REVOKE CONNECT ON DATABASE hexta_media FROM PUBLIC;
GRANT CONNECT ON DATABASE hexta_media TO hexta_media;
SQL
fi

psqlx -d hexta <<'SQL'
ALTER SCHEMA public OWNER TO hexta_api;
CREATE SCHEMA IF NOT EXISTS ai_runtime AUTHORIZATION hexta_ai;
CREATE SCHEMA IF NOT EXISTS atlas_ai_revisions AUTHORIZATION hexta_ai;
CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;
SQL
echo "hexta databases provisioned in $c"
