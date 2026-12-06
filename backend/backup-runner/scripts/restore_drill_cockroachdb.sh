#!/usr/bin/env bash
# Restore one encrypted CockroachDB dump into a new, isolated database. This
# never drops or overwrites an existing database.
set -euo pipefail
umask 077

: "${BACKUP_FILE:?Set BACKUP_FILE to one .tar.gz.gpg backup}"
: "${RESTORE_DATABASE_URL:?Set RESTORE_DATABASE_URL to an isolated CockroachDB cluster}"
: "${RESTORE_DATABASE:?Set a new database name for the drill}"
: "${BACKUP_ENCRYPTION_PASSPHRASE_FILE:?Set the protected backup passphrase file}"

if [[ "${ENV:-development}" == "production" && "${RESTORE_DRILL_CONFIRMATION:-}" != "I_AM_USING_AN_ISOLATED_RESTORE_TARGET" ]]; then
  echo "Production restore drills require explicit confirmation of an isolated target." >&2
  exit 1
fi
[[ "$BACKUP_FILE" == *.tar.gz.gpg && -s "$BACKUP_FILE" ]] || {
  echo "BACKUP_FILE must be a non-empty encrypted .tar.gz.gpg archive" >&2; exit 1;
}
[[ -s "$BACKUP_FILE.sha256" ]] || { echo "Backup SHA-256 sidecar is missing" >&2; exit 1; }
[[ -s "$BACKUP_ENCRYPTION_PASSPHRASE_FILE" ]] || { echo "Backup passphrase file is missing" >&2; exit 1; }
[[ "$RESTORE_DATABASE" =~ ^[A-Za-z_][A-Za-z0-9_]{0,62}$ ]] || {
  echo "RESTORE_DATABASE must be a simple SQL identifier" >&2; exit 1;
}
command -v cockroach >/dev/null 2>&1 || { echo "cockroach CLI is required" >&2; exit 1; }
command -v gpg >/dev/null 2>&1 || { echo "gpg is required" >&2; exit 1; }

expected="$(awk 'NR==1 {print $1}' "$BACKUP_FILE.sha256")"
actual="$(sha256sum "$BACKUP_FILE" | awk '{print $1}')"
[[ -n "$expected" && "$expected" == "$actual" ]] || {
  echo "Backup archive checksum mismatch" >&2; exit 1;
}

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT HUP INT TERM
ARCHIVE="$TMP_DIR/restore.tar.gz"
gpg --batch --yes --pinentry-mode loopback \
  --passphrase-file "$BACKUP_ENCRYPTION_PASSPHRASE_FILE" \
  --output "$ARCHIVE" --decrypt "$BACKUP_FILE"
gzip -t "$ARCHIVE"

# Reject absolute paths and parent traversal before extracting untrusted data.
while IFS= read -r member; do
  case "$member" in
    /*|../*|*/../*|*/..)
      echo "Unsafe path in backup archive: $member" >&2
      exit 1
      ;;
  esac
done < <(tar -tzf "$ARCHIVE")

mkdir "$TMP_DIR/unpacked"
tar -xzf "$ARCHIVE" -C "$TMP_DIR/unpacked"
mapfile -t SQL_FILES < <(find "$TMP_DIR/unpacked" -type f -name '*.sql' -print)
[[ "${#SQL_FILES[@]}" -eq 1 && -s "${SQL_FILES[0]}" ]] || {
  echo "Expected exactly one non-empty SQL dump in backup archive" >&2
  exit 1
}

# Never overwrite. The restore destination must be a fresh database on an
# isolated cluster; create it only after confirming it does not already exist.
if cockroach sql "$RESTORE_DATABASE_URL" --format=tsv --execute="SHOW DATABASES" \
   | tr -d '\r' | grep -Fxq "$RESTORE_DATABASE"; then
  echo "Restore database already exists; refusing to overwrite it" >&2
  exit 1
fi
cockroach sql "$RESTORE_DATABASE_URL" --execute="CREATE DATABASE $RESTORE_DATABASE"
cockroach sql "$RESTORE_DATABASE_URL" --database="$RESTORE_DATABASE" --file="${SQL_FILES[0]}"

# Smoke-check core relations and report row counts. A successful CLI exit is
# not enough: all required tables must be visible after schema restoration.
table_count="$(cockroach sql "$RESTORE_DATABASE_URL" --database="$RESTORE_DATABASE" --format=tsv \
  --execute="SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name IN ('alerts','users','evidence_ledger')")"
[[ "$table_count" == "3" ]] || {
  echo "Restore is missing one or more required tables (alerts, users, evidence_ledger)" >&2
  exit 1
}
for table in alerts users evidence_ledger; do
  count="$(cockroach sql "$RESTORE_DATABASE_URL" --database="$RESTORE_DATABASE" --format=tsv \
    --execute="SELECT count(*) FROM $table")"
  printf '%s_rows=%s\n' "$table" "$count"
done
printf 'restore_drill=PASS\nrestored_database=%s\n' "$RESTORE_DATABASE"
echo "Record restore duration and validate application invariants before accepting the rehearsal."
