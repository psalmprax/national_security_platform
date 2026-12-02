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
| Government deployment (sovereign style) | Built | One deployment per country or organisation (Docker Compose, Kubernetes `infra/k8s`), able to run with no internet ([offline.md](offline.md)). |
| Dedicated and shared tiers | Built | Dedicated: the same deployment in the customer's cloud. Shared: one database cluster with a database and SQL user per tenant, one namespace and message broker per tenant, made by `nsp-admin tenant create` and `tenant render` (`infra/shared`). CI runs a Ghana tenant beside Nigeria end to end. |
| Public network | Designed only | |
| Jurisdiction exchange | Partly built | Sharing single incidents between deployments is built (section 2). Routing reports from a public network is not, as there is none yet. |

## 2. Tenants and who sees what

- Each country or organisation is a tenant. Special users (security services; critical-infrastructure operators, NGOs, private security) are separate tenants. A non-government tenant sees official data only when a government tenant shares a specific incident.
- Inside a deployment, permissions are per role and stored in the database; classification levels decide what a user's clearance releases.

| Element | Status | Notes |
| --- | --- | --- |
| Permission-based roles, editable at runtime | Built | `internal/rbac`, dashboard Access → Roles. |
| Clearance-based release of incident content | Built | `db.ReleaseAlert`. |
| Audit entry in the same transaction as each change | Built | `db.Audited`. |
| Tenant code on sensors, MQTT topics and app inbox | Built | `NSP_TENANT`, topics `nsp/v1/{tenant}/…`. |
| Tenant separation for alerts, users, agencies and every query | Built | A database per tenant rather than a tenant column, so every table and query is the tenant's own (`internal/tenancy`). |
| Sharing one incident with another tenant or deployment | Built | `internal/exchange`: signed (Ed25519) messages between deployments, a partner list with the highest classification each may receive, exact or area-only positions, retries, acknowledgements back. Dashboard: Share with partner, Partners panel, partner administration. CI shares a Ghana incident with Nigeria within 5 s and back. |

## 3. Country packs

Everything country-specific moves into a pack chosen per deployment: languages, administrative geography, emergency numbers, identity scheme, community-leader hierarchy and weights, SMS and USSD providers, legal limits (for example licence-plate recognition off unless the law allows it), and the alert types in use.

| Element | Status | Notes |
| --- | --- | --- |
| Country packs | Partly built | Per deployment: geography (section 4a); the data-protection law and regulator shown at consent (`NSP_PRIVACY_*`); whether the traditional-ruler role is used (`NSP_TRADITIONAL_RULERS`, on in Nigeria only); SMS through Africa's Talking or Twilio; the analyser's place names and number plates; road speeds for arrival estimates. App messages come in English and French. National ID formats for 13 countries (NG, GH, KE, UG, TZ, RW, ZA, EG, IN, PK, BD, ID, BR) or a custom one (`NSP_ID_*`), confirmed only by the register's service (`NSP_ID_VERIFY_URL`); production confirms nothing without one. |
| Second pilot (francophone West Africa), Arabic test build for right-to-left | Designed only | |

## 4. Geography and public alerts

- Places are indexed by H3 cells. Public alerts go to the cells they cover, and the public app subscribes to the cells around the user (`nsp/v1/{tenant}/cells/{h3}/alerts`).
- Public warnings are exchanged as CAP 1.2, both ways: meteorological and other agencies' CAP feeds come in; the platform's own warnings go out as CAP.

| Element | Status | Notes |
| --- | --- | --- |
| H3 cell index and cell topics | Designed only | Today alerts are placed by PostGIS point and the deployment's own areas (section 4a). |
| CAP in and out | Built | `internal/warnings`: warnings written in the dashboard as CAP 1.2; a CAP Atom feed and documents out (`/api/v1/cap/alerts`); other agencies' feeds and documents in (`NSP_CAP_FEEDS`, `/api/v1/cap/ingest`); withdrawals as CAP Cancel. |

## 4a. Every country sees its own map

A deployment names its country with `NSP_COUNTRY` (ISO 3166-1, for example `GH` or `KEN`; without it, a country-code `NSP_TENANT` is used, then Nigeria). From that alone:

