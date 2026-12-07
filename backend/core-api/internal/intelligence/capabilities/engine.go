// Package capabilities provides conservative, explainable, aggregate-only
// intelligence views over authorised platform records. It deliberately avoids
// person-level scoring, automatic dispatch, and automatic public warning.
package capabilities

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	NIFE  = "NIFE"
	NEPR  = "NEPR"
	NSAE  = "NSAE"
	IACN  = "IACN"
	NEWRE = "NEWRE"
	TVE   = "TVE"
	NCIX  = "NCIX"
	SDGA  = "SDGA"
)

type Incident struct {
	HasLocation             bool
	AlertType               string
	PriorityClass           string
	Status                  string
	Severity                float64
	HasSeverity             bool
	VerificationCount       int
	NonCoercedVerifierCount int
	Source                  string
	SensorEventCount        int
	SensorDeviceCount       int
	CreatedAt               time.Time
	Latitude                float64
	Longitude               float64
}

type ExchangeStats struct {
	PeerCount       int
	ActivePeers     int
	PendingOutbox   int
	FailedOutbox    int
	ReceivedLast24H int
}

// GovernanceStatus is the result of the signed data governance register
// check made when the API started (production only).
type GovernanceStatus struct {
	Checked         bool
	RegisterID      string
	RegisterStatus  string
	ReviewDueAt     string
	ApprovedSources int
	CheckedAt       time.Time
}

// EvidenceStats summarises the signed evidence ledger: counts only.
type EvidenceStats struct {
	SignedRecords int
	LegacyRecords int
	ActiveKeys    int
	RetiredKeys   int
	RevokedKeys   int
	LegacyAnchor  bool
}

type Snapshot struct {
	Incidents      []Incident
	MissionByState map[string]int
	Exchange       ExchangeStats
	Governance     GovernanceStatus
	Evidence       EvidenceStats
	GeneratedAt    time.Time
}

type Result struct {
	Code                string    `json:"code"`
	Name                string    `json:"name"`
	Purpose             string    `json:"purpose"`
	Maturity            string    `json:"maturity"`
	Remaining           []string  `json:"remaining"`
	Status              string    `json:"status"`
	GeneratedAt         time.Time `json:"generated_at"`
	SourceRecords       int       `json:"source_records"`
	RequiresHumanReview bool      `json:"requires_human_review"`
	Data                any       `json:"data"`
	Caveats             []string  `json:"caveats"`
}

// Maturity says how much of a capability's stated purpose exists, not
// whether it is validated: no capability has been independently validated.
const (
	// Implemented: working code integrated into the API for the stated purpose.
	Implemented = "IMPLEMENTED"
	// Partial: some of the stated purpose works; the rest is in Remaining.
	Partial = "PARTIALLY_IMPLEMENTED"
	// Proposed: defined in the architecture, no working code yet.
	Proposed = "PROPOSED"
)

type definition struct {
	Name, Purpose, Maturity string
	Remaining               []string
}

