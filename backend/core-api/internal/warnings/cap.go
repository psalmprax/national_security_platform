// Package warnings issues public warnings for areas of the country, delivers
// them to phones, and exchanges them in CAP 1.2 (OASIS Common Alerting
// Protocol): the platform's own warnings are published as CAP, and CAP
// feeds from meteorological and other agencies come in.
package warnings

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CAPNamespace is the CAP 1.2 XML namespace.
const CAPNamespace = "urn:oasis:names:tc:emergency:cap:1.2"

// CAPContentType is CAP's registered media type.
const CAPContentType = "application/common-alerting-protocol+xml"

// CAPAlert is a CAP 1.2 <alert>.
type CAPAlert struct {
	XMLName     xml.Name  `xml:"urn:oasis:names:tc:emergency:cap:1.2 alert"`
	Identifier  string    `xml:"identifier"`
	Sender      string    `xml:"sender"`
	Sent        string    `xml:"sent"`
	Status      string    `xml:"status"`
	MsgType     string    `xml:"msgType"`
	Source      string    `xml:"source,omitempty"`
	Scope       string    `xml:"scope"`
	Restriction string    `xml:"restriction,omitempty"`
	Addresses   string    `xml:"addresses,omitempty"`
	Code        []string  `xml:"code,omitempty"`
	Note        string    `xml:"note,omitempty"`
	References  string    `xml:"references,omitempty"`
	Incidents   string    `xml:"incidents,omitempty"`
	Info        []CAPInfo `xml:"info"`
}

// CAPInfo is a CAP <info> block.
type CAPInfo struct {
	Language     string     `xml:"language,omitempty"`
	Category     []string   `xml:"category"`
	Event        string     `xml:"event"`
	ResponseType []string   `xml:"responseType,omitempty"`
	Urgency      string     `xml:"urgency"`
	Severity     string     `xml:"severity"`
	Certainty    string     `xml:"certainty"`
	Audience     string     `xml:"audience,omitempty"`
	EventCode    []CAPValue `xml:"eventCode,omitempty"`
	Effective    string     `xml:"effective,omitempty"`
	Onset        string     `xml:"onset,omitempty"`
	Expires      string     `xml:"expires,omitempty"`
	SenderName   string     `xml:"senderName,omitempty"`
	Headline     string     `xml:"headline,omitempty"`
	Description  string     `xml:"description,omitempty"`
	Instruction  string     `xml:"instruction,omitempty"`
	Web          string     `xml:"web,omitempty"`
	Contact      string     `xml:"contact,omitempty"`
	Parameter    []CAPValue `xml:"parameter,omitempty"`
	Area         []CAPArea  `xml:"area,omitempty"`
}

// CAPValue is a valueName/value pair (eventCode, parameter, geocode).
type CAPValue struct {
	ValueName string `xml:"valueName"`
	Value     string `xml:"value"`
}

// CAPArea is a CAP <area>.
type CAPArea struct {
	AreaDesc string     `xml:"areaDesc"`
	Polygon  []string   `xml:"polygon,omitempty"`
	Circle   []string   `xml:"circle,omitempty"`
	Geocode  []CAPValue `xml:"geocode,omitempty"`
	Altitude string     `xml:"altitude,omitempty"`
	Ceiling  string     `xml:"ceiling,omitempty"`
}

// Values CAP 1.2 allows.
var (
	Statuses      = set("Actual", "Exercise", "System", "Test", "Draft")
	MsgTypes      = set("Alert", "Update", "Cancel", "Ack", "Error")
	Scopes        = set("Public", "Restricted", "Private")
	Categories    = set("Geo", "Met", "Safety", "Security", "Rescue", "Fire", "Health", "Env", "Transport", "Infra", "CBRNE", "Other")
	ResponseTypes = set("Shelter", "Evacuate", "Prepare", "Execute", "Avoid", "Monitor", "Assess", "AllClear", "None")
	Urgencies     = set("Immediate", "Expected", "Future", "Past", "Unknown")
	Severities    = set("Extreme", "Severe", "Moderate", "Minor", "Unknown")
	Certainties   = set("Observed", "Likely", "Possible", "Unlikely", "Unknown")
)

func set(v ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range v {
		m[s] = true
	}
	return m
}

// CAPTime writes a time as CAP requires: seconds precision and an explicit
// offset, with UTC written "-00:00".
func CAPTime(t time.Time) string {
	s := t.Truncate(time.Second).Format("2006-01-02T15:04:05-07:00")
	return strings.Replace(s, "+00:00", "-00:00", 1)
}

// ParseCAPTime reads a CAP time (also accepting "Z" for UTC, which some
// senders write).
func ParseCAPTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty time")
	}
	return time.Parse(time.RFC3339, s)
}

// Ring is a polygon ring as longitude/latitude pairs (GeoJSON order).
type Ring [][2]float64

// ParseCAPPolygon reads "lat,lon lat,lon …" (at least four pairs, the
// first and last the same) into a GeoJSON-ordered ring.
func ParseCAPPolygon(s string) (Ring, error) {
	var ring Ring
	for _, pair := range strings.Fields(s) {
		parts := strings.Split(pair, ",")
		if len(parts) != 2 {
			return nil, fmt.Errorf("polygon point %q is not lat,lon", pair)
		}
		lat, err1 := strconv.ParseFloat(parts[0], 64)
		lon, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			return nil, fmt.Errorf("polygon point %q out of range", pair)
		}
		ring = append(ring, [2]float64{lon, lat})
	}
	if len(ring) < 4 {
		return nil, fmt.Errorf("a polygon needs at least four points")
	}
	if ring[0] != ring[len(ring)-1] {
		return nil, fmt.Errorf("a polygon's first and last points must be the same")
	}
	return ring, nil
}

