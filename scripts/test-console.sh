#!/bin/sh
# Opens the Hexta test console (test/mockplatform UI) against the production-style server, for demos and load tests.
# Nothing is added to the deployed Compose stack: a throwaway container joins the stack's networks, reads the
# connector and API databases with read-only sessions and signs Facebook webhooks with the real Meta app secret, so
# only use it on test tenants. The UI listens on the server's loopback only; this script tunnels it to your machine.
#   ./scripts/test-console.sh up      build, start, and forward http://127.0.0.1:8090 (Ctrl-C closes the tunnel)
#   ./scripts/test-console.sh down    remove the container and its server files (binary, app secret copy)
# Env: TEST_CONSOLE_HOST (ssh alias, default eztech), TEST_CONSOLE_PORT (local port, default 8090),
#      HEXTA_DIR (server checkout, default /opt/hexta), HEXTA_NETWORK / HEXTA_DATA_NETWORK (Docker networks).
set -eu
host=${TEST_CONSOLE_HOST:-eztech}
port=${TEST_CONSOLE_PORT:-8090}
dir=${HEXTA_DIR:-/opt/hexta}
net=${HEXTA_NETWORK:-hexta-prod_default}
data_net=${HEXTA_DATA_NETWORK:-hexta-data}
name=hexta-test-console
cd "$(dirname "$0")/.."
case "${1:-up}" in
down)
    ssh "$host" "docker rm -f $name >/dev/null 2>&1 || true; rm -rf $dir/test-console; echo removed $name"
    ;;
up)
    (cd test && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o ../.test-console-bin ./cmd/mockplatform)
    trap 'rm -f .test-console-bin' EXIT
    ssh "$host" "umask 077; mkdir -p $dir/test-console"
    scp -q .test-console-bin "$host:$dir/test-console/mockplatform"
    ssh "$host" sh -s -- "$dir" "$net" "$data_net" "$name" <<'REMOTE'
set -eu
dir=$1; net=$2; data_net=$3; name=$4
env_file=$dir/infrastructure/prod/.env
val() { sed -n "s/^$1=//p" "$env_file" | tail -1; }
secret=$(val META_APP_SECRET); [ -n "$secret" ] || secret=$(cat "$dir/infrastructure/prod/secrets/meta_app_secret")
printf %s "$secret" >"$dir/test-console/app_secret"; chmod 644 "$dir/test-console/app_secret"
chmod 755 "$dir/test-console/mockplatform"
ro='?default_transaction_read_only=on&sslmode=disable'
docker rm -f "$name" >/dev/null 2>&1 || true
docker create --name "$name" --network "$net" --read-only --cap-drop ALL --security-opt no-new-privileges --user 65534 \
  --memory 256m -p 127.0.0.1:8090:8090 \
  -v "$dir/test-console/mockplatform:/mockplatform:ro" -v "$dir/test-console/app_secret:/secret:ro" \
  -e MOCK_APP_SECRET_FILE=/secret -e MOCK_LISTEN_ADDR=0.0.0.0:8090 -e MOCK_CONNECTOR_URL=http://connector:8091 \
  -e "MOCK_CONNECTOR_DB_URL=postgres://hexta_connector:$(val CONNECTOR_DB_PASSWORD)@postgres:5432/hexta_connector$ro" \
  -e "MOCK_API_DB_URL=postgres://hexta_api:$(val API_DB_PASSWORD)@postgres:5432/hexta$ro" \
  alpine:3.20 /mockplatform >/dev/null
docker network connect "$data_net" "$name"
docker start "$name" >/dev/null
echo "started $name"
REMOTE
    echo "Test console: http://127.0.0.1:$port (Ctrl-C to close the tunnel; './scripts/test-console.sh down' removes the container)"
    exec ssh -N -L "127.0.0.1:$port:127.0.0.1:8090" "$host"
    ;;
*)
    echo "usage: $0 up|down" >&2
    exit 2
    ;;
esac