// Catalogue holds the official names (approved by the programme owner on
// 7 December 2026) and the honest state of each capability.
var Catalogue = map[string]definition{
	NIFE: {"National Intelligence Fusion Engine",
		"Combines intelligence from multiple sources, correlates alerts, and identifies related security incidents.",
		Partial, []string{
			"Correlation is by incident type, coarse area and 24-hour window only; records shared by several partners are not yet deduplicated.",
			"Cluster quality has not been measured against independently labelled incidents.",
		}},
	NEPR: {"National Emergency Pattern Recognition",
		"Identifies and compares emergency incident patterns, volumes, frequencies, and unusual changes.",
		Partial, []string{
			"Compares report volumes per area only; patterns by incident type, time of day and season are not built yet.",
			"False-alert rates per area have not been measured.",
		}},
	NSAE: {"National Security Analytics Engine",
		"Performs aggregate security analytics, identifies trends, and generates intelligence insights.",
		Implemented, nil},
	IACN: {"Inter-Agency Coordination Network",
		"Supports inter-agency information exchange, coordination monitoring, and collaboration indicators.",
		Implemented, nil},
	NEWRE: {"National Early Warning and Risk Evaluation",
		"Identifies emerging threats, evaluates potential risks, and generates early-warning candidates for human review.",
		Partial, []string{
			"Candidates come only from unusual rises in report volume; there is no risk evaluation model yet.",
			"How often candidates prove real has not been measured.",
		}},
	TVE: {"Threat Verification Engine",
		"Corroborates intelligence and evidence from multiple sources to assess the reliability of reported threats.",
		Partial, []string{
			"Counts distinct confirming accounts; it does not yet assess the reliability of each report or the independence of its sources.",
			"Partner reports and signed evidence are not yet part of the corroboration count.",
		}},
	NCIX: {"National Critical Infrastructure Exchange",
		"Monitors the health, availability, and information exchange status of critical infrastructure systems.",
		Partial, []string{
			"Reports the status of information exchange with partner deployments only.",
			"No critical infrastructure system (power, water, telecoms, transport) is connected yet, so their health and availability are not monitored.",
		}},
	SDGA: {"Secure Data Governance and Assurance",
		"Monitors data governance, security controls, access compliance, integrity, and information-handling standards.",
		Partial, []string{
			"The signed data governance register is checked when the API starts, not continuously.",
			"Access compliance and information-handling checks are not built yet; evidence integrity is reported from the signed ledger.",
		}},
}

// Order is the order the capabilities are returned and shown in.
var Order = []string{NIFE, NEPR, NSAE, IACN, NEWRE, TVE, NCIX, SDGA}

func result(code, status string, generated time.Time, sourceRecords int, review bool, data any, caveats []string) Result {
	d := Catalogue[code]
	remaining := d.Remaining
	if remaining == nil {
		remaining = []string{}
	}
	return Result{Code: code, Name: d.Name, Purpose: d.Purpose, Maturity: d.Maturity, Remaining: remaining,
		Status: status, GeneratedAt: generated, SourceRecords: sourceRecords, RequiresHumanReview: review,
		Data: data, Caveats: caveats}
}

type cellKey struct {
	Lat int
	Lon int
}

type bucket struct {
	Cell               cellKey
	Kind               string
	Count              int
	LocalAlertRecords  int
	PartnerExchange    int
	SensorBackedAlerts int
	SensorEventRecords int
	SensorDeviceLinks  int
	SeverityCount      int
	SeveritySum        float64
	MaxSeverity        float64
}

type spike struct {
	Cell          cellKey
	Current7D     int
	Previous28D   int
	BaselinePer7D float64
	ChangePercent float64
}

func Build(s Snapshot, now time.Time) []Result {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	generated := s.GeneratedAt
	if generated.IsZero() {
		generated = now
	}
	incidents := make([]Incident, 0, len(s.Incidents))
	for _, in := range s.Incidents {
		if in.CreatedAt.IsZero() || in.CreatedAt.After(now) {
			continue
		}
		if in.AlertType == "" {
			in.AlertType = "UNSPECIFIED"
		}
		in.AlertType = strings.ToUpper(strings.TrimSpace(in.AlertType))
		incidents = append(incidents, in)
	}
	return []Result{
		buildNIFE(incidents, generated, now),
		buildNEPR(incidents, generated, now),
		buildNSAE(incidents, generated, now),
		buildIACN(s, generated),
		buildNEWRE(incidents, generated, now),
		buildTVE(incidents, generated, now),
		buildNCIX(s, generated),
		buildSDGA(s, generated, now),
	}
}

