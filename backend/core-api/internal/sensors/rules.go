package sensors

import (
	"math"
	"os"
	"sort"
	"strings"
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

	// Level rules need the reading at or above the sensor's own threshold
	// or, when it has none, Level (in Unit), held for Sustain: every reading
	// from the sensor over at least that long at or above it.
	Level   float64
	Unit    string
	Sustain time.Duration

	// CountEvents corroborates by detections rather than distinct sensors:
	// one camera seeing the same thing in consecutive frames counts.
	CountEvents bool

	// AttachFor overrides AttachWindow for slow-reporting sensors, so an
	// episode that lasts hours stays one incident.
	AttachFor time.Duration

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

	// Vehicle and vessel trackers. Positions move the linked asset and are
	// checked against geofences (GeofenceBreach); these kinds open incidents.
	"tracker.panic":  {AlertType: "PANIC", Priority: "CRITICAL", Label: "Panic button pressed on a tracked vehicle", Corroborate: 1, ImpactRadiusM: 500},
	"tracker.tamper": {AlertType: "TRACKER_TAMPER", Priority: "URGENT", Label: "Tracker tampered with (power cut, jamming or removal)", MinConf: 0.8, Corroborate: 1, ImpactRadiusM: 2000},
	"crash.impact":   {AlertType: "ROAD_CRASH", Priority: "URGENT", Label: "Vehicle crash detected", MinConf: 0.8, Corroborate: 1, ImpactRadiusM: 300},

	// Air quality: the start of the US AQI "Very Unhealthy" band (AQI 201,
	// 40 CFR 58 Appendix G as revised in 2024), held for an hour. A sensor's
	// own threshold replaces the level, in the same unit.
	"air.pm25": {AlertType: "AIR_QUALITY", Priority: "URGENT", Label: "Fine particles (PM2.5) very unhealthy for an hour", Corroborate: 1, Level: 125.5, Unit: "ug/m3", Sustain: time.Hour, AttachFor: 3 * time.Hour, ImpactRadiusM: 3000},
	"air.pm10": {AlertType: "AIR_QUALITY", Priority: "URGENT", Label: "Coarse particles (PM10) very unhealthy for an hour", Corroborate: 1, Level: 355, Unit: "ug/m3", Sustain: time.Hour, AttachFor: 3 * time.Hour, ImpactRadiusM: 3000},
	"air.o3":   {AlertType: "AIR_QUALITY", Priority: "URGENT", Label: "Ozone very unhealthy for an hour", Corroborate: 1, Level: 205, Unit: "ppb", Sustain: time.Hour, AttachFor: 3 * time.Hour, ImpactRadiusM: 5000},
	"air.no2":  {AlertType: "AIR_QUALITY", Priority: "URGENT", Label: "Nitrogen dioxide very unhealthy for an hour", Corroborate: 1, Level: 650, Unit: "ppb", Sustain: time.Hour, AttachFor: 3 * time.Hour, ImpactRadiusM: 3000},
	"air.so2":  {AlertType: "AIR_QUALITY", Priority: "URGENT", Label: "Sulphur dioxide very unhealthy for an hour", Corroborate: 1, Level: 305, Unit: "ppb", Sustain: time.Hour, AttachFor: 3 * time.Hour, ImpactRadiusM: 3000},
	"air.co":   {AlertType: "AIR_QUALITY", Priority: "URGENT", Label: "Carbon monoxide very unhealthy for an hour", Corroborate: 1, Level: 15.5, Unit: "ppm", Sustain: time.Hour, AttachFor: 3 * time.Hour, ImpactRadiusM: 2000},

	// Camera analytics: events computed on the camera, never video or faces.
	"camera.fire":          {AlertType: "FIRE", Priority: "URGENT", Label: "Fire seen by a camera", MinConf: 0.8, Corroborate: 2, CountEvents: true, Window: 20 * time.Second, RadiusM: 300, SoloConf: 0.95, ImpactRadiusM: 300},
	"camera.smoke":         {AlertType: "FIRE", Priority: "URGENT", Label: "Smoke seen by a camera", MinConf: 0.8, Corroborate: 2, CountEvents: true, Window: 20 * time.Second, RadiusM: 300, SoloConf: 0.95, ImpactRadiusM: 300},
	"camera.weapon":        {AlertType: "WEAPON", Priority: "CRITICAL", Label: "Weapon seen by a camera", MinConf: 0.85, Corroborate: 2, CountEvents: true, Window: 10 * time.Second, RadiusM: 200, SoloConf: 0.97, ImpactRadiusM: 300},
	"camera.intrusion":     {AlertType: "INTRUSION", Priority: "URGENT", Label: "Person in a restricted area, seen by a camera", MinConf: 0.7, Corroborate: 2, CountEvents: true, Window: 30 * time.Second, RadiusM: 300, ImpactRadiusM: 200},
	"camera.crowd_density": {AlertType: "CROWD", Priority: "URGENT", Label: "Dangerous crowd density", Corroborate: 1, Threshold: true, Level: 5, Unit: "persons/m2", ImpactRadiusM: 500},
	"camera.plate_match":   {AlertType: "WATCHLIST_VEHICLE", Priority: "URGENT", Label: "Vehicle on a watchlist seen by a camera", MinConf: 0.9, Corroborate: 1, ImpactRadiusM: 1000},
}

