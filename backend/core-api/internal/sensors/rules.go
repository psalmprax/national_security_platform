package sensors

import (
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
)

// Rule says when detections of one kind open an incident.
type Rule struct {
	Kind      string
	AlertType string // incident type opened (alerts.alert_type)
	Priority  string // CRITICAL, URGENT or ROUTINE
	Label     string // plain name used in the incident text

	MinConf float64 // detections below this confidence are stored but never count

	// Corroboration: Corroborate distinct sensors within Window and RadiusM.
	// A single detection at SoloConf or above is enough on its own (0 = never).
	Corroborate int
	Window      time.Duration
	RadiusM     float64
	SoloConf    float64

	// Threshold rules compare the reading with the sensor's own threshold and
	// re-arm once it falls 10% below (hysteresis), so a level hovering at the
	// line opens one incident, not hundreds.
	Threshold bool
	// MinValue rules need the reading at or above this value (magnitude).
	MinValue float64

	ImpactRadiusM int
}

// Detections near an open sensor incident of the same type are added to it
// instead of opening another.
const (
	AttachWindow  = 10 * time.Minute
	AttachRadiusM = 1000.0
	RearmFraction = 0.9
)

// Rules for version 1 of the contract, keyed by kind.
var Rules = map[string]Rule{
	"panic.button":        {AlertType: "PANIC", Priority: "CRITICAL", Label: "Panic button pressed", Corroborate: 1, ImpactRadiusM: 200},
	"wearable.man_down":   {AlertType: "OFFICER_DOWN", Priority: "CRITICAL", Label: "Officer down alarm", Corroborate: 1, ImpactRadiusM: 200},
	"acoustic.gunshot":    {AlertType: "GUNFIRE", Priority: "CRITICAL", Label: "Gunfire detected", MinConf: 0.5, Corroborate: 2, Window: 3 * time.Second, RadiusM: 1000, SoloConf: 0.97, ImpactRadiusM: 500},
	"chem.gas":            {AlertType: "HAZMAT", Priority: "CRITICAL", Label: "Dangerous gas detected", MinConf: 0.8, Corroborate: 1, ImpactRadiusM: 1000},
	"chem.radiation":      {AlertType: "HAZMAT", Priority: "CRITICAL", Label: "Radiation detected", MinConf: 0.8, Corroborate: 1, ImpactRadiusM: 1000},
	"fire.smoke":          {AlertType: "FIRE", Priority: "URGENT", Label: "Smoke alarm", MinConf: 0.8, Corroborate: 1, ImpactRadiusM: 300},
	"fire.heat":           {AlertType: "FIRE", Priority: "URGENT", Label: "Heat alarm", MinConf: 0.8, Corroborate: 1, ImpactRadiusM: 300},
	"water.level":         {AlertType: "FLOOD", Priority: "URGENT", Label: "Water above flood threshold", Corroborate: 1, Threshold: true, ImpactRadiusM: 2000},
	"seismic.event":       {AlertType: "EARTHQUAKE", Priority: "CRITICAL", Label: "Earthquake", Corroborate: 1, MinValue: 4.5, ImpactRadiusM: 20000},
	"perimeter.intrusion": {AlertType: "INTRUSION", Priority: "URGENT", Label: "Perimeter intrusion", MinConf: 0.5, Corroborate: 2, Window: 30 * time.Second, RadiusM: 300, ImpactRadiusM: 200},
}

func init() {
	for k, r := range Rules {
		r.Kind = k
		Rules[k] = r
	}
}

