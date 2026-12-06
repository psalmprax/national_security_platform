# Core API

Go service (chi, pgx, CockroachDB, NATS JetStream, Redis, MinIO) behind the gateway at `/api/v1`. This note covers the parts an operator configures or an auditor asks about: who may do what, how classified content is released, and where the System page's figures come from.

## Roles and permissions

Access is permission-based. Each route requires one or more permissions; each role holds a set of permissions. Roles and their grants live in the database (`rbac_roles`, `rbac_role_permissions`, migration 000035) and are edited in the dashboard under **Access control → Roles & permissions**.

- **Catalogue.** The permission names are fixed in code (`internal/rbac/rbac.go`, `Catalogue`) and grouped as Workspaces, Alerts, Fleet, Missions, Public input and Administration. `GET /api/v1/admin/permissions` returns it.
- **Built-in roles.** On start-up the API creates any missing built-in role with its default grants (`Defaults`). An existing role is never overwritten, so edits made in the dashboard survive restarts and upgrades.
- **ADMIN** holds every permission and cannot be edited or deleted.
- **Propagation.** Grants are cached per instance for 30 seconds. A change made on one instance applies everywhere within that window. If the database is unreachable, the cache falls back to the built-in defaults rather than denying everything.
- **Sessions.** The session token only proves who the caller is. On every request the API reads the user's current role, clearance and account status from the database (cached for 30 seconds per instance; `middleware.SessionLookup`). A demotion, clearance change or suspension therefore applies to open sessions within 30 seconds, and at once on the instance that made it. Accounts that are not `ACTIVE` are refused. If the database cannot be reached, the last state seen for that user applies; a user with no known state is refused (503) rather than trusted on the token's claims. The live event stream re-checks the same way every 30 seconds and adjusts its clearance or closes.

### Who can grant what

| Rule | Enforced in |
| --- | --- |
| Nobody can change their own role or clearance, or edit or delete the role they hold. | `targetUserID`, `isOwnRole` |
| Operational permissions (workspaces, alerts, fleet, missions, public input) can be assigned by anyone holding `users.manage` (to users) or `roles.manage` (to roles). | route guards |
| Administrative permissions (`users.manage`, `roles.manage`, `audit.read`, `system.read`) can only be passed on by someone who holds them. | `rbac.Grantable` |
| Only ADMIN can grant the ADMIN role. | `canAssignRole` |
| You cannot change the access of, or edit, a user or role holding administrative permissions you lack, or a user cleared above you. | `canManageUser`, `saveRole`, `handleDeleteRole` |
| You cannot grant a clearance above your own. | `canGrantClearance` |
| Built-in roles can be edited but not deleted; custom roles can be deleted once no user holds them. | `rbac.DeleteRole` |

### Audit log

Every access and mission change (approval, rejection, role or clearance change, role create, edit or delete, alert classification, mission creation and status change) writes its audit entry **in the same database transaction as the change** (`db.Audited`; roles via `rbac.RecordFunc`). Either both are committed or neither is: if the audit entry cannot be written, the change is rolled back and the caller gets an error. Each entry records the actor, the target and the before and after values.

Other events (alert submission, asset dispatch) are audited through the durable `AUDIT_LOGS` JetStream stream. The worker acknowledges a message only after storing it; if the database write fails, the message is redelivered every 15 seconds until it succeeds (`mq.AuditRetryDelay`). Only malformed messages are discarded. A failure to queue an entry is logged as `AUDIT ENTRY NOT RECORDED`.

### Access requests

`POST /api/v1/auth/request-access` creates a user in `PENDING` status with the role they asked for. If the applicant names an agency, the membership is stored **inactive**: it grants nothing until approval. A reviewer with `users.manage` approves (`POST /admin/users/{id}/approve` with `role`, `clearance_level`, optional `note`), which activates the account and confirms the declared agency in one transaction, or rejects (`POST /admin/users/{id}/reject` with `note`), which drops the unconfirmed membership. The reviewer, time and note are stored on the user record (`reviewed_by`, `reviewed_at`, `review_note`).

### Agencies and fleet

- Any signed-in client can list agencies (names and types, for pickers).
- Registering, editing and removing agencies needs `agencies.manage`. Removal cascades to the agency's assets and personnel.
- Adding or removing agency members needs `users.manage`, because membership decides whose fleet and missions a user can act on.
- Holders of `assets.manage` / `assets.dispatch` who lack `assets.read` (agency officers by default) can only register and dispatch their own agency's assets.

### Missions

`missions.manage` holders can create missions and set any status. Status changes are compare-and-set: if two people act on the same mission at once (an abort racing an arrival), the second gets 409 and must reload. Clearance, role and classification changes work the same way. `missions.agency` holders see only missions assigned to their own agency's assets and can only move them forward (Assigned → En route → On site → Completed); they cannot abort. Mission ETA is estimated from the asset-to-incident distance and the asset type (`db.EstimateETAMinutes`): road assets use a 1.35 road-distance factor; aircraft fly direct.

