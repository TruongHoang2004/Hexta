#!/bin/sh
# Builds every publishing service binary into $1.
set -eu
out=${1:?output directory}
mkdir -p "$out"
out=$(cd "$out" && pwd)
cd "$(dirname "$0")/.."
CGO_ENABLED=0 GOOS=linux go build -trimpath -o "$out/" ./cmd/publishing-http ./cmd/publishing-worker