// Refused says why a kind is never accepted, whatever the device. Face
// recognition of the public is never done; licence plates only where the
// country's law allows it and NSP_LPR=on says so. Refused events are not
// stored at all, so no plate or face data is kept.
func Refused(kind string) (string, bool) {
	k := strings.ToLower(kind)
	switch {
	case strings.HasPrefix(k, "camera.face"):
		return "face recognition is not used on this platform", true
	case strings.HasPrefix(k, "camera.plate") && !strings.EqualFold(os.Getenv("NSP_LPR"), "on"):
		return "licence-plate recognition is off in this deployment (NSP_LPR)", true
	}
	return "", false
}

// Units the air-quality rules convert between. Gases at 25 °C and 1 atm
// (EPA's convention): ppb = µg/m³ × 24.45 / molecular weight.
var molecularWeight = map[string]float64{"air.o3": 48.00, "air.no2": 46.01, "air.so2": 64.07, "air.co": 28.01}

// NormalizeUnit converts a reading of kind into the rule's unit. It reports
// false when the unit is unknown or cannot be converted; a reading with no
// unit is taken to be in the rule's unit already.
func NormalizeUnit(kind string, v float64, unit string) (float64, bool) {
	r, ok := Rules[kind]
	if !ok || r.Unit == "" {
		return v, true
	}
	u := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(unit), "³", "3"), " ", ""))
	u = strings.NewReplacer("µ", "u", "μ", "u").Replace(u)
	if u == "" || u == r.Unit {
		return v, true
	}
	switch {
	case r.Unit == "ug/m3" && u == "mg/m3":
		return v * 1000, true
	case r.Unit == "ppb" && u == "ppm":
		return v * 1000, true
	case r.Unit == "ppm" && u == "ppb":
		return v / 1000, true
	}
	if mw, ok := molecularWeight[kind]; ok {
		var ppb float64
		switch u {
		case "ug/m3":
			ppb = v * 24.45 / mw
		case "mg/m3":
			ppb = v * 1000 * 24.45 / mw
		default:
			return 0, false
		}
		if r.Unit == "ppm" {
			return ppb / 1000, true
		}
		return ppb, true
	}
	if r.Unit == "persons/m2" && (u == "persons/m^2" || u == "people/m2" || u == "p/m2") {
		return v, true
	}
	return 0, false
}

// level is the reading a Level or Threshold rule compares with.
func (r Rule) level(s SensorState) *float64 {
	if s.Threshold != nil {
		return s.Threshold
	}
	if r.Level > 0 {
		l := r.Level
		return &l
	}
	return nil
}

