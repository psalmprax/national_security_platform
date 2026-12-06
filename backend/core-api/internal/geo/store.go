package geo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Area is a first-level (state, region, county) or second-level (LGA,
// district, sub-county) administrative area.
type Area struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Code       string `json:"code,omitempty"`
	Level      int    `json:"level"`
	ParentID   string `json:"parent_id,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
	// Source is where the area came from: "seed" areas are the first
	// deployment's placeholders (small squares around capitals), not borders.
	Source   string          `json:"source"`
	Center   *[2]float64     `json:"center,omitempty"` // lon, lat
	Geometry json.RawMessage `json:"geometry,omitempty"`
}

// Store reads and writes a country's areas.
type Store struct{ Pool *pgxpool.Pool }

// Areas lists a country's areas of one level. With geometry, each comes
// with its outline simplified to tolerance degrees (0 keeps it as stored).
func (s Store) Areas(ctx context.Context, country string, level int, geometry bool, tolerance float64) ([]Area, error) {
	var q string
	switch level {
	case 1:
		q = `SELECT id::STRING, name, COALESCE(code, ''), '', '', source,
		            ST_X(COALESCE(centroid, ST_PointOnSurface(area_geom))), ST_Y(COALESCE(centroid, ST_PointOnSurface(area_geom))),
		            CASE WHEN $2::BOOL AND area_geom IS NOT NULL THEN ST_AsGeoJSON(CASE WHEN $3::FLOAT8 > 0 THEN ST_SimplifyPreserveTopology(area_geom, $3::FLOAT8) ELSE area_geom END, 5) END
		       FROM states WHERE country = $1 AND NOT retired ORDER BY name`
	case 2:
		q = `SELECT l.id::STRING, l.name, COALESCE(l.code, ''), COALESCE(l.state_id::STRING, ''), COALESCE(s.name, ''), l.source,
		            ST_X(COALESCE(l.centroid, ST_PointOnSurface(l.area_geom))), ST_Y(COALESCE(l.centroid, ST_PointOnSurface(l.area_geom))),
		            CASE WHEN $2::BOOL AND l.area_geom IS NOT NULL THEN ST_AsGeoJSON(CASE WHEN $3::FLOAT8 > 0 THEN ST_SimplifyPreserveTopology(l.area_geom, $3::FLOAT8) ELSE l.area_geom END, 5) END
		       FROM lgas l LEFT JOIN states s ON s.id = l.state_id
		      WHERE l.country = $1 AND NOT l.retired ORDER BY s.name, l.name`
	default:
		return nil, fmt.Errorf("level must be 1 or 2")
	}
	rows, err := s.Pool.Query(ctx, q, country, geometry, tolerance)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Area{}
	for rows.Next() {
		a := Area{Level: level}
		var lon, lat *float64
		var geom *string
		if err := rows.Scan(&a.ID, &a.Name, &a.Code, &a.ParentID, &a.ParentName, &a.Source, &lon, &lat, &geom); err != nil {
			return nil, err
		}
		if lon != nil && lat != nil {
			a.Center = &[2]float64{*lon, *lat}
		}
		if geom != nil {
			a.Geometry = json.RawMessage(*geom)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Summary counts a country's areas and names their sources.
func (s Store) Summary(ctx context.Context, country string) (AreaSummary, error) {
	var sum AreaSummary
	err := s.Pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM states WHERE country = $1 AND NOT retired),
		       (SELECT count(*) FROM lgas WHERE country = $1 AND NOT retired),
		       ARRAY(SELECT DISTINCT source FROM (
		               SELECT source FROM states WHERE country = $1 AND NOT retired
		               UNION ALL SELECT source FROM lgas WHERE country = $1 AND NOT retired) AS src ORDER BY 1)`,
		country).Scan(&sum.Level1, &sum.Level2, &sum.Sources)
	return sum, err
}

// Outline returns the country's imported outline, if it has one.
func (s Store) Outline(ctx context.Context, country string) (json.RawMessage, string, error) {
	var g, src string
	err := s.Pool.QueryRow(ctx, `SELECT ST_AsGeoJSON(outline, 5), source FROM geo_outlines WHERE country = $1`, country).Scan(&g, &src)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return json.RawMessage(g), src, nil
}