func buildNIFE(incidents []Incident, generated, now time.Time) Result {
	groups := map[bucketKey]*bucket{}
	for _, in := range incidents {
		if !in.HasLocation || in.CreatedAt.Before(now.Add(-24*time.Hour)) {
			continue
		}
		key := bucketKey{Cell: gridCell(in.Latitude, in.Longitude), Kind: in.AlertType}
		b := groups[key]
		if b == nil {
			b = &bucket{Cell: key.Cell, Kind: key.Kind}
			groups[key] = b
		}
		b.Count++
		source := strings.ToUpper(strings.TrimSpace(in.Source))
		if source == "PARTNER_EXCHANGE" {
			b.PartnerExchange++
		} else {
			b.LocalAlertRecords++
			if in.SensorEventCount > 0 {
				b.SensorBackedAlerts++
				b.SensorEventRecords += in.SensorEventCount
				b.SensorDeviceLinks += in.SensorDeviceCount
			}
		}
		// Existing unit-test fixtures have no source or HasSeverity marker; treat
		// them as local records, while SQL explicitly marks partner severity absent.
		hasSeverity := in.HasSeverity || source == ""
		if hasSeverity {
			severity := clamp(in.Severity, 0, 1)
			b.SeverityCount++
			b.SeveritySum += severity
			b.MaxSeverity = math.Max(b.MaxSeverity, severity)
		}
	}
	type cluster struct {
		AreaCell                 string  `json:"area_cell"`
		IncidentType             string  `json:"incident_type"`
		RecordCount              int     `json:"record_count"`
		LocalAlertRecords        int     `json:"local_alert_records"`
		PartnerExchangeRecords   int     `json:"partner_exchange_records"`
		SensorBackedAlerts       int     `json:"sensor_backed_alerts"`
		LinkedSensorEventRecords int     `json:"linked_sensor_event_records"`
		SensorDeviceAlertLinks   int     `json:"sensor_device_alert_links"`
		SeverityRecordCount      int     `json:"reported_severity_records"`
		MeanSeverity             float64 `json:"mean_reported_severity"`
		MaximumSeverity          float64 `json:"maximum_reported_severity"`
	}
	clusters := make([]cluster, 0)
	for _, b := range groups {
		if b.Count < 3 {
			continue
		}
		meanSeverity := 0.0
		if b.SeverityCount > 0 {
			meanSeverity = round(b.SeveritySum/float64(b.SeverityCount), 3)
		}
		clusters = append(clusters, cluster{
			AreaCell: areaName(b.Cell), IncidentType: b.Kind, RecordCount: b.Count,
			LocalAlertRecords: b.LocalAlertRecords, PartnerExchangeRecords: b.PartnerExchange,
			SensorBackedAlerts: b.SensorBackedAlerts, LinkedSensorEventRecords: b.SensorEventRecords,
			SensorDeviceAlertLinks: b.SensorDeviceLinks, SeverityRecordCount: b.SeverityCount,
			MeanSeverity: meanSeverity, MaximumSeverity: round(b.MaxSeverity, 3),
		})
	}
	sort.Slice(clusters, func(i, j int) bool {
		if clusters[i].RecordCount == clusters[j].RecordCount {
			return clusters[i].AreaCell < clusters[j].AreaCell
		}
		return clusters[i].RecordCount > clusters[j].RecordCount
	})
	status := "READY"
	if len(clusters) == 0 {
		status = "INSUFFICIENT_DATA"
	}
	return result(NIFE, status, generated, len(incidents), false,
		map[string]any{"window": "24h", "minimum_cluster_size": 3, "clusters": clusters},
		[]string{
			"Combines local platform alerts with trusted partner reports received through the exchange; linked sensor detections enrich their parent alert and are not counted as separate incidents.",
			"Local and partner records are not automatically deduplicated across organisations; a shared real-world event may appear as more than one source record.",
			"Severity averages use only records with a stored severity value; partner records without one are not assigned an invented score.",
			"Deterministic aggregation of incident types and coarse geographic cells; not actor attribution or proof of coordination.",
			"Cells are approximately 20 km across; groups below three reports are suppressed.",
		})
}

type bucketKey struct {
	Cell cellKey
	Kind string
}

