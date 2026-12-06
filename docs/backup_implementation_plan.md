# Backup and disaster recovery: verified implementation status

This document describes what is present in the repository now. It does not
claim that backups are off-site, that a restore has been rehearsed, or that a
disaster-recovery site is operational.

## Current implementation

The `backend/backup-runner` container installs the CockroachDB 23.1 CLI,
MinIO client and GnuPG. Its crontab schedules:
- database logical dump daily at 02:00;
- MinIO bucket mirror daily at 03:00;
- database schema export weekly on Sunday at 04:00.

The scripts are:
- `scripts/backup_cockroachdb.sh`: uses `cockroach dump` for the configured
  application database (default `defaultdb`), compresses the SQL dump and
  writes a checksum;
- `scripts/backup_minio.sh`: mirrors the configured buckets
  (`national-security-evidence`, `alerts-media`, `user-uploads`, `documents`, `evidence` by default),
  compresses the mirror and writes a checksum;
- `scripts/backup_config.sh`: exports schema DDL with
  `SHOW CREATE ALL TABLES`. It is a schema snapshot, not a backup of all
  application configuration or runtime secrets.

Production Compose sets `ENV=production` and requires:
- a separate CockroachDB backup identity and its client certificate;
- a separately provisioned MinIO backup identity;
- a protected file mounted at
  `/run/secrets/backup-passphrase`;
- a persistent host backup directory.

When running in production the database and MinIO scripts refuse to save an
unencrypted archive if the passphrase file is missing. Archives are encrypted
with GnuPG symmetric AES-256 before they are retained on the backup volume.
The checksum file is for ciphertext integrity, not authenticity. The passphrase
must be held separately in a secret manager and must not be stored next to the
backup archive. Losing the passphrase makes the archives unrecoverable.

Retention is controlled by `BACKUP_RETENTION_DAYS` (7 days in the script
defaults; 14 days in the production Compose overlay). The mounted backup
directory must be on encrypted storage with restricted access.

## Current limitations — not yet a complete disaster-recovery programme

The repository does not currently implement or demonstrate:
- off-site or cross-region replication of the encrypted archives;
- immutable or object-lock retention against ransomware or administrator
  compromise;
- CockroachDB changefeed/transaction-log backups or point-in-time recovery;
- MinIO object versioning or cross-region replication;
- automatic restore verification or regular isolated restore drills;
- standby-site provisioning, database failover or DNS/traffic cutover;
- backup success/failure alerting, an accountable on-call rotation or a
  tested escalation path;
- measured recovery point objective (RPO) and recovery time objective (RTO).

The previous aspirational multi-region S3 and point-in-time examples have
therefore been removed. The scripts do not perform those actions. The
scheduled runner creates local encrypted files only.

## Controlled restore rehearsal

Do not restore over a live database or production bucket during a routine
verification. Use a disposable CockroachDB 23.1-compatible cluster and
isolated MinIO instance.

### CockroachDB logical dump

1. Select an encrypted `database/*.tar.gz.gpg` archive and its adjacent
   `.sha256` file from the protected backup directory.
2. Verify the checksum with `sha256sum -c` before decryption.
3. Retrieve the passphrase from the authorised secret manager; never paste it
   into a shell command or terminal transcript.
4. Decrypt into a restricted temporary directory using
   `gpg --batch --pinentry-mode loopback --passphrase-file ... --decrypt ...`.
5. Inspect the tar listing, extract the SQL file and create a fresh empty
   scratch database on an isolated CockroachDB cluster.
6. Restore the SQL dump into the scratch database with the matching CockroachDB
   CLI. Confirm the dump's database qualification before executing it; never
   point this command at the production URL.
7. Run schema checks, migration-version checks and representative row-count
   and referential-integrity queries. Compare these with the source snapshot
   manifest or independently recorded counts.
8. Start a test build against the restored database and run API readiness,
   authentication, alert, mission and evidence-ledger smoke tests.
9. Record the elapsed restore time, source backup timestamp, data cut-off,
   row counts, checksums, errors and reviewer sign-off.

### MinIO mirror

1. Verify the ciphertext checksum and decrypt the archive into a restricted
   temporary directory.
2. Inspect the archive and confirm it contains only the intended buckets.
3. Configure an isolated MinIO target with a dedicated restore identity.
4. Mirror each extracted bucket into a new scratch bucket, not over production.
5. Compare object counts and byte totals; sample-download objects and verify
   their content hashes against an approved manifest.
6. Record missing, extra or unreadable objects and the restore time.

### Test record

Every rehearsal must create a record with at least:

| Field | Required evidence |
|---|---|
| Exercise ID and date | Unique ID, start/end timestamps and operator |
| Source snapshot | Backup name, source timestamp, SHA-256 checksum |
| Key handling | Secret-manager version/reference; never the passphrase itself |
| Database restore | Scratch cluster version, restore result, schema and row-count checks |
| Media restore | Scratch bucket names, object counts, byte totals, sample hashes |
| Application validation | API readiness and documented smoke-test results |
| RPO / RTO | Measured values and whether the approved targets were met |
| Defects | Owner, severity, remediation date and retest evidence |
| Approval | Technical owner and business continuity owner |

## Production acceptance gates

Do not claim disaster-recovery readiness until at least two consecutive
scheduled backups have been observed, both database and media restore
rehearsals have passed in isolation, ciphertext is replicated to a separately
administered off-site location, restore keys are recoverable independently,
and a documented failover exercise has met approved RPO/RTO targets.

The off-site location, retention period, encryption-key escrow, RPO/RTO,
business continuity owner and legal retention policy require explicit
organisational decisions. They must not be inferred or filled with invented
targets by the application code.
