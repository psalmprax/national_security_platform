// Package geo gives every deployment its own country: the national outline
// and map view (built in for every country, from Natural Earth), and the
// administrative areas (regions, districts) loaded from geoBoundaries or the
// country's own official files.
package geo

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
)

//go:embed countries.json.gz
var countriesGz []byte

// Country is one entry of the built-in world catalogue.
type Country struct {
	ISO2        string          `json:"iso2"`
	ISO3        string          `json:"iso3"`
	Name        string          `json:"name"`
	Center      [2]float64      `json:"center"`              // lon, lat
	Bounds      [4]float64      `json:"bounds"`              // west, south, east, north; east > 180 when it crosses the antimeridian
	Timezones   []string        `json:"timezones,omitempty"` // IANA zones, the main one first
	CallingCode int             `json:"calling_code,omitempty"`
	Outline     json.RawMessage `json:"outline,omitempty"`
	// Shape is a finer outline (about 1 km) used to tell which side of a
	// border a point is on; Outline is the lighter one for drawing.
	Shape json.RawMessage `json:"shape,omitempty"`
	// View is the government whose point of view the borders are drawn
	// from (ISO alpha-2), or empty for Natural Earth's default depiction.
	View string `json:"-"`
}

// viewEntry is how one country is drawn from a government's point of view.
type viewEntry struct {
	Center  [2]float64      `json:"center"`
	Bounds  [4]float64      `json:"bounds"`
	Outline json.RawMessage `json:"outline"`
	Shape   json.RawMessage `json:"shape"`
}

var (
	loadOnce    sync.Once
	byCode      map[string]*Country
	views       map[string]map[string]*viewEntry
	loadErr     error
	catSource   string
	viewsSource string
)

func load() {
	r, err := gzip.NewReader(bytes.NewReader(countriesGz))
	if err != nil {
		loadErr = err
		return
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		loadErr = err
		return
	}
	var doc struct {
		Source      string                           `json:"source"`
		Countries   map[string]*Country              `json:"countries"`
		Views       map[string]map[string]*viewEntry `json:"views"`
		ViewsSource string                           `json:"views_source"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		loadErr = err
		return
	}
	catSource = doc.Source
	views, viewsSource = doc.Views, doc.ViewsSource
	byCode = map[string]*Country{}
	for _, c := range doc.Countries {
		byCode[c.ISO2] = c
		if c.ISO3 != "" && c.ISO3 != "-99" {
			byCode[c.ISO3] = c
		}
	}
}

// Lookup finds a country by ISO 3166-1 alpha-2 or alpha-3 code.
func Lookup(code string) (*Country, bool) {
	loadOnce.Do(load)
	if loadErr != nil {
		return nil, false
	}
	c, ok := byCode[strings.ToUpper(strings.TrimSpace(code))]
	return c, ok
}

// Countries lists the catalogue (without outlines), sorted by name.
func Countries() []Country {
	loadOnce.Do(load)
	seen := map[string]bool{}
	var out []Country
	for _, c := range byCode {
		if seen[c.ISO2] {
			continue
		}
		seen[c.ISO2] = true
		cp := *c
		cp.Outline, cp.Shape = nil, nil
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// CatalogueSource names where the built-in outlines come from.
func CatalogueSource() string {
	loadOnce.Do(load)
	return catSource
}

// DeploymentCountry is the country this deployment serves: NSP_COUNTRY, or
// the tenant code (NSP_TENANT) when that is a country code, or Nigeria, the
// first deployment.
func DeploymentCountry() (*Country, error) {
	for _, code := range []string{os.Getenv("NSP_COUNTRY"), os.Getenv("NSP_TENANT")} {
		if code == "" {
			continue
		}
		if c, ok := Lookup(code); ok {
			return InView(c, BorderView(c.ISO2)), nil
		}
		if os.Getenv("NSP_COUNTRY") == code {
			return nil, fmt.Errorf("NSP_COUNTRY %q is not an ISO 3166-1 country code", code)
		}
	}
	c, ok := Lookup("NG")
	if !ok {
		return nil, fmt.Errorf("country catalogue unreadable: %v", loadErr)
	}
	return InView(c, BorderView(c.ISO2)), nil
}

// Labels are the names a country gives its administrative levels.
type Labels struct {
	Level1       string `json:"level1"`
	Level1Plural string `json:"level1_plural"`
	Level2       string `json:"level2"`
	Level2Plural string `json:"level2_plural"`
}

// knownLabels are the usual English names for some countries' first and
// second administrative levels. Others get Region and District, and any
// deployment can set its own with NSP_ADMIN1_LABEL / NSP_ADMIN2_LABEL.
var knownLabels = map[string]Labels{
	"NG": {"State", "States", "LGA", "LGAs"},
	"GH": {"Region", "Regions", "District", "Districts"},
	"KE": {"County", "Counties", "Sub-county", "Sub-counties"},
	"US": {"State", "States", "County", "Counties"},
	"DE": {"State", "States", "District", "Districts"},
	"FR": {"Region", "Regions", "Department", "Departments"},
	"SN": {"Region", "Regions", "Department", "Departments"},
	"ZA": {"Province", "Provinces", "District", "Districts"},
	"CM": {"Region", "Regions", "Division", "Divisions"},
	"IN": {"State", "States", "District", "Districts"},
	"CA": {"Province", "Provinces", "Census division", "Census divisions"},
}

// AdminLabels returns the deployment's names for its levels.
func AdminLabels(iso2 string) Labels {
	l, ok := knownLabels[strings.ToUpper(iso2)]
	if !ok {
		l = Labels{"Region", "Regions", "District", "Districts"}
	}
	if v := os.Getenv("NSP_ADMIN1_LABEL"); v != "" {
		l.Level1, l.Level1Plural = v, pluralOf(v, os.Getenv("NSP_ADMIN1_LABEL_PLURAL"))
	}
	if v := os.Getenv("NSP_ADMIN2_LABEL"); v != "" {
		l.Level2, l.Level2Plural = v, pluralOf(v, os.Getenv("NSP_ADMIN2_LABEL_PLURAL"))
	}
	return l
}

func pluralOf(s, given string) string {
	if given != "" {
		return given
	}
	return s + "s"
}

// BorderView is the government whose point of view a deployment draws
// disputed borders from: NSP_BORDER_VIEW (an ISO code, or "default"), else
// the country's own when Natural Earth has one (India, China, Pakistan,
// Morocco and about 25 others), else Natural Earth's de facto depiction.
func BorderView(iso2 string) string {
	loadOnce.Do(load)
	v := strings.ToUpper(strings.TrimSpace(os.Getenv("NSP_BORDER_VIEW")))
	switch v {
	case "DEFAULT", "NONE":
		return ""
	case "":
		v = strings.ToUpper(iso2)
	default:
		if c, ok := Lookup(v); ok {
			v = c.ISO2
		}
	}
	if _, ok := views[v]; ok {
		return v
	}
	return ""
}

// InView returns the country as drawn from a government's point of view
// (unchanged when that view draws it like everyone else).
func InView(c *Country, view string) *Country {
	if c == nil || view == "" {
		return c
	}
	cp := *c
	cp.View = view
	if e, ok := views[view][c.ISO2]; ok {
		cp.Center, cp.Bounds, cp.Outline, cp.Shape = e.Center, e.Bounds, e.Outline, e.Shape
	}
	return &cp
}

// ViewsSource names where the point-of-view outlines come from.
func ViewsSource() string {
	loadOnce.Do(load)
	return viewsSource
}
