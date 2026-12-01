# Worldwide architecture: the design and what is built

This records the design agreed for running the platform beyond Nigeria, for both government and special users and the general public, in near real time. It also records, part by part, how much of it exists in this repository today. The use cases, sensor rules and MQTT contract are in `docs/use-cases-and-realtime.md`.

Status words: **Built** (in the code and tested), **Partly built** (a first slice exists; the rest is listed), **Designed only** (nothing in the code yet).

## 1. Shape

Three parts:

1. **Public network.** One global service for general users (citizens, travellers, community leaders), run by the platform operator in several regions (EU and Africa first). It holds no government data.
2. **Government and special deployments.** One per country or organisation, in one of three tiers:
   - *Sovereign*: on the government's own infrastructure, able to run with no internet.
   - *Dedicated*: a single-tenant cloud deployment run for the customer.
   - *Shared*: a multi-tenant cloud for smaller organisations (NGOs, licensed private security).
3. **Jurisdiction exchange.** Routes reports from the public network to the deployment responsible for the place, and carries agreed, minimum-necessary sharing between deployments (cross-border cases, mutual aid).

| Part | Status | Notes |
| --- | --- | --- |
| Government deployment (sovereign style) | Partly built | Today's code is one deployment (Docker Compose, Kubernetes manifests) serving one tenant. |
| Dedicated and shared tiers | Designed only | Needs tenant separation throughout the data model (see 2). |
| Public network | Designed only | |
| Jurisdiction exchange | Designed only | |

## 2. Tenants and who sees what

- Each country or organisation is a tenant. Special users (security services; critical-infrastructure operators, NGOs, private security) are separate tenants. A non-government tenant sees official data only when a government tenant shares a specific incident.
- Inside a deployment, permissions are per role and stored in the database; classification levels decide what a user's clearance releases.

| Element | Status | Notes |
| --- | --- | --- |
| Permission-based roles, editable at runtime | Built | `internal/rbac`, dashboard Access → Roles. |
| Clearance-based release of incident content | Built | `db.ReleaseAlert`. |
| Audit entry in the same transaction as each change | Built | `db.Audited`. |
| Tenant code on sensors, MQTT topics and app inbox | Built | `NSP_TENANT`, topics `nsp/v1/{tenant}/…`. |
| Tenant on alerts, users, agencies and every query | Designed only | The core tables are single-tenant. Needed before the shared tier. |
| Sharing one incident with another tenant | Designed only | |

## 3. Country packs

Everything country-specific moves into a pack chosen per deployment: languages, administrative geography, emergency numbers, identity scheme, community-leader hierarchy and weights, SMS and USSD providers, legal limits (for example licence-plate recognition off unless the law allows it), and the alert types in use.

| Element | Status | Notes |
| --- | --- | --- |
| Country packs | Designed only | Nigeria is built in: states and LGAs tables, NIN/NIMC checks, the traditional-ruler hierarchy, +234 numbers, Africa's Talking SMS. A first piece exists: app messages come in English and French, with a deployment default language. |
| Second pilot (francophone West Africa), Arabic test build for right-to-left | Designed only | |

## 4. Geography and public alerts

- Places are indexed by H3 cells. Public alerts go to the cells they cover, and the public app subscribes to the cells around the user (`nsp/v1/{tenant}/cells/{h3}/alerts`).
- Public warnings are exchanged as CAP 1.2, both ways: meteorological and other agencies' CAP feeds come in; the platform's own warnings go out as CAP.

| Element | Status | Notes |
| --- | --- | --- |
| H3 cell index and cell topics | Designed only | Today alerts are placed by PostGIS point and LGA/state lookup. |
| CAP in and out | Designed only | Public alerts exist (`handlers/public_alerts.go`) but not in CAP format. |

## 5. Near real time

Budgets (95th percentile): SOS to responders 3 s; new report on the dashboard 2 s; public warning to phones 30 s; partner deployment 5 s. The SOS path must stay within budget during a surge.

| Element | Status | Notes |
| --- | --- | --- |
| Live dashboard feed | Built | NATS → server-sent events. |
| Sensor ingestion over MQTT, kept in a JetStream queue until handled | Built | `internal/sensors`, rules for 8 sensor kinds. |
| Per-client broker logins (sensors and app users) | Built | `internal/brokerauth` (NATS auth callout). |
| App inbox pushed live over MQTT | Built | `internal/inbox`; Flutter live link in `mobile/lib/services/live`. |
| Measured latency against the budgets; load tests | Partly built | CI measures sensor events under a telemetry flood (p95 under 1 s against a 2 s budget). The other budgets are not measured yet. |
| Separate fast lane under surge | Partly built | Sensor events have their own consumer apart from routine telemetry. App SOS reports still share the normal API path. |
| Push notifications when the app is closed | Built | Firebase, generic notice only; needs a Firebase project. |
| Public warnings by cell to phones | Designed only | Depends on 4. |

## 6. Working without coverage, and without internet

| Element | Status | Notes |
| --- | --- | --- |
| Reports queued on the phone and sent on reconnect | Partly built | `sync_service.dart` queues reports in SQLite. |
| SMS and USSD reporting | Partly built | Outbound SMS to responders exists; inbound SMS/USSD reporting does not. |
| Fully disconnected (air-gapped) deployment | Partly built | Services are self-hosted. Still depends on the internet: Mapbox maps in the dashboard, Google ads in the app, and Firebase for push notifications. Offline map tiles and an ad-free official build are needed; without Firebase, apps receive messages while open. |
| One-way (data-diode) links | Designed only | Planned for v2. |

## 7. Apps

Two apps on one codebase: a **public app** (report, SOS, public warnings, report status) and an **official app** (assignments, live link, officer-down).

| Element | Status | Notes |
| --- | --- | --- |
| App inbox and live link | Built | Assignments and report status, pushed over MQTT. Off in duress mode. |
| Real user identity after sign-in | Built | Taken from the session token (was hard-coded). |
| Public app rebuild | Designed only | |
| Silent duress alert | Designed only | `_sendDuressAlert` sends nothing yet. |
| Other known gaps | Open | Fixed fallback coordinates; consent screen not wired in and overflows; agency selection unreachable; acoustic toggle does nothing; fixed report text and no photos; no citizen role at registration; placeholder storage figure; small, low-contrast text; ads in an emergency app. |

## 8. Sensors

| Element | Status | Notes |
| --- | --- | --- |
| Registry, secrets, rules, correlation, incidents | Built | See `docs/use-cases-and-realtime.md`. |
| Dashboard Sensors workspace | Built | List, health, register with one-time secret, edit, new secret, recent detections. |
| Rules for trackers, air quality, camera analytics | Designed only | Their messages are verified and stored but open nothing. |
| Offline-sensor alerts to operators | Built | Offline, silent and low-battery sensors go to sensor managers' inbox and phones, once each. |
| Evidence: re-verifiable detections | Built | Signed messages and secret history kept; proof endpoint and "Check signature" in the dashboard. |
| Delayed (stored-and-forwarded) detections | Built | Accepted up to 24 hours late, marked as late. |
