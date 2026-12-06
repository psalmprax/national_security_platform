package geo

import (
	"regexp"
	"strconv"

	"encoding/json"
	"national_security_platform/backend/core-api/internal/identity"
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
		// BorderView is the government whose point of view the built-in
		// outlines follow (empty: Natural Earth's de facto depiction).
		BorderView string `json:"border_view,omitempty"`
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
	// Privacy names the data-protection law and regulator shown to people
	// before they share personal data (NSP_PRIVACY_*).
	Privacy Privacy `json:"privacy"`
	// Identity is the national ID check offered at registration, if this
	// deployment has one (today: Nigeria's NIN, through NIMC).
	Identity *Identity `json:"identity,omitempty"`
	// TraditionalRulers turns on the traditional-ruler role and its
	// hierarchy (NSP_TRADITIONAL_RULERS; on by default in Nigeria only).
	TraditionalRulers bool `json:"traditional_rulers"`
}

// Privacy is the data-protection law and regulator for a deployment.
type Privacy struct {
	Law       string `json:"law,omitempty"`
	Authority string `json:"authority,omitempty"`
	Contact   string `json:"contact,omitempty"`
}

// Identity describes a national ID check (internal/identity).
type Identity struct {
	Code      string `json:"code"`      // short name, e.g. NIN
	Label     string `json:"label"`     // e.g. National Identification Number
	Authority string `json:"authority"` // who issues and verifies it
	Example   string `json:"example"`   // what a number looks like
	Pattern   string `json:"pattern"`   // the normalised number matches this
	Numeric   bool   `json:"numeric"`   // digits only
	MaxLength int    `json:"max_length"`
	Length    int    `json:"length"` // exact digits, 0 if not fixed (older apps)
	// Verifiable says a verification service is configured, so a number
	// can be confirmed against the register, not only checked for format.
	Verifiable bool `json:"verifiable"`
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
	if c.View != "" {
		d.Map.BorderView = c.View
		if _, redrawn := views[c.View][c.ISO2]; redrawn {
			d.OutlineSource = ViewsSource()
		}
	}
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
	d.Privacy = PrivacyFor(c.ISO2)
	d.Identity = IdentityFor(c.ISO2)
	d.TraditionalRulers = TraditionalRulers(c.ISO2)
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

// knownPrivacy are the data-protection laws and regulators for countries
// with deployments; others set NSP_PRIVACY_LAW and NSP_PRIVACY_AUTHORITY.
var knownPrivacy = map[string]Privacy{
	"NG": {Law: "Nigeria Data Protection Act 2023", Authority: "Nigeria Data Protection Commission (NDPC)"},
}

// PrivacyFor gives the deployment's data-protection details.
func PrivacyFor(iso2 string) Privacy {
	p := knownPrivacy[strings.ToUpper(iso2)]
	if v := os.Getenv("NSP_PRIVACY_LAW"); v != "" {
		p.Law = v
	}
	if v := os.Getenv("NSP_PRIVACY_AUTHORITY"); v != "" {
		p.Authority = v
	}
	if v := os.Getenv("NSP_PRIVACY_CONTACT"); v != "" {
		p.Contact = v
	}
	return p
}

// IdentityFor is the national ID check this deployment offers, from the
// country's scheme (internal/identity; NSP_ID_* settings describe one that
// is not built in, NSP_ID_CHECK=off turns it off).
func IdentityFor(iso2 string) *Identity {
	s := identity.For(iso2)
	if s == nil {
		return nil
	}
	id := &Identity{Code: s.Code, Label: s.Label, Authority: s.Authority, Example: s.Example,
		Pattern: s.Pattern(), Numeric: s.Numeric, MaxLength: s.MaxLength}
	if m := fixedDigits.FindStringSubmatch(id.Pattern); m != nil {
		id.Length, _ = strconv.Atoi(m[1])
	}
	_, err := identity.VerifierFromEnv(s)
	id.Verifiable = err == nil
	return id
}

var fixedDigits = regexp.MustCompile(`^\^\\d\{(\d+)\}\$$`)

// TraditionalRulers reports whether the traditional-ruler role and its
// hierarchy are used: NSP_TRADITIONAL_RULERS=on|off, on by default in
// Nigeria, where the hierarchy comes from.
func TraditionalRulers(iso2 string) bool {
	switch strings.ToLower(os.Getenv("NSP_TRADITIONAL_RULERS")) {
	case "on", "true", "1":
		return true
	case "off", "false", "0":
		return false
	}
	return strings.ToUpper(iso2) == "NG"
}
