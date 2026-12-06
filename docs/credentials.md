# Published keys: what was exposed and how to rotate

The repository is public. Until December 2026 it contained private keys and
a sign-in cookie, so anyone could download them. They are no longer in the
files, but they stay in the git history and in every copy made before then,
so **they must be treated as known to everyone**. Removing them from history
would not make them secret again; replacing them is what matters.

## What was published

| File | Since | What it gives someone who has it |
|---|---|---|
| `certs/ca.key`, `cockroach-certs/ca.key` | 22 Feb 2026 | The root CA: they can issue certificates every service trusts, including database client certificates for any user. |
| `cockroach-certs/client.root.key` (+ `.crt`) | 22 Feb 2026 | A ready-made certificate for the database's `root` user. Anyone who can reach the database port connects as root. |
| `cockroach-certs/node.key` (+ `.crt`) | 22 Feb 2026 | The database server's identity: they can impersonate the database to the services. |
| `gateway/certs/server.key` (+ `.crt`) | 30 Jan 2026 | The gateway's HTTPS identity: they can impersonate the gateway or read intercepted traffic. |
| `cookies.txt` | 31 Jan 2026 | An administrator's session token (expired 1 Feb 2026). It is not signed with any secret found in the repository or its history, so it cannot be used to forge new tokens; it does show what a token contains. |

SHA-256 fingerprints of the published certificates:

- CA: `9d38e442ac73baaa1e6788b5934c3ec7b1f4c346277591144d3098ab7e500ef6`
- Gateway: `768734aafc53cc09c4136d6fa429cbe79c770f4247ab28071662b4ffb7512da5`
- Database node: `a03f3fb8907f4752059a433773446de88fb8f070df8a99d4a0bc9fd6e632be48`
- Database root client: `a866f40581c3d5e73bf3e9779a93b3f63f397b23aa9610842df99a964a30baed`

## Who is affected

Every machine that ran the platform from a copy of the repository with
these files and did not make its own certificates. That includes servers
deployed by `Jenkinsfile.remote`: it copies the working tree to the server
and then runs `scripts/generate_certs.sh`, which used to keep certificates
that already existed. So the server it deploys to (130.61.26.105 in that
file) has been running on the published keys.

Check a machine with:

```sh
openssl x509 -in cockroach-certs/ca.crt -noout -fingerprint -sha256
openssl x509 -in gateway/certs/server.crt -noout -fingerprint -sha256
```

If either matches a fingerprint above, rotate.

## Rotate (docker-compose)

On each affected machine, from the platform's folder:

1. Stop the platform: `docker-compose down` (the database's data is kept
   in its volume).
2. Run `scripts/generate_certs.sh`. It recognises the published
   certificates, moves them to `certs/published-<time>/` and makes a new CA,
   gateway certificate and database certificates. (A deployment through
   `Jenkinsfile.remote` now does this by itself on its next run.)
3. Start again: `docker-compose up -d`. Check the database is healthy and
   the API answers (`curl -sk https://localhost:8443/health/core`).
4. For anything reachable from outside, replace the gateway certificate
   with one from a real CA (Let's Encrypt or the government's own), in
   `gateway/certs/server.crt` and `server.key`.
5. Remove trust in the old CA wherever it was installed: phones, browsers
   or other servers that were told to trust `ca.crt` for testing.
6. Once the new certificates work, delete `certs/published-*/`.

## Check for misuse

The database root certificate allowed full access to anyone who could reach
port 26257. docker-compose does not publish that port, but check the
machine's firewall history. If it was ever reachable:

- list users and roles (`SHOW USERS;`, `SHOW GRANTS;`) for anything unknown;
- review recent schema changes (`SHOW JOBS;`) and the audit log's hash chain
  (the dashboard's audit verification, or `audit_logs` directly);
- consider the data on that database as possibly read.

## Other secrets to change if they were ever used

Placeholder values written in the repository are public too. Make sure no
environment uses them:

- `scripts/setup_vault.sh`: `DB_PASSWORD`, `JWT_SECRET`, `NATS_TOKEN`,
  `AT_API_KEY` sample values;
- `Jenkinsfile.remote`: `MINIO_ROOT_PASSWORD`, `NATS_TOKEN` sample values;
- the `JWT_SECRET` of the machine `cookies.txt` came from (localhost), if
  the same value is used anywhere else. Changing it signs everyone out.

## History

Rewriting history (`git filter-repo`) would only tidy the repository: the
keys are already public. If you want it anyway, do it after rotating, as one
coordinated step: everyone re-clones, open pull requests are rebased, and
GitHub support can be asked to drop cached views of the old commits.

## Keeping it from happening again

- `certs/`, `cockroach-certs/` and `gateway/certs/` each have a
  `.gitignore` that ignores everything in them.
- The secret scan added in PR #3 (Gitleaks) checks each pull request's
  commits. A scan of all history would report these files until history is
  rewritten.
