#!/bin/sh
# One-off, repeatable copy of the AI schemas from the shared API database into the dedicated hexta_ai database
# (DDD separation plan, Phase 1). Expand -> Backfill -> Cutover -> Contract: this script does Backfill and verification;
# switching AI_DATABASE_URL is the Cutover and dropping the source schema is the Contract step, which only runs with
# --drop-source after verification succeeds. Run it with the AI service stopped so no run is written during the copy.
#
# Required environment (never printed):
#   SOURCE_DATABASE_URL  superuser or owner URL of the shared database (holds ai_runtime and atlas_ai_revisions)
#   TARGET_DATABASE_URL  hexta_ai owner URL of the empty, provisioned hexta_ai database (infrastructure/local/init.sql
#                        or the production provisioning has already created the role, database and vector extension)
# Requires psql, pg_dump and pg_restore on PATH.
set -eu

drop_source=0
case "${1:-}" in
    '') ;;
    --drop-source) drop_source=1 ;;
    *) echo "Unknown argument: $1 (only --drop-source is supported)" >&2; exit 1 ;;
esac
test -n "${SOURCE_DATABASE_URL:-}" || { echo 'SOURCE_DATABASE_URL is required' >&2; exit 1; }
test -n "${TARGET_DATABASE_URL:-}" || { echo 'TARGET_DATABASE_URL is required' >&2; exit 1; }

dump_file=$(mktemp)
trap 'rm -f "$dump_file"' EXIT HUP INT TERM

# Per-table row counts for the AI tables, sorted, as "table count" lines.
tables='runs knowledge_sources knowledge_chunks session_summaries'
count_rows() {
    for t in $tables; do
        printf '%s %s\n' "$t" "$(psql "$1" -X -A -t -v ON_ERROR_STOP=1 -c "SELECT count(*) FROM ai_runtime.$t")"
    done
}

source_has_schema=$(psql "$SOURCE_DATABASE_URL" -X -A -t -v ON_ERROR_STOP=1 \
    -c "SELECT count(*) FROM pg_namespace WHERE nspname='ai_runtime'")
if [ "$source_has_schema" = 0 ]; then
    echo 'Source has no ai_runtime schema: nothing to copy.'
    exit 0
fi

# Refuse to copy over a target that already holds data. The tables may not exist yet, so probe before counting.
target_has_runs=$(psql "$TARGET_DATABASE_URL" -X -A -t -v ON_ERROR_STOP=1 -c "SELECT to_regclass('ai_runtime.runs') IS NOT NULL")
target_rows=0
if [ "$target_has_runs" = t ]; then
    target_rows=$(psql "$TARGET_DATABASE_URL" -X -A -t -v ON_ERROR_STOP=1 -c "SELECT (SELECT count(*) FROM ai_runtime.runs) + (SELECT count(*) FROM ai_runtime.knowledge_sources) + (SELECT count(*) FROM ai_runtime.session_summaries)")
fi
if [ "$target_rows" != 0 ]; then
    echo 'Target ai_runtime already holds data; refusing to copy over it.' >&2
    exit 1
fi

echo 'Dumping ai_runtime and atlas_ai_revisions from the source...'
pg_dump "$SOURCE_DATABASE_URL" --format=custom --no-owner --no-privileges \
    --schema=ai_runtime --schema=atlas_ai_revisions --file="$dump_file"

echo 'Restoring into the target (replacing empty provisioned objects)...'
pg_restore --dbname="$TARGET_DATABASE_URL" --no-owner --no-privileges --clean --if-exists --exit-on-error "$dump_file"

echo 'Verifying row counts...'
source_counts=$(count_rows "$SOURCE_DATABASE_URL")
target_counts=$(count_rows "$TARGET_DATABASE_URL")
if [ "$source_counts" != "$target_counts" ]; then
    echo 'Row counts differ between source and target:' >&2
    echo "source:" >&2; echo "$source_counts" >&2
    echo "target:" >&2; echo "$target_counts" >&2
    exit 1
fi
echo "$target_counts"

if [ "$drop_source" = 1 ]; then
    echo 'Dropping ai_runtime and atlas_ai_revisions from the source (counts verified).'
    psql "$SOURCE_DATABASE_URL" -X -v ON_ERROR_STOP=1 -c 'DROP SCHEMA ai_runtime CASCADE' -c 'DROP SCHEMA IF EXISTS atlas_ai_revisions CASCADE'
else
    echo 'Copy verified. Switch AI_DATABASE_URL to hexta_ai, soak, then re-run with --drop-source.'
fi
