package sensors

import (
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
)

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// Ikeja, Lagos; ~111 m per 0.001° of latitude.
const lat0, lon0 = 6.6018, 3.3515

func det(sensor, kind string, dt time.Duration, dLat, conf float64) Detection {
	return Detection{SensorID: sensor, EventID: sensor + dt.String(), Kind: kind, At: t0.Add(dt), Lat: lat0 + dLat, Lon: lon0, Conf: conf}
}

func f(v float64) *float64 { return &v }

func TestGunfireNeedsTwoSensorsOrVeryHighConfidence(t *testing.T) {
	r := Rules["acoustic.gunshot"]
	first := det("ac-1", "acoustic.gunshot", 0, 0, 0.9)

	if d := Decide(r, first, nil, SensorState{}); d.Action != ActionStore {
		t.Fatalf("single detection at 0.9: %v (%s), want store", d.Action, d.Reason)
	}

	second := det("ac-2", "acoustic.gunshot", 2*time.Second, 0.004, 0.8) // ~450 m away
	d := Decide(r, second, []Detection{first}, SensorState{})
	if d.Action != ActionOpen || len(d.Members) != 1 || d.Members[0].SensorID != "ac-1" {
		t.Fatalf("two sensors within 3 s and 1 km: %+v", d)
	}

	sameSensor := det("ac-1", "acoustic.gunshot", time.Second, 0, 0.9)
	if d := Decide(r, sameSensor, []Detection{first}, SensorState{}); d.Action != ActionStore {
		t.Fatalf("one sensor twice must not corroborate itself: %v", d.Action)
	}

	far := det("ac-3", "acoustic.gunshot", time.Second, 0.02, 0.9) // ~2.2 km
	if d := Decide(r, far, []Detection{first}, SensorState{}); d.Action != ActionStore {
		t.Fatalf("sensor 2 km away: %v", d.Action)
	}

	late := det("ac-2", "acoustic.gunshot", 10*time.Second, 0.001, 0.9)
	if d := Decide(r, late, []Detection{first}, SensorState{}); d.Action != ActionStore {
		t.Fatalf("detections 10 s apart: %v", d.Action)
	}

	weak := det("ac-2", "acoustic.gunshot", time.Second, 0.001, 0.3)
	if d := Decide(r, weak, []Detection{first}, SensorState{}); d.Action != ActionStore {
		t.Fatalf("low-confidence detection: %v", d.Action)
	}

	solo := det("ac-1", "acoustic.gunshot", 0, 0, 0.98)
	if d := Decide(r, solo, nil, SensorState{}); d.Action != ActionOpen {
		t.Fatalf("single detection at 0.98: %v", d.Action)
	}
}

func TestDetectionsJoinAnOpenIncidentNearby(t *testing.T) {
	r := Rules["acoustic.gunshot"]
	alert := uuid.New()
	opened := det("ac-1", "acoustic.gunshot", 0, 0, 0.98)
	opened.AlertID = &alert

	next := det("ac-2", "acoustic.gunshot", 4*time.Minute, 0.003, 0.99)
	d := Decide(r, next, []Detection{opened}, SensorState{})
	if d.Action != ActionAttach || d.AlertID != alert {
		t.Fatalf("detection 4 min later nearby: %+v", d)
	}

	afterWindow := det("ac-2", "acoustic.gunshot", 11*time.Minute, 0.003, 0.99)
	if d := Decide(r, afterWindow, []Detection{opened}, SensorState{}); d.Action != ActionOpen {
		t.Fatalf("detection 11 min later: %v", d.Action)
	}

	// A smoke alarm next to an open gunfire incident is a different incident.
	smoke := det("sm-1", "fire.smoke", time.Minute, 0, 0.95)
	if d := Decide(Rules["fire.smoke"], smoke, []Detection{opened}, SensorState{}); d.Action != ActionOpen {
		t.Fatalf("different incident type: %v", d.Action)
	}

	// Gas and radiation both open HAZMAT, so one joins the other.
	gas := det("gas-1", "chem.gas", 0, 0, 0.9)
	gas.AlertID = &alert
	rad := det("rad-1", "chem.radiation", time.Minute, 0.001, 0.9)
	if d := Decide(Rules["chem.radiation"], rad, []Detection{gas}, SensorState{}); d.Action != ActionAttach {
		t.Fatalf("radiation next to open hazmat: %v", d.Action)
	}
}

