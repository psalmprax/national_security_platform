# Eight intelligence capabilities

**Implementation status:** A deterministic decision-support layer, integrated into the API and the dashboard (Intelligence → Capabilities). Two capabilities are implemented and six partially implemented (see Maturity). This is not a declaration of operational certification or validated predictive performance.

## Official names

The programme owner approved these names on 7 December 2026. The codes stay the stable API identifiers.

| Code | Name | Purpose |
|---|---|---|
| NIFE | National Intelligence Fusion Engine | Combines intelligence from multiple sources, correlates alerts, and identifies related security incidents. |
| NEPR | National Emergency Pattern Recognition | Identifies and compares emergency incident patterns, volumes, frequencies, and unusual changes. |
| NSAE | National Security Analytics Engine | Performs aggregate security analytics, identifies trends, and generates intelligence insights. |
| IACN | Inter-Agency Coordination Network | Supports inter-agency information exchange, coordination monitoring, and collaboration indicators. |
| NEWRE | National Early Warning and Risk Evaluation | Identifies emerging threats, evaluates potential risks, and generates early-warning candidates for human review. |
| TVE | Threat Verification Engine | Corroborates intelligence and evidence from multiple sources to assess the reliability of reported threats. |
| NCIX | National Critical Infrastructure Exchange | Monitors the health, availability, and information exchange status of critical infrastructure systems. |
| SDGA | Secure Data Governance and Assurance | Monitors data governance, security controls, access compliance, integrity, and information-handling standards. |

## Maturity

Each result carries `maturity` and `remaining`, and the dashboard shows both (Intelligence → Capabilities):

- **Implemented** (`IMPLEMENTED`): working code, integrated into the platform, for the stated purpose.
- **Partially implemented** (`PARTIALLY_IMPLEMENTED`): part of the stated purpose works; `remaining` says what does not.
- **Proposed** (`PROPOSED`): defined in the architecture, no working code yet.

Maturity says how much of a purpose exists, not whether it is right: no capability has been tested against independently labelled data, and the response says so (`validation_status: NOT_INDEPENDENTLY_VALIDATED`).

| Code | Maturity | What exists | What remains |
|---|---|---|---|
| NIFE | Partially implemented | Clusters of three or more reports by type, coarse area and 24 hours, local and partner records, sensor-backed counts | Correlation beyond type, area and time; deduplication of records shared by several partners; measured cluster quality |
| NEPR | Partially implemented | Report volume per area, last 7 days against the 28 before | Patterns by incident type, time of day and season; measured false-alert rates |
| NSAE | Implemented | Counts, priority, status and source mixes, mean stored severity, busiest coarse areas | — |
| IACN | Implemented | Missions by status, active missions, partner connections and outbox state | — |
| NEWRE | Partially implemented | Early-warning candidates from unusual rises in volume, always for human review | A risk evaluation model; how often candidates prove real |
| TVE | Partially implemented | Alerts confirmed by two or more distinct, non-coerced accounts | Reliability of each report and independence of its sources; partner reports and signed evidence in the count |
| NCIX | Partially implemented | Status of information exchange with partner deployments | Any connected critical infrastructure system (power, water, telecoms, transport) and its health and availability |
| SDGA | Partially implemented | Governance register check at startup; evidence integrity from the signed ledger | Continuous register checks; access-compliance and information-handling checks |

## Runtime integration

The protected, read-only endpoint is:

`GET /api/v1/intelligence/capabilities`

It returns all eight capability results in one response. Access requires the `intelligence.read` permission. The built-in grants are limited to SYSTEM_ADMIN, SECURITY_OFFICER, CYBER_ANALYST and STRATEGIC_PLANNER; custom roles can be granted the permission through the existing role-management interface.

The API reads the existing CockroachDB alert, sensor-event, corroboration, mission and trusted-exchange tables within the current tenant database; it does not silently aggregate across other tenant databases or countries. Local alerts are combined with received trusted-partner reports from `exchange_received`. Sensor events are rolled up onto their linked alert and are not counted a second time as separate incidents. The endpoint requires both `intelligence.read` and a recognised caller clearance. Alert, corroboration, mission and received-exchange aggregates are filtered to records at or below that clearance; unknown classification labels are excluded, and an unknown caller clearance is rejected. The response declares its `classification_ceiling` and `data_scope` so filtered metrics are not mistaken for an unrestricted national picture. It loads at most 10,000 eligible alert records from the preceding 90 days. If a required source query fails, the endpoint fails closed with a service-unavailable response rather than publishing a partial set as complete.

## Capability behaviour

### NIFE — multi-source incident fusion and clustering

- Groups located local alerts and received trusted-partner reports from the previous 24 hours by alert type and approximately 0.2-degree latitude/longitude cell; east-west cell width varies with latitude.
- Local sensor events are rolled up onto their parent alert, showing sensor-backed alert count, linked sensor-event count and sensor-device alert links without inflating the incident count.
- Publishes a cluster only when at least three source records fall in that group.
- Reports local-alert versus partner-report mix and averages only severity values actually stored by the source; partner records without severity are not assigned a fabricated score.
- Records from multiple organisations are not automatically deduplicated across real-world events; one event shared by more than one partner may appear as multiple source records.
- It does not infer a perpetrator, prove coordination, merge identities or label an unverified report as fact.

### NEPR — emergency pattern recognition