// FormatCAPPolygon writes a GeoJSON-ordered ring as CAP "lat,lon …".
func FormatCAPPolygon(r Ring) string {
	parts := make([]string, len(r))
	for i, p := range r {
		parts[i] = strconv.FormatFloat(p[1], 'f', -1, 64) + "," + strconv.FormatFloat(p[0], 'f', -1, 64)
	}
	return strings.Join(parts, " ")
}

// Circle is a round area: centre and radius in kilometres.
type Circle struct {
	Lat, Lon, RadiusKM float64
}

// ParseCAPCircle reads "lat,lon radius_km".
func ParseCAPCircle(s string) (Circle, error) {
	f := strings.Fields(s)
	if len(f) != 2 {
		return Circle{}, fmt.Errorf("circle %q is not \"lat,lon radius\"", s)
	}
	parts := strings.Split(f[0], ",")
	if len(parts) != 2 {
		return Circle{}, fmt.Errorf("circle centre %q is not lat,lon", f[0])
	}
	lat, err1 := strconv.ParseFloat(parts[0], 64)
	lon, err2 := strconv.ParseFloat(parts[1], 64)
	r, err3 := strconv.ParseFloat(f[1], 64)
	if err1 != nil || err2 != nil || err3 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 || r < 0 || r > 5000 {
		return Circle{}, fmt.Errorf("circle %q out of range", s)
	}
	return Circle{lat, lon, r}, nil
}

// ParseCAP reads a CAP 1.2 document and checks what the standard requires.
func ParseCAP(data []byte) (*CAPAlert, error) {
	var a CAPAlert
	if err := xml.Unmarshal(data, &a); err != nil {
		return nil, fmt.Errorf("not a CAP 1.2 alert: %w", err)
	}
	if err := a.Validate(); err != nil {
		return nil, err
	}
	return &a, nil
}

// Validate checks the required elements and their allowed values.
func (a *CAPAlert) Validate() error {
	switch {
	case strings.TrimSpace(a.Identifier) == "" || strings.ContainsAny(a.Identifier, " ,<&"):
		return fmt.Errorf("CAP identifier missing or has spaces, commas or reserved characters")
	case strings.TrimSpace(a.Sender) == "" || strings.ContainsAny(a.Sender, " ,<&"):
		return fmt.Errorf("CAP sender missing or has spaces, commas or reserved characters")
	case !Statuses[a.Status]:
		return fmt.Errorf("CAP status %q is not one of Actual, Exercise, System, Test, Draft", a.Status)
	case !MsgTypes[a.MsgType]:
		return fmt.Errorf("CAP msgType %q is not one of Alert, Update, Cancel, Ack, Error", a.MsgType)
	case !Scopes[a.Scope]:
		return fmt.Errorf("CAP scope %q is not one of Public, Restricted, Private", a.Scope)
	case (a.MsgType == "Update" || a.MsgType == "Cancel") && strings.TrimSpace(a.References) == "":
		return fmt.Errorf("a CAP %s must name the message it refers to (references)", a.MsgType)
	}
	if _, err := ParseCAPTime(a.Sent); err != nil {
		return fmt.Errorf("CAP sent time: %w", err)
	}
	for i, in := range a.Info {
		if len(in.Category) == 0 {
			return fmt.Errorf("info %d: at least one category", i+1)
		}
		for _, c := range in.Category {
			if !Categories[c] {
				return fmt.Errorf("info %d: category %q is not a CAP category", i+1, c)
			}
		}
		for _, rt := range in.ResponseType {
			if !ResponseTypes[rt] {
				return fmt.Errorf("info %d: responseType %q is not a CAP response type", i+1, rt)
			}
		}
		switch {
		case strings.TrimSpace(in.Event) == "":
			return fmt.Errorf("info %d: event is required", i+1)
		case !Urgencies[in.Urgency]:
			return fmt.Errorf("info %d: urgency %q", i+1, in.Urgency)
		case !Severities[in.Severity]:
			return fmt.Errorf("info %d: severity %q", i+1, in.Severity)
		case !Certainties[in.Certainty]:
			return fmt.Errorf("info %d: certainty %q", i+1, in.Certainty)
		}
		for _, t := range []string{in.Effective, in.Onset, in.Expires} {
			if t != "" {
				if _, err := ParseCAPTime(t); err != nil {
					return fmt.Errorf("info %d: %w", i+1, err)
				}
			}
		}
		for j, ar := range in.Area {
			if strings.TrimSpace(ar.AreaDesc) == "" {
				return fmt.Errorf("info %d area %d: areaDesc is required", i+1, j+1)
			}
			for _, p := range ar.Polygon {
				if _, err := ParseCAPPolygon(p); err != nil {
					return fmt.Errorf("info %d area %d: %w", i+1, j+1, err)
				}
			}
			for _, c := range ar.Circle {
				if _, err := ParseCAPCircle(c); err != nil {
					return fmt.Errorf("info %d area %d: %w", i+1, j+1, err)
				}
			}
		}
	}
	return nil
}

// Reference is one entry of CAP <references>: "sender,identifier,sent".
type Reference struct{ Sender, Identifier, Sent string }

// ParseReferences splits a CAP references element.
func ParseReferences(s string) []Reference {
	var out []Reference
	for _, f := range strings.Fields(s) {
		p := strings.Split(f, ",")
		if len(p) == 3 {
			out = append(out, Reference{p[0], p[1], p[2]})
		}
	}
	return out
}

// Marshal writes a CAP document with the XML declaration.
func (a *CAPAlert) Marshal() ([]byte, error) {
	body, err := xml.MarshalIndent(a, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), body...), nil
}
