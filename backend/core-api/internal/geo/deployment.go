package geo

import (
	"encoding/json"
	"os"
	"strings"
)

// Deployment describes this deployment's country to the dashboard and the
// mobile app: which map to open, its outline and what its areas are called.
type Deployment struct {
	Country struct {
		ISO2 string `json:"iso2"`
		ISO3 string `json:"iso3"`
		Name string `json:"name"`
	} `json:"country"`
	Map struct {
		Center   [2]float64 `json:"center"` // lon, lat
		Bounds   [4]float64 `json:"bounds"` // west, south, east, north
		StyleURL string     `json:"style_url,omitempty"`
		// Worldview picks how the street map draws disputed borders
		// (Mapbox: CN, IN, JP or US); empty leaves the map's default.
		Worldview string `json:"worldview,omitempty"`
	} `json:"map"`
	// Neighbours are the countries around the map, clipped to it, so the
	// offline map can show where the border runs.
	Neighbours    []NeighbourOutline `json:"neighbours"`
	Outline       json.RawMessage    `json:"outline"`
	OutlineSource string             `json:"outline_source"`
	Labels        Labels             `json:"labels"`
	Areas         AreaSummary        `json:"areas"`
	Language      string             `json:"language"`
	Tenant        string             `json:"tenant"`
	// Timezone is the zone times are shown in (NSP_TIMEZONE, or the
	// country's main zone); empty means the viewer's own.
	Timezone    string `json:"timezone"`
	CallingCode int    `json:"calling_code,omitempty"`
}

// AreaSummary says how many areas of each level the deployment has loaded.
type AreaSummary struct {
	Level1  int      `json:"level1"`
	Level2  int      `json:"level2"`
	Sources []string `json:"sources"`
}

// Describe builds the deployment description. outline is the country's own
// outline when one was imported; otherwise the built-in one is used.
func Describe(c *Country, outline json.RawMessage, outlineSource string, areas AreaSummary, neighbours []NeighbourOutline) Deployment {
	var d Deployment
	d.Country.ISO2, d.Country.ISO3, d.Country.Name = c.ISO2, c.ISO3, c.Name
	d.Map.Center, d.Map.Bounds = c.Center, c.Bounds
	d.Outline, d.OutlineSource = c.Outline, CatalogueSource()
	if len(outline) > 0 {
		if b, err := BoundsOf(outline); err == nil {
			d.Outline, d.OutlineSource = outline, outlineSource
			d.Map.Bounds = b
			lon, lat := c.Center[0], c.Center[1]
			if lon < b[0] || lon > b[2] || lat < b[1] || lat > b[3] {
				d.Map.Center = [2]float64{(b[0] + b[2]) / 2, (b[1] + b[3]) / 2}
			}
		}
	}
	d.Map.StyleURL = os.Getenv("NSP_MAP_STYLE_URL")
	d.Map.Worldview = Worldview(c.ISO2)
	if neighbours == nil {
		neighbours = []NeighbourOutline{}
	}
	d.Neighbours = neighbours
	d.Labels = AdminLabels(c.ISO2)
	if areas.Sources == nil {
		areas.Sources = []string{}
	}
	d.Areas = areas
	d.Language = os.Getenv("NSP_DEFAULT_LANGUAGE")
	if d.Language == "" {
		d.Language = "en"
	}
	d.Timezone = os.Getenv("NSP_TIMEZONE")
	if d.Timezone == "" && len(c.Timezones) > 0 {
		d.Timezone = c.Timezones[0]
	}
	d.CallingCode = c.CallingCode
	d.Tenant = os.Getenv("NSP_TENANT")
	if d.Tenant == "" {
		d.Tenant = "ng"
	}
	return d
}

// mapWorldviews are the points of view the street map (Mapbox Streets v8)
// can draw disputed borders from.
var mapWorldviews = map[string]bool{"CN": true, "IN": true, "JP": true, "US": true}

// Worldview is NSP_MAP_WORLDVIEW, or the country's own point of view when
// the street map has one (India's maps, for instance, must show India's
// borders), or empty for the map's default.
func Worldview(iso2 string) string {
	if v := strings.ToUpper(strings.TrimSpace(os.Getenv("NSP_MAP_WORLDVIEW"))); v != "" {
		return v
	}
	if mapWorldviews[strings.ToUpper(iso2)] {
		return strings.ToUpper(iso2)
	}
	return ""
}
