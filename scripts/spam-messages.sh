#!/bin/sh
# Runs scripts/spam-messages.py inside the production Docker network on the server, so it can reach the connector
# (not published to the host) with the real app secret from infrastructure/prod. Test tenants only.
# Example: ./scripts/spam-messages.sh --page-id 1142894052248262 --count 200 --rate 5 --customers 20
set -eu
cd "$(dirname "$0")/.."
env_file=infrastructure/prod/.env
secret=$(sed -n 's/^META_APP_SECRET=//p' "$env_file" | tail -1)
[ -n "$secret" ] || secret=$(cat infrastructure/prod/secrets/meta_app_secret 2>/dev/null || true)
[ -n "$secret" ] || { echo "META_APP_SECRET not found in $env_file or secrets/" >&2; exit 1; }
META_APP_SECRET=$secret exec docker run --rm -e META_APP_SECRET --network "${HEXTA_NETWORK:-hexta-prod_default}" \
    -v "$PWD/scripts/spam-messages.py:/spam.py:ro" python:3.12-alpine python /spam.py "$@"
