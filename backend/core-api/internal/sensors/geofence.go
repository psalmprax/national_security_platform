package sensors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"national_security_platform/backend/core-api/internal/db"
)

// Geofence is a zone a tracker must stay in (KEEP_IN) or out of (KEEP_OUT).
type Geofence struct {
	ID        uuid.UUID       `json:"id"`
	Tenant    string          `json:"tenant"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Area      json.RawMessage `json:"area"` // GeoJSON geometry
	SensorIDs []string        `json:"sensor_ids,omitempty"`
	Active    bool            `json:"active"`
	CreatedAt time.Time       `json:"created_at"`
}

// GeofenceInput is what an operator supplies: a GeoJSON polygon, or a
// circle around a point.
type GeofenceInput struct {
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Area      json.RawMessage `json:"area,omitempty"`
	Circle    *Circle         `json:"circle,omitempty"`
	SensorIDs []string        `json:"sensor_ids,omitempty"`
}

// Circle is a round zone.
type Circle struct {
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	RadiusM float64 `json:"radius_m"`
}

// ErrUnknownGeofence is returned for a geofence that does not exist.
var ErrUnknownGeofence = errors.New("unknown geofence")

func (in *GeofenceInput) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return invalid("name is required (up to 120 characters)")
	}
	if in.Kind != "KEEP_IN" && in.Kind != "KEEP_OUT" {
		return invalid("kind must be KEEP_IN (stay inside) or KEEP_OUT (stay out)")
	}
	switch {
	case in.Circle != nil && len(in.Area) > 0:
		return invalid("give an area or a circle, not both")
	case in.Circle != nil:
		c := in.Circle
		if c.Lat < -90 || c.Lat > 90 || c.Lon < -180 || c.Lon > 180 {
			return invalid("circle centre out of range")
		}
		if c.RadiusM < 10 || c.RadiusM > 500_000 {
			return invalid("circle radius must be between 10 m and 500 km")
		}
	case len(in.Area) > 0:
		var g struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(in.Area, &g) != nil || (g.Type != "Polygon" && g.Type != "MultiPolygon") {
			return invalid("area must be a GeoJSON Polygon or MultiPolygon")
		}
	default:
		return invalid("give the zone's area (GeoJSON) or a circle")
	}
	for _, id := range in.SensorIDs {
		if !ValidSensorID(id) {
			return invalid(fmt.Sprintf("unknown sensor ID %q", id))
		}
	}
	return nil
}

// Geofences lists the tenant's geofences.
func (st *PGStore) Geofences(ctx context.Context, tenant string) ([]Geofence, error) {
	rows, err := st.Pool.Query(ctx, `
		SELECT id, tenant, name, kind, ST_AsGeoJSON(area), sensor_ids, active, created_at
		FROM geofences WHERE ($1 = '' OR tenant = $1) ORDER BY name`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Geofence{}
	for rows.Next() {
		var g Geofence
		var area string
		if err := rows.Scan(&g.ID, &g.Tenant, &g.Name, &g.Kind, &area, &g.SensorIDs, &g.Active, &g.CreatedAt); err != nil {
			return nil, err
		}
		g.Area = json.RawMessage(area)
		out = append(out, g)
	}
	return out, rows.Err()
}

// CreateGeofence stores a geofence and records who made it.
func (st *PGStore) CreateGeofence(ctx context.Context, in GeofenceInput, actor uuid.UUID) (*Geofence, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	var ids []string
	if len(in.SensorIDs) > 0 {
		ids = in.SensorIDs
	}
	// A polygon that crosses itself is repaired to its polygons; a circle is
	// buffered on the sphere, so its radius is metres everywhere.
	area := `(SELECT CASE WHEN ST_IsValid(g) THEN g ELSE ST_CollectionExtract(ST_MakeValid(g), 3) END
		FROM (SELECT ST_SetSRID(ST_GeomFromGeoJSON($4::STRING), 4326) AS g))`
	args := []any{st.Tenant, in.Name, in.Kind, string(in.Area), ids, nullUUID(actor)}
	if in.Circle != nil {
		area = `ST_Buffer(ST_SetSRID(ST_MakePoint($4::FLOAT8, $7::FLOAT8), 4326)::GEOGRAPHY, $8::FLOAT8)::GEOMETRY`
		args = []any{st.Tenant, in.Name, in.Kind, in.Circle.Lon, ids, nullUUID(actor), in.Circle.Lat, in.Circle.RadiusM}
	}
	var g Geofence
	err := st.retryTx(ctx, func(tx pgx.Tx) error {
		var geo string
		err := tx.QueryRow(ctx, `
			INSERT INTO geofences (tenant, name, kind, area, sensor_ids, created_by)
			VALUES ($1, $2, $3, `+area+`, $5, $6)
			ON CONFLICT (tenant, name) DO NOTHING
			RETURNING id, tenant, name, kind, ST_AsGeoJSON(area), sensor_ids, active, created_at`, args...).
			Scan(&g.ID, &g.Tenant, &g.Name, &g.Kind, &geo, &g.SensorIDs, &g.Active, &g.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("a geofence with that name already exists")
		}
		if err != nil {
			return err
		}
		g.Area = json.RawMessage(geo)
		return db.InsertAudit(ctx, tx, db.AuditRecord{
			ActorID: actor, EntityID: g.ID, Action: "CREATE_GEOFENCE",
			Changes:        map[string]any{"name": g.Name, "kind": g.Kind, "sensor_ids": g.SensorIDs},
			Classification: "RESTRICTED",
		})
	})
	if err != nil {
		return nil, err
	}
	return &g, nil
}

// DeleteGeofence removes a geofence and records who did it.
func (st *PGStore) DeleteGeofence(ctx context.Context, id uuid.UUID, actor uuid.UUID) error {
	return st.retryTx(ctx, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `DELETE FROM geofences WHERE id = $1 AND ($2 = '' OR tenant = $2) RETURNING name`, id, st.Tenant).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknownGeofence
		}
		if err != nil {
			return err
		}
		return db.InsertAudit(ctx, tx, db.AuditRecord{
			ActorID: actor, EntityID: id, Action: "DELETE_GEOFENCE",
			Changes: map[string]any{"name": name}, Classification: "RESTRICTED",
		})
	})
}
