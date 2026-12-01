package handlers

import (
	"net/http"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/middleware"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SearchResult represents a single search hit
type SearchResult struct {
	ID            string   `json:"id"`
	AlertType     string   `json:"alert_type"`
	ContentText   *string  `json:"content_text,omitempty"`
	Status        string   `json:"status"`
	PriorityClass string   `json:"priority_class"`
	SeverityScore *float64 `json:"severity_score,omitempty"`
	StateName     *string  `json:"state_name,omitempty"`
	LGAName       *string  `json:"lga_name,omitempty"`
	CreatedAt     string   `json:"created_at"`
	Rank          float64  `json:"rank"`
}

// RegisterSearchRoutes registers the semantic search API routes
func RegisterSearchRoutes(r chi.Router, pool *pgxpool.Pool) {
	r.Get("/api/v1/search/alerts", handleSearchAlerts(pool))
}

func handleSearchAlerts(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query().Get("q")
		if query == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "Query parameter 'q' is required"})
			return
		}

		// Report text is encrypted at rest and cannot be searched, so matches come
		// from incident type, place (resolved through LGA boundaries) and ID.
		sqlQuery := `
			SELECT
				a.id::text,
				a.alert_type,
				a.content_text,
				COALESCE(a.classification_level, 'UNCLASSIFIED'),
				a.status,
				a.priority_class,
				a.severity_score,
				s.name,
				l.name,
				a.created_at::text,
				CASE WHEN a.alert_type ILIKE $1 THEN 1.0 ELSE 0.5 END AS rank
			FROM alerts a
			LEFT JOIN LATERAL (
				SELECT name, state_id FROM lgas
				WHERE country = $2 AND NOT retired AND ST_Contains(area_geom, a.location::geometry)
				LIMIT 1
			) l ON true
			LEFT JOIN states s ON s.id = l.state_id
			WHERE a.alert_type ILIKE '%' || $1 || '%'
				OR replace(a.alert_type, '_', ' ') ILIKE '%' || $1 || '%'
				OR l.name ILIKE '%' || $1 || '%'
				OR s.name ILIKE '%' || $1 || '%'
				OR a.id::text ILIKE $1 || '%'
			ORDER BY rank DESC, a.created_at DESC
			LIMIT 50
		`

		rows, err := pool.Query(r.Context(), sqlQuery, query, db.AreaCountry)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "Search query failed"})
			return
		}
		defer rows.Close()

		// Content is released per the caller's clearance.
		clearance, _ := r.Context().Value(middleware.UserClearanceKey).(string)
		results := []SearchResult{}
		for rows.Next() {
			var s SearchResult
			var classification string
			if err := rows.Scan(&s.ID, &s.AlertType, &s.ContentText, &classification, &s.Status, &s.PriorityClass, &s.SeverityScore, &s.StateName, &s.LGAName, &s.CreatedAt, &s.Rank); err != nil {
				continue
			}
			s.ContentText, _ = db.ReleaseContent(s.ContentText, classification, clearance)
			results = append(results, s)
		}

		respondJSON(w, http.StatusOK, map[string]interface{}{
			"query":   query,
			"results": results,
			"count":   len(results),
		})
	}
}
