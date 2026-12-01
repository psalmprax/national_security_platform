# Use cases, channels and the real-time contract

This is the reference for what the platform must handle, from an everyday street incident to a cross-border emergency, and how reports arrive: the mobile apps, SMS and USSD, and machines over MQTT. It builds on the two-network architecture: a global **public network** for general users, **government and special deployments** for official work, and a **jurisdiction exchange** between them.

## Decisions taken

| Decision | Choice | Why |
| --- | --- | --- |
| Who runs the public network | The platform operator, as a multi-region cloud: an EU region (Frankfurt) and an African region first; Americas and Asia when a pilot needs them | General users anywhere need the same app and fast routing. The public network holds no government data, so running it centrally does not breach sovereignty. |
| Who counts as "special" | State forces and security services (sovereign tier). Also critical-infrastructure operators, humanitarian NGOs and licensed private security (dedicated or shared cloud tier) | Each is its own tenant. A non-state tenant never sees official data unless a government tenant shares a specific incident with it. |
| Air-gapped support in v1 | Every deployment must run fully disconnected: no internet dependencies, self-hosted images, offline map tiles, store-and-forward sync | Special units and sovereign installs need it from day one. Certified one-way (data-diode) links come in v2. |
| Second pilot | A francophone West African country, chosen with partners | It proves a second language, legal regime and identity scheme. Right-to-left scripts are proven with an Arabic test build before an RTL pilot. |

## Who and what can raise an incident

| Source | Channel | Examples |
| --- | --- | --- |
| General users | Public app, web, SMS, USSD | Citizens, travellers, community leaders, observers |
| Officials | Official app, dashboard | Officers, commanders, analysts, agency staff |
| Machines | MQTT (directly or through LoRaWAN / NB-IoT gateways) | Panic buttons, acoustic gunshot detectors, flood gauges, wearables, perimeter sensors |
| Partner feeds | Server-side adapters | Meteorological warnings in CAP format, satellite fire hotspots, other countries' deployments |

## Use cases

Speed targets are 95th percentile. "Reporter status" means a plain update (received, verified, help on the way) returned to whoever raised it.

### Everyday and local

| # | Use case | Raised by | Channel | What the platform does | Target |
| --- | --- | --- | --- | --- | --- |
| 1 | Crime in progress (robbery, assault, break-in) | Citizen, anonymously or not | Public app, SMS | Routes to the jurisdiction, suggests the nearest patrol, returns reporter status | Dashboard 2 s |
| 2 | Personal SOS | Person in danger | Public app (3 s hold), SMS fallback | Live location every 5 s, nearest responders by push, trusted contacts alerted, offers the local emergency number | Responders 3 s |
| 3 | Signing in under duress | Coerced user | Either app (duress PIN) | Silent alarm with location; the app behaves normally | Dashboard 2 s |
| 4 | Abduction witnessed | Citizen | Public app with photo | Vehicle description and photo to patrols in surrounding map cells | Responders 3 s |
| 5 | Missing person | Family, police | Official app, dashboard | Registry entry; optional public notice in nearby cells; sightings come back as tips | Notice 30 s |
| 6 | Fire | Citizen; smoke or heat sensor | Public app; MQTT | Fire service dispatch; nearby residents warned if it spreads | Dashboard 2 s |
| 7 | Road crash | Citizen; vehicle crash detector | Public app; MQTT | Ambulance and police; photo evidence | Dashboard 2 s |
| 8 | Medical emergency | Citizen | Public app | Routes to emergency medical services; first-aid guidance on screen | Dashboard 2 s |
| 9 | Domestic or gender-based violence | Victim, witness | Public app in discreet mode | Disguised entry point, no notifications on the victim's phone, safe contact window | Dashboard 2 s |
| 10 | Panic button in a school, bank, hospital or bus | Staff | MQTT panic button | Critical incident at the button's registered location; lockdown guidance | Dashboard 2 s |
| 11 | Gunfire in a city | Acoustic sensors | MQTT | Detections from 2 or more sensors within 3 s and 1 km become one gunfire incident, often before any call | Dashboard 5 s |
| 12 | Suspicious object or activity | Citizen | Public app with photo | Tip to triage; bomb-disposal routing when confirmed | Triage 2 s |
| 13 | Report by a community leader | Traditional ruler, chief, ward head | Public app, SMS | Weighted as a trusted reporter by the country pack's hierarchy | Dashboard 2 s |
| 14 | Officer down | Wearable (no motion, button) | MQTT, official app | Officer-down incident with last position; nearest units | Responders 3 s |
| 15 | Hazard to the public (downed line, gas leak) | Citizen; utility sensor | Public app; MQTT | Routed to the utility's tenant and to police | Dashboard 2 s |

