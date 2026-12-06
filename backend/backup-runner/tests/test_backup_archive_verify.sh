#!/usr/bin/env bash
set -euo pipefail

SCRIPT="$(cd "$(dirname "$0")/.." && pwd)/scripts/verify_backup_archive.sh"
ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT
chmod 0700 "$ROOT"
mkdir -p "$ROOT/db" "$ROOT/minio_backup_ci"
printf 'CREATE TABLE ci_restore_probe (id INT PRIMARY KEY);\n' > "$ROOT/national_security_ci.sql"
tar -czf "$ROOT/database.tar.gz" -C "$ROOT" national_security_ci.sql
printf 'test-only archive passphrase\n' > "$ROOT/passphrase"
gpg --batch --yes --no-tty --pinentry-mode loopback \
  --passphrase-file "$ROOT/passphrase" --symmetric --cipher-algo AES256 \
  --output "$ROOT/database.tar.gz.gpg" "$ROOT/database.tar.gz"
sha256sum "$ROOT/database.tar.gz.gpg" > "$ROOT/database.tar.gz.gpg.sha256"
"$SCRIPT" database "$ROOT/database.tar.gz.gpg" "$ROOT/database.tar.gz.gpg.sha256" "$ROOT/passphrase"

printf 'object-fixture' > "$ROOT/minio_backup_ci/evidence-object"
tar -czf "$ROOT/minio.tar.gz" -C "$ROOT" minio_backup_ci
gpg --batch --yes --no-tty --pinentry-mode loopback \
  --passphrase-file "$ROOT/passphrase" --symmetric --cipher-algo AES256 \
  --output "$ROOT/minio.tar.gz.gpg" "$ROOT/minio.tar.gz"
sha256sum "$ROOT/minio.tar.gz.gpg" > "$ROOT/minio.tar.gz.gpg.sha256"
"$SCRIPT" minio "$ROOT/minio.tar.gz.gpg" "$ROOT/minio.tar.gz.gpg.sha256" "$ROOT/passphrase"

# Corruption must be detected before decryption.
cp "$ROOT/database.tar.gz.gpg" "$ROOT/corrupt.tar.gz.gpg"
printf 'x' >> "$ROOT/corrupt.tar.gz.gpg"
sha256sum "$ROOT/database.tar.gz.gpg" | sed "s#database.tar.gz.gpg#corrupt.tar.gz.gpg#" > "$ROOT/corrupt.tar.gz.gpg.sha256"
if "$SCRIPT" database "$ROOT/corrupt.tar.gz.gpg" "$ROOT/corrupt.tar.gz.gpg.sha256" "$ROOT/passphrase"; then
  echo "Corrupted archive unexpectedly passed verification." >&2
  exit 1
fi

# An incorrect passphrase must also fail.
printf 'incorrect passphrase\n' > "$ROOT/wrong-passphrase"
if "$SCRIPT" database "$ROOT/database.tar.gz.gpg" "$ROOT/database.tar.gz.gpg.sha256" "$ROOT/wrong-passphrase"; then
  echo "Incorrect passphrase unexpectedly passed verification." >&2
  exit 1
fi

echo "Backup archive verification tests passed."
