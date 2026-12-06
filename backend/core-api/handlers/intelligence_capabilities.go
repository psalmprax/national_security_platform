package handlers

import (
	"database/sql"
	"net/http"

	"github.com/go-chi/chi/v5"
	"time"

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
		now := time.Now().UTC()
		rows, err := pool.Query(ctx, `
			SELECT
				COALESCE(a.alert_type, 'UNSPECIFIED'),
				COALESCE(a.priority_class, ''),
				COALESCE(a.status, ''),
				COALESCE(a.severity_score, 0)::FLOAT8,
				COALESCE(a.verification_count, 0),
				COALESCE(c.non_coerced_verifier_count, 0),
				a.created_at,
				ST_Y(a.location::geometry)::FLOAT8,
				ST_X(a.location::geometry)::FLOAT8
			FROM alerts a
			LEFT JOIN (
				SELECT alert_id,
				       COUNT(DISTINCT CASE WHEN is_coerced_report = false THEN verifier_id END)::INT AS non_coerced_verifier_count
				FROM corroborations
				GROUP BY alert_id
			) c ON c.alert_id = a.id
			WHERE a.created_at >= now() - INTERVAL '90 days'
			ORDER BY a.created_at DESC, a.id DESC
			LIMIT 10000`)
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

		missionRows, err := pool.Query(ctx, `SELECT status, COUNT(*) FROM missions GROUP BY status`)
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
			FROM exchange_outbox`).Scan(&exchange.PendingOutbox, &exchange.FailedOutbox); err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Partner exchange queue unavailable"})
			return
		}
		if err := pool.QueryRow(ctx, `
			SELECT COUNT(*) FROM exchange_received WHERE received_at >= now() - INTERVAL '24 hours'`).Scan(&exchange.ReceivedLast24H); err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Partner exchange receipt metrics unavailable"})
			return
		}

		results := capabilities.Build(capabilities.Snapshot{
			Incidents: incidents, MissionByState: missionByState,
			Exchange: exchange, GeneratedAt: now,
		}, now)
		respondJSON(w, http.StatusOK, map[string]any{
			"generated_at": now,
			"window": "90d",
			"records_loaded": len(incidents),
			"record_limit": 10000,
			"capabilities": results,
			"operational_mode": "AGGREGATE_DECISION_SUPPORT",
			"automatic_dispatch": false,
			"automatic_public_broadcast": false,
		})
	}
}
