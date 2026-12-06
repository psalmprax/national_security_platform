#!/usr/bin/env bash
# Encrypted mirror of configured MinIO buckets to the local backup volume.
set -euo pipefail
umask 077

: "${MINIO_URL:?MINIO_URL is required}"
: "${MINIO_BACKUP_USER:?MINIO backup username is required}"
: "${MINIO_BACKUP_PASSWORD:?MINIO backup password is required}"
BACKUP_DIR="${BACKUP_DIR:-/app/backups/minio}"
RETENTION_DAYS="${BACKUP_RETENTION_DAYS:-7}"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
BACKUP_NAME="minio_backup_${STAMP}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
MINIO_ALIAS="minio_backup"
BUCKETS=(${MINIO_BACKUP_BUCKETS:-national-security-evidence alerts-media user-uploads documents evidence})

mkdir -p "$BACKUP_DIR" "$TMP_DIR/$BACKUP_NAME"
mc alias set "$MINIO_ALIAS" "$MINIO_URL" "$MINIO_BACKUP_USER" "$MINIO_BACKUP_PASSWORD" >/dev/null

for bucket in "${BUCKETS[@]}"; do
  echo "Mirroring MinIO bucket: $bucket"
  mkdir -p "$TMP_DIR/$BACKUP_NAME/$bucket"
  mc mirror --quiet "$MINIO_ALIAS/$bucket" "$TMP_DIR/$BACKUP_NAME/$bucket"
done

ARCHIVE_FILE="$TMP_DIR/${BACKUP_NAME}.tar.gz"
tar -czf "$ARCHIVE_FILE" -C "$TMP_DIR" "$BACKUP_NAME"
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

echo "MinIO backup created: $(basename "$OUTPUT")"
echo "Local retention: $RETENTION_DAYS days; off-site replication is not configured by this script."
