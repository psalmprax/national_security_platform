# Production security remediation and release gates

**Status:** Implementation advanced on `feat/nsp-completion-program`; production certification remains blocked by operator-controlled and independently verifiable gates below. This checklist is not a certification or proof of a live production deployment.

## Implemented in the completion branch

- Production startup now requires Vault AppRole over HTTPS, JWT and master encryption keys, required database and messaging settings, non-default passwords, HTTPS origins, TLS MQTT, mutual-TLS gRPC, evidence signing configuration and the NATS broker-auth callout. Production startup fails if the callout cannot establish a working authorization service.
- Core API fails closed when production Vault, NATS, gRPC or object-storage dependencies cannot be established.
- The production Compose overlay replaces old root database client mounts with separate Core API, Intelligence, Sentinel and backup database identities; removes host exposure of internal management ports; disables the development Vault profile; uses TLS MQTT and a TLS-configured MinIO endpoint. A one-shot MinIO provisioner creates the approved buckets—including the actual `national-security-evidence` API bucket—and binds bucket-scoped application read/write and backup read-only policies.
- Production Compose now requires immutable SHA-256 image digests for CockroachDB, Redis, MinIO, the MinIO client, NATS, the gateway and monitoring containers; Jenkins rejects mutable tags.
- Jenkins deployment no longer disables SSH host-key verification, no longer copies local secret/certificate directories, and performs a production preflight for required secrets, service certificates and the merged Compose configuration.
- The Vault setup helper is explicitly local-development-only and creates random local development secrets rather than publishing a shared root token.
- Scheduled database and media backups are encrypted in production before retention. The scripts fail closed when the protected encryption passphrase file is missing. A non-destructive archive verifier and encrypted archive CI tests verify checksum, GPG integrity and tar structure; they are not a database/object-store restore drill.
- Production startup now requires a current, signed governance register with source owner, purpose, legal basis, jurisdiction, classification, retention and explicit cross-border decision fields. It validates the Ed25519 signature and review window; the authority must still approve the contents.
- Gitleaks full-history scanning and CodeQL workflows have been added. Secret scanning has passed on recent tested branch revisions; latest full CI results remain in progress and must be checked before merging.
- Migration 000049 is narrowly scoped to known demo fixtures and was exercised against CockroachDB in integration CI. Its fixture-removal integration test was updated so it no longer assumes the legacy alert remains after migration.
- Migration 000050 introduces ordered, signed evidence rows and a public signing-key registry while explicitly preserving prior rows as unsigned legacy records.
- Evidence ledger append and verification routes now use canonical metadata, Ed25519 signatures, a serialized global sequence, an immutable key ID registry and whole-suffix verification. The record endpoints are permission-gated. Historical unsigned rows are never described as cryptographically verified.
- Migration 000051 and RBAC defaults introduce the dedicated `intelligence.read` permission.
- The eight named capability codes are exposed through a protected read-only aggregate API and documented in `docs/intelligence_capabilities.md`.

## Capability implementation status

| Code | Current implementation | Not yet demonstrated |
|---|---|---|
| NIFE | Recent clusters fuse local alerts and received trusted-partner records; linked sensor detections enrich parent alerts without double counting; coarse cells and minimum group size | Cross-organisation deduplication, additional authorised external feeds and independently validated source/incident matching |
| NEPR | Seven-day versus prior-28-day area-level volume comparison using clearance-filtered local and partner records | Independently labelled preparedness forecast; calibration and false-alert testing |
| NSAE | Aggregate 24-hour/7-day indicators with local-versus-partner source mix and no fabricated partner severity | Independently validated national-level analytic quality and complete source coverage |
| IACN | Mission workload and trusted-partner summary | Live command workflow, data-sharing governance and cross-agency operational exercise |
| NEWRE | Human-review-only early-warning candidates derived from aggregate trend deviations | Approved reviewer workflow, public-warning integration, measured detection quality |
| TVE | Aggregates distinct verifier account IDs from non-coercion-flagged corroboration rows and reports the legacy marker separately | Human/account identity assurance, independent-source validation, anti-collusion checks and externally validated evidence quality |
| NCIX | Trusted exchange partner and queue health | New partner onboarding, real cross-border feeds and legally approved exchange programme |
| SDGA | Coarse geographic aggregation with minimum-count suppression across the authorised local/partner record sample | Broader authorised geospatial source catalogue and independently validated strategic analysis |

The acronyms were not defined in the repository. Their full names in the documentation are working interpretations and require programme-owner approval before formal use. This first layer is deterministic aggregate decision support, not eight trained prediction engines. It has not been validated on independently labelled operational data. It does not expose person-level threat scores, identify actors, dispatch personnel, or automatically issue public warnings.

## Non-negotiable credential response

Treat every credential that was ever committed as compromised, even if the file is absent from the current branch.

1. Inventory affected CA, database client, gateway, JWT, NATS, Vault and application credentials, including CI artifacts and developer clones.
2. Generate replacement keys in the production secret manager or approved offline PKI. Never place production private keys in Git, pull requests, CI logs or this repository.
3. Reissue certificates from the replacement CA; deploy trust bundles first, then rotate leaf certificates and clients in a coordinated window.
4. Rotate JWT signing secrets, NATS callout seed, NATS/MQTT credentials, database client credentials, Vault AppRole credentials, MinIO root/application/backup users, and external API credentials.
5. Invalidate sessions and refresh tokens that can no longer be trusted.
6. Verify each service uses the replacement credential, reject every old credential, and review authentication and access logs for unexplained use.
7. Record owner, change window, serial/fingerprint, revocation status and verification evidence in the controlled incident register.

