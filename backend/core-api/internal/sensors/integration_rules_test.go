package sensors

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
)

func ingestAt(t *testing.T, st *PGStore, s *Sensor, eid, kind string, at time.Time, lat, lon float64, val *float64) *EventResult {
	t.Helper()
	conf := 1.0
	p := &Payload{V: 1, EID: eid, SID: s.ID, Ten: s.Tenant, TS: at, Kind: kind, Conf: &conf, Lat: &lat, Lon: &lon, Val: val}
	d := Detection{SensorID: s.ID, EventID: eid, Kind: kind, At: at, Lat: lat, Lon: lon, Conf: conf, Value: val}
	var r *Rule
	if rule, ok := Rules[kind]; ok {
		r = &rule
	}
	res, err := st.IngestEvent(context.Background(), s, d, p, r, signedEnvelope(s, p))
	if err != nil {
		t.Fatalf("ingest %s: %v", eid, err)
	}
	return res
}

func TestPGStoreTrackersMoveAssetsAndBreakGeofences(t *testing.T) {
	st := requireDB(t)
	ctx := context.Background()
	assetID := uuid.New()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO assets (id, name, type) VALUES ($1, 'IT patrol boat', 'PATROL_VEHICLE')`, assetID); err != nil {
		t.Fatal(err)
	}
	id := uniq("it-trk")
	if _, _, err := st.Register(ctx, Registration{ID: id, Tenant: "ng", DeviceClass: "vehicle_tracker", Name: "IT tracker", AssetID: &assetID}, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	s, err := st.Sensor(ctx, id)
	if err != nil || s.AssetID == nil || *s.AssetID != assetID {
		t.Fatalf("tracker not linked to its asset: %+v %v", s, err)
	}

	// A restricted zone (500 m around a point) for this tracker only, and
	// a permitted zone (20 km) it must stay in.
	port := Circle{Lat: lat0 + 0.05, Lon: lon0, RadiusM: 500}
	keepOut, err := st.CreateGeofence(ctx, GeofenceInput{Name: uniq("IT port"), Kind: "KEEP_OUT", Circle: &port, SensorIDs: []string{id}}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	region := Circle{Lat: lat0, Lon: lon0, RadiusM: 20000}
	keepIn, err := st.CreateGeofence(ctx, GeofenceInput{Name: uniq("IT patrol area"), Kind: "KEEP_IN", Circle: &region, SensorIDs: []string{id}}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateGeofence(ctx, GeofenceInput{Name: keepIn.Name, Kind: "KEEP_IN", Circle: &region}, uuid.Nil); err == nil {
		t.Fatal("a second geofence with the same name was accepted")
	}

	now := time.Now().UTC().Add(-time.Minute).Truncate(time.Millisecond)
	if r := ingestAt(t, st, s, "p1", "tracker.position", now, lat0, lon0, nil); r.Alert != nil {
		t.Fatalf("a position inside the patrol area and outside the port opened %s", r.Alert.AlertType)
	}
	var lat, lon float64
	if err := db.Pool.QueryRow(ctx, `SELECT ST_Y(location), ST_X(location) FROM assets WHERE id = $1`, assetID).Scan(&lat, &lon); err != nil || lat != lat0 || lon != lon0 {
		t.Fatalf("the asset did not move with its tracker: %v,%v %v", lat, lon, err)
	}
	r := ingestAt(t, st, s, "p2", "tracker.position", now.Add(time.Second), port.Lat, port.Lon, nil)
	if r.Alert == nil || r.Alert.AlertType != "GEOFENCE_BREACH" || r.Alert.LocationSource != "SENSOR" {
		t.Fatalf("entering the port did not open a geofence breach: %+v", r.Decision)
	}
	if r := ingestAt(t, st, s, "p3", "tracker.position", now.Add(2*time.Second), port.Lat, port.Lon+0.001, nil); r.Alert != nil {
		t.Fatal("staying in the port opened a second incident")
	}
	if r := ingestAt(t, st, s, "p4", "tracker.position", now.Add(3*time.Second), lat0, lon0, nil); r.Alert != nil {
		t.Fatal("leaving the restricted zone opened an incident")
	}
	far := lat0 + 0.5 // ~55 km: out of the patrol area
	r = ingestAt(t, st, s, "p5", "tracker.position", now.Add(4*time.Second), far, lon0, nil)
	if r.Alert == nil || r.Alert.AlertType != "GEOFENCE_BREACH" {
		t.Fatalf("leaving the patrol area did not open a breach: %+v", r.Decision)
	}
	if r := ingestAt(t, st, s, "p6", "tracker.position", now.Add(5*time.Second), far+0.01, lon0, nil); r.Alert != nil {
		t.Fatal("staying outside the patrol area opened a second incident")
	}
	// A tamper alarm opens its own incident.
	if r := ingestAt(t, st, s, "t1", "tracker.tamper", now.Add(6*time.Second), far, lon0, nil); r.Alert == nil || r.Alert.AlertType != "TRACKER_TAMPER" {
		t.Fatalf("tamper alarm: %+v", r.Decision)
	}

	list, err := st.Geofences(ctx, "ng")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, g := range list {
		if g.ID == keepOut.ID || g.ID == keepIn.ID {
			found++
			if len(g.Area) < 20 {
				t.Fatalf("geofence area not returned as GeoJSON: %s", g.Area)
			}
		}
	}
	if found != 2 {
		t.Fatalf("listed %d of the 2 geofences", found)
	}
	for _, g := range []*Geofence{keepOut, keepIn} {
		if err := st.DeleteGeofence(ctx, g.ID, uuid.Nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.DeleteGeofence(ctx, keepIn.ID, uuid.Nil); err != ErrUnknownGeofence {
		t.Fatalf("deleting twice: %v", err)
	}
	// Unlinking the asset.
	empty := ""
	if s2, err := st.Apply(ctx, id, Update{AssetID: &empty}, uuid.Nil); err != nil || s2.AssetID != nil {
		t.Fatalf("unlink asset: %+v %v", s2, err)
	}
}

func TestPGStoreAirQualityOpensAfterAnHour(t *testing.T) {
	st := requireDB(t)
	s := register(t, st, uniq("it-aq"), "air_quality", 0.2, nil)
	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	var opened *EventResult
	for i := 0; i <= 7; i++ {
		r := ingest(t, st, s, uniq("aq"), "air.pm25", start.Add(time.Duration(i)*10*time.Minute), 1, f(150))
		switch {
		case i < 6 && r.Alert != nil:
			t.Fatalf("opened after %d minutes", i*10)
		case i == 6:
			if r.Alert == nil || r.Alert.AlertType != "AIR_QUALITY" {
				t.Fatalf("an hour at 150 µg/m³ did not open: %+v", r.Decision)
			}
			opened = r
		case i == 7 && (r.Alert != nil || r.Decision.Action != ActionAttach || r.Decision.AlertID != opened.Alert.ID):
			t.Fatalf("the episode's next reading: %+v", r.Decision)
		}
	}
}