- **Outline and map view.** Every country's outline, map centre and bounds are built into core-api (`internal/geo/countries.json.gz`, 237 countries from Natural Earth, public domain). The dashboard's sign-in page, offline map and street map open on that country; countries across the antimeridian (Fiji, Russia) stay in one piece.
- **Its own areas.** First- and second-level areas (states and LGAs in Nigeria, regions and districts in Ghana, counties and sub-counties in Kenya) are loaded once per deployment with `geo-import -country GH -all` (geoBoundaries gbOpen, open licences) or from the country's official GeoJSON with `-file`. The national outline can be replaced by the official one with `-level 0`. Areas with the same code or name are updated in place; the rest of that level is retired, not deleted.
- **Its own words, time and numbers.** Labels for the two levels (State/LGA, Region/District, County/Sub-county; `NSP_ADMIN1_LABEL` and `NSP_ADMIN2_LABEL` override), the country's time zone (IANA; `NSP_TIMEZONE` overrides) and its dialling code reach the dashboard through `GET /api/v1/deployment`.
- **Place names from its own areas.** An incident is named after the area that contains it, or the nearest within 25 km (coasts, borders); otherwise it is "Unknown". Safety scores, search and response-team matching use the same areas. Another country's areas are never used.
- **Across the border.** An incident outside the national outline (the official one if imported, else the built-in one, accurate to about 1 km) is named after the country it is in, for example "Togo (across the border)", rather than after the nearest home district; it does not count towards the country's own areas or safety scores. Points at sea, or within the few hundred metres where two borders do not quite meet, keep the nearest-area rule (25 km).
- **Seeing the border.** The offline map fills its panel: the country in the middle, its neighbours drawn faintly around it with their names, so an incident just across the border is visibly on the other side. The street map draws disputed borders from the country's own point of view where Mapbox has one (China, India, Japan, United States), or from `NSP_MAP_WORLDVIEW`.
- **No invented positions.** A report or SOS sent without a position fix uses the device's last known position (marked `LAST_KNOWN`), or goes out with no position (`UNKNOWN`) rather than at a made-up place; the SOS is still accepted and responders are told.

| Element | Status | Notes |
| --- | --- | --- |
| Built-in outline, map view, time zone and dialling code for every country | Built | `internal/geo`, rebuilt with `tools/geo/build_countries.py`. |
| `GET /api/v1/deployment` (public) and `GET /api/v1/geo/areas` | Built | Used by the sign-in page, maps, labels and clocks. |
| Area import (geoBoundaries or official files), outline override | Built | `cmd/geo-import`; CI imports Ghana and checks the result end to end. |
| Area names per country across the dashboard | Built | Tables, filters, search, strategic overview, agency jurisdiction. |
| Incidents across the border named after their country | Built | `geo.Locator`; CI checks a report from Kpalimé, Togo, on the Ghana deployment. |
| Neighbours on the offline map; street-map border point of view | Built | `/api/v1/deployment` `neighbours`, `map.worldview`. |
| Sharing a cross-border incident with the neighbour's deployment | Built | Through the exchange (section 2). |
| Reports and SOS without a position fix | Built | App: `PositionFix`; server: `location_source` `LAST_KNOWN` / `UNKNOWN`. |
| Self-hosted map tiles for offline street maps | Built | `tools/tiles/make-tiles.sh` cuts the country from the Protomaps/OpenStreetMap build into one PMTiles file with fonts, icons and a style; the gateway serves it at `/tiles/`; with `NSP_MAP_STYLE_URL=/tiles/style.json` the dashboard draws streets with MapLibre, no token or internet ([offline.md](offline.md)). |
| Nigerian demo incidents and users from early migrations | Built | `nsp-admin remove-demo` (see the go-live checklist, `docs/go-live.md`). |
| Disputed borders on the offline map | Built | The built-in outlines follow the deployment's own government where Natural Earth has its point of view (about 30, among them India, China, Pakistan and Morocco), or `NSP_BORDER_VIEW`. |

Setting up a new country:

```sh
NSP_COUNTRY=GH NSP_TENANT=gh                        # in the core-api environment
DATABASE_URL=... geo-import -country GH -all        # outline, regions, districts
DATABASE_URL=... geo-import -country GH -level 2 -file districts.geojson -source "Ghana Statistical Service"   # official file instead
```

## 5. Near real time

Budgets (95th percentile): SOS to responders 3 s; new report on the dashboard 2 s; public warning to phones 30 s; partner deployment 5 s. The SOS path must stay within budget during a surge.

