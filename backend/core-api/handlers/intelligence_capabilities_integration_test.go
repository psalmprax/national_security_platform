package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"national_security_platform/backend/core-api/internal/middleware"
)

func capabilityIntegrationBody(t *testing.T, pool *pgxpool.Pool, clearance string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/intelligence/capabilities", nil)
	r = r.WithContext(context.WithValue(r.Context(), middleware.UserClearanceKey, clearance))
	w := httptest.NewRecorder()
	handleIntelligenceCapabilities(pool).ServeHTTP(w, r)
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode capability response: %v; body=%s", err, w.Body.String())
	}
	return w.Code, body
}

func capabilityMetric(t *testing.T, body map[string]any, code, name string) int {
	t.Helper()
	items, ok := body["capabilities"].([]any)
	if !ok {
		t.Fatalf("capabilities array missing: %#v", body["capabilities"])
	}
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok || entry["code"] != code {
			continue
		}
		data, ok := entry["data"].(map[string]any)
		if !ok {
			t.Fatalf("%s data missing: %#v", code, entry["data"])
		}
		value, ok := data[name].(float64)
		if !ok {
			t.Fatalf("%s.%s missing or not numeric: %#v", code, name, data[name])
		}
		return int(value)
	}
	t.Fatalf("capability %s missing from response", code)
	return 0
}

