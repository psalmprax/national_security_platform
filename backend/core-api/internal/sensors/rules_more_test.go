package sensors

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func reading(sensor, kind string, dt time.Duration, v float64) Detection {
	d := det(sensor, kind, dt, 0, 1)
	d.Value = f(v)
	return d
}

func TestAirQualityNeedsAnHourAboveTheLevel(t *testing.T) {
	r := Rules["air.pm25"]
	var history []Detection
	// Readings every 10 minutes at 140 µg/m³ (above 125.5).
	for i := 0; i < 6; i++ {
		history = append(history, reading("aq-1", "air.pm25", time.Duration(i)*10*time.Minute, 140))
	}
	at50 := reading("aq-1", "air.pm25", 50*time.Minute, 140)
	if d := Decide(r, at50, history[:5], SensorState{}); d.Action != ActionStore {
		t.Fatalf("50 minutes above the level opened: %s", d.Reason)
	}
	at60 := reading("aq-1", "air.pm25", 60*time.Minute, 140)
	if d := Decide(r, at60, history, SensorState{}); d.Action != ActionOpen {
		t.Fatalf("an hour above the level: %v (%s)", d.Action, d.Reason)
	}
	// A dip below the level restarts the hour.
	dipped := append([]Detection{}, history...)
	dipped[3] = reading("aq-1", "air.pm25", 30*time.Minute, 60)
	if d := Decide(r, at60, dipped, SensorState{}); d.Action != ActionStore {
		t.Fatalf("a dip did not restart the hour: %s", d.Reason)
	}
	// Silence for most of the hour cannot vouch for it.
	sparse := []Detection{history[0]}
	if d := Decide(r, at60, sparse, SensorState{}); d.Action != ActionStore {
		t.Fatalf("a 60-minute gap counted as an hour above: %s", d.Reason)
	}
	// The sensor's own threshold replaces the level.
	if d := Decide(r, reading("aq-1", "air.pm25", 60*time.Minute, 50), nil, SensorState{Threshold: f(45)}); d.Reason == "below level" {
		t.Fatalf("sensor threshold ignored: %s", d.Reason)
	}
	// Further readings join the open episode for hours, not 10 minutes.
	id := uuid.New()
	open := reading("aq-1", "air.pm25", 60*time.Minute, 140)
	open.AlertID = &id
	later := reading("aq-1", "air.pm25", 85*time.Minute, 150)
	if d := Decide(r, later, []Detection{open}, SensorState{}); d.Action != ActionAttach {
		t.Fatalf("a reading 25 minutes into the episode: %v", d.Action)
	}
}

func TestUnitsAreConverted(t *testing.T) {
	cases := []struct {
		kind, unit string
		in, want   float64
		ok         bool
	}{
		{"air.pm25", "µg/m³", 130, 130, true},
		{"air.pm25", "mg/m3", 0.13, 130, true},
		{"air.no2", "ppm", 0.7, 700, true},
		{"air.co", "ppb", 20000, 20, true},
		{"air.no2", "ug/m3", 1222.7, 650, true}, // 1222.7 × 24.45 / 46.01 ≈ 650 ppb
		{"air.pm25", "ppm", 1, 0, false},
		{"air.pm25", "", 99, 99, true},
		{"water.level", "m", 2, 2, true},
	}
	for _, c := range cases {
		got, ok := NormalizeUnit(c.kind, c.in, c.unit)
		if ok != c.ok || (ok && (got < c.want-0.5 || got > c.want+0.5)) {
			t.Errorf("%s %v %s: got %v %v, want %v %v", c.kind, c.in, c.unit, got, ok, c.want, c.ok)
		}
	}
}

func TestCameraEventsCorroborateAcrossFrames(t *testing.T) {
	r := Rules["camera.weapon"]
	first := det("cam-1", "camera.weapon", 0, 0, 0.9)
	if d := Decide(r, first, nil, SensorState{}); d.Action != ActionStore {
		t.Fatalf("one frame at 0.9 opened: %s", d.Reason)
	}
	second := det("cam-1", "camera.weapon", 3*time.Second, 0, 0.9)
	if d := Decide(r, second, []Detection{first}, SensorState{}); d.Action != ActionOpen {
		t.Fatalf("two frames from one camera within 10 s: %v (%s)", d.Action, d.Reason)
	}
	if d := Decide(r, det("cam-1", "camera.weapon", 0, 0, 0.98), nil, SensorState{}); d.Action != ActionOpen {
		t.Fatal("one frame at 0.98 should be enough")
	}
	if d := Decide(r, det("cam-1", "camera.weapon", 0, 0, 0.5), nil, SensorState{}); d.Action != ActionStore {
		t.Fatal("a weak detection counted")
	}
	// Crowd density uses its default level with hysteresis.
	crowd := Rules["camera.crowd_density"]
	if d := Decide(crowd, reading("cam-2", "camera.crowd_density", 0, 6), nil, SensorState{Armed: true}); d.Action != ActionOpen {
		t.Fatalf("6 people/m² did not open: %s", d.Reason)
	}
	if d := Decide(crowd, reading("cam-2", "camera.crowd_density", 0, 3), nil, SensorState{Armed: true}); d.Action != ActionStore {
		t.Fatal("3 people/m² opened")
	}
}

func TestFacesAndPlatesAreRefused(t *testing.T) {
	t.Setenv("NSP_LPR", "")
	if _, refused := Refused("camera.face_match"); !refused {
		t.Fatal("face recognition accepted")
	}
	if _, refused := Refused("camera.plate_match"); !refused {
		t.Fatal("plates accepted while licence-plate recognition is off")
	}
	t.Setenv("NSP_LPR", "on")
	if _, refused := Refused("camera.plate_match"); refused {
		t.Fatal("NSP_LPR=on ignored")
	}
	if _, refused := Refused("camera.face_match"); !refused {
		t.Fatal("NSP_LPR must never allow faces")
	}
}

func TestGeofenceBreachesAreReportedOnce(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		kind      string
		inside    bool
		wasInside *bool
		want      bool
	}{
		{"KEEP_IN", false, &yes, true},  // left the zone
		{"KEEP_IN", false, &no, false},  // still outside: already reported
		{"KEEP_IN", false, nil, true},   // first position, outside
		{"KEEP_IN", true, nil, false},   // first position, inside
		{"KEEP_OUT", true, &no, true},   // entered a restricted zone
		{"KEEP_OUT", true, &yes, false}, // still inside: already reported
		{"KEEP_OUT", false, nil, false},
	}
	for _, c := range cases {
		if got := GeofenceBreach(c.kind, c.inside, c.wasInside); got != c.want {
			t.Errorf("%s inside=%v was=%v: got %v", c.kind, c.inside, c.wasInside, got)
		}
	}
	if r := GeofenceRule("Port zone", "KEEP_OUT"); r.AlertType != "GEOFENCE_BREACH" || r.Label == "" {
		t.Fatalf("geofence rule %+v", r)
	}
}
