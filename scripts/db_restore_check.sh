#!/usr/bin/env bash
set -euo pipefail

BACKUP_FILE="${1:?Usage: $0 <path/to/backup.dump>}"
: "${TEST_PG_ADMIN_URL:?TEST_PG_ADMIN_URL is required (postgres://... pointing at maintenance db)}"

TMP_DB="traccar_restore_check_$(date -u +%s)"
echo "Creating temporary restore database: ${TMP_DB}"
psql "$TEST_PG_ADMIN_URL" -v ON_ERROR_STOP=1 -c "CREATE DATABASE \"${TMP_DB}\";"
trap 'psql "$TEST_PG_ADMIN_URL" -c "DROP DATABASE IF EXISTS \"${TMP_DB}\";" >/dev/null 2>&1 || true' EXIT

RESTORE_URL="${TEST_PG_ADMIN_URL%/*}/${TMP_DB}"
pg_restore --no-owner --no-acl --exit-on-error --dbname="$RESTORE_URL" "$BACKUP_FILE"

psql "$RESTORE_URL" -v ON_ERROR_STOP=1 -c "SELECT PostGIS_Version();"
psql "$RESTORE_URL" -v ON_ERROR_STOP=1 -c "SELECT COUNT(*) AS positions_default_rows FROM positions_default;"
echo "Restore verification passed."