// This integration test uses the real CockroachDB schema created by the API
// startup in go-ci.yml. It proves classification filtering and TVE's
// non-coercion-flagged distinct-verifier count at the SQL/API boundary.
func TestIntelligenceCapabilitiesCockroachClearanceAndTVE(t *testing.T) {
	databaseURL := os.Getenv("NSP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("NSP_TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to integration database: %v", err)
	}
	defer pool.Close()

	baseRestrictedCode, baseRestricted := capabilityIntegrationBody(t, pool, "RESTRICTED")
	baseTopCode, baseTop := capabilityIntegrationBody(t, pool, "TOP_SECRET")
	if baseRestrictedCode != http.StatusOK || baseTopCode != http.StatusOK {
		t.Fatalf("baseline capability calls returned %d and %d; restricted=%#v top_secret=%#v", baseRestrictedCode, baseTopCode, baseRestricted, baseTop)
	}

	alertRestricted, alertSecond := uuid.New(), uuid.New()
	verifierOne, verifierTwo := uuid.New(), uuid.New()
	peerID := uuid.New()
	sensorID := "ci-sensor-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	remoteID := uuid.New()
	peerCode := "ci-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	phoneSuffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	phones := []string{"+999" + phoneSuffix + "1", "+999" + phoneSuffix + "2"}
	cleanup := func() {
		_, _ = pool.Exec(ctx, "DELETE FROM corroborations WHERE alert_id IN ($1, $2)", alertRestricted, alertSecond)
		_, _ = pool.Exec(ctx, "DELETE FROM sensor_events WHERE sensor_id = $1", sensorID)
		_, _ = pool.Exec(ctx, "DELETE FROM exchange_received WHERE peer_id = $1 AND remote_id = $2", peerID, remoteID)
		_, _ = pool.Exec(ctx, "DELETE FROM exchange_peers WHERE id = $1", peerID)
		_, _ = pool.Exec(ctx, "DELETE FROM alerts WHERE id IN ($1, $2)", alertRestricted, alertSecond)
		_, _ = pool.Exec(ctx, "DELETE FROM sensors WHERE id = $1", sensorID)
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id IN ($1, $2)", verifierOne, verifierTwo)
	}
	defer cleanup()

	for i, id := range []uuid.UUID{verifierOne, verifierTwo} {
		_, err := pool.Exec(ctx, "INSERT INTO users (id, phone_number, full_name, role, clearance_level, status) VALUES ($1, $2, 'Capability CI verifier', 'CITIZEN', 'UNCLASSIFIED', 'ACTIVE')", id, phones[i])
		if err != nil {
			t.Fatalf("insert test verifier: %v", err)
		}
	}
	_, err = pool.Exec(ctx, "INSERT INTO alerts (id, alert_type, priority_class, status, classification_level, location) VALUES ($1, 'CI_MULTI_SOURCE', 'ROUTINE', 'PENDING', 'RESTRICTED', ST_SetSRID(ST_MakePoint(3.31, 6.51), 4326)), ($2, 'CI_MULTI_SOURCE', 'ROUTINE', 'PENDING', 'SECRET', ST_SetSRID(ST_MakePoint(3.32, 6.52), 4326))", alertRestricted, alertSecond)
	if err != nil {
		t.Fatalf("insert test alerts: %v", err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO corroborations (alert_id, verifier_id, confidence_score, is_coerced_report) VALUES ($1, $3, 0.8, false), ($1, $4, 0.9, true), ($2, $3, 0.8, false), ($2, $4, 0.9, false)", alertRestricted, alertSecond, verifierOne, verifierTwo)
	if err != nil {
		t.Fatalf("insert test corroborations: %v", err)
	}

	// Attach a stored sensor detection to one local alert. This evidence is
	// enriched onto its parent alert rather than counted as a new incident.
	if _, err := pool.Exec(ctx, "INSERT INTO sensors (id, tenant, device_class, name, secret_enc) VALUES ($1, 'ng', 'acoustic', 'CI multisource sensor', 'ciphertext')", sensorID); err != nil {
		t.Fatalf("insert multisource sensor: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO sensor_events (sensor_id, event_id, tenant, kind, observed_at, latitude, longitude, alert_id) VALUES ($1, 'ci-event-1', 'ng', 'acoustic.gunshot', now() - INTERVAL '1 minute', 6.51, 3.31, $2)", sensorID, alertRestricted); err != nil {
		t.Fatalf("insert linked sensor event: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO exchange_peers (id, code, country, name, url, public_key) VALUES ($1, $2, 'GH', 'CI partner', 'https://partner.invalid', 'ci-public-key')", peerID, peerCode); err != nil {
		t.Fatalf("insert trusted partner: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO exchange_received (peer_id, remote_id, ref, alert_type, priority, classification, occurred_at, location) VALUES ($1, $2, 'ci-remote-ref', 'CI_MULTI_SOURCE', 'ROUTINE', 'SECRET', now() - INTERVAL '1 minute', ST_SetSRID(ST_MakePoint(3.33, 6.53), 4326))", peerID, remoteID); err != nil {
		t.Fatalf("insert trusted partner record: %v", err)
	}

	restrictedCode, restricted := capabilityIntegrationBody(t, pool, "RESTRICTED")
	topCode, top := capabilityIntegrationBody(t, pool, "TOP_SECRET")
	if restrictedCode != http.StatusOK || topCode != http.StatusOK {
		t.Fatalf("capability calls returned %d and %d", restrictedCode, topCode)
	}
	if got := int(restricted["records_loaded"].(float64)) - int(baseRestricted["records_loaded"].(float64)); got != 1 {
		t.Fatalf("restricted caller saw %d extra local records, want 1", got)
	}
	if got := int(top["records_loaded"].(float64)) - int(baseTop["records_loaded"].(float64)); got != 3 {
		t.Fatalf("top-secret caller saw %d extra records (2 local + 1 partner), want 3", got)
	}
	metric := "alerts_with_2plus_distinct_noncoerced_verifier_accounts"
	if got := capabilityMetric(t, restricted, "TVE", metric) - capabilityMetric(t, baseRestricted, "TVE", metric); got != 0 {
		t.Fatalf("restricted caller's TVE metric increased by %d; coercion-marked verifier must not count", got)
	}
	if got := capabilityMetric(t, top, "TVE", metric) - capabilityMetric(t, baseTop, "TVE", metric); got != 1 {
		t.Fatalf("top-secret caller's TVE metric increased by %d, want 1 local alert (not partner report)", got)
	}
	for _, raw := range top["capabilities"].([]any) {
		entry := raw.(map[string]any)
		if entry["code"] != "NIFE" {
			continue
		}
		data := entry["data"].(map[string]any)
		clusters := data["clusters"].([]any)
		var found bool
		for _, rawCluster := range clusters {
			cluster := rawCluster.(map[string]any)
			if cluster["incident_type"] == "CI_MULTI_SOURCE" {
				found = true
				for key, want := range map[string]int{
					"record_count":                3,
					"local_alert_records":         2,
					"partner_exchange_records":    1,
					"linked_sensor_event_records": 1,
				} {
					if got := int(cluster[key].(float64)); got != want {
						t.Fatalf("NIFE %s = %d, want %d", key, got, want)
					}
				}
			}
		}
		if !found {
			t.Fatalf("NIFE did not produce expected 3-record cluster: %#v", data)
		}
	}

	unknownCode, _ := capabilityIntegrationBody(t, pool, "SPECIAL_ACCESS")
	if unknownCode != http.StatusForbidden {
		t.Fatalf("unknown clearance returned HTTP %d, want 403", unknownCode)
	}

	// SDGA reads the signed evidence ledger and its key registry on the real
	// schema; NCIX states that no infrastructure system is connected.
	if top["validation_status"] != "NOT_INDEPENDENTLY_VALIDATED" {
		t.Fatalf("validation_status = %#v", top["validation_status"])
	}
	for _, item := range top["capabilities"].([]any) {
		entry := item.(map[string]any)
		if entry["name"] == "" || entry["purpose"] == "" || entry["maturity"] == "" {
			t.Fatalf("%v lacks name, purpose or maturity: %#v", entry["code"], entry)
		}
		data, _ := entry["data"].(map[string]any)
		switch entry["code"] {
		case "SDGA":
			integrity, ok := data["evidence_integrity"].(map[string]any)
			if !ok {
				t.Fatalf("SDGA evidence_integrity missing: %#v", data)
			}
			for _, key := range []string{"signed_records", "legacy_unsigned_records", "active_signing_keys", "revoked_signing_keys"} {
				if _, ok := integrity[key].(float64); !ok {
					t.Fatalf("SDGA evidence_integrity.%s missing: %#v", key, integrity)
				}
			}
		case "NCIX":
			if data["infrastructure_monitoring"] != "NOT_CONNECTED" {
				t.Fatalf("NCIX infrastructure_monitoring = %#v", data["infrastructure_monitoring"])
			}
		}
	}
}
