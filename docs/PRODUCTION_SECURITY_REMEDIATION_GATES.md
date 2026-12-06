# Production security remediation and release gates

**Status:** Operational checklist; not a certification or proof of completed remediation.

## Non-negotiable credential response

Treat every credential that was ever committed as compromised, even if the file is absent from the current branch.

1. Inventory affected CA, database client, gateway, JWT, NATS, Vault and application credentials.
2. Generate replacement keys in the production secret manager or approved offline PKI. Never place production private keys in Git, pull requests, CI logs or this repository.
3. Reissue certificates from the replacement CA; deploy trust bundles first, then rotate leaf certificates and clients in a coordinated window.
4. Rotate JWT signing secrets and service credentials. Invalidate sessions/tokens that can no longer be trusted.
5. Verify each service uses the new credential, old credentials fail, and monitoring shows no unexpected authentication failures.
6. Record owner, change window, serial/fingerprint, revocation status and verification evidence in the controlled incident register.

Deleting a file or adding a .gitignore entry does not complete rotation.

## Git history remediation

A current-tree scan does not prove historical objects are clean. Before rewriting history:
- preserve an access-controlled incident snapshot for investigation;
- rotate/revoke exposed credentials first;
- identify affected refs, tags, forks, caches and release artifacts;
- coordinate a repository-wide history rewrite with contributors;
- force-update refs only under an approved maintenance window;
- require fresh clones and verify old object IDs are no longer reachable;
- run full-history secret scanning again.

This change does not rewrite history and does not claim that history has been cleaned.

## Database migration safety

- Never edit a migration that may already have been applied to a deployed database.
- New migrations must be narrowly scoped and tested against an empty database and a copy of the previous schema.
- Never use unqualified DELETE, TRUNCATE, or destructive fixture resets in production migrations.
- Migration 000049 quarantines known legacy demonstration accounts and removes only specifically identified scenario fixtures. Validate it in a disposable CockroachDB environment before production rollout.
- Legacy mock geographic data and scenario data require source-of-truth review; do not present them as verified operational intelligence.

## Production fail-closed gates

Verify from the actual deployment configuration:
- explicit production environment is set;
- default/demo passwords are disabled;
- required JWT and encryption secrets come from the secret manager;
- development NATS tokens, plaintext MQTT, permissive CORS and placeholder API keys are rejected;
- internal gRPC and database connections use authenticated TLS;
- development seeders and simulation feeds are disabled;
- readiness fails if mandatory dependencies or security controls are unavailable.

## Evidence, audit and recovery gates

- Evidence hashes must be bound to canonical manifests and custody events.
- Chain verification must be independently executable and fail closed on missing, reordered or altered records.
- Signing keys must be held outside the application database and rotated by an accountable key custodian.
- Restore backups into an isolated environment; record RPO/RTO, row counts, integrity checks and application smoke tests.
- Exercise failover; do not infer it from a successful backup job.

## Privacy and governance gates

Define and enforce data classification, purpose limitation, least privilege, access justification, retention schedules, legal holds, deletion workflows, inter-agency sharing agreements and independent oversight. Maintain auditable policy decisions and periodic access recertification.

## Intelligence capability acceptance

NIFE, NEPR, NSAE, IACN, NEWRE, TVE, NCIX and SDGA are not complete merely because a package, table or dashboard exists. Each requires:
- a documented threat/use-case model and data provenance;
- explicit ownership, access boundaries and failure modes;
- integration tests using synthetic and authorised real data;
- precision/recall, calibration, latency and false-alert measurements where applicable;
- adversarial, drift and outage tests;
- human review and appeal/override paths for consequential decisions;
- reproducible evaluation reports and signed release evidence.

No operational deployment should treat unverified model output as fact or automatically trigger coercive action.

## Release decision

Do not merge to main or claim production readiness until security owners complete credential rotation/history remediation, the migration passes disposable-database tests, disaster recovery is demonstrated, and every capability claimed in the release passes its acceptance suite.
