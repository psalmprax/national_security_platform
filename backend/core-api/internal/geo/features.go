package geo

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// Feature is one area read from a GeoJSON file.
type Feature struct {
	Name     string
	Code     string
	Geometry json.RawMessage
}

// Property names used by the common boundary sources, tried in order:
// geoBoundaries (shapeName/shapeISO/shapeID), OCHA common operational
// datasets (ADM1_EN/ADM1_PCODE), GADM (NAME_1/GID_1) and plain files.
func nameFields(level int) []string {
	return []string{"shapeName", fmt.Sprintf("ADM%d_EN", level), fmt.Sprintf("ADM%d_NAME", level), fmt.Sprintf("NAME_%d", level), "name", "NAME", "Name"}
}

func codeFields(level int) []string {
	return []string{"shapeISO", fmt.Sprintf("ADM%d_PCODE", level), fmt.Sprintf("GID_%d", level), "iso_3166_2", "code", "CODE", "shapeID"}
}

// ParseFeatures reads a GeoJSON FeatureCollection of areas. nameField and
// codeField pick the properties to use; empty means try the usual ones.
func ParseFeatures(raw []byte, level int, nameField, codeField string) ([]Feature, error) {
	var fc struct {
		Type     string `json:"type"`
		Features []struct {
			Properties map[string]any  `json:"properties"`
			Geometry   json.RawMessage `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(raw, &fc); err != nil {
		return nil, fmt.Errorf("not GeoJSON: %w", err)
	}
	if fc.Type != "FeatureCollection" {
		return nil, fmt.Errorf("expected a FeatureCollection, got %q", fc.Type)
	}
	names, codes := nameFields(level), codeFields(level)
	if nameField != "" {
		names = []string{nameField}
	}
	if codeField != "" {
		codes = []string{codeField}
	}
	var out []Feature
	for i, f := range fc.Features {
		var g struct {
			Type string `json:"type"`
		}
		if len(f.Geometry) == 0 || json.Unmarshal(f.Geometry, &g) != nil || (g.Type != "Polygon" && g.Type != "MultiPolygon") {
			continue // points, lines and empty geometries are not areas
		}
		name := firstString(f.Properties, names)
		if name == "" && level > 0 {
			return nil, fmt.Errorf("feature %d has none of the name properties %v", i, names)
		}
		out = append(out, Feature{Name: name, Code: firstString(f.Properties, codes), Geometry: f.Geometry})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no polygon features in the file")
	}
	return out, nil
}

func firstString(props map[string]any, keys []string) string {
	for _, k := range keys {
		switch v := props[k].(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" && s != "None" {
				return s
			}
		case float64:
			return fmt.Sprintf("%.0f", v)
		}
	}
	return ""
}

// BoundsOf gives the west, south, east and north edges of a Polygon or
// MultiPolygon. A country that crosses the antimeridian (Fiji, Russia) gets
// east > 180, so its view stays in one piece.
func BoundsOf(geometry json.RawMessage) ([4]float64, error) {
	var g struct {
		Type        string            `json:"type"`
		Coordinates json.RawMessage   `json:"coordinates"`
		Geometries  []json.RawMessage `json:"geometries"`
	}
	if err := json.Unmarshal(geometry, &g); err != nil {
		return [4]float64{}, err
	}
	if g.Type == "GeometryCollection" {
		var polys []Feature
		for _, part := range g.Geometries {
			polys = append(polys, Feature{Geometry: part})
		}
		merged, err := MergePolygons(polys)
		if err != nil {
			return [4]float64{}, err
		}
		return BoundsOf(merged)
	}
	var rings [][][]float64
	switch g.Type {
	case "Polygon":
		if err := json.Unmarshal(g.Coordinates, &rings); err != nil {
			return [4]float64{}, err
		}
	case "MultiPolygon":
		var polys [][][][]float64
		if err := json.Unmarshal(g.Coordinates, &polys); err != nil {
			return [4]float64{}, err
		}
		for _, p := range polys {
			rings = append(rings, p...)
		}
	default:
		return [4]float64{}, fmt.Errorf("unsupported geometry %q", g.Type)
	}
	box := func(shift bool) [4]float64 {
		b := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
		for _, r := range rings {
			for _, pt := range r {
				if len(pt) < 2 {
					continue
				}
				x, y := pt[0], pt[1]
				if shift && x < 0 {
					x += 360
				}
				b[0], b[1], b[2], b[3] = math.Min(b[0], x), math.Min(b[1], y), math.Max(b[2], x), math.Max(b[3], y)
			}
		}
		return b
	}
	b := box(false)
	if math.IsInf(b[0], 0) {
		return b, fmt.Errorf("geometry has no coordinates")
	}
	if b[2]-b[0] > 180 {
		if s := box(true); s[2]-s[0] < b[2]-b[0] {
			b = s
		}
	}
	return b, nil
}
