#!/usr/bin/env bash
set -euo pipefail

: "${DATABASE_URL:?DATABASE_URL is required}"
BACKUP_DIR="${BACKUP_DIR:-./backups}"
mkdir -p "$BACKUP_DIR"

STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
OUT_FILE="${BACKUP_DIR}/traccar_go_${STAMP}.dump"

echo "Creating PostgreSQL custom-format backup: ${OUT_FILE}"
pg_dump --format=custom --no-owner --no-acl --dbname="$DATABASE_URL" --file="$OUT_FILE"
sha256sum "$OUT_FILE" > "${OUT_FILE}.sha256"
echo "Backup complete."