### National

| # | Use case | Raised by | Channel | What the platform does | Target |
| --- | --- | --- | --- | --- | --- |
| 16 | Coordinated or mass-casualty attack | Many citizens, sensors | All | SOS lane stays fast during the surge; reports grouped into one incident; multi-agency command view | SOS 2 s under surge |
| 17 | Rural banditry and insurgency | Villagers, community leaders | SMS, USSD, offline app | Store-and-forward when out of coverage; pattern analysis across reports | Delivery on reconnect |
| 18 | Mass abduction (for example, a school) | Citizens, panic buttons | All | Merged incident; road-block coordination; geofenced public alert | Alert 30 s |
| 19 | Unrest and riots | Citizens, officers | Apps | Safety guidance to the public. No tracking of people at lawful assemblies (built-in limit) | Guidance 30 s |
| 20 | River and flash floods | Water-level and rain gauges | MQTT, CAP feeds | Rising-level threshold opens a flood incident; downstream cells warned; shelters listed | Warning 30 s |
| 21 | Earthquake or landslide | Seismic sensors, feeds | MQTT, CAP | Incident with magnitude; "I'm safe" check-ins; damage reports | Alert 30 s |
| 22 | Wildfire | Satellite hotspots, sensors, citizens | Feeds, MQTT, app | Hotspots matched with reports; evacuation alerts | Alert 30 s |
| 23 | Disease outbreak signal | Health workers | Official app (health tenant) | Symptom clusters, kept to the health tenant, never to the public network | Dashboard 2 s |
| 24 | Industrial or chemical accident | Gas, chemical and radiation sensors | MQTT | Hazmat incident; shelter-in-place alert shaped by wind direction | Alert 30 s |
| 25 | Attack on or outage of critical infrastructure | Grid, telecom and water telemetry | MQTT, adapters | Incident at the operator's tenant; linked to cyber findings | Dashboard 2 s |
| 26 | Election day | Observers (NGO tenant), officers | Apps | Incident map per polling unit; observer reports visible to approved parties only | Dashboard 2 s |
| 27 | Large public event | Temporary sensors, staff | MQTT, official app | Crowd-density alerts, lost children, medical points | Dashboard 2 s |
| 28 | Escaped dangerous fugitive | Agency | Dashboard | Approved public notice with photo; sightings as tips | Alert 30 s |
| 29 | Hijacking on roads or inland waterways | Vehicle and vessel trackers, citizens | MQTT, app | Last positions to responders; neighbouring units alerted | Responders 3 s |
| 30 | Mass displacement | NGOs, camp managers | Official app (NGO tenant) | Camp check-ins, needs, safety incidents | Dashboard 2 s |
| 31 | National drill | Exercise controllers | All | Exercise flag end to end: real people see "drill", nothing is dispatched for real | Same as live |

### International and cross-border

| # | Use case | Raised by | Channel | What the platform does | Target |
| --- | --- | --- | --- | --- | --- |
| 32 | Cross-border abduction or trafficking | Agency in country A | Federation | Minimum necessary data to the neighbouring country's deployment, by agreement | Partner 5 s |
| 33 | Transnational threat intelligence | Agencies | Federation | Shared under mapped classification levels; each side keeps its own audit | Partner 5 s |
| 34 | Pandemic early warning | Health tenants | Federation | Counts and trends only, never individual records | Daily or hourly |
| 35 | Regional storm or cross-border flood | Meteorological agencies | CAP feeds | Alerts in each country's languages to the affected cells | Alert 30 s |
| 36 | Citizen in trouble abroad | Traveller using the public app | Public app | SOS goes to the local jurisdiction; with consent, their own consulate is told | Local 3 s |
| 37 | Humanitarian crisis | UN agencies, NGOs | Shared cloud | Coordination across organisations, with incidents shared deliberately | Dashboard 2 s |
| 38 | Piracy or distress at sea | Vessels, coast guards | Tracker feeds, MQTT | Distress position to the responsible coast guards | Partner 5 s |
| 39 | Aviation incident | Airport authority | Feeds, official app | Incident with last known position; multi-agency response | Dashboard 2 s |
| 40 | Cross-border wildfire or smoke | Sensors, satellite | MQTT, feeds | Alerts on both sides of the border | Alert 30 s |
| 41 | Cyberattack on several countries | CERTs, sentinel | Adapters, federation | Linked incidents; indicators shared machine to machine | Partner 5 s |
| 42 | Mutual aid | Agency lending responders | Federation | Temporary, audited access for the visiting units to one incident | Partner 5 s |

