# Eight intelligence capabilities

**Implementation status:** First integrated, deterministic decision-support layer on the completion branch. This is not a declaration of operational certification or validated predictive performance.

## Naming assumptions

The existing repository architecture and expansion documents did not define the expansions of NIFE, NEPR, NSAE, IACN, NEWRE, TVE, NCIX or SDGA. The following names are therefore **working interpretations used by this implementation**, not previously approved programme definitions:

| Code | Working name | Capability boundary |
|---|---|---|
| NIFE | National Intelligence Fusion Engine | Combine incident attributes into time-bounded, coarse-area clusters |
| NEPR | National Emergency Preparedness and Resilience | Compare recent area-level incident volumes with a historical baseline |
| NSAE | National Security Analytics Engine | Produce aggregate operational and incident indicators |
| IACN | Inter-Agency Coordination Network | Summarise mission workload and coordination indicators |
| NEWRE | National Early-Warning and Response Engine | Present aggregate anomaly candidates for human review |
| TVE | Threat Verification Engine | Aggregate distinct non-coercion-flagged verifier-account indicators without claiming source independence |
| NCIX | National Crime Intelligence Exchange | Summarise the health and throughput of the existing trusted partner exchange |
| SDGA | Strategic Decision and Geospatial Analytics | Produce coarse-cell spatial summaries for strategic planning |

The programme owner should confirm or replace these names before the acronyms are used in formal policy, procurement or external material. The implementation uses the codes as stable API identifiers so that naming can change without rewriting the analysis contracts.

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

### NEPR — preparedness and resilience trends

- Compares the most recent seven days with the preceding 28 days, grouped by coarse geographic cell.
- Requires at least five current reports and ten baseline reports.
- Emits a monitoring candidate only when the current count is at least twice the baseline's average seven-day count.
- A missing or small baseline is reported as insufficient data, not as zero risk.
- A volume change is not a forecast and does not establish that an area is unsafe.

### NSAE — aggregate security analytics

- Reports local-alert and partner-record counts for the last 24 hours and seven days, plus seven-day priority and status distributions and mean stored severity where a source value exists.
- Does not expose user identifiers, report text, device identifiers or precise coordinates.
- Stored severity is a platform field, not independently established harm.

### IACN — inter-agency coordination indicators

- Summarises mission counts by status, active mission count and trusted-partner connection counts.
- Does not create missions, dispatch personnel, move assets, grant permissions or expose partner identities.

### NEWRE — early-warning candidate triage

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

### NCIX — trusted exchange health

- Reports configured and active partner counts, pending and failed outbound records, and inbound records received during the previous 24 hours. Its `source_records` is the sum of these operational metadata counts.
- It reads status metadata only; it does not display raw partner records, partner public keys, foreign watchlists or individual profiles.
- Data sharing remains governed by the existing signed partner exchange and each partner's allowed classification.

### SDGA — coarse geospatial analytics

- Aggregates located reports from the previous 30 days into approximately 0.2-degree cells.
- Suppresses cells with fewer than five reports and returns at most the 20 most active cells.
- Returns stable coarse cell labels and counts, not point coordinates, reporter identities or movement histories.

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

Future versions should keep the common result envelope (`code`, `name`, `status`, `generated_at`, `source_records`, `requires_human_review`, `data`, `caveats`). New data sources must be explicitly authorised, source-attributed, bounded by retention and access policy, and introduced with integration tests. A new capability must not silently increase data granularity or decision authority.
