#!/bin/sh
# Production Compose wrapper for the single-host deployment (see infrastructure/README.deploy.md).
# Loads only infrastructure/prod/.env; never prints resolved configuration.
set -eu
cd "$(dirname "$0")/.."
env_file=infrastructure/prod/.env
if [ ! -f "$env_file" ]; then
    echo "Missing $env_file; copy infrastructure/prod/.env.example and fill it in." >&2
    exit 1
fi
# Connector secrets live in .env. Servers set up before 2026-12-01 may still keep them as files in prod/secrets/:
# a value missing from .env is read from its file when this user can read it (root can; the deploy agent's `deploy`
# user cannot read the uid-10001 files, so such servers must move the values to .env before this release deploys).
for pair in CONNECTOR_CREDENTIAL_KEY:connector_credential_key META_APP_SECRET:meta_app_secret META_VERIFY_TOKEN:meta_verify_token; do
    var=${pair%%:*}
    file=infrastructure/prod/secrets/${pair#*:}
    grep -qE "^$var=.+" "$env_file" && continue
    if [ -r "$file" ] && [ -s "$file" ]; then
        export "$var=$(cat "$file")"
    elif [ -e "$file" ]; then
        echo "$var is only in $file, which $(id -un) cannot read: move the connector secrets to $env_file" \
            "(infrastructure/README.deploy.md, \"Move connector secrets to .env\")" >&2
        exit 1
    else
        echo "Missing $var in $env_file; see infrastructure/README.deploy.md" >&2
        exit 1
    fi
done
# Image version: an explicit HEXTA_IMAGE_TAG wins; otherwise the tag the deploy agent last deployed.
if [ -z "${HEXTA_IMAGE_TAG:-}" ] && [ -s infrastructure/prod/state/deployed ]; then
    HEXTA_IMAGE_TAG=$(cat infrastructure/prod/state/deployed)
    export HEXTA_IMAGE_TAG
fi
# Extra -f files (local build override) must come before the Compose command; see compose.prod.build.yml.
exec docker compose --env-file "$env_file" -f infrastructure/compose.prod.yml "$@"