// asArea turns a GeoJSON geometry parameter into a valid area: an invalid
// one (overlapping or touching parts) is repaired and kept to its polygons.
const asArea = `(SELECT CASE WHEN ST_IsValid(g) THEN g ELSE ST_CollectionExtract(ST_MakeValid(g), 3) END FROM (SELECT ST_SetSRID(ST_GeomFromGeoJSON(%s::STRING), 4326) AS g))`

// ImportResult reports what an import changed.
type ImportResult struct {
	Added, Updated, Retired, Unplaced int
}

// SetOutline stores the country's own outline: all the features' polygons
// together as one multipolygon.
func (s Store) SetOutline(ctx context.Context, country, source string, features []Feature) error {
	outline, err := MergePolygons(features)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `UPSERT INTO geo_outlines (country, outline, source, updated_at) VALUES ($1, `+fmt.Sprintf(asArea, "$2")+`, $3, now())`,
		country, string(outline), source)
	return err
}

// MergePolygons joins the features' polygons into one MultiPolygon.
func MergePolygons(features []Feature) (json.RawMessage, error) {
	var all []json.RawMessage
	for i, f := range features {
		var g struct {
			Type        string          `json:"type"`
			Coordinates json.RawMessage `json:"coordinates"`
		}
		if err := json.Unmarshal(f.Geometry, &g); err != nil {
			return nil, fmt.Errorf("feature %d: %w", i+1, err)
		}
		switch g.Type {
		case "Polygon":
			all = append(all, g.Coordinates)
		case "MultiPolygon":
			var polys []json.RawMessage
			if err := json.Unmarshal(g.Coordinates, &polys); err != nil {
				return nil, fmt.Errorf("feature %d: %w", i+1, err)
			}
			all = append(all, polys...)
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("no polygons in the outline")
	}
	return json.Marshal(map[string]any{"type": "MultiPolygon", "coordinates": all})
}

// codesFor gives each feature a code unique within the import: the file's
// own code when it has one (prefixed with the country unless it already is),
// otherwise one made from the country and the feature's position.
func codesFor(country string, level int, features []Feature) []string {
	used := map[string]bool{}
	out := make([]string, len(features))
	for i, f := range features {
		c := strings.TrimSpace(f.Code)
		if c != "" && !strings.HasPrefix(strings.ToUpper(c), country) {
			c = country + "-" + c
		}
		if c == "" || used[c] {
			c = fmt.Sprintf("%s-A%d-%04d", country, level, i+1)
		}
		used[c] = true
		out[i] = c
	}
	return out
}

// ImportLevel1 loads a country's first-level areas. Existing areas with the
// same code or name are updated in place (keeping their links to villages
// and users); with replace, the country's other first-level areas are
// retired so only the imported set is used.
func (s Store) ImportLevel1(ctx context.Context, country, source string, features []Feature, replace bool) (ImportResult, error) {
	var res ImportResult
	codes := codesFor(country, 1, features)
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		res = ImportResult{}
		var kept []string
		for i, f := range features {
			var id string
			err := tx.QueryRow(ctx, `SELECT id::STRING FROM states WHERE country = $1 AND (code = $2 OR lower(name) = lower($3))
			                          ORDER BY (code = $2) DESC LIMIT 1`, country, codes[i], f.Name).Scan(&id)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				err = tx.QueryRow(ctx, `INSERT INTO states (name, code, country, source, area_geom) VALUES ($1, $2, $3, $4, `+fmt.Sprintf(asArea, "$5")+`)
				                         RETURNING id::STRING`, f.Name, codes[i], country, source, string(f.Geometry)).Scan(&id)
				res.Added++
			case err == nil:
				_, err = tx.Exec(ctx, `UPDATE states SET name = $2, code = $3, source = $4, retired = false, area_geom = `+fmt.Sprintf(asArea, "$5")+` WHERE id = $1::STRING::UUID`,
					id, f.Name, codes[i], source, string(f.Geometry))
				res.Updated++
			}
			if err != nil {
				return fmt.Errorf("%s: %w", f.Name, err)
			}
			kept = append(kept, id)
		}
		if _, err := tx.Exec(ctx, `UPDATE states SET centroid = ST_PointOnSurface(area_geom) WHERE id::STRING = ANY($1::STRING[])`, kept); err != nil {
			return err
		}
		if replace {
			tag, err := tx.Exec(ctx, `UPDATE states SET retired = true WHERE country = $1 AND NOT retired AND id::STRING <> ALL($2::STRING[])`, country, kept)
			if err != nil {
				return err
			}
			res.Retired = int(tag.RowsAffected())
		}
		return nil
	})
	return res, err
}