Deleting a file or adding a .gitignore entry does not complete rotation. The current branch does not perform production credential rotation.

## Git history remediation

A current-tree scan does not prove historical objects are clean. Before rewriting history:
- preserve an access-controlled incident snapshot for investigation;
- rotate/revoke exposed credentials first;
- identify affected refs, tags, forks, caches and release artifacts;
- coordinate a repository-wide history rewrite with contributors;
- force-update refs only under an approved maintenance window;
- require fresh clones and verify old object IDs are no longer reachable;
- run full-history secret scanning again.

This change does not rewrite history and does not claim that history has been cleaned. Secret scanning can pass while already-public credentials remain compromised.

## Database migration and evidence tests

- Never edit a migration that may already have been applied to a deployed database.
- Migration 000049 is narrowly scoped to identified simulation fixtures and quarantines legacy demonstration users. Its integration path has been exercised against CockroachDB; re-run the full current branch integration suite before release.
- Migrations 000050 and 000051 are new in this branch and must pass both migration guards and integration tests against the actual CockroachDB version before merge.
- Keep old evidence rows at `integrity_version=0`; do not backfill signatures or claim historic cryptographic integrity.
- Confirm evidence signing private key is held in Vault/KMS, the configured public key matches, key IDs are immutable, old public keys remain available, and key rotation/revocation is exercised.
- An independently held checkpoint or external immutable audit anchor is still required to detect an administrator rewriting the complete database and its chain state.
- The current HTTP verifier has a 10,000-record online limit; larger historical chains need a separately tested offline verifier before broad use.

## Production deployment preflight

The deployment owner must provision and verify:
- approved HTTPS Vault address and least-privilege AppRole;
- JWT, master encryption and evidence signing private keys;
- a NATS account callout public issuer configured in NATS and matching private seed in Vault; ensure the NATS URLs in the protected host environment contain the same user passwords configured for the NATS server;
- authenticated NATS service credentials;
- replacement CockroachDB CA, node identity and per-service database client identities, with non-root service users and `sslmode=verify-full` URLs;
- replacement internal gRPC client/server certificates;
- a publicly/organisation-trusted MinIO TLS certificate whose SAN matches the configured internal Docker DNS alias;
- MinIO root credentials plus distinct least-privilege application and backup identities and bucket policies; verify the provisioner against the exact deployed MinIO version and rehearse identity rotation;
- MQTT TLS listener certificate and public DNS;
- public gateway HTTPS certificate;
- protected backup encryption passphrase file and persistent encrypted backup volume;
- Jenkins credentials `OCI_SSH_KEY` and `OCI_KNOWN_HOSTS`, with the latter independently verified.

The deployment preflight validates configured paths and presence; it cannot establish that a certificate is correctly issued, that a secret is active in Vault, that MinIO user policies are least-privilege, or that all old credentials have been revoked. Exercise the Jenkins pipeline on a controlled host with a verified host key and rollback plan before production use.

## Backup and disaster recovery

Production backup jobs now produce encrypted local archives, but this is not yet a full disaster-recovery programme. The repository does not yet implement or demonstrate:
- off-site/cross-region replication or immutable object-lock retention;
- point-in-time database recovery or MinIO object versioning;
- automatic isolated restore verification or regular restore rehearsals;
- standby-site provisioning, database failover or DNS/traffic cutover;
- alerting and accountable on-call procedures for failed backups;
- measured and approved recovery point and recovery time objectives.

Do not claim disaster-recovery readiness until encrypted backups are replicated to a separately administered location, key recovery is independently tested, database and media restores pass in isolation, and a failover exercise meets approved RPO/RTO targets.

## Privacy and governance

`docs/data_governance.md` provides a framework, but it does not create legal approval or a lawful basis. The accountable data controller, privacy/legal function, security owner and operational owners must approve:
- the data-source register, purposes and legal authority;
- data classification, retention schedules, legal holds and deletion workflows;
- partner/cross-border sharing instruments and onward-disclosure limits;
- impact assessments, transparency/correction/appeal processes and independent oversight;
- reviewer authority, training, audit access and periodic access recertification.

Do not ingest new external sources or expand a capability's purpose or granularity until the approval is recorded.

## Intelligence capability acceptance

For the initial deterministic modules, pass API-level CockroachDB integration tests against local alert, linked sensor-event and trusted-partner fixtures; test caller-clearance filtering, TVE coercion filtering, permission denial/allow paths, aggregation suppression, query performance at production-scale volumes and missing-data/outage cases. The new CI tests exercise some of these database/API boundaries but do not validate operational-scale performance, external ground truth or cross-partner deduplication. The engine unit tests alone do not prove the integrated data path.

For any later predictive capability, require independently labelled time-separated holdout data and publish precision, recall, calibration, false-alert rates per area/time window, geographic coverage, drift and latency. Include adversarial and missing-data tests. NEWRE remains human-review-only. No operational deployment should treat an unverified model output as fact or automatically trigger coercive action.

## Release decision

Keep PR #4 in draft until:
1. the latest Go, Python, Compose, CodeQL and secret-scanning workflows finish successfully on the same head commit;
2. CockroachDB migrations 000050/000051 and the new endpoint pass integration tests;
3. production operators demonstrate replacement credentials and certificate rotation;
4. the Jenkins pipeline, MinIO policies and backup restore are exercised in controlled infrastructure;
5. governance and privacy approvals are recorded;
6. capability acceptance evidence and an accountable owner are attached to the release.

Do not merge to main or claim production readiness until these gates are closed.