func (r Rule) attachWindow() time.Duration {
	if r.AttachFor > AttachWindow {
		return r.AttachFor
	}
	return AttachWindow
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
		lvl := r.level(s)
		if lvl == nil || cur.Value == nil {
			return false, "no threshold set for this sensor"
		}
		if *cur.Value < *lvl {
			return false, "below threshold"
		}
		if !s.Armed {
			return false, "threshold already reported; waiting to re-arm"
		}
	}
	if r.Sustain > 0 {
		lvl := r.level(s)
		if lvl == nil || cur.Value == nil || *cur.Value < *lvl {
			return false, "below level"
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
		if d.AlertID == nil || absDur(cur.At.Sub(d.At)) > r.attachWindow() || DistanceM(cur.Lat, cur.Lon, d.Lat, d.Lon) > AttachRadiusM {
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

	if r.Sustain > 0 {
		if held := heldFor(r, cur, recent, *r.level(s)); held < r.Sustain {
			return Decision{Action: ActionStore, Reason: "above level, not yet for " + r.Sustain.String()}
		}
	}

	if r.Corroborate <= 1 || (r.SoloConf > 0 && cur.Conf >= r.SoloConf) {
		return Decision{Action: ActionOpen, Reason: "rule met by one detection"}
	}

	sensors := map[string]bool{cur.SensorID: true}
	count := 1
	var members []Detection
	for _, d := range recent {
		if d.Kind != cur.Kind || d.AlertID != nil || d.Conf < r.MinConf {
			continue
		}
		if absDur(cur.At.Sub(d.At)) > r.Window || DistanceM(cur.Lat, cur.Lon, d.Lat, d.Lon) > r.RadiusM {
			continue
		}
		sensors[d.SensorID] = true
		count++
		members = append(members, d)
	}
	if r.CountEvents && count >= r.Corroborate {
		return Decision{Action: ActionOpen, Members: members, Reason: "seen in consecutive detections"}
	}
	if len(sensors) >= r.Corroborate {
		return Decision{Action: ActionOpen, Members: members, Reason: "corroborated by nearby sensors"}
	}
	return Decision{Action: ActionStore, Reason: "waiting for corroboration"}
}

// heldFor is how long the sensor's readings have stayed at or above lvl,
// ending with cur. A gap longer than half of Sustain breaks the run: a
// sensor that was silent cannot vouch for the time it said nothing.
func heldFor(r Rule, cur Detection, recent []Detection, lvl float64) time.Duration {
	var own []Detection
	for _, d := range recent {
		if d.SensorID == cur.SensorID && d.Kind == cur.Kind && !d.At.After(cur.At) {
			own = append(own, d)
		}
	}
	sort.Slice(own, func(i, j int) bool { return own[i].At.After(own[j].At) })
	start, last := cur.At, cur.At
	for _, d := range own {
		if d.Value == nil || *d.Value < lvl || last.Sub(d.At) > r.Sustain/2 {
			break
		}
		start, last = d.At, d.At
	}
	return cur.At.Sub(start)
}

// SearchRadiusM and SearchBefore/After bound the query for recent detections.
func (r Rule) SearchRadiusM() float64 { return math.Max(r.RadiusM, AttachRadiusM) }
func (r Rule) SearchBefore() time.Duration {
	d := r.attachWindow()
	if r.Window > d {
		d = r.Window
	}
	if r.Sustain+r.Sustain/2 > d {
		d = r.Sustain + r.Sustain/2
	}
	return d
}

// GeofenceBreach reports whether a tracker's position breaks a geofence:
// leaving a KEEP_IN zone, or entering a KEEP_OUT one. wasInside is the
// tracker's last known state for that zone (nil when never seen), so a
// tracker already outside a keep-in zone is reported once, not at every
// position.
func GeofenceBreach(kind string, inside bool, wasInside *bool) bool {
	switch kind {
	case "KEEP_IN":
		return !inside && (wasInside == nil || *wasInside)
	case "KEEP_OUT":
		return inside && (wasInside == nil || !*wasInside)
	}
	return false
}

// GeofenceRule is the rule a breach opens an incident under.
func GeofenceRule(zone, kind string) Rule {
	label := "Tracked vehicle left its permitted area " + zone
	if kind == "KEEP_OUT" {
		label = "Tracked vehicle entered restricted area " + zone
	}
	return Rule{Kind: "tracker.geofence", AlertType: "GEOFENCE_BREACH", Priority: "URGENT", Label: label, Corroborate: 1, ImpactRadiusM: 1000}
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
