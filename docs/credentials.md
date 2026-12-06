# Exposed repository credentials: containment and rotation

The repository history contains private certificates, a database root client
key, a gateway key and a session cookie that were previously committed. Treat
every such item as compromised, regardless of expiry or whether the path is
present in the current branch. Removing a file or adding it to `.gitignore`
does not revoke the credential and does not erase Git objects, forks, caches,
clones or build artifacts.

## Known exposed paths

| Historical path | Risk |
|---|---|
| `certs/ca.key`, `cockroach-certs/ca.key` | Unauthorised certificate issuance for services that trusted the old CA |
| `cockroach-certs/client.root.key` and certificate | Database root client identity |
| `cockroach-certs/node.key` and certificate | Database server identity impersonation |
| `gateway/certs/server.key` and certificate | Gateway TLS identity impersonation |
| `cookies.txt` | Exposed authenticated session material; revoke sessions and investigate use |
| `VAULT_ROLE_ID` / `VAULT_SECRET_ID` values once written into `docker-compose.yml`, `Jenkinsfile.remote` and `docs/gap_analysis_2026_02_25.md` | Vault login as the core-api AppRole: revoke that secret ID (`vault write auth/approle/role/core-api/secret-id-accessor/destroy ...`) and issue a new one on every Vault that used it |
| Test keys in old CI files and `backend/core-api/README.md` (`MASTER_ENCRYPTION_KEY`, `JWT_SECRET`) | None if they were only ever used by tests; check that no environment ever ran with them. CI now generates fresh values each run |

The repository's earlier documentation recorded certificate fingerprints.
Those fingerprints are useful to check old hosts and should be compared with
newly issued certificates, but they do not prove that the old keys have been
revoked.

## Immediate containment runbook

Perform these actions on every environment that may have consumed the old
files or sample credentials. Record the responsible owner, date, verification
and evidence in the organisation's controlled incident register.

1. **Identify affected deployments.** Inventory hosts, containers, database
   volumes, gateways, mobile trust bundles, CI workspaces, developer clones,
   release artifacts and any copied certificates.
2. **Replace the CA.** Generate a new CA using an approved offline PKI or
   managed certificate authority. Do not reuse the published CA.
3. **Reissue service identities.** Deploy the new trust bundle, then rotate
   database node and client certificates, gRPC client/server certificates
   and externally trusted gateway certificates. Validate hostname, SAN,
   issuer, expiry and mutual authentication.
4. **Revoke old identities.** Remove the old CA from trust stores and revoke
   old leaf certificates where the issuing PKI supports revocation. Test that
   old identities are rejected.
5. **Rotate application credentials.** Replace JWT signing secrets,
   database passwords, NATS credentials, MQTT credentials, Vault AppRole
   credentials, object-store credentials and external API keys. Do not reuse
   sample values from Git.
6. **Invalidate sessions.** Revoke active sessions and refresh tokens that
   could have been derived from affected secrets. Verify that old session
   material fails authentication.
7. **Investigate possible access.** Review database firewall exposure,
   authentication logs, unexpected users/roles, schema changes, issued
   certificates, object-store access, NATS and MQTT connections, and the
   audit logs for each affected environment.
8. **Verify closure.** Demonstrate that each replacement is active, each old
   credential is rejected, and monitoring shows no unexplained use.

Do not run a bulk restart or destroy persistent volumes as a substitute for
this coordinated rotation. Plan the trust-bundle transition and service
restart order to avoid losing database availability or data.

## Production deployment pipeline requirements

The current `Jenkinsfile.remote` no longer disables SSH host verification,
does not copy local `.env` or private-key directories, and does not call the
development certificate generator or database seeder. It expects Jenkins
credentials named `OCI_SSH_KEY` and `OCI_KNOWN_HOSTS`, with the latter
containing an independently verified host key. It performs a production
preflight, validates the merged Compose configuration, deploys the
production overlay and checks service readiness.

The pipeline does **not** create or rotate production certificates, rotate
JWT/NATS/Vault/application credentials, or clean Git history. Before it can
run successfully, the deployment owner must provision the Jenkins
credentials, approved production `.env` settings and these certificate
files under the configured `GRPC_CERTS_DIR`:

- `ca.crt`
- `core-api.crt` and `core-api.key`
- `intelligence-service.crt` and `intelligence-service.key`

The gateway's public HTTPS certificate must also be issued by an appropriate
public or organisational CA and installed through the approved gateway
certificate procedure. The internal gRPC CA and the public gateway
certificate are different trust roles; do not treat one as a replacement
for the other.

The Jenkins deploy pipeline has not been validated against the actual Jenkins
controller or production host in this change. Operators must test it in a
controlled deployment window with a verified host key and rollback plan.

## Vault handling

`scripts/setup_vault.sh` is now an explicitly local-development helper. It
refuses a production environment, requires an explicit Vault token, accepts
only local development Vault endpoints, generates random development
secrets, and stores the AppRole values in an ignored file with restrictive
permissions. Do not use this script or its generated values in production.

Production Vault must be provisioned independently with HTTPS, a narrowly
scoped AppRole policy, short-lived AppRole credentials and secret values
generated by the approved secret manager. Production must provision
`EVIDENCE_SIGNING_PRIVATE_KEY` and `EVIDENCE_SIGNING_KEY_ID`; the public key
can be derived from the private key at startup, or supplied as
`EVIDENCE_SIGNING_PUBLIC_KEY` and checked against it. Private signing keys
must never be put in Git or in the evidence database.

## MinIO identities and storage TLS

The production Compose overlay runs `scripts/provision_minio.sh` as a
one-shot dependency before the Core API and backup worker. It creates the
approved application buckets, attaches a bucket-scoped read/write policy to
the application identity, and a read-only policy to the backup identity.
The provisioner uses the MinIO root identity only for this bootstrap; neither
runtime identity receives the root credentials.

The MinIO TLS certificate must be trusted by the `minio/mc` provisioner,
Core API and backup worker, and its SAN must match `MINIO_INTERNAL_DNS`.
Use a certificate chain trusted by the container runtime; do not disable TLS
verification to make an internal self-signed certificate work.

The provisioner is idempotent for bucket/policy attachment, but it does not
automatically rotate the password of an already-existing MinIO user. Rotate
application and backup identities through an approved change procedure:
create or rotate the identity, update the protected deployment environment,
redeploy the dependent services, verify bucket-scoped access, then disable
the old identity. Do not copy MinIO root credentials into application or
backup containers.

NATS broker user passwords and the NATS connection URLs are supplied through
the protected host deployment environment so that the NATS server, Core API
and broker-auth service use the same values. The deployment preflight checks
that each URL contains its configured user/password pair. The private
`NATS_CALLOUT_SEED` is held in Vault; the corresponding public account key
(`NATS_CALLOUT_ISSUER`) is configured on the broker. The Core API now refuses
production startup if the callout cannot connect and answer authorization
requests.

## Secret scanning

`.github/workflows/secret-scan.yml` runs a pinned, checksummed Gitleaks over
every branch and tag, full history, on each push and pull request to `stage`
and `main`. The findings above were published before the clean-up; each is
listed by its exact Gitleaks fingerprint (commit, path, rule, line) in
`.gitleaksignore`, so the scan passes on old history but fails on anything
new, including the same text committed again. Add to that file only after
the credential has been rotated and the row added to the table above.
`.gitleaks.toml` holds the two false positives (generated protobuf code and
the RFC 8291 example push keys in the end-to-end test), each scoped to one
file and one line pattern.

## Git history and distribution cleanup

This branch adds ignore rules and automated secret scanning, but it does not
rewrite Git history. A history rewrite must happen only after the actual
credentials have been rotated and an organisation-wide plan is agreed.

Before rewriting history:
- preserve an access-controlled incident snapshot as required by the
  investigation owner;
- identify affected branches, tags, forks, mirrors, caches and releases;
- coordinate a maintenance window with all contributors;
- rewrite every affected ref and update the remote repository;
- require contributors to make fresh clones rather than merge old history;
- ask hosting/support channels about cached views and artifacts;
- scan the resulting full history and verify old object IDs are no longer
  reachable from the repository refs.

A clean current working tree or a passing secret-scan job is not proof that
all copies of a previously public credential have been erased. Credential
rotation is the security control; history rewriting is repository hygiene
and exposure reduction.