func findSpikes(incidents []Incident, now time.Time) []spike {
	current := map[cellKey]int{}
	previous := map[cellKey]int{}
	for _, in := range incidents {
		if !in.HasLocation {
			continue
		}
		if in.CreatedAt.After(now.Add(-7 * 24 * time.Hour)) {
			current[gridCell(in.Latitude, in.Longitude)]++
		} else if in.CreatedAt.After(now.Add(-35 * 24 * time.Hour)) {
			previous[gridCell(in.Latitude, in.Longitude)]++
		}
	}
	spikes := make([]spike, 0)
	for cell, count := range current {
		baselineCount := previous[cell]
		if count < 5 || baselineCount < 10 {
			continue
		}
		baseline := float64(baselineCount) / 4
		change := (float64(count) - baseline) / baseline * 100
		if baseline > 0 && change >= 100 {
			spikes = append(spikes, spike{cell, count, baselineCount, round(baseline, 2), round(change, 1)})
		}
	}
	sort.Slice(spikes, func(i, j int) bool {
		if spikes[i].ChangePercent == spikes[j].ChangePercent {
			return areaName(spikes[i].Cell) < areaName(spikes[j].Cell)
		}
		return spikes[i].ChangePercent > spikes[j].ChangePercent
	})
	return spikes
}

func buildNEPR(incidents []Incident, generated, now time.Time) Result {
	spikes := findSpikes(incidents, now)
	type item struct {
		AreaCell      string  `json:"area_cell"`
		Current7D     int     `json:"current_7d"`
		Previous28D   int     `json:"previous_28d"`
		BaselinePer7D float64 `json:"baseline_per_7d"`
		ChangePercent float64 `json:"change_percent"`
	}
	out := make([]item, 0, len(spikes))
	for _, v := range spikes {
		out = append(out, item{areaName(v.Cell), v.Current7D, v.Previous28D, v.BaselinePer7D, v.ChangePercent})
	}
	status := "READY"
	if len(out) == 0 {
		status = "INSUFFICIENT_DATA"
	}
	return result(NEPR, status, generated, len(incidents), false,
		map[string]any{"comparison": "last 7 days vs preceding 28 days", "minimum_current_reports": 5, "minimum_baseline_reports": 10, "spike_candidates": out},
		[]string{"A volume change is a monitoring signal, not a forecast or a judgement that an area is unsafe.", "Small samples and cells without a baseline are withheld; the 90-day query horizon limits the source data."})
}

func buildNSAE(incidents []Incident, generated, now time.Time) Result {
	var last24 int
	var n7, severityCount int
	var severitySum float64
	priorities := map[string]int{}
	statuses := map[string]int{}
	sourceMix := map[string]int{}
	for _, in := range incidents {
		age := now.Sub(in.CreatedAt)
		source := strings.ToUpper(strings.TrimSpace(in.Source))
		if source == "" {
			source = "LOCAL_ALERT"
		}
		sourceMix[source]++
		if age <= 24*time.Hour {
			last24++
		}
		if age <= 7*24*time.Hour {
			n7++
			if in.HasSeverity || (in.Source == "" && source == "LOCAL_ALERT") {
				severitySum += clamp(in.Severity, 0, 1)
				severityCount++
			}
			priority := strings.ToUpper(strings.TrimSpace(in.PriorityClass))
			if priority == "" {
				priority = "UNSPECIFIED"
			}
			priorities[priority]++
			status := strings.ToUpper(strings.TrimSpace(in.Status))
			if status == "" {
				status = "UNSPECIFIED"
			}
			statuses[status]++
		}
	}
	status := "READY"
	if n7 == 0 {
		status = "INSUFFICIENT_DATA"
	}
	mean := 0.0
	if severityCount > 0 {
		mean = round(severitySum/float64(severityCount), 3)
	}
	return result(NSAE, status, generated, len(incidents), false,
		map[string]any{"records_last_24h": last24, "records_last_7d": n7, "mean_reported_severity_7d": mean, "severity_records_7d": severityCount, "source_mix_90d": sourceMix, "priority_mix_7d": priorities, "status_mix_7d": statuses,
			"area_window": "30d", "grid_size_degrees": 0.2, "minimum_cell_reports": 5, "area_cells": areaCells(incidents, now)},
		[]string{
			"Area cells are about 20 km across, cover 30 days and hide cells with fewer than five reports; no reporter coordinates, identities or movement histories are returned.",
			"Counts combine the authorised local alert and received trusted-partner records returned by this tenant-scoped API query; locationless records are excluded from spatial modules.",
			"Local sensor detections enrich their linked alert and are not counted again as separate incidents.",
			"Severity averages include only records with a stored severity value; partner records without a severity field are not assigned an invented score.",
			"Severity is a platform-reported field, not independently established harm.",
		})
}
func buildIACN(s Snapshot, generated time.Time) Result {
	missions := map[string]int{}
	totalMissions := 0
	for state, count := range s.MissionByState {
		missions[strings.ToUpper(strings.TrimSpace(state))] = count
		if count > 0 {
			totalMissions += count
		}
	}
	active := missions["ASSIGNED"] + missions["EN_ROUTE"] + missions["ON_SITE"]
	sourceRecords := totalMissions + s.Exchange.PeerCount
	return result(IACN, "READY", generated, sourceRecords, false,
		map[string]any{"missions_by_status": missions, "active_missions": active, "active_partner_connections": s.Exchange.ActivePeers, "configured_trusted_partners": s.Exchange.PeerCount, "outbox_pending": s.Exchange.PendingOutbox, "outbox_failed": s.Exchange.FailedOutbox},
		[]string{"Read-only coordination indicators. They do not dispatch personnel, move assets, or grant access.", "Partner identities and incident payloads are not included in this aggregate view."})
}

