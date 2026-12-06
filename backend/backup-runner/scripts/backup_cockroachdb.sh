#!/usr/bin/env bash
# Encrypted local snapshot of the application database.
set -euo pipefail
umask 077

: "${DATABASE_URL:?DATABASE_URL is required}"
BACKUP_DIR="${BACKUP_DIR:-/app/backups/database}"
RETENTION_DAYS="${BACKUP_RETENTION_DAYS:-7}"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
BACKUP_NAME="national_security_${STAMP}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

mkdir -p "$BACKUP_DIR"
SQL_FILE="$TMP_DIR/${BACKUP_NAME}.sql"
ARCHIVE_FILE="$TMP_DIR/${BACKUP_NAME}.tar.gz"

echo "Exporting CockroachDB database..."
cockroach dump "$DATABASE_URL" --database="${BACKUP_DATABASE:-defaultdb}" > "$SQL_FILE"
test -s "$SQL_FILE"

tar -czf "$ARCHIVE_FILE" -C "$TMP_DIR" "$(basename "$SQL_FILE")"
gzip -t "$ARCHIVE_FILE"

ENCRYPTION_FILE="${BACKUP_ENCRYPTION_PASSPHRASE_FILE:-}"
if [[ "${ENV:-development}" == "production" ]]; then
  if [[ -z "$ENCRYPTION_FILE" || ! -s "$ENCRYPTION_FILE" ]]; then
    echo "Production backup encryption key file is required." >&2
    exit 1
  fi
fi

if [[ -n "$ENCRYPTION_FILE" ]]; then
  test -s "$ENCRYPTION_FILE"
  OUTPUT="$BACKUP_DIR/${BACKUP_NAME}.tar.gz.gpg"
  gpg --batch --yes --pinentry-mode loopback \
    --passphrase-file "$ENCRYPTION_FILE" \
    --symmetric --cipher-algo AES256 \
    --output "$OUTPUT" "$ARCHIVE_FILE"
  gpg --batch --yes --pinentry-mode loopback \
    --passphrase-file "$ENCRYPTION_FILE" \
    --output "$TMP_DIR/verify.tar.gz" --decrypt "$OUTPUT"
  tar -tzf "$TMP_DIR/verify.tar.gz" >/dev/null
else
  OUTPUT="$BACKUP_DIR/${BACKUP_NAME}.tar.gz"
  cp "$ARCHIVE_FILE" "$OUTPUT"
fi

sha256sum "$OUTPUT" > "$OUTPUT.sha256"
find "$BACKUP_DIR" -type f \
  \( -name '*.tar.gz' -o -name '*.tar.gz.gpg' -o -name '*.sha256' \) \
  -mtime +"$RETENTION_DAYS" -delete

echo "Database backup created: $(basename "$OUTPUT")"
echo "Local retention: $RETENTION_DAYS days; off-site replication is not configured by this script."
