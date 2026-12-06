#!/usr/bin/env bash
# Restore an encrypted MinIO backup into a new set of buckets on a separate
# MinIO endpoint. The script never writes to the production MINIO_URL.
set -euo pipefail
umask 077

: "${BACKUP_FILE:?Set BACKUP_FILE to one .tar.gz.gpg backup}"
: "${RESTORE_MINIO_URL:?Set a separate isolated MinIO restore endpoint}"
: "${RESTORE_MINIO_USER:?Set restore MinIO user}"
: "${RESTORE_MINIO_PASSWORD:?Set restore MinIO password}"
: "${BACKUP_ENCRYPTION_PASSPHRASE_FILE:?Set protected backup passphrase file}"
: "${RESTORE_DRILL_PREFIX:?Set a unique prefix for new restore buckets}"

if [[ "${ENV:-development}" == "production" && "${RESTORE_DRILL_CONFIRMATION:-}" != "I_AM_USING_AN_ISOLATED_RESTORE_TARGET" ]]; then
  echo "Production restore drills require explicit confirmation of an isolated target." >&2
  exit 1
fi
[[ "$RESTORE_DRILL_PREFIX" =~ ^[a-z0-9][a-z0-9-]{2,30}$ ]] || {
  echo "RESTORE_DRILL_PREFIX must be a 3-31 character lowercase bucket-safe prefix" >&2; exit 1;
}
[[ "$BACKUP_FILE" == *.tar.gz.gpg && -s "$BACKUP_FILE" && -s "$BACKUP_FILE.sha256" ]] || {
  echo "Encrypted backup and checksum sidecar are required" >&2; exit 1;
}
[[ -s "$BACKUP_ENCRYPTION_PASSPHRASE_FILE" ]] || { echo "Backup passphrase file is missing" >&2; exit 1; }
command -v mc >/dev/null 2>&1 || { echo "MinIO client (mc) is required" >&2; exit 1; }

expected="$(awk 'NR==1 {print $1}' "$BACKUP_FILE.sha256")"
actual="$(sha256sum "$BACKUP_FILE" | awk '{print $1}')"
[[ -n "$expected" && "$expected" == "$actual" ]] || { echo "Backup checksum mismatch" >&2; exit 1; }

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT HUP INT TERM
ARCHIVE="$TMP_DIR/restore.tar.gz"
gpg --batch --yes --pinentry-mode loopback --passphrase-file "$BACKUP_ENCRYPTION_PASSPHRASE_FILE" \
  --output "$ARCHIVE" --decrypt "$BACKUP_FILE"
gzip -t "$ARCHIVE"
while IFS= read -r member; do
  case "$member" in /*|../*|*/../*|*/..) echo "Unsafe path in backup archive: $member" >&2; exit 1;; esac
done < <(tar -tzf "$ARCHIVE")
mkdir "$TMP_DIR/unpacked"
tar -xzf "$ARCHIVE" -C "$TMP_DIR/unpacked"
mapfile -t roots < <(find "$TMP_DIR/unpacked" -mindepth 1 -maxdepth 1 -type d)
[[ "${#roots[@]}" -eq 1 ]] || { echo "Expected one MinIO backup root directory" >&2; exit 1; }

ALIAS="nsp-restore-drill"
mc alias set "$ALIAS" "$RESTORE_MINIO_URL" "$RESTORE_MINIO_USER" "$RESTORE_MINIO_PASSWORD" >/dev/null
for bucket_dir in "${roots[0]}"/*; do
  [[ -d "$bucket_dir" ]] || continue
  source_bucket="$(basename "$bucket_dir")"
  target_bucket="$RESTORE_DRILL_PREFIX-${source_bucket//_/-}"
  [[ "$target_bucket" =~ ^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$ ]] || {
    echo "Generated restore bucket name is invalid: $target_bucket" >&2; exit 1;
  }
  if mc ls "$ALIAS/$target_bucket" >/dev/null 2>&1; then
    echo "Restore target bucket already exists; refusing to overwrite: $target_bucket" >&2
    exit 1
  fi
  mc mb "$ALIAS/$target_bucket" >/dev/null
  mc mirror --quiet "$bucket_dir" "$ALIAS/$target_bucket"
  local_count="$(find "$bucket_dir" -type f | wc -l | tr -d ' ')"
  remote_count="$(mc find "$ALIAS/$target_bucket" --type f | wc -l | tr -d ' ')"
  [[ "$local_count" == "$remote_count" ]] || {
    echo "Object-count mismatch for $source_bucket: local=$local_count remote=$remote_count" >&2
    exit 1
  }
  printf 'restored_bucket=%s objects=%s\n' "$target_bucket" "$remote_count"
done
echo "restore_drill=PASS"
echo "This drill validates object transfer and counts; application-level media retrieval must also be tested."