// KindsFor returns every kind that opens alertType, sorted.
func KindsFor(alertType string) []string {
	var out []string
	for k, r := range Rules {
		if r.AlertType == alertType {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// Detection is one stored sensor event, as the rules see it.
type Detection struct {
	SensorID string
	EventID  string
	Kind     string
	At       time.Time
	Lat, Lon float64
	Conf     float64
	Value    *float64
	AlertID  *uuid.UUID
}

// Action is what an event leads to.
type Action int

const (
	ActionStore  Action = iota // keep the event; no incident (yet)
	ActionAttach               // add to an open incident
	ActionOpen                 // open a new incident
)

func (a Action) String() string {
	return [...]string{"store", "attach", "open"}[a]
}

// Decision is the outcome of Decide.
type Decision struct {
	Action  Action
	AlertID uuid.UUID   // incident to attach to
	Members []Detection // for Open: the earlier detections that corroborate it
	Reason  string
}

// SensorState is what a threshold rule needs about the sensor.
type SensorState struct {
	Threshold *float64
	Armed     bool
}

// Trips reports whether cur crosses the rule's gate on its own: confidence,
// threshold or minimum value. It does not consider corroboration.
func (r Rule) Trips(cur Detection, s SensorState) (bool, string) {
	if cur.Conf < r.MinConf {
		return false, "confidence below rule minimum"
	}
	if r.Threshold {
		if s.Threshold == nil || cur.Value == nil {
			return false, "no threshold set for this sensor"
		}
		if *cur.Value < *s.Threshold {
			return false, "below threshold"
		}
		if !s.Armed {
			return false, "threshold already reported; waiting to re-arm"
		}
	}
	if r.MinValue > 0 && (cur.Value == nil || *cur.Value < r.MinValue) {
		return false, "below minimum value"
	}
	return true, ""
}

// NextArmed is a threshold sensor's armed state after reading v.
func NextArmed(armed bool, threshold, v *float64) bool {
	if threshold == nil || v == nil {
		return armed
	}
	if *v >= *threshold {
		return false
	}
	if *v <= *threshold*RearmFraction {
		return true
	}
	return armed
}

// Decide applies rule r to the current detection, given recent detections
// near it (any sensor, kinds of the same incident type, excluding cur).
func Decide(r Rule, cur Detection, recent []Detection, s SensorState) Decision {
	ok, why := r.Trips(cur, s)
	if !ok {
		return Decision{Action: ActionStore, Reason: why}
	}

	// An open incident of the same type nearby takes the detection.
	var best *Detection
	for i := range recent {
		d := &recent[i]
		if d.AlertID == nil || absDur(cur.At.Sub(d.At)) > AttachWindow || DistanceM(cur.Lat, cur.Lon, d.Lat, d.Lon) > AttachRadiusM {
			continue
		}
		if Rules[d.Kind].AlertType != r.AlertType {
			continue
		}
		if best == nil || d.At.After(best.At) {
			best = d
		}
	}
	if best != nil {
		return Decision{Action: ActionAttach, AlertID: *best.AlertID, Reason: "added to open incident"}
	}

	if r.Corroborate <= 1 || (r.SoloConf > 0 && cur.Conf >= r.SoloConf) {
		return Decision{Action: ActionOpen, Reason: "rule met by one detection"}
	}

	sensors := map[string]bool{cur.SensorID: true}
	var members []Detection
	for _, d := range recent {
		if d.Kind != cur.Kind || d.AlertID != nil || d.Conf < r.MinConf {
			continue
		}
		if absDur(cur.At.Sub(d.At)) > r.Window || DistanceM(cur.Lat, cur.Lon, d.Lat, d.Lon) > r.RadiusM {
			continue
		}
		sensors[d.SensorID] = true
		members = append(members, d)
	}
	if len(sensors) >= r.Corroborate {
		return Decision{Action: ActionOpen, Members: members, Reason: "corroborated by nearby sensors"}
	}
	return Decision{Action: ActionStore, Reason: "waiting for corroboration"}
}

// SearchRadiusM and SearchBefore/After bound the query for recent detections.
func (r Rule) SearchRadiusM() float64 { return math.Max(r.RadiusM, AttachRadiusM) }
func (r Rule) SearchBefore() time.Duration {
	if r.Window > AttachWindow {
		return r.Window
	}
	return AttachWindow
}
func (r Rule) SearchAfter() time.Duration { return r.Window }

// DistanceM is the great-circle distance in metres.
func DistanceM(lat1, lon1, lat2, lon2 float64) float64 {
	const earth = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earth * math.Asin(math.Min(1, math.Sqrt(a)))
}

// BoundingBox returns lat/lon bounds that contain every point within m metres.
func BoundingBox(lat, lon, m float64) (minLat, maxLat, minLon, maxLon float64) {
	dLat := m / 111320.0
	c := math.Cos(lat * math.Pi / 180)
	dLon := 180.0
	if c > 1e-6 {
		dLon = math.Min(180, m/(111320.0*c))
	}
	return lat - dLat, lat + dLat, lon - dLon, lon + dLon
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