func TestPanicButtonOpensOnEveryPressButJoinsRepeatPresses(t *testing.T) {
	r := Rules["panic.button"]
	press := det("pb-1", "panic.button", 0, 0, 1)
	if d := Decide(r, press, nil, SensorState{}); d.Action != ActionOpen {
		t.Fatalf("panic press: %v", d.Action)
	}
	alert := uuid.New()
	press.AlertID = &alert
	again := det("pb-1", "panic.button", 30*time.Second, 0, 1)
	if d := Decide(r, again, []Detection{press}, SensorState{}); d.Action != ActionAttach {
		t.Fatalf("second press 30 s later: %v", d.Action)
	}
}

func TestWaterLevelThresholdWithHysteresis(t *testing.T) {
	r := Rules["water.level"]
	threshold := f(3.0)
	armed := true
	opens := 0
	for i, level := range []float64{2.0, 2.9, 3.1, 3.4, 2.95, 3.2, 2.6, 3.05} {
		cur := det("wl-1", "water.level", time.Duration(i)*time.Hour, 0, 1)
		cur.Value = f(level)
		d := Decide(r, cur, nil, SensorState{Threshold: threshold, Armed: armed})
		if d.Action == ActionOpen {
			opens++
		}
		armed = NextArmed(armed, threshold, cur.Value)
	}
	// Opens at 3.1; 3.4 and 3.2 are the same flood (not re-armed: 2.95 is
	// above 2.7); re-arms at 2.6; opens again at 3.05.
	if opens != 2 {
		t.Fatalf("flood incidents opened = %d, want 2", opens)
	}

	noThreshold := det("wl-2", "water.level", 0, 0, 1)
	noThreshold.Value = f(9)
	if d := Decide(r, noThreshold, nil, SensorState{Armed: true}); d.Action != ActionStore {
		t.Fatalf("sensor without threshold: %v", d.Action)
	}
}

func TestEarthquakeMinimumMagnitude(t *testing.T) {
	r := Rules["seismic.event"]
	small := det("sz-1", "seismic.event", 0, 0, 1)
	small.Value = f(3.9)
	if d := Decide(r, small, nil, SensorState{}); d.Action != ActionStore {
		t.Fatalf("magnitude 3.9: %v", d.Action)
	}
	big := det("sz-1", "seismic.event", 0, 0, 1)
	big.Value = f(5.2)
	if d := Decide(r, big, nil, SensorState{}); d.Action != ActionOpen {
		t.Fatalf("magnitude 5.2: %v", d.Action)
	}
}

func TestEveryRuleIsComplete(t *testing.T) {
	for k, r := range Rules {
		if r.Kind != k || r.AlertType == "" || r.Label == "" || r.Corroborate < 1 || r.ImpactRadiusM <= 0 {
			t.Errorf("rule %s incomplete: %+v", k, r)
		}
		switch r.Priority {
		case "CRITICAL", "URGENT", "ROUTINE":
		default:
			t.Errorf("rule %s priority %q", k, r.Priority)
		}
		if r.Corroborate > 1 && (r.Window <= 0 || r.RadiusM <= 0) {
			t.Errorf("rule %s corroborates without a window or radius", k)
		}
		if !kindRe.MatchString(k) {
			t.Errorf("rule kind %q does not match the kind format", k)
		}
	}
	if got := KindsFor("HAZMAT"); len(got) != 2 || got[0] != "chem.gas" || got[1] != "chem.radiation" {
		t.Fatalf("KindsFor(HAZMAT) = %v", got)
	}
}

func TestDistanceAndBoundingBox(t *testing.T) {
	// Lagos (Ikeja) to Abuja is about 530 km.
	if d := DistanceM(6.6018, 3.3515, 9.0765, 7.3986); math.Abs(d-530000) > 15000 {
		t.Fatalf("Lagos–Abuja = %.0f m", d)
	}
	if d := DistanceM(lat0, lon0, lat0+0.001, lon0); math.Abs(d-111) > 2 {
		t.Fatalf("0.001° latitude = %.1f m", d)
	}
	minLat, maxLat, minLon, maxLon := BoundingBox(lat0, lon0, 1000)
	for _, p := range [][2]float64{{lat0 + 0.0089, lon0}, {lat0, lon0 + 0.009}, {lat0 - 0.0089, lon0 - 0.009}} {
		if DistanceM(lat0, lon0, p[0], p[1]) <= 1000 && (p[0] < minLat || p[0] > maxLat || p[1] < minLon || p[1] > maxLon) {
			t.Fatalf("point %v within 1 km falls outside the box", p)
		}
	}
	// Near the poles the box widens to all longitudes rather than dividing by zero.
	if _, _, a, b := BoundingBox(90, 0, 1000); a != -180 || b != 180 {
		t.Fatalf("polar box lon = %v..%v", a, b)
	}
}
