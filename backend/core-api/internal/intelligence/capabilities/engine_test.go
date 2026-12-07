package capabilities

import (
	"encoding/json"
	"testing"
	"time"
)

func decode(t *testing.T, data any) map[string]any {
	t.Helper()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBuildReturnsAllEightCapabilities(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	results := Build(Snapshot{}, now)
	want := []string{NIFE, NEPR, NSAE, IACN, NEWRE, TVE, NCIX, SDGA}
	if len(results) != len(want) {
		t.Fatalf("got %d capabilities, want %d", len(results), len(want))
	}
	for i, code := range want {
		if results[i].Code != code {
			t.Errorf("capability %d = %s, want %s", i, results[i].Code, code)
		}
	}
}

func TestAggregateEnginesSuppressSmallCellsAndRequireHumanReview(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	incidents := make([]Incident, 0, 24)
	for i := 0; i < 8; i++ {
		incidents = append(incidents, Incident{
			AlertType: "THEFT", PriorityClass: "HIGH", Status: "PENDING",
			Severity: .7, VerificationCount: 3, NonCoercedVerifierCount: 2, HasLocation: true,
			CreatedAt: now.Add(-time.Duration(i+1) * time.Hour),
			Latitude:  6.50 + float64(i%2)*.01, Longitude: 3.30 + float64(i%2)*.01,
		})
	}
	for i := 0; i < 16; i++ {
		incidents = append(incidents, Incident{
			AlertType: "THEFT", PriorityClass: "MEDIUM", Status: "RESOLVED",
			Severity: .4, HasLocation: true, CreatedAt: now.Add(-time.Duration(10+i) * 24 * time.Hour),
			Latitude: 6.50, Longitude: 3.30,
		})
	}
	results := Build(Snapshot{
		Incidents:      incidents,
		MissionByState: map[string]int{"ASSIGNED": 2, "EN_ROUTE": 1, "COMPLETED": 4},
		Exchange:       ExchangeStats{PeerCount: 3, ActivePeers: 2, PendingOutbox: 1, FailedOutbox: 0, ReceivedLast24H: 5},
	}, now)

	byCode := map[string]Result{}
	for _, result := range results {
		byCode[result.Code] = result
	}
	if byCode[NIFE].Status != "READY" {
		t.Fatalf("NIFE status = %s", byCode[NIFE].Status)
	}
	if byCode[NEPR].Status != "READY" {
		t.Fatalf("NEPR should detect a sufficiently sampled volume deviation: %#v", byCode[NEPR].Data)
	}
	if !byCode[NEWRE].RequiresHumanReview {
		t.Fatal("NEWRE must require a human reviewer")
	}
	newre := decode(t, byCode[NEWRE].Data)
	if newre["automatic_broadcast"] != false || newre["automatic_dispatch"] != false || newre["review_required"] != true {
		t.Fatalf("early-warning safety controls missing: %#v", newre)
	}
	if byCode[TVE].Status != "READY" {
		t.Fatal("TVE should report a sufficient sample")
	}
	tve := decode(t, byCode[TVE].Data)
	if tver := int(tve["alerts_with_2plus_distinct_noncoerced_verifier_accounts"].(float64)); tver != 8 {
		t.Fatalf("TVE distinct non-coerced verifier count = %d, want 8", tver)
	}
	if legacy := int(tve["alerts_with_3plus_legacy_verification_marks"].(float64)); legacy != 8 {
		t.Fatalf("TVE legacy verification-mark count = %d, want 8", legacy)
	}
	nsaeAreas := decode(t, byCode[NSAE].Data)
	cells, ok := nsaeAreas["area_cells"].([]any)
	if !ok || len(cells) != 1 {
		t.Fatalf("NSAE should have one coarse area cell, got %#v", nsaeAreas["area_cells"])
	}
	cell := cells[0].(map[string]any)
	if _, ok := cell["latitude"]; ok {
		t.Fatal("NSAE area cells must not expose precise coordinates")
	}
	if _, ok := cell["longitude"]; ok {
		t.Fatal("NSAE area cells must not expose precise coordinates")
	}
	iacn := decode(t, byCode[IACN].Data)
	if iacn["active_missions"].(float64) != 3 {
		t.Fatalf("IACN active mission count = %#v", iacn["active_missions"])
	}
	if byCode[IACN].SourceRecords != 10 {
		t.Fatalf("IACN source records = %d, want 10 (7 missions + 3 partners)", byCode[IACN].SourceRecords)
	}
	ncix := decode(t, byCode[NCIX].Data)
	if ncix["active_partners"].(float64) != 2 {
		t.Fatalf("NCIX active partner count = %#v", ncix["active_partners"])
	}
	if byCode[NCIX].SourceRecords != 9 {
		t.Fatalf("NCIX source records = %d, want 9", byCode[NCIX].SourceRecords)
	}
}

func TestLowSampleNeverProducesClusterOrSpatialDisclosure(t *testing.T) {
	now := time.Now().UTC()
	results := Build(Snapshot{Incidents: []Incident{{
		AlertType: "OTHER", CreatedAt: now.Add(-time.Hour), Latitude: 6.5, Longitude: 3.3, HasLocation: true,
	}}}, now)
	for _, result := range results {
		if result.Code == NIFE && result.Status != "INSUFFICIENT_DATA" {
			t.Fatalf("NIFE unexpectedly promoted a one-record group: %#v", result.Data)
		}
		if result.Code == NSAE {
			if cells := decode(t, result.Data)["area_cells"].([]any); len(cells) != 0 {
				t.Fatalf("NSAE unexpectedly exposed a one-record cell: %#v", cells)
			}
		}
		if result.Code == NEWRE && !result.RequiresHumanReview {
			t.Fatal("NEWRE must always require human review")
		}
	}
}

func TestGridCellIsCoarseAndStable(t *testing.T) {
	a := gridCell(6.51, 3.31)
	b := gridCell(6.59, 3.39)
	if a != b {
		t.Fatalf("nearby points should share the same coarse cell: %#v %#v", a, b)
	}
	if areaName(a) == "" {
		t.Fatal("coarse cell label must be present")
	}
}

func TestLocationlessAlertsCountInNationalMetricsButNotSpatialModules(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	incidents := make([]Incident, 5)
	for i := range incidents {
		incidents[i] = Incident{
			AlertType:         "THEFT",
			PriorityClass:     "HIGH",
			Status:            "PENDING",
			Severity:          .8,
			VerificationCount: 3,
			CreatedAt:         now.Add(-time.Duration(i+1) * time.Hour),
			HasLocation:       false,
		}
	}
	results := Build(Snapshot{Incidents: incidents}, now)
	byCode := map[string]Result{}
	for _, result := range results {
		byCode[result.Code] = result
	}
	nsae := decode(t, byCode[NSAE].Data)
	if int(nsae["records_last_24h"].(float64)) != 5 {
		t.Fatalf("NSAE should count all five locationless alerts: %#v", nsae)
	}
	if int(nsae["records_last_7d"].(float64)) != 5 {
		t.Fatalf("NSAE 7-day count should include locationless alerts: %#v", nsae)
	}
	if byCode[NIFE].Status != "INSUFFICIENT_DATA" {
		t.Fatalf("NIFE must not fabricate coordinates for locationless alerts: %#v", byCode[NIFE].Data)
	}
	if byCode[NEPR].Status != "INSUFFICIENT_DATA" {
		t.Fatalf("NEPR must omit alerts without a valid area cell: %#v", byCode[NEPR].Data)
	}
	if cells := nsae["area_cells"].([]any); len(cells) != 0 {
		t.Fatalf("NSAE area cells must omit alerts without a valid location: %#v", cells)
	}
}

func TestTVERequiresTwoDistinctNonCoercedVerifierAccounts(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	incidents := []Incident{
		{CreatedAt: now.Add(-time.Hour), VerificationCount: 9, NonCoercedVerifierCount: 1},
		{CreatedAt: now.Add(-2 * time.Hour), VerificationCount: 0, NonCoercedVerifierCount: 2},
		{CreatedAt: now.Add(-3 * time.Hour), VerificationCount: 3, NonCoercedVerifierCount: 3},
		{CreatedAt: now.Add(-4 * time.Hour), VerificationCount: 0, NonCoercedVerifierCount: 0},
	}
	results := Build(Snapshot{Incidents: incidents}, now)
	var tve Result
	for _, result := range results {
		if result.Code == TVE {
			tve = result
			break
		}
	}
	data := decode(t, tve.Data)
	if got := int(data["alerts_with_2plus_distinct_noncoerced_verifier_accounts"].(float64)); got != 2 {
		t.Fatalf("TVE qualifying alerts = %d, want 2", got)
	}
	if got := int(data["alerts_with_3plus_legacy_verification_marks"].(float64)); got != 2 {
		t.Fatalf("TVE legacy marker count = %d, want 2", got)
	}
}

func TestNIFEFusesPartnerReportsAndLinkedSensorEvidence(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	incidents := []Incident{
		{Source: "LOCAL_ALERT", AlertType: "GUNFIRE", CreatedAt: now.Add(-time.Hour), HasLocation: true, Latitude: 6.51, Longitude: 3.31, HasSeverity: true, Severity: 0.8, NonCoercedVerifierCount: 1, SensorEventCount: 2, SensorDeviceCount: 1},
		{Source: "LOCAL_ALERT", AlertType: "GUNFIRE", CreatedAt: now.Add(-2 * time.Hour), HasLocation: true, Latitude: 6.52, Longitude: 3.32, HasSeverity: true, Severity: 0.6, NonCoercedVerifierCount: 1},
		{Source: "PARTNER_EXCHANGE", AlertType: "GUNFIRE", CreatedAt: now.Add(-30 * time.Minute), HasLocation: true, Latitude: 6.53, Longitude: 3.33, Severity: 0, HasSeverity: false, NonCoercedVerifierCount: 99},
	}
	results := Build(Snapshot{Incidents: incidents}, now)
	byCode := map[string]Result{}
	for _, result := range results {
		byCode[result.Code] = result
	}

	nife := decode(t, byCode[NIFE].Data)
	clusters := nife["clusters"].([]any)
	if len(clusters) != 1 {
		t.Fatalf("NIFE should fuse three same-cell records, got %#v", nife["clusters"])
	}
	cluster := clusters[0].(map[string]any)
	for key, want := range map[string]int{
		"record_count":                3,
		"local_alert_records":         2,
		"partner_exchange_records":    1,
		"sensor_backed_alerts":        1,
		"linked_sensor_event_records": 2,
		"sensor_device_alert_links":   1,
		"reported_severity_records":   2,
	} {
		if got := int(cluster[key].(float64)); got != want {
			t.Fatalf("NIFE %s = %d, want %d", key, got, want)
		}
	}
	if got := cluster["mean_reported_severity"].(float64); got != 0.7 {
		t.Fatalf("partner's missing severity was fabricated: mean = %v, want 0.7", got)
	}

	nsae := decode(t, byCode[NSAE].Data)
	mix := nsae["source_mix_90d"].(map[string]any)
	if int(mix["LOCAL_ALERT"].(float64)) != 2 || int(mix["PARTNER_EXCHANGE"].(float64)) != 1 {
		t.Fatalf("NSAE source mix = %#v", mix)
	}
	if int(nsae["severity_records_7d"].(float64)) != 2 {
		t.Fatalf("NSAE counted a partner record with no severity: %#v", nsae)
	}

	tve := decode(t, byCode[TVE].Data)
	if int(tve["alerts_with_2plus_distinct_noncoerced_verifier_accounts"].(float64)) != 0 {
		t.Fatalf("TVE must not treat a partner report as locally corroborated: %#v", tve)
	}
}

func TestEveryCapabilityCarriesItsOfficialNameAndMaturity(t *testing.T) {
	names := map[string]string{
		NIFE:  "National Intelligence Fusion Engine",
		NEPR:  "National Emergency Pattern Recognition",
		NSAE:  "National Security Analytics Engine",
		IACN:  "Inter-Agency Coordination Network",
		NEWRE: "National Early Warning and Risk Evaluation",
		TVE:   "Threat Verification Engine",
		NCIX:  "National Critical Infrastructure Exchange",
		SDGA:  "Secure Data Governance and Assurance",
	}
	for _, r := range Build(Snapshot{}, time.Now().UTC()) {
		if r.Name != names[r.Code] {
			t.Errorf("%s name = %q, want %q", r.Code, r.Name, names[r.Code])
		}
		if r.Purpose == "" {
			t.Errorf("%s has no purpose", r.Code)
		}
		switch r.Maturity {
		case Implemented:
			if len(r.Remaining) != 0 {
				t.Errorf("%s is implemented but lists remaining work %v", r.Code, r.Remaining)
			}
		case Partial, Proposed:
			if len(r.Remaining) == 0 {
				t.Errorf("%s is %s but says nothing about what remains", r.Code, r.Maturity)
			}
		default:
			t.Errorf("%s has unknown maturity %q", r.Code, r.Maturity)
		}
		if r.Remaining == nil {
			t.Errorf("%s remaining must encode as [] not null", r.Code)
		}
	}
	if len(Order) != len(Catalogue) {
		t.Fatalf("Order lists %d capabilities, Catalogue %d", len(Order), len(Catalogue))
	}
}

func TestNCIXSaysInfrastructureIsNotConnected(t *testing.T) {
	for _, r := range Build(Snapshot{}, time.Now().UTC()) {
		if r.Code != NCIX {
			continue
		}
		d := decode(t, r.Data)
		if d["infrastructure_monitoring"] != "NOT_CONNECTED" || d["infrastructure_systems_connected"].(float64) != 0 {
			t.Fatalf("NCIX must state that no infrastructure system is connected: %#v", d)
		}
	}
}

func TestSDGAReportsGovernanceAndEvidenceIntegrity(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	byCode := func(s Snapshot) Result {
		for _, r := range Build(s, now) {
			if r.Code == SDGA {
				return r
			}
		}
		t.Fatal("SDGA missing")
		return Result{}
	}
	if r := byCode(Snapshot{}); r.Status != "INSUFFICIENT_DATA" {
		t.Fatalf("SDGA with no register check and no evidence must say so, got %s", r.Status)
	}
	r := byCode(Snapshot{
		Governance: GovernanceStatus{Checked: true, RegisterID: "reg-1", RegisterStatus: "APPROVED", ReviewDueAt: "2026-12-01", ApprovedSources: 4, CheckedAt: now},
		Evidence:   EvidenceStats{SignedRecords: 30, LegacyRecords: 10, ActiveKeys: 1, RevokedKeys: 1, LegacyAnchor: true},
	})
	if r.Status != "READY" || r.SourceRecords != 40 {
		t.Fatalf("SDGA status %s, records %d", r.Status, r.SourceRecords)
	}
	d := decode(t, r.Data)
	reg := d["governance_register"].(map[string]any)
	if reg["status"] != "VERIFIED_AT_STARTUP" || reg["approved_sources"].(float64) != 4 {
		t.Fatalf("register = %#v", reg)
	}
	if reg["review_overdue"] != true {
		t.Fatalf("a review due on 1 December is overdue on 7 December: %#v", reg)
	}
	ev := d["evidence_integrity"].(map[string]any)
	if ev["signed_share"].(float64) != 0.75 || ev["revoked_signing_keys"].(float64) != 1 {
		t.Fatalf("evidence = %#v", ev)
	}
	if d["access_compliance"] != "NOT_BUILT" {
		t.Fatalf("access compliance must be reported as not built: %#v", d["access_compliance"])
	}
}