func buildNEWRE(incidents []Incident, generated, now time.Time) Result {
	spikes := findSpikes(incidents, now)
	candidates := make([]map[string]any, 0, len(spikes))
	for _, v := range spikes {
		candidates = append(candidates, map[string]any{
			"area_cell":       areaName(v.Cell),
			"current_7d":      v.Current7D,
			"previous_28d":    v.Previous28D,
			"baseline_per_7d": v.BaselinePer7D,
			"change_percent":  v.ChangePercent,
			"disposition":     "HUMAN_REVIEW_REQUIRED",
		})
	}
	status := "READY"
	if len(candidates) == 0 {
		status = "INSUFFICIENT_DATA"
	}
	return result(NEWRE, status, generated, len(incidents), true,
		map[string]any{"review_required": true, "automatic_broadcast": false, "automatic_dispatch": false, "candidate_count": len(candidates), "candidates": candidates, "candidate_source": "NEPR aggregate baseline deviations"},
		[]string{"This endpoint never creates or publishes a public warning.", "A designated human reviewer must validate source data, context and corroboration before any warning or response decision."})
}

func buildTVE(incidents []Incident, generated, now time.Time) Result {
	var observed, legacyMarked, distinctNonCoercedMarked int
	for _, in := range incidents {
		if strings.EqualFold(strings.TrimSpace(in.Source), "PARTNER_EXCHANGE") {
			continue
		}
		if in.CreatedAt.Before(now.Add(-90 * 24 * time.Hour)) {
			continue
		}
		observed++
		if in.VerificationCount >= 3 {
			legacyMarked++
		}
		// These are distinct verifier account IDs whose corroboration rows are
		// not coercion-flagged. They are not proof of distinct human sources.
		if in.NonCoercedVerifierCount >= 2 {
			distinctNonCoercedMarked++
		}
	}
	status := "READY"
	if observed == 0 {
		status = "INSUFFICIENT_DATA"
	}
	return result(TVE, status, generated, observed, false,
		map[string]any{
			"alerts_with_2plus_distinct_noncoerced_verifier_accounts": distinctNonCoercedMarked,
			"alerts_with_3plus_legacy_verification_marks":             legacyMarked,
			"alerts_observed": observed,
		},
		[]string{
			"TVE uses local alert corroboration rows only; received partner records are not treated as locally corroborated alerts.",
			"Distinct verifier account IDs are counted only when their corroboration rows are not marked as coercion-related.",
			"Distinct accounts do not establish independent human sources, source independence, report accuracy or absence of collusion.",
			"The legacy alerts.verification_count field is reported separately and is not substituted for distinct verifier provenance.",
			"This aggregate does not certify report accuracy and does not replace signed chain-of-custody verification.",
		})
}