### Running the system (every scale)

- **No coverage:** reports queue on the device and send on reconnect, with the time they were made.
- **Bad networks:** small payloads, uploads that resume after a drop, SMS when there is no data.
- **False and abusive reports:** app-integrity checks, rate limits, duplicate grouping, reporter trust scores.
- **Lost or stolen official device:** remote wipe; credentials revoked within 30 s.
- **People's data rights:** export and deletion of a person's own data.
- **Accountability:** every access and decision is audited in the same transaction as the change.
- **Built-in limits:** no facial recognition of the public. Licence-plate recognition only where a country's law allows it, and off by default.

## Sensors

| Sensor | Typical owner | Sends | Can raise |
| --- | --- | --- | --- |
| Acoustic gunshot detector | Police (urban) | Detections with confidence | Gunfire, when 2 or more agree |
| Fixed panic button | Schools, banks, hospitals, transport | Press | Panic (critical) |
| Wearable man-down or duress | Agencies | No-motion, button | Officer down (critical) |
| Water-level gauge, rain gauge | Water and meteorological agencies | Readings | Flood, when a threshold is crossed (with hysteresis) |
| Seismometer | Geological survey | Events with magnitude | Earthquake |
| Smoke, heat, flame | Building operators | Alarms | Fire |
| Gas, chemical, radiation | Industrial sites, civil defence | Concentrations | Hazmat (critical) |
| Air quality | Environment agency | Readings (PM2.5, PM10, O3, NO2, SO2, CO) | Air-quality incident after an hour at a very unhealthy level |
| Perimeter intrusion (fence, PIR, radar) | Critical-infrastructure operators | Intrusions | Intrusion, when corroborated |
| Vehicle or vessel tracker | Agency fleets, transport operators | Position, panic, tamper | Moves the vehicle on the map; geofence breach, panic, tamper |
| Vehicle crash detector | Fleets, telematics | Crash event | Road crash |
| Infrastructure health (power, telecom, pipeline) | Operators | Outage, pressure drop | Infrastructure incident |
| Camera analytics, events only | Operators | Fire, smoke, weapon, intrusion, crowd density | As the rule says; no video, no faces |

Every sensor above has rules (below) except infrastructure health, whose messages are verified and stored but open nothing yet.

## MQTT contract, version 1

### Connection

- Production: MQTT 3.1.1 over TLS on port 8883 to the deployment's NATS server, which has MQTT built in (`infra/nats/mqtt-tls.conf`; Kubernetes exposes it through the `nats-mqtt` load balancer with a cert-manager certificate). Port 1883 without TLS (`mqtt-dev.conf`) is for local development only.
- Every client has its own login. NATS asks core-api about each connection (auth callout), and core-api answers with permissions for that client's own topics only, valid for a limited time:

| Client | Username | Password | May publish | May subscribe | Login lasts |
| --- | --- | --- | --- | --- | --- |
| Sensor | its sensor ID | `v1:<unix seconds>:<hex HMAC-SHA256 of "mqtt-connect:{tenant}:{sensorId}:<unix seconds>" under the secret>`, made fresh for each connect and valid for 5 minutes | its own `events`, `telemetry`, `status` | its own `config` | 24 hours |
| App user | `user:<user ID>` | their session token | their own `presence` | their own `inbox` | until the token expires |

