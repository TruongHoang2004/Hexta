#!/bin/sh
# Builds every API binary into $1 (one go build: shared packages compile once). Used by the Dockerfile and by CI,
# which compiles on the runner and passes the result to the image (BUILD_MODE=prebuilt).
set -eu
out=${1:?output directory}
mkdir -p "$out"
out=$(cd "$out" && pwd)
cd "$(dirname "$0")/.."
CGO_ENABLED=0 GOOS=linux go build -trimpath -o "$out/" ./cmd/main.go
mv "$out/main" "$out/api"
CGO_ENABLED=0 GOOS=linux go build -trimpath -o "$out/" ./cmd/platform-operator ./cmd/ingress ./cmd/messaging-command ./cmd/knowledge-resync ./cmd/channel-events-backfill ./cmd/bot-events-backfill ./cmd/connection-events-backfill ./cmd/bot-worker ./cmd/stats-worker ./cmd/thread-state-check
