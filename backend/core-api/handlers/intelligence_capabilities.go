package handlers

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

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
			SELECT
				COALESCE(a.alert_type, 'UNSPECIFIED'),
				COALESCE(a.priority_class, ''),
				COALESCE(a.status, ''),
				COALESCE(a.severity_score, 0)::FLOAT8,
				COALESCE(a.verification_count, 0),
				COALESCE((
					SELECT COUNT(DISTINCT c.verifier_id)::INT
					FROM corroborations c
					WHERE c.alert_id = a.id AND c.is_coerced_report = false AND c.verifier_id IS NOT NULL
				), 0),
				a.created_at,
				ST_Y(a.location::geometry)::FLOAT8,
				ST_X(a.location::geometry)::FLOAT8
			FROM alerts a
			WHERE a.created_at >= now() - INTERVAL '90 days'
			  AND CASE UPPER(COALESCE(a.classification_level, 'UNCLASSIFIED'))
			    WHEN 'UNCLASSIFIED' THEN 1 WHEN 'RESTRICTED' THEN 2
			    WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4
			    WHEN 'TOP_SECRET' THEN 5 ELSE 999 END <= $1
			ORDER BY a.created_at DESC, a.id DESC
			LIMIT 10000`, clearanceRank)
		if err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Intelligence source query unavailable"})
			return
		}
		incidents := make([]capabilities.Incident, 0, 10000)
		for rows.Next() {
			var incident capabilities.Incident
			var latitude, longitude sql.NullFloat64
			if err := rows.Scan(
				&incident.AlertType, &incident.PriorityClass, &incident.Status,
				&incident.Severity, &incident.VerificationCount, &incident.NonCoercedVerifierCount, &incident.CreatedAt,
				&latitude, &longitude,
			); err != nil {
				rows.Close()
				respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Intelligence source data could not be decoded"})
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
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Intelligence source stream failed"})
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
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Mission coordination data unavailable"})
			return
		}
		missionByState := make(map[string]int)
		for missionRows.Next() {
			var state string
			var count int
			if err := missionRows.Scan(&state, &count); err != nil {
				missionRows.Close()
				respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Mission coordination data could not be decoded"})
				return
			}
			missionByState[state] = count
		}
		if err := missionRows.Err(); err != nil {
			missionRows.Close()
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Mission coordination data stream failed"})
			return
		}
		missionRows.Close()

		var exchange capabilities.ExchangeStats
		if err := pool.QueryRow(ctx, `
			SELECT COUNT(*), COALESCE(SUM(CASE WHEN active THEN 1 ELSE 0 END),0)
			FROM exchange_peers`).Scan(&exchange.PeerCount, &exchange.ActivePeers); err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Trusted partner registry unavailable"})
			return
		}
		if err := pool.QueryRow(ctx, `
			SELECT COALESCE(SUM(CASE WHEN status = 'PENDING' THEN 1 ELSE 0 END),0),
			       COALESCE(SUM(CASE WHEN status = 'FAILED' THEN 1 ELSE 0 END),0)
			FROM exchange_outbox o
			LEFT JOIN alerts a ON a.id = o.alert_id
			WHERE a.id IS NOT NULL AND CASE UPPER(COALESCE(a.classification_level, 'UNCLASSIFIED'))
			  WHEN 'UNCLASSIFIED' THEN 1 WHEN 'RESTRICTED' THEN 2
			  WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4
			  WHEN 'TOP_SECRET' THEN 5 ELSE 999 END <= $1`, clearanceRank).Scan(&exchange.PendingOutbox, &exchange.FailedOutbox); err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Partner exchange queue unavailable"})
			return
		}
		if err := pool.QueryRow(ctx, `
			SELECT COUNT(*) FROM exchange_received
			WHERE received_at >= now() - INTERVAL '24 hours'
			  AND CASE UPPER(COALESCE(classification, 'UNCLASSIFIED'))
			    WHEN 'UNCLASSIFIED' THEN 1 WHEN 'RESTRICTED' THEN 2
			    WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4
			    WHEN 'TOP_SECRET' THEN 5 ELSE 999 END <= $1`, clearanceRank).Scan(&exchange.ReceivedLast24H); err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Partner exchange receipt metrics unavailable"})
			return
		}

		results := capabilities.Build(capabilities.Snapshot{
			Incidents: incidents, MissionByState: missionByState,
			Exchange: exchange, GeneratedAt: now,
		}, now)
		clearance, _ := r.Context().Value(middleware.UserClearanceKey).(string)
		respondJSON(w, http.StatusOK, map[string]any{
			"generated_at": now,
			"window": "90d",
			"classification_ceiling": strings.ToUpper(strings.TrimSpace(clearance)),
			"data_scope": "TENANT_DATABASE_RECORDS_AT_OR_BELOW_CALLER_CLEARANCE",
			"records_loaded": len(incidents),
			"record_limit": 10000,
			"capabilities": results,
			"operational_mode": "AGGREGATE_DECISION_SUPPORT",
			"automatic_dispatch": false,
			"automatic_public_broadcast": false,
		})
	}
}

// intelligenceClearanceRank returns a fail-closed classification ceiling for
// the authenticated request. Unknown values never inherit a permissive rank.
func intelligenceClearanceRank(r *http.Request) (int, bool) {
	clearance, ok := r.Context().Value(middleware.UserClearanceKey).(string)
	if !ok { return 0, false }
	rank := middleware.ClearanceRank(strings.ToUpper(strings.TrimSpace(clearance)))
	return rank, rank > 0
}