- The secret never leaves the device. A disabled sensor, a suspended user or an expired token is refused at the next connect, and an open connection is dropped at once when a sensor is disabled or given a new secret, or a user's access is withdrawn (core-api asks NATS to disconnect it through the system account).
- Devices without a reliable clock get the time from `GET /api/v1/time` (no sign-in) before connecting, and from the topic `nsp/v1/{tenant}/time` (every 30 s) once connected.
- Platform services sign in as `core` and the login service as `auth` (`infra/nats/nats.conf`); neither goes through the callout.
- The callout's signing key comes from `go run ./cmd/nats-callout-key` (public half in `NATS_CALLOUT_ISSUER` for NATS, seed in `NATS_CALLOUT_SEED` for core-api). The development key in `docker-compose.yml` is public, so core-api refuses it when `ENV=production`.

### Topics

| Topic | Direction | QoS | Purpose |
| --- | --- | --- | --- |
| `nsp/v1/{tenant}/sensors/{sensorId}/events` | Device → platform | 1 | Detections and alarms |
| `nsp/v1/{tenant}/sensors/{sensorId}/telemetry` | Device → platform | 0 | Battery, signal, readings |
| `nsp/v1/{tenant}/sensors/{sensorId}/status` | Device → platform | 1, retained | Kind `status.online` on connect; kind `status.offline` as the MQTT last will |
| `nsp/v1/{tenant}/sensors/{sensorId}/config` | Platform → device | 1 | Status and threshold, signed with the sensor's secret; sent when an operator changes them |
| `nsp/v1/{tenant}/users/{userId}/inbox` | Platform → app | 1 | New assignments for the user's agency; the status of their own reports |
| `nsp/v1/{tenant}/cells/{h3}/alerts` | Platform → public app | 1 | Public alerts by map cell (public network; not built yet) |

`{tenant}` is a lowercase country or organisation code. `{sensorId}` uses lowercase letters, digits, `-` and `_`. On the NATS side, `/` becomes `.`, so the events topic is the subject `nsp.v1.{tenant}.sensors.{sensorId}.events`.

### Message envelope

Every message on `events`, `telemetry` and `status` is:

```json
{ "p": "<base64 of the payload JSON bytes>", "s": "<hex HMAC-SHA256 of those bytes with the sensor secret>" }
```

The payload:

```json
{
  "v": 1,
  "eid": "2b0d6c1e-6b57-4b1f-a0a1-6d2f0f0c9e11",
  "sid": "lagos-ikeja-ac-014",
  "ten": "ng",
  "ts": "2026-12-01T09:12:44.120Z",
  "kind": "acoustic.gunshot",
  "conf": 0.93,
  "lat": 6.6018,
  "lon": 3.3515,
  "acc": 25,
  "val": null,
  "unit": null,
  "seq": 4182,
  "data": {}
}
```

The secret is 32 random bytes, issued as 64 hex characters when the sensor is registered; the HMAC key is the decoded bytes. `tools/sensor-sim/sensorsim.py` shows the signing in a few lines of Python, and a shared test vector keeps it identical to the platform.

The platform rejects a message, and removes it from the queue, when any of these holds:
- the sensor is not registered, is not `ACTIVE`, or belongs to another tenant
- the signature does not verify
- `sid` or `ten` differ from the topic
- `ts` is more than 5 minutes ahead of server time, or older than 24 hours (`events`) or 5 minutes (`telemetry`). Sensors out of coverage may store events and send them later; such incidents say how late they arrived
- `eid` was already received (replay)
- the envelope is over 16 KB

`lat` and `lon` are optional for fixed sensors; the registered position is used. `val` and `unit` carry readings (`2.85`, `"m"`). `conf` defaults to 1 (a button press).

Status messages are exempt from the 5-minute check, because the broker publishes a last will long after the device signed it at connect time. Instead a status is applied only if its `ts` is later than the last one applied. A device therefore signs `status.online` with its connect time and its last will with that time plus 1 ms.

Telemetry may carry `data.battery_pct`, `data.signal_dbm` and `data.firmware`; they update the sensor's record.

### Kinds and rules (version 1)