| Element | Status | Notes |
| --- | --- | --- |
| Live dashboard feed | Built | NATS → server-sent events. |
| Sensor ingestion over MQTT, kept in a JetStream queue until handled | Built | `internal/sensors`, rules per sensor kind (`docs/use-cases-and-realtime.md`). |
| Per-client broker logins (sensors and app users) | Built | `internal/brokerauth` (NATS auth callout). |
| App inbox pushed live over MQTT | Built | `internal/inbox`; Flutter live link in `mobile/lib/services/live`. |
| Measured latency against the budgets; load tests | Built | CI's `nsp-load` runs a surge of reports and reads while timing SOS to the live feed (3 s), a report on the dashboard (2 s) and a warning to phones (30 s), and fails the build when a budget is missed; sensor events are timed under a telemetry flood; partner sharing within 5 s in the country test. |
| Separate fast lane under surge | Built | SOS reports have their own database connections at critical priority (`NSP_SOS_POOL_SIZE`), are never rate-limited, and reach the live feed at once; sensor events have their own consumer. |
| Push notifications when the app is closed | Built | Firebase, or UnifiedPush through the deployment's own push server with no Google involved (Android); a short notice only. |
| Public warnings by area to phones | Built | Every phone with the app open hears every warning on its live link, those for where it is first; phones last seen or registered in the area also get a push notification. Areas are districts or polygons, not H3 cells. |

## 6. Working without coverage, and without internet

| Element | Status | Notes |
| --- | --- | --- |
| Reports queued on the phone and sent on reconnect | Partly built | `sync_service.dart` queues reports in SQLite. |
| SMS and USSD reporting | Built | `internal/inbound`: keyword SMS in English and French and a USSD menu by area, through Africa's Talking, Twilio (signature checked) or any gateway; per-number limits, SOS never limited; reports are placed in the area they name. |
| Fully disconnected (air-gapped) deployment | Built | Street maps from the deployment's own tiles (MapLibre), phone notifications through its own UnifiedPush server (ntfy, Web Push encrypted per RFC 8291, optional VAPID) instead of Firebase, app builds without ads; the Kubernetes `components/offline` adds both ([offline.md](offline.md)). SMS, ID checks and CAP feeds use services on the network when configured. iPhones have no UnifiedPush and get messages while the app is open. |
| One-way (data-diode) links | Designed only | Planned for v2. |

## 7. Apps

Two apps on one codebase: a **public app** (report, SOS, public warnings, report status) and an **official app** (assignments, live link, officer-down).

| Element | Status | Notes |
| --- | --- | --- |
| App inbox and live link | Built | Assignments and report status, pushed over MQTT. Off in duress mode. |
| Real user identity after sign-in | Built | Taken from the session token (was hard-coded). |
| Public app rebuild | Designed only | |
| Silent duress alert | Built | Unlocking under duress sends a SECRET `DURESS` report with the best position, queued if offline, with no logs, prompts or visible trace (`duress_reporter.dart`). |
| Other known gaps | Open | Fixed fallback coordinates; consent screen not wired in and overflows; agency selection unreachable; acoustic toggle does nothing; fixed report text and no photos; no citizen role at registration; placeholder storage figure; small, low-contrast text; ads in an emergency app. |

## 8. Sensors

| Element | Status | Notes |
| --- | --- | --- |
| Registry, secrets, rules, correlation, incidents | Built | See `docs/use-cases-and-realtime.md`. |
| Dashboard Sensors workspace | Built | List, health, register with one-time secret, edit, new secret, recent detections. |
| Rules for trackers, air quality, camera analytics | Built | Trackers: panic, tamper, crash and geofences drawn in the dashboard; air quality at the US AQI "very unhealthy" thresholds for PM2.5, PM10, O3, NO2, SO2 and CO; cameras: fire, smoke, weapon, intrusion, crowd density, watched plates. |
| Offline-sensor alerts to operators | Built | Offline, silent and low-battery sensors go to sensor managers' inbox and phones, once each. |
| Evidence: re-verifiable detections | Built | Signed messages and secret history kept; proof endpoint and "Check signature" in the dashboard. |
| Delayed (stored-and-forwarded) detections | Built | Accepted up to 24 hours late, marked as late. |