## Classification and release of report content

Report text is encrypted at rest (AES-256-GCM, `MASTER_ENCRYPTION_KEY`).

- **At creation** every alert is classified by policy (`service.ClassifyAlert`): duress, kidnapping and SOS reports and critical-priority alerts are SECRET, urgent alerts CONFIDENTIAL, everything else UNCLASSIFIED. Alert types are normalised first (`"duress"`, `"Duress "` → `DURESS`), so spelling cannot dodge the policy. Holders of `alerts.classify` can raise or lower it afterwards, but never above their own clearance.
- **On read** (`db.ReleaseAlert`, used by the alerts list and related alerts; search uses `db.ReleaseContent`) content is decrypted only for callers cleared at or above the alert's level. Below it, everything derived from the report is withheld: the text (replaced with `[REDACTED - INSUFFICIENT CLEARANCE]`), the reporter's identity, attached media and the extracted keywords (which can name people, places and weapons). Type, priority, location and time stay visible so responders can still act.
- **Live stream** (`/events/stream`): the API decrypts each alert once, then sends the full copy to subscribers cleared for it and a redacted copy (same fields withheld) to everyone else.
- Search matches alert type, LGA and state. Encrypted text is not searchable by design.

## System status

Everything on the dashboard's **System** page is measured. Nothing is simulated.

### Network (`GET /system/network`)

The API probes its dependencies concurrently (2 s timeout, cached 10 s): CockroachDB (ping plus pool use), Redis, NATS (round trip), MinIO (`/minio/health/live`), the intelligence service (`INTELLIGENCE_HTTP_URL/health`) and the security sentinel (`SENTINEL_URL/health`). A dependency that is not configured is reported as `DISABLED`, not as down.

The response also summarises **field devices**: the mobile app posts a heartbeat (`POST /devices/heartbeat`) every five minutes while it is open, recording platform, app version, network type and how many reports are queued offline on the device. A device is *online* if it checked in within 15 minutes. Devices appear only once reporters run an app version that sends heartbeats.

### Uplink (`GET /system/uplink`)

A background collector samples every `UPLINK_INTERVAL_SEC` seconds:

- **Throughput** from the interface byte counters in `UPLINK_NET_DEV` (default `/proc/net/dev`).
- **Round trip, loss and jitter** from TCP connects to `UPLINK_PROBE_TARGETS`. This is a TCP handshake time, not ICMP ping, so it works without extra container privileges.

The link type and provider are **declared, not detected**. Set them so the page names the link:

| Variable | Example | Purpose |
| --- | --- | --- |
| `UPLINK_TYPE` | `VSAT`, `Starlink`, `Fibre`, `LTE` | Shown as the link type |
| `UPLINK_PROVIDER` | `NigComSat-1R` | Shown as the provider |
| `UPLINK_INTERFACE` | `eth0` | Interface to measure (default: busiest non-loopback) |
| `UPLINK_NET_DEV` | `/host/proc/net/dev` | Counter file to read |
| `UPLINK_PROBE_TARGETS` | `1.1.1.1:443,8.8.8.8:443` | Comma-separated `host:port` |
| `UPLINK_INTERVAL_SEC` | `10` | Sampling interval |

**Containers.** Inside Docker, `/proc/net/dev` describes the container's own virtual interface, not the site's uplink. To measure the real link, either run the core API with `network_mode: host`, or mount the host's `/proc` read-only and read the counters of the host's PID 1, which lives in the host network namespace:

```yaml
core-api:
  volumes:
    - /proc:/host/proc:ro
  environment:
    - UPLINK_NET_DEV=/host/proc/1/net/dev
    - UPLINK_INTERFACE=wan0        # the host's uplink interface
```

The probe latency is measured from the container either way; on a bridge network that adds well under a millisecond.

Status is `DOWN` when every probe fails, and `DEGRADED` when loss exceeds 20% or the round trip exceeds 800 ms (geostationary satellite links normally sit at 550–700 ms).

### Analysis pipeline (`GET /system/pipeline`)

Three independent sources, so a failure in one does not hide the others:

- **Backlog** from the alerts table: reports received in the last 24 hours, how many have `analysed_at` set, the oldest still waiting, and median and 95th-percentile time from receipt to stored analysis.
- **Client** statistics kept by this API instance for its gRPC calls to the intelligence service: calls, failures, average latency, last error, and whether the channel uses mutual TLS.
- **Service** metrics from the intelligence service's `/pipeline-status`: per-tier counters and latency for tier 1 (keyword and entity extraction), tier 2 (LLM deep analysis, only when `LLM_PROVIDER` is configured) and the write-back to the alerts table. These reset when that service restarts.

## Development

Tests need two variables; any fresh random values will do:

```sh
MASTER_ENCRYPTION_KEY=$(openssl rand -base64 32) JWT_SECRET=$(openssl rand -hex 32) go test ./...
```

Database queries are exercised by the integration environment (CockroachDB), not by the unit tests.
