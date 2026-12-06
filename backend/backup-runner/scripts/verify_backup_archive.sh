#!/usr/bin/env bash
# Verify one backup archive without modifying a database or bucket.
set -euo pipefail
umask 077

usage() {
  echo "Usage: $0 <database|minio> <archive.tar.gz.gpg|archive.tar.gz> <archive.sha256> [passphrase-file]" >&2
  exit 2
}

[[ $# -ge 3 && $# -le 4 ]] || usage
MODE="$1"
ARCHIVE="$2"
CHECKSUM="$3"
PASSPHRASE_FILE="${4:-}"

[[ "$MODE" == "database" || "$MODE" == "minio" ]] || usage
[[ -s "$ARCHIVE" ]] || { echo "Backup archive is missing or empty." >&2; exit 1; }
[[ -s "$CHECKSUM" ]] || { echo "Backup checksum file is missing or empty." >&2; exit 1; }

# The checksum must refer to the exact supplied archive.
EXPECTED_NAME="$(basename "$ARCHIVE")"
if ! grep -Fq "  $EXPECTED_NAME" "$CHECKSUM"; then
  echo "Checksum file does not describe the supplied archive." >&2
  exit 1
fi
sha256sum --check --status "$CHECKSUM" || {
  echo "Backup ciphertext/archive checksum verification failed." >&2
  exit 1
}

TMP_DIR="$(mktemp -d)"
chmod 0700 "$TMP_DIR"
trap 'rm -rf "$TMP_DIR"' EXIT
DECOMPRESSED="$TMP_DIR/verified.tar.gz"

case "$ARCHIVE" in
  *.tar.gz.gpg)
    [[ -n "$PASSPHRASE_FILE" && -s "$PASSPHRASE_FILE" ]] || {
      echo "Encrypted backup verification requires a protected passphrase file." >&2
      exit 1
    }
    gpg --batch --no-tty --pinentry-mode loopback \
      --passphrase-file "$PASSPHRASE_FILE" \
      --output "$DECOMPRESSED" --decrypt "$ARCHIVE"
    ;;
  *.tar.gz)
    [[ "${ENV:-development}" != "production" ]] || {
      echo "Production backup verification refuses an unencrypted archive." >&2
      exit 1
    }
    cp -- "$ARCHIVE" "$DECOMPRESSED"
    ;;
  *)
    echo "Unsupported backup archive format." >&2
    exit 1
    ;;
esac

gzip --test "$DECOMPRESSED"
tar -tzf "$DECOMPRESSED" > "$TMP_DIR/archive.list"
[[ -s "$TMP_DIR/archive.list" ]] || {
  echo "Backup archive contains no entries." >&2
  exit 1
}
if grep -Eq '(^/|(^|/)\.\.?(/|$))' "$TMP_DIR/archive.list"; then
  echo "Backup archive contains an unsafe absolute or parent-relative path." >&2
  exit 1
fi

case "$MODE" in
  database)
    grep -Eq '(^|/)national_security_[^/]+\.sql$' "$TMP_DIR/archive.list" || {
      echo "Database archive does not contain the expected SQL dump." >&2
      exit 1
    }
    ;;
  minio)
    grep -Eq '(^|/)minio_backup_[^/]+/' "$TMP_DIR/archive.list" || {
      echo "MinIO archive does not contain the expected backup root." >&2
      exit 1
    }
    ;;
esac

echo "Backup archive integrity verified (mode=$MODE)."
echo "This verifies archive integrity only; it does not prove a database or object-store restore."