func buildNCIX(s Snapshot, generated time.Time) Result {
	sourceRecords := s.Exchange.PeerCount + s.Exchange.PendingOutbox + s.Exchange.FailedOutbox + s.Exchange.ReceivedLast24H
	return result(NCIX, "READY", generated, sourceRecords, false,
		map[string]any{"configured_partners": s.Exchange.PeerCount, "active_partners": s.Exchange.ActivePeers, "outbox_pending": s.Exchange.PendingOutbox, "outbox_failed": s.Exchange.FailedOutbox, "received_last_24h": s.Exchange.ReceivedLast24H,
			"infrastructure_systems_connected": 0, "infrastructure_monitoring": "NOT_CONNECTED"},
		[]string{"Critical infrastructure systems are not connected yet; only partner-exchange status is measured.", "Reports only aggregate counts from existing trusted exchange; no raw partner incident data or watchlists are exposed.", "Cross-deployment sharing remains governed by partner trust, signatures, classification limits and data minimisation."})
}

func areaCells(incidents []Incident, now time.Time) []areaCount {
	cells := map[cellKey]int{}
	for _, in := range incidents {
		if in.HasLocation && in.CreatedAt.After(now.Add(-30*24*time.Hour)) {
			cells[gridCell(in.Latitude, in.Longitude)]++
		}
	}
	out := make([]areaCount, 0)
	for c, n := range cells {
		if n >= 5 {
			out = append(out, areaCount{areaName(c), n})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Reports == out[j].Reports {
			return out[i].Cell < out[j].Cell
		}
		return out[i].Reports > out[j].Reports
	})
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

type areaCount struct {
	Cell    string `json:"area_cell"`
	Reports int    `json:"reports"`
}

func buildSDGA(s Snapshot, generated, now time.Time) Result {
	g := s.Governance
	register := map[string]any{"checked_at_startup": g.Checked, "status": "NOT_CHECKED"}
	if g.Checked {
		register = map[string]any{
			"checked_at_startup": true,
			"status":             "VERIFIED_AT_STARTUP",
			"register_id":        g.RegisterID,
			"register_status":    g.RegisterStatus,
			"approved_sources":   g.ApprovedSources,
			"review_due_at":      g.ReviewDueAt,
			"review_overdue":     reviewOverdue(g.ReviewDueAt, now),
			"checked_at":         g.CheckedAt,
		}
	}
	e := s.Evidence
	total := e.SignedRecords + e.LegacyRecords
	signedShare := 0.0
	if total > 0 {
		signedShare = round(float64(e.SignedRecords)/float64(total), 3)
	}
	status := "READY"
	if !g.Checked && total == 0 {
		status = "INSUFFICIENT_DATA"
	}
	return result(SDGA, status, generated, total, false,
		map[string]any{
			"governance_register": register,
			"evidence_integrity": map[string]any{
				"signed_records":                  e.SignedRecords,
				"legacy_unsigned_records":         e.LegacyRecords,
				"signed_share":                    signedShare,
				"active_signing_keys":             e.ActiveKeys,
				"retired_signing_keys":            e.RetiredKeys,
				"revoked_signing_keys":            e.RevokedKeys,
				"chain_starts_from_legacy_anchor": e.LegacyAnchor,
			},
			"access_compliance": "NOT_BUILT",
		},
		[]string{
			"The governance register is verified (signature and required approvals) when the API starts; a register changed later is not re-read until restart.",
			"Evidence counts come from the signed ledger; each record's signature is checked when it is written and when it is verified through the evidence API, not on every request here.",
			"Legacy records written before signing was introduced cannot be proven unaltered; they only anchor the signed chain.",
		})
}

func reviewOverdue(due string, now time.Time) bool {
	due = strings.TrimSpace(due)
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, due); err == nil {
			return now.After(t)
		}
	}
	return false
}

func gridCell(latitude, longitude float64) cellKey {
	const size = 0.2
	return cellKey{Lat: int(math.Floor(latitude / size)), Lon: int(math.Floor(longitude / size))}
}

func areaName(c cellKey) string {
	const size = 0.2
	return fmt.Sprintf("lat[%0.1f,%0.1f),lon[%0.1f,%0.1f)", float64(c.Lat)*size, float64(c.Lat+1)*size, float64(c.Lon)*size, float64(c.Lon+1)*size)
}
func clamp(v, low, high float64) float64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}
func round(v float64, digits int) float64 { p := math.Pow10(digits); return math.Round(v*p) / p }