- Compares the most recent seven days with the preceding 28 days, grouped by coarse geographic cell.
- Requires at least five current reports and ten baseline reports.
- Emits a monitoring candidate only when the current count is at least twice the baseline's average seven-day count.
- A missing or small baseline is reported as insufficient data, not as zero risk.
- A volume change is not a forecast and does not establish that an area is unsafe.

### NSAE — aggregate security analytics

- Reports local-alert and partner-record counts for the last 24 hours and seven days, plus seven-day priority and status distributions and mean stored severity where a source value exists.
- Lists the busiest coarse areas of the last 30 days (about 0.2-degree cells, at most 20, cells under five reports suppressed); this summary was part of SDGA before the official names.
- Does not expose user identifiers, report text, device identifiers or precise coordinates.
- Stored severity is a platform field, not independently established harm.

### IACN — inter-agency coordination indicators

- Summarises mission counts by status, active mission count and trusted-partner connection counts.
- Does not create missions, dispatch personnel, move assets, grant permissions or expose partner identities.

### NEWRE — early warning and risk evaluation

- Reuses NEPR's aggregate baseline-deviation candidates and presents their coarse cell, current count, historical baseline and percentage change.
- Every candidate is marked `HUMAN_REVIEW_REQUIRED`.
- The endpoint has no write access to public warnings and explicitly returns `automatic_broadcast=false` and `automatic_dispatch=false`.
- A designated reviewer must validate context, source quality, corroboration and the proposed public-safety message before any separate authorised warning workflow is used.

### TVE — corroboration indicators

- Aggregates local alerts with at least two distinct verifier account IDs in the existing `corroborations` relation, counting only rows whose `is_coerced_report` flag is false. Partner reports are never counted as locally corroborated alerts. The query is limited to the same recent local-alert sample used by the endpoint.
- Reports the legacy `alerts.verification_count` threshold separately so it cannot be confused with the distinct-account count.
- Returns aggregate counts only; no verifier IDs, names, comments or individual corroboration records leave the service.
- Distinct account IDs do not prove distinct people, independent sources, absence of collusion, or that a report is true. Confidence values and verifier account quality still require separate assessment.
- A coercion flag is only as reliable as the process that records it; unflagged data must not be interpreted as a guarantee that coercion did not occur.
- TVE does not automatically verify, reject, rank or escalate individual reports. It does not replace signed chain-of-custody checks in the evidence ledger.

### NCIX — critical infrastructure exchange

- Reports configured and active partner counts, pending and failed outbound records, and inbound records received during the previous 24 hours. Its `source_records` is the sum of these operational metadata counts.
- States `infrastructure_systems_connected: 0` and `infrastructure_monitoring: NOT_CONNECTED`: no power, water, telecoms or transport system feeds the platform yet, so their health and availability are not monitored.
- It reads status metadata only; it does not display raw partner records, partner public keys, foreign watchlists or individual profiles.
- Data sharing remains governed by the existing signed partner exchange and each partner's allowed classification.

### SDGA — data governance and assurance

- Governance register: whether the signed register passed its check when the API started (production only), with its ID, number of approved sources, review date and whether that date has passed. Approver names, source owners and legal references are not returned.
- Evidence integrity: signed and legacy (unsigned) record counts in the evidence ledger, the signed share, active, retired and revoked signing keys, and whether the signed chain starts from legacy records.
- `access_compliance: NOT_BUILT`: access-compliance and information-handling checks do not exist yet.
- Counts only. Signatures are checked when a record is written and when it is verified through the evidence API, not on every request here. The register is not re-read until the API restarts.

## Data minimisation and safety controls

- No person-level threat score, identity resolution, face recognition, device fingerprint or movement profile is created by these modules.
- Alert content, phone numbers, names, NIN, raw media, precise coordinates and partner payloads are not returned.
- Spatial outputs use coarse cells and minimum-count suppression.
- Corroboration rows marked as coercion-related are excluded from the TVE distinct-account indicator; the legacy aggregate marker remains a separate count.
- NEWRE is advisory only. No capability automatically dispatches, classifies, detains, broadcasts or changes a user's access.
- Every capability exposes status, data window, sample count and caveats. `INSUFFICIENT_DATA` is a valid result and must not be relabelled as low risk.

## What is not yet demonstrated

The current implementation is a deterministic rules-and-aggregation layer. It does **not** contain a trained predictive model, real-time external data ingestion or independent ground-truth labels. No claim is made for predictive precision, recall, calibration, geographic coverage, cross-border completeness or operational benefit.

Before operational use, the data owner and safety/governance reviewers must authorise sources and intended purposes, then evaluate on time-separated, independently labelled datasets. Required measurements include false alerts per area/time window, precision/recall at each review threshold, calibration, subgroup and geographic coverage, data drift, outage behaviour, processing latency, reviewer override rates and audit completeness. Testing must include adversarial and missing-data cases. Any higher-consequence response remains a separate human-authorised workflow.

## Extension contract

Future versions should keep the common result envelope (`code`, `name`, `purpose`, `maturity`, `remaining`, `status`, `generated_at`, `source_records`, `requires_human_review`, `data`, `caveats`). A capability moves to Implemented only when nothing remains for its stated purpose; update `Catalogue` in `internal/intelligence/capabilities/engine.go` and the Maturity table here together. New data sources must be explicitly authorised, source-attributed, bounded by retention and access policy, and introduced with integration tests. A new capability must not silently increase data granularity or decision authority.