| Kind | Opens | Priority | Rule |
| --- | --- | --- | --- |
| `panic.button` | Panic | Critical | Every press |
| `wearable.man_down` | Officer down | Critical | Every event |
| `acoustic.gunshot` | Gunfire | Critical | 2 or more sensors within 3 s and 1 km (each at confidence 0.5 or above), or one sensor at confidence 0.97 or above |
| `chem.gas`, `chem.radiation` | Hazmat | Critical | Confidence 0.8 or above |
| `fire.smoke`, `fire.heat` | Fire | Urgent | Confidence 0.8 or above |
| `water.level` | Flood | Urgent | Reading at or above the sensor's threshold; re-arms when it falls 10% below |
| `seismic.event` | Earthquake | Critical | Magnitude 4.5 or above |
| `perimeter.intrusion` | Intrusion | Urgent | 2 or more sensors within 30 s and 300 m (each at confidence 0.5 or above) |
| `tracker.position` | Geofence breach | Urgent | Moves the vehicle or vessel the tracker is fitted to. Leaving a keep-in zone, or entering a keep-out zone, opens one incident per breach, not one per position |
| `tracker.panic` | Panic | Critical | Every press |
| `tracker.tamper` | Tracker tamper | Urgent | Confidence 0.8 or above (power cut, jamming, removal) |
| `crash.impact` | Road crash | Urgent | Confidence 0.8 or above |
| `air.pm25`, `air.pm10`, `air.o3`, `air.no2`, `air.so2`, `air.co` | Air quality | Urgent | Every reading for an hour at or above the start of the US AQI "Very Unhealthy" band (PM2.5 125.5 µg/m³, PM10 355 µg/m³, O3 205 ppb, NO2 650 ppb, SO2 305 ppb, CO 15.5 ppm), or the sensor's own threshold. A gap of more than 30 minutes restarts the hour. Readings in µg/m³, mg/m³, ppm or ppb are converted (gases at 25 °C). Later readings join the episode for 3 hours |
| `camera.fire`, `camera.smoke` | Fire | Urgent | 2 detections within 20 s (consecutive frames count), each at confidence 0.8 or above, or one at 0.95 |
| `camera.weapon` | Weapon | Critical | 2 detections within 10 s at 0.85 or above, or one at 0.97 |
| `camera.intrusion` | Intrusion | Urgent | 2 detections within 30 s at 0.7 or above |
| `camera.crowd_density` | Crowd | Urgent | Persons per m² at or above the sensor's threshold, or 5; re-arms 10% below |
| `camera.plate_match` | Watchlist vehicle | Urgent | Only where the law allows licence-plate recognition and `NSP_LPR=on`; otherwise these events are refused and not stored |

Events whose kind starts with `camera.face` are always refused and never stored: the platform does no face recognition. Kinds are lower-case words separated by dots; segments after the first may contain digits (`air.pm25`).

Geofences are managed under Sensors → Geofences (`GET/POST /api/v1/geofences`, `DELETE /api/v1/geofences/{id}`): a GeoJSON polygon or a circle, keep-in or keep-out, for every tracker or chosen ones. A tracker is linked to its vehicle or vessel with `asset_id` when it is registered or edited.

Further detections within 10 minutes and 1 km of an open sensor incident of the same type are added to it as corroboration, not opened as new incidents. Events of other kinds are stored but open nothing.

Sensor incidents have no reporting user, carry location source `SENSOR`, and are classified like any report (critical → SECRET, urgent → CONFIDENTIAL). Their text says they are automatic and not yet confirmed by a person. Critical ones are texted to the configured responders, as reports from people are. Each opening is written to the audit log in the same transaction, with no actor.

## How it runs

