#!/usr/bin/env bash
# Schema-only snapshot; application settings and private keys are never copied.
set -euo pipefail
umask 077

: "${DATABASE_URL:?DATABASE_URL is required}"
BACKUP_DIR="${BACKUP_DIR:-/app/backups/config}"
RETENTION_DAYS="${BACKUP_RETENTION_DAYS:-7}"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
BACKUP_NAME="schema_${STAMP}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

mkdir -p "$BACKUP_DIR" "$TMP_DIR/$BACKUP_NAME"
cockroach sql "$DATABASE_URL" --execute="SHOW CREATE ALL TABLES;" > "$TMP_DIR/$BACKUP_NAME/schema.sql"
test -s "$TMP_DIR/$BACKUP_NAME/schema.sql"
tar -czf "$TMP_DIR/${BACKUP_NAME}.tar.gz" -C "$TMP_DIR" "$BACKUP_NAME"

ENCRYPTION_FILE="${BACKUP_ENCRYPTION_PASSPHRASE_FILE:-}"
if [[ "${ENV:-development}" == "production" ]]; then
  if [[ -z "$ENCRYPTION_FILE" || ! -s "$ENCRYPTION_FILE" ]]; then
    echo "Production backup encryption key file is required." >&2
    exit 1
  fi
fi

if [[ -n "$ENCRYPTION_FILE" ]]; then
  OUTPUT="$BACKUP_DIR/${BACKUP_NAME}.tar.gz.gpg"
  gpg --batch --yes --pinentry-mode loopback --passphrase-file "$ENCRYPTION_FILE" \
    --symmetric --cipher-algo AES256 --output "$OUTPUT" "$TMP_DIR/${BACKUP_NAME}.tar.gz"
else
  OUTPUT="$BACKUP_DIR/${BACKUP_NAME}.tar.gz"
  cp "$TMP_DIR/${BACKUP_NAME}.tar.gz" "$OUTPUT"
fi

sha256sum "$OUTPUT" > "$OUTPUT.sha256"
find "$BACKUP_DIR" -type f \
  \( -name '*.tar.gz' -o -name '*.tar.gz.gpg' -o -name '*.sha256' \) \
  -mtime +"$RETENTION_DAYS" -delete

echo "Schema backup created: $(basename "$OUTPUT")"
