# Secret exposure remediation runbook

## Purpose

This runbook covers the response to private-key and credential-bearing artifacts that were committed to the repository. Removing a file from the current branch does not invalidate the credential, remove earlier Git objects, remove clones, or guarantee that caches and artifacts are clean.

## Immediate containment

1. Treat every committed private key, bearer/session token, password and certificate private key as exposed. Do not copy its contents into tickets, chat, logs or pull-request descriptions.
2. Identify the owning service and deployment, then rotate the credential using its authoritative system (PKI, CockroachDB, Vault, gateway, NATS, MQTT, MinIO or application authentication).
3. Revoke the old credential or certificate after a verified overlap/cutover. Confirm that clients using the old material are rejected; merely issuing a replacement is not revocation.
4. For a committed browser cookie jar or JWT, revoke relevant sessions and rotate the JWT signing secret through Vault. Confirm that old tokens fail verification and that users can authenticate again.
5. For a CockroachDB CA, node or client key, issue a replacement CA/leaf set, install the new trust chain on all dependent nodes/services, verify cluster connectivity, then revoke/retire the exposed chain. Coordinate this with the DB operator; do not delete live certificates to achieve Git cleanup.
6. For a gateway TLS private key, rotate the leaf certificate and key, validate SAN/expiry/chain at the external endpoint, then revoke/retire the exposed certificate as appropriate.
7. For NATS/MQTT, Vault, MinIO and service credentials discovered by secret scanning, rotate credentials in their systems of record and restart/reload all dependent consumers. Confirm old credentials are rejected.

## Repository cleanup

- Remove secret-bearing files from every active branch's current tree and add ignore rules that prevent accidental re-addition.
- Run a full-history secret scan against every protected branch, tag and reachable ref. Record only the path, secret class, commit and remediation status; do not reproduce the secret.
- After operators confirm rotation/revocation and the repository owner coordinates contributors, forks, open pull requests, deployments and clones, perform an approved Git-history rewrite (for example with `git filter-repo`) across affected branches and tags. Force-push only in the approved maintenance window.
- Require contributors to re-clone or securely reset stale clones. Old clones can reintroduce deleted objects.
- Review release archives, GitHub Actions artifacts, caches, container images, backups, logs and other mirrors that may contain the old files. Apply their respective retention/deletion controls.
- Re-run full-history scanning after the rewrite and verify old Git object reachability is eliminated from the canonical repository refs.

## Evidence required before closure

- Rotation records and timestamps for each exposed credential class.
- Successful negative tests proving old credentials/certificates are rejected.
- Successful connection/authentication tests using the replacements.
- Full-history scan results covering every protected branch and tag before and after rewrite.
- Confirmation that affected artifacts, caches and deployment copies have been handled.
- Approval from repository owner, service owners and operations/security lead.

## What this runbook does not do

A repository pull request cannot rotate production secrets, revoke deployed certificates, invalidate external sessions, rewrite collaborators' clones, or delete GitHub-side artifacts on behalf of service owners. These are coordinated operational actions and must be evidenced before the exposure can be considered contained.