// ImportLevel2 loads a country's second-level areas. Each is placed in the
// first-level area that contains a point inside it (or the nearest one), so
// the first level must be loaded first.
func (s Store) ImportLevel2(ctx context.Context, country, source string, features []Feature, replace bool) (ImportResult, error) {
	var res ImportResult
	var parents int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM states WHERE country = $1 AND NOT retired AND area_geom IS NOT NULL`, country).Scan(&parents); err != nil {
		return res, err
	}
	if parents == 0 {
		return res, fmt.Errorf("%s has no first-level areas with outlines: import level 1 first", country)
	}
	codes := codesFor(country, 2, features)
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		res = ImportResult{}
		var kept []string
		for i, f := range features {
			var parent *string
			err := tx.QueryRow(ctx, `
				WITH p AS (SELECT ST_PointOnSurface(`+fmt.Sprintf(asArea, "$2")+`) AS pt)
				SELECT s.id::STRING FROM states s, p
				 WHERE s.country = $1 AND NOT s.retired AND s.area_geom IS NOT NULL
				 ORDER BY ST_Contains(s.area_geom, p.pt) DESC, ST_Distance(s.area_geom, p.pt)
				 LIMIT 1`, country, string(f.Geometry)).Scan(&parent)
			if err != nil {
				return fmt.Errorf("%s: placing it: %w", f.Name, err)
			}
			var id string
			err = tx.QueryRow(ctx, `SELECT id::STRING FROM lgas WHERE country = $1 AND (code = $2 OR (state_id = $3::STRING::UUID AND lower(name) = lower($4)))
			                         ORDER BY (code = $2) DESC LIMIT 1`, country, codes[i], parent, f.Name).Scan(&id)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				err = tx.QueryRow(ctx, `INSERT INTO lgas (state_id, name, code, country, source, area_geom) VALUES ($1::STRING::UUID, $2, $3, $4, $5, `+fmt.Sprintf(asArea, "$6")+`)
				                         RETURNING id::STRING`, parent, f.Name, codes[i], country, source, string(f.Geometry)).Scan(&id)
				res.Added++
			case err == nil:
				_, err = tx.Exec(ctx, `UPDATE lgas SET state_id = $2::STRING::UUID, name = $3, code = $4, source = $5, retired = false, area_geom = `+fmt.Sprintf(asArea, "$6")+` WHERE id = $1::STRING::UUID`,
					id, parent, f.Name, codes[i], source, string(f.Geometry))
				res.Updated++
			}
			if err != nil {
				return fmt.Errorf("%s: %w", f.Name, err)
			}
			kept = append(kept, id)
		}
		if _, err := tx.Exec(ctx, `UPDATE lgas SET centroid = ST_PointOnSurface(area_geom) WHERE id::STRING = ANY($1::STRING[])`, kept); err != nil {
			return err
		}
		if replace {
			tag, err := tx.Exec(ctx, `UPDATE lgas SET retired = true WHERE country = $1 AND NOT retired AND id::STRING <> ALL($2::STRING[])`, country, kept)
			if err != nil {
				return err
			}
			res.Retired = int(tag.RowsAffected())
		}
		return nil
	})
	return res, err
}

// SortedNames is a helper for reports and tests.
func SortedNames(areas []Area) []string {
	out := make([]string, len(areas))
	for i, a := range areas {
		out[i] = a.Name
	}
	sort.Strings(out)
	return out
}

// CheckAreas confirms that a first-level area, and a second-level area
// within it, belong to the country and are in use. Empty IDs are allowed.
func (s Store) CheckAreas(ctx context.Context, country, level1ID, level2ID string) error {
	if level1ID != "" {
		var n int
		if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM states WHERE id::STRING = $1 AND country = $2 AND NOT retired`, level1ID, country).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("unknown area %q", level1ID)
		}
	}
	if level2ID != "" {
		var n int
		if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM lgas WHERE id::STRING = $1 AND country = $2 AND NOT retired
		                                 AND ($3 = '' OR state_id::STRING = $3)`, level2ID, country, level1ID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("unknown area %q, or not inside %q", level2ID, level1ID)
		}
	}
	return nil
}