- NATS turns each MQTT publish into a NATS message. The `SENSORS` JetStream stream keeps `events`, `telemetry` and `status` messages (work queue, 24 h) until core-api has handled them, so nothing is lost while core-api restarts.
- Events have their own durable consumer (16 messages at once), apart from telemetry and status (4 at once), so routine traffic never queues in front of a panic press. CI floods 3,000 telemetry messages and checks panic presses stay within the 2-second budget (p95 under 1 s so far).
- All core-api replicas share each consumer, so a message is handled once. A message is acknowledged once stored, removed if it can never be accepted, and retried after 2 s if the database is unavailable.
- Each stored event keeps the signed message exactly as received and which secret signed it. Old secrets are kept when a new one is issued, so `GET /api/v1/sensors/{id}/events/{eventId}/proof` can re-verify any detection later.
- Sensor incidents go to the intelligence service for analysis, like reports from people, and to the agencies that respond to their type.
- Counts from every replica are added up in the database (the dashboard shows the last 24 hours); Prometheus metrics are on `/metrics` (`nsp_sensor_*`, `nsp_broker_*`, `nsp_inbox_*`, `nsp_push_*`).
- Sensors that go offline, fall silent for 30 minutes or drop below 20% battery are reported once to everyone who manages sensors, until they recover.
- Retention: events that opened or joined an incident 10 years, other events 90 days, inbox messages 180 days, counts 30 days.
- Each event is stored and judged in one serializable transaction. When two nearby detections arrive at the same moment on different replicas, the database makes one wait for the other, so they open one incident, not two.
- Events are keyed by sensor and `eid` in the database, which stops replays across replicas. Telemetry and status replays are stopped in memory for 10 minutes and by the timestamp checks.
- Registry changes (disable, new secret) reach a running replica within 30 seconds, and the replica that made the change at once.

## Sensor registry API

| Method and path | Permission | Purpose |
| --- | --- | --- |
| `GET /api/v1/sensors?tenant=ng` | `sensors.read` | Sensors with connection, last seen, battery, and ingest counters |
| `POST /api/v1/sensors` | `sensors.manage` | Register; returns the secret once and the MQTT topics |
| `PATCH /api/v1/sensors/{id}` | `sensors.manage` | Name, status, position, threshold; pushes the new settings to the device |
| `POST /api/v1/sensors/{id}/rotate-secret` | `sensors.manage` | Issue a new secret; the old one stops working |
| `GET /api/v1/sensors/{id}/events` | `sensors.read` | Recent detections and the incident each opened or joined |
| `GET /api/v1/sensors/{id}/events/{eventId}/proof` | `sensors.read` | Re-verify a stored detection's signed message |

Device classes: acoustic, panic_button, wearable, water_level, rain_gauge, seismic, smoke, heat, gas, radiation, air_quality, perimeter, vehicle_tracker, crash_detector, infrastructure, camera_analytics.

System administrators get both permissions and tactical command gets `sensors.read`; other roles can be given them under Access.

## App inbox

The inbox is how the app hears about things without polling:

| Event | Who is told | Message |
| --- | --- | --- |
| Mission created | Active members of the asset's agency, except whoever created it | New assignment, with incident reference, type and estimated time |
| Mission state changes | The same, except whoever changed it | Mission is now EN_ROUTE, ON_SITE, COMPLETED or ABORTED |
| Mission created, on site, completed | The person who reported the incident | Help dispatched; responders on site; incident closed |
| Report verified | The person who reported it | Your report has been confirmed |
| New CRITICAL or URGENT incident (report, SOS, sensor) | Members of every agency that responds to its type | Type, priority and reference |
| Sensor offline, silent or low on battery | Everyone who manages sensors | Which sensor and what is wrong |

Messages carry references and statuses, never report text. People who reported duress, kidnapping, SOS or panic are never sent anything: the phone may be in someone else's hands. An app signed in under duress opens no inbox at all.

Messages are written in the user's language (English or French so far; `PUT /api/v1/me/language`, deployment default `NSP_DEFAULT_LANGUAGE`). Each one is stored (`inbox_messages`), pushed on the user's MQTT topic, and announced to their phones by push notification (Firebase) when the app is closed. The notification only says a message is waiting; nothing about the incident goes through Google or Apple. The app loads `GET /api/v1/inbox` when it starts, again whenever the live link reconnects or the app returns to the foreground, and receives new ones live in between; `GET /api/v1/inbox/live` tells it where the broker is (`MQTT_PUBLIC_HOST`, `MQTT_PUBLIC_PORT`, `MQTT_PUBLIC_TLS`). Web builds, which cannot open sockets, refresh every minute instead.

## Build order

1. MQTT ingestion and sensor registry in the core API (done).
2. Sensors in the dashboard, per-device broker logins, app inbox and live link (done).
3. Public app rebuild.
4. Public network and jurisdiction exchange.

See `docs/architecture-worldwide.md` for the whole design and what is built.
