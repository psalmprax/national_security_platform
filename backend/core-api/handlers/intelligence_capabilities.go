package handlers

import (
	"database/sql"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"national_security_platform/backend/core-api/internal/governance"
	"national_security_platform/backend/core-api/internal/intelligence/capabilities"
	"national_security_platform/backend/core-api/internal/middleware"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RegisterIntelligenceCapabilityRoutes exposes aggregate-only intelligence
// views. The route is intentionally permission-gated and read-only.
func RegisterIntelligenceCapabilityRoutes(r chi.Router, pool *pgxpool.Pool) {
	r.With(middleware.RequirePermission("intelligence.read")).Get("/api/v1/intelligence/capabilities", handleIntelligenceCapabilities(pool))
}

func handleIntelligenceCapabilities(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		clearanceRank, ok := intelligenceClearanceRank(r)
		if !ok {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "A recognised security clearance is required"})
			return
		}
		now := time.Now().UTC()
		rows, err := pool.Query(ctx, `
			WITH sensor_rollup AS (
				SELECT alert_id, COUNT(*)::INT AS event_count,
				       COUNT(DISTINCT sensor_id)::INT AS sensor_count
				FROM sensor_events
				WHERE alert_id IS NOT NULL
				GROUP BY alert_id
			),
			source_records AS (
				SELECT
					COALESCE(a.alert_type, 'UNSPECIFIED') AS alert_type,
					COALESCE(a.priority_class, '') AS priority_class,
					COALESCE(a.status, '') AS status,
					COALESCE(a.severity_score, 0)::FLOAT8 AS severity,
					a.severity_score IS NOT NULL AS has_severity,
					COALESCE(a.verification_count, 0)::INT AS verification_count,
					COALESCE((
						SELECT COUNT(DISTINCT c.verifier_id)::INT
						FROM corroborations c
						WHERE c.alert_id = a.id AND c.is_coerced_report = false AND c.verifier_id IS NOT NULL
					), 0)::INT AS non_coerced_verifier_count,
					a.created_at::TIMESTAMPTZ AS created_at,
					ST_Y(a.location::geometry)::FLOAT8 AS latitude,
					ST_X(a.location::geometry)::FLOAT8 AS longitude,
					'LOCAL_ALERT'::STRING AS source,
					COALESCE(sr.event_count, 0)::INT AS sensor_event_count,
					COALESCE(sr.sensor_count, 0)::INT AS sensor_device_count
				FROM alerts a
				LEFT JOIN sensor_rollup sr ON sr.alert_id = a.id
				WHERE a.created_at >= now() - INTERVAL '90 days'
				  AND CASE UPPER(COALESCE(a.classification_level, 'UNCLASSIFIED'))
				    WHEN 'UNCLASSIFIED' THEN 1 WHEN 'RESTRICTED' THEN 2
				    WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4
				    WHEN 'TOP_SECRET' THEN 5 ELSE 999 END <= $1

				UNION ALL

				SELECT
					COALESCE(er.alert_type, 'UNSPECIFIED') AS alert_type,
					COALESCE(er.priority, 'UNSPECIFIED') AS priority_class,
					COALESCE(er.status, 'NEW') AS status,
					0::FLOAT8 AS severity,
					false AS has_severity,
					0::INT AS verification_count,
					0::INT AS non_coerced_verifier_count,
					er.occurred_at AS created_at,
					ST_Y(er.location::geometry)::FLOAT8 AS latitude,
					ST_X(er.location::geometry)::FLOAT8 AS longitude,
					'PARTNER_EXCHANGE'::STRING AS source,
					0::INT AS sensor_event_count,
					0::INT AS sensor_device_count
				FROM exchange_received er
				WHERE er.received_at >= now() - INTERVAL '90 days'
				  AND er.occurred_at >= now() - INTERVAL '90 days'
				  AND CASE UPPER(COALESCE(er.classification, 'UNCLASSIFIED'))
				    WHEN 'UNCLASSIFIED' THEN 1 WHEN 'RESTRICTED' THEN 2
				    WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4
				    WHEN 'TOP_SECRET' THEN 5 ELSE 999 END <= $1
			)
			SELECT alert_type, priority_class, status, severity, has_severity,
			       verification_count, non_coerced_verifier_count, created_at,
			       latitude, longitude, source, sensor_event_count, sensor_device_count
			FROM source_records
			ORDER BY created_at DESC, alert_type
			LIMIT 10000`, clearanceRank)
		if err != nil {
			log.Printf("intelligence capability source query failed: %v", err)
			intelligenceSourceUnavailable(w, "local_partner_sensor_records")
			return
		}
		incidents := make([]capabilities.Incident, 0, 10000)
		for rows.Next() {
			var incident capabilities.Incident
			var latitude, longitude sql.NullFloat64
			if err := rows.Scan(
				&incident.AlertType, &incident.PriorityClass, &incident.Status,
				&incident.Severity, &incident.HasSeverity,
				&incident.VerificationCount, &incident.NonCoercedVerifierCount, &incident.CreatedAt,
				&latitude, &longitude, &incident.Source, &incident.SensorEventCount, &incident.SensorDeviceCount,
			); err != nil {
				rows.Close()
				log.Printf("intelligence capability source scan failed: %v", err)
				intelligenceSourceUnavailable(w, "local_partner_sensor_decode")
				return
			}
			incident.HasLocation = latitude.Valid && longitude.Valid
			if incident.HasLocation {
				incident.Latitude = latitude.Float64
				incident.Longitude = longitude.Float64
			}
			incidents = append(incidents, incident)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			log.Printf("intelligence capability source stream failed: %v", err)
			intelligenceSourceUnavailable(w, "local_partner_sensor_stream")
			return
		}
		rows.Close()

		missionRows, err := pool.Query(ctx, `
			SELECT m.status, COUNT(*)
			FROM missions m
			JOIN alerts a ON a.id = m.alert_id
			WHERE CASE UPPER(COALESCE(a.classification_level, 'UNCLASSIFIED'))
			  WHEN 'UNCLASSIFIED' THEN 1 WHEN 'RESTRICTED' THEN 2
			  WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4
			  WHEN 'TOP_SECRET' THEN 5 ELSE 999 END <= $1
			GROUP BY m.status`, clearanceRank)
		if err != nil {
			intelligenceSourceUnavailable(w, "mission_status")
			return
		}
		missionByState := make(map[string]int)
		for missionRows.Next() {
			var state string
			var count int
			if err := missionRows.Scan(&state, &count); err != nil {
				missionRows.Close()
				intelligenceSourceUnavailable(w, "mission_status_decode")
				return
			}
			missionByState[state] = count
		}
		if err := missionRows.Err(); err != nil {
			missionRows.Close()
			intelligenceSourceUnavailable(w, "mission_status_stream")
			return
		}
		missionRows.Close()

		var exchange capabilities.ExchangeStats
		if err := pool.QueryRow(ctx, `
			SELECT COUNT(*), COALESCE(SUM(CASE WHEN active THEN 1 ELSE 0 END),0)
			FROM exchange_peers`).Scan(&exchange.PeerCount, &exchange.ActivePeers); err != nil {
			intelligenceSourceUnavailable(w, "exchange_peer_registry")
			return
		}
		if err := pool.QueryRow(ctx, `
			SELECT COALESCE(SUM(CASE WHEN o.status = 'PENDING' THEN 1 ELSE 0 END),0),
			       COALESCE(SUM(CASE WHEN o.status = 'FAILED' THEN 1 ELSE 0 END),0)
			FROM exchange_outbox o
			LEFT JOIN alerts a ON a.id = o.alert_id
			WHERE a.id IS NOT NULL AND CASE UPPER(COALESCE(a.classification_level, 'UNCLASSIFIED'))
			  WHEN 'UNCLASSIFIED' THEN 1 WHEN 'RESTRICTED' THEN 2
			  WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4
			  WHEN 'TOP_SECRET' THEN 5 ELSE 999 END <= $1`, clearanceRank).Scan(&exchange.PendingOutbox, &exchange.FailedOutbox); err != nil {
			intelligenceSourceUnavailable(w, "exchange_outbox")
			return
		}
		if err := pool.QueryRow(ctx, `
			SELECT COUNT(*) FROM exchange_received
			WHERE received_at >= now() - INTERVAL '24 hours'
			  AND CASE UPPER(COALESCE(classification, 'UNCLASSIFIED'))
			    WHEN 'UNCLASSIFIED' THEN 1 WHEN 'RESTRICTED' THEN 2
			    WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4
			    WHEN 'TOP_SECRET' THEN 5 ELSE 999 END <= $1`, clearanceRank).Scan(&exchange.ReceivedLast24H); err != nil {
			intelligenceSourceUnavailable(w, "exchange_received_metrics")
			return
		}

		// Evidence integrity for SDGA: counts only, never record contents.
		var evidenceStats capabilities.EvidenceStats
		if err := pool.QueryRow(ctx, `
			SELECT COALESCE(SUM(CASE WHEN integrity_version >= 1 THEN 1 ELSE 0 END),0),
			       COALESCE(SUM(CASE WHEN integrity_version < 1 THEN 1 ELSE 0 END),0)
			FROM evidence_ledger`).Scan(&evidenceStats.SignedRecords, &evidenceStats.LegacyRecords); err != nil {
			intelligenceSourceUnavailable(w, "evidence_ledger")
			return
		}
		if err := pool.QueryRow(ctx, `
			SELECT COALESCE(SUM(CASE WHEN status = 'ACTIVE' THEN 1 ELSE 0 END),0),
			       COALESCE(SUM(CASE WHEN status = 'RETIRED' THEN 1 ELSE 0 END),0),
			       COALESCE(SUM(CASE WHEN status = 'REVOKED' THEN 1 ELSE 0 END),0)
			FROM evidence_signing_keys`).Scan(&evidenceStats.ActiveKeys, &evidenceStats.RetiredKeys, &evidenceStats.RevokedKeys); err != nil {
			intelligenceSourceUnavailable(w, "evidence_signing_keys")
			return
		}
		if err := pool.QueryRow(ctx, `
			SELECT COALESCE(bool_or(legacy_anchor), false) FROM evidence_chain_state WHERE chain_id = 'GLOBAL'`).Scan(&evidenceStats.LegacyAnchor); err != nil {
			intelligenceSourceUnavailable(w, "evidence_chain_state")
			return
		}
		var governanceStatus capabilities.GovernanceStatus
		if summary, ok := governance.StartupCheck(); ok {
			governanceStatus = capabilities.GovernanceStatus{
				Checked: true, RegisterID: summary.RegisterID, RegisterStatus: summary.Status,
				ReviewDueAt: summary.ReviewDueAt, ApprovedSources: summary.ApprovedSources, CheckedAt: summary.CheckedAt,
			}
		}

		results := capabilities.Build(capabilities.Snapshot{
			Incidents: incidents, MissionByState: missionByState,
			Exchange: exchange, Governance: governanceStatus, Evidence: evidenceStats, GeneratedAt: now,
		}, now)
		clearance, _ := r.Context().Value(middleware.UserClearanceKey).(string)
		respondJSON(w, http.StatusOK, map[string]any{
			"generated_at":               now,
			"window":                     "90d",
			"classification_ceiling":     strings.ToUpper(strings.TrimSpace(clearance)),
			"data_scope":                 "TENANT_DATABASE_RECORDS_AT_OR_BELOW_CALLER_CLEARANCE",
			"records_loaded":             len(incidents),
			"record_limit":               10000,
			"capabilities":               results,
			"operational_mode":           "AGGREGATE_DECISION_SUPPORT",
			"automatic_dispatch":         false,
			"automatic_public_broadcast": false,
			// No capability has been tested against independently labelled
			// data yet; see docs/intelligence_capabilities.md.
			"validation_status": "NOT_INDEPENDENTLY_VALIDATED",
		})
	}
}

// intelligenceClearanceRank returns a fail-closed classification ceiling for
// the authenticated request. Unknown values never inherit a permissive rank.
func intelligenceClearanceRank(r *http.Request) (int, bool) {
	clearance, ok := r.Context().Value(middleware.UserClearanceKey).(string)
	if !ok {
		return 0, false
	}
	rank := middleware.ClearanceRank(strings.ToUpper(strings.TrimSpace(clearance)))
	return rank, rank > 0
}

// intelligenceSourceUnavailable identifies the unavailable dependency without
// exposing database errors, query text, row contents or credentials.
func intelligenceSourceUnavailable(w http.ResponseWriter, source string) {
	respondJSON(w, http.StatusServiceUnavailable, map[string]string{
		"error":  "Intelligence source unavailable",
		"source": source,
	})
}
