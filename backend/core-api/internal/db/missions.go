package db

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"national_security_platform/backend/core-api/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrNotFound is returned when a record does not exist.
var ErrNotFound = errors.New("not found")

const missionColumns = `m.id, m.alert_id, m.asset_id, m.commander_id, m.status, m.priority, m.eta_minutes,
	m.dispatch_time, m.arrival_time, m.completion_time, m.created_at, m.updated_at`

func scanMissions(rows pgx.Rows) ([]models.Mission, error) {
	defer rows.Close()
	missions := []models.Mission{}
	for rows.Next() {
		var m models.Mission
		if err := rows.Scan(
			&m.ID, &m.AlertID, &m.AssetID, &m.CommanderID, &m.Status, &m.Priority,
			&m.ETAMinutes, &m.DispatchTime, &m.ArrivalTime, &m.CompletionTime,
			&m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan mission: %w", err)
		}
		missions = append(missions, m)
	}
	return missions, rows.Err()
}

// GetActiveMissionsForAgency returns active missions whose asset belongs to the agency.
func GetActiveMissionsForAgency(ctx context.Context, agencyID uuid.UUID) ([]models.Mission, error) {
	rows, err := Pool.Query(ctx, `
		SELECT `+missionColumns+`
		FROM missions m
		JOIN assets a ON a.id = m.asset_id
		WHERE a.agency_id = $1 AND m.status NOT IN ('COMPLETED', 'ABORTED')
		ORDER BY m.created_at DESC`, agencyID)
	if err != nil {
		return nil, fmt.Errorf("failed to query agency missions: %w", err)
	}
	return scanMissions(rows)
}

// MissionOwnership returns a mission's current status, its asset and the agency that owns the asset.
func MissionOwnership(ctx context.Context, missionID uuid.UUID) (status string, assetID uuid.UUID, agencyID *uuid.UUID, err error) {
	err = Pool.QueryRow(ctx, `
		SELECT m.status, m.asset_id, a.agency_id
		FROM missions m
		LEFT JOIN assets a ON a.id = m.asset_id
		WHERE m.id = $1`, missionID).Scan(&status, &assetID, &agencyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", uuid.Nil, nil, ErrNotFound
	}
	return status, assetID, agencyID, err
}

// AssetRouteToAlert returns the straight-line distance in metres from an asset to an alert, and the asset type.
func AssetRouteToAlert(ctx context.Context, assetID, alertID uuid.UUID) (meters float64, assetType string, err error) {
	err = Pool.QueryRow(ctx, `
		SELECT ST_Distance(s.location::geography, al.location::geography), s.type
		FROM assets s, alerts al
		WHERE s.id = $1 AND al.id = $2 AND s.location IS NOT NULL AND al.location IS NOT NULL`, assetID, alertID).Scan(&meters, &assetType)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	return meters, assetType, err
}

// EstimateETAMinutes turns a straight-line distance into a travel-time estimate.
// Road distance is taken as 1.35× the straight line and vehicles average
// 40 km/h, figures measured on Nigerian roads; a deployment elsewhere sets
// its own with NSP_ROAD_DETOUR_FACTOR and NSP_ROAD_SPEED_KMH.
func EstimateETAMinutes(meters float64, assetType string) int {
	speedKmh := envFloat("NSP_ROAD_SPEED_KMH", 40)
	detour := envFloat("NSP_ROAD_DETOUR_FACTOR", 1.35)
	switch t := strings.ToUpper(assetType); {
	case strings.Contains(t, "HELI") || strings.Contains(t, "AIR"):
		return int(math.Ceil(meters / 1000 / 180 * 60)) // flies direct
	case strings.Contains(t, "BOAT") || strings.Contains(t, "MARINE"):
		speedKmh = 25
	case strings.Contains(t, "FOOT"):
		speedKmh = 5
	case strings.Contains(t, "MOTORCYCLE") || strings.Contains(t, "BIKE"):
		speedKmh = 45
	}
	eta := int(math.Ceil(meters * detour / 1000 / speedKmh * 60))
	if eta < 1 {
		eta = 1
	}
	return eta
}

// AssetAgency returns the agency an asset belongs to.
func AssetAgency(ctx context.Context, assetID uuid.UUID) (uuid.UUID, error) {
	var agencyID uuid.UUID
	err := Pool.QueryRow(ctx, `SELECT agency_id FROM assets WHERE id = $1`, assetID).Scan(&agencyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return agencyID, err
}

// envFloat reads a positive number from the environment, or the default.
func envFloat(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil && v > 0 {
		return v
	}
	return def
}
