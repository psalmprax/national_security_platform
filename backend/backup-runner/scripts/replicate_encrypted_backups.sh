#!/usr/bin/env bash
# Copy only verified encrypted backup archives and their SHA-256 sidecars to
# a separately administered rclone destination. Bucket/object-lock retention
# must be configured and independently audited at the destination.
set -euo pipefail
umask 077

: "${RCLONE_REMOTE:?RCLONE_REMOTE must name the immutable off-site destination}"
RCLONE_CONFIG="${RCLONE_CONFIG:-/run/secrets/rclone.conf}"
BACKUP_ROOT="${BACKUP_ROOT:-/app/backups}"
ENVIRONMENT="${ENV:-development}"

command -v rclone >/dev/null 2>&1 || { echo "rclone is required" >&2; exit 1; }
[[ -s "$RCLONE_CONFIG" ]] || { echo "Protected rclone config is missing" >&2; exit 1; }
export RCLONE_CONFIG

REMOTE="${RCLONE_REMOTE%/}"
if [[ "$REMOTE" != *:* || "$REMOTE" == *" "* ]]; then
  echo "RCLONE_REMOTE must use a configured rclone remote:path form" >&2
  exit 1
fi

replicate_directory() {
  local name="$1"
  local source="$BACKUP_ROOT/$name"
  local destination="$REMOTE/$name"
  [[ -d "$source" ]] || return 0

  if [[ "$ENVIRONMENT" == "production" ]] && find "$source" -maxdepth 1 -type f -name '*.tar.gz' -print -quit | grep -q .; then
    echo "Refusing to replicate plaintext .tar.gz backups from $source" >&2
    return 1
  fi

  local found=0
  while IFS= read -r -d '' archive; do
    found=1
    [[ "$archive" == *.tar.gz.gpg ]] || {
      echo "Unexpected unencrypted backup archive: $archive" >&2
      return 1
    }
    [[ -s "$archive.sha256" ]] || {
      echo "Missing checksum sidecar for $archive" >&2
      return 1
    }
    local expected actual
    expected="$(awk 'NR==1 {print $1}' "$archive.sha256")"
    actual="$(sha256sum "$archive" | awk '{print $1}')"
    [[ -n "$expected" && "$expected" == "$actual" ]] || {
      echo "Local backup checksum mismatch: $archive" >&2
      return 1
    }
  done < <(find "$source" -maxdepth 1 -type f -name '*.tar.gz.gpg' -print0)

  if [[ "$found" -eq 0 ]]; then
    echo "No encrypted archives in $source; nothing to replicate"
    return 0
  fi

  # --immutable prevents replacing a previously uploaded object with different
  # content. Unique timestamped archive names make reruns idempotent.
  rclone copy "$source" "$destination" \
    --immutable --checksum --include '*.tar.gz.gpg' --include '*.sha256' \
    --log-level INFO
  rclone check "$source" "$destination" --download \
    --include '*.tar.gz.gpg' --include '*.sha256'
  echo "Verified encrypted backup replication: $name"
}

replicate_directory database
replicate_directory minio
replicate_directory config

echo "Off-site replication completed. This script cannot prove that the remote has Object Lock/WORM retention enabled."
