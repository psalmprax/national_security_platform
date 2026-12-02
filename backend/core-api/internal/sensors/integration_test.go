package sensors

// Integration tests against a real CockroachDB and a real NATS server. They
// run when the environment names them (CI starts both in containers):
//
//	NSP_TEST_DATABASE_URL=postgresql://root@localhost:26257/defaultdb?sslmode=disable
//	NSP_TEST_NATS_URL=nats://core:<password>@localhost:4222

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/mq"
)

var dbOnce sync.Once
var dbErr error

func requireDB(t *testing.T) *PGStore {
	t.Helper()
	url := os.Getenv("NSP_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NSP_TEST_DATABASE_URL not set")
	}
	dbOnce.Do(func() {
		os.Setenv("DATABASE_URL", url)
		if dbErr = db.RunMigrations(); dbErr != nil {
			return
		}
		dbErr = db.InitDB()
	})
	if dbErr != nil {
		// One line, so CI annotations show the database's own message.
		msg := strings.Join(strings.Fields(dbErr.Error()), " ")
		if len(msg) > 900 {
			msg = msg[:300] + " … " + msg[len(msg)-600:]
		}
		t.Fatalf("database: %s", msg)
	}
	return &PGStore{Pool: db.Pool, Tenant: "ng"}
}

func uniq(prefix string) string { return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano()%1e12) }

func register(t *testing.T, st *PGStore, id, class string, dLat float64, threshold *float64) *Sensor {
	t.Helper()
	s, secret, err := st.Register(context.Background(), Registration{
		ID: id, Tenant: "ng", DeviceClass: class, Name: "Test " + id, Latitude: f(lat0 + dLat), Longitude: f(lon0), Threshold: threshold,
	}, uuid.Nil)
	if err != nil {
		t.Fatalf("register %s: %v", id, err)
	}
	if len(secret) != 64 {
		t.Fatalf("secret %q is not 32 hex bytes", secret)
	}
	full, err := st.Sensor(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(full.Secret) != secret {
		t.Fatal("stored secret does not decrypt to the one issued")
	}
	if s.Status != StatusActive || !s.Armed {
		t.Fatalf("new sensor = %+v", s)
	}
	return full
}

func ingest(t *testing.T, st *PGStore, s *Sensor, eid, kind string, at time.Time, conf float64, val *float64) *EventResult {
	t.Helper()
	p := &Payload{V: 1, EID: eid, SID: s.ID, Ten: s.Tenant, TS: at, Kind: kind, Conf: &conf, Val: val}
	d := Detection{SensorID: s.ID, EventID: eid, Kind: kind, At: at, Lat: *s.Latitude, Lon: *s.Longitude, Conf: conf, Value: val}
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

// signedEnvelope signs p as the sensor would.
func signedEnvelope(s *Sensor, p *Payload) []byte {
	body, _ := json.Marshal(p)
	raw, _ := json.Marshal(Sign(body, s.Secret))
	return raw
}

func TestPGStoreGunfireLifecycle(t *testing.T) {
	st := requireDB(t)
	ctx := context.Background()
	a := register(t, st, uniq("it-ac-a"), "acoustic", 0, nil)
	b := register(t, st, uniq("it-ac-b"), "acoustic", 0.003, nil)
	c := register(t, st, uniq("it-ac-c"), "acoustic", 0.005, nil)
	now := time.Now().UTC().Truncate(time.Millisecond)

	if r := ingest(t, st, a, "g1", "acoustic.gunshot", now, 0.9, nil); r.Alert != nil || r.Decision.Action != ActionStore {
		t.Fatalf("first detection: %+v", r.Decision)
	}
	if r := ingest(t, st, a, "g1", "acoustic.gunshot", now, 0.9, nil); !r.Duplicate {
		t.Fatal("repeated eid was stored twice")
	}
	r := ingest(t, st, b, "g2", "acoustic.gunshot", now.Add(time.Second), 0.85, nil)
	if r.Alert == nil {
		t.Fatalf("second sensor did not open an incident: %+v", r.Decision)
	}
	alertID := r.Alert.ID

	// The incident is stored without a reporting user and reads back through
	// the dashboard query.
	var userID *uuid.UUID
	var source, class string
	if err := st.Pool.QueryRow(ctx, `SELECT user_id, location_source, classification_level FROM alerts WHERE id = $1`, alertID).Scan(&userID, &source, &class); err != nil {
		t.Fatal(err)
	}
	if userID != nil || source != "SENSOR" || class != "SECRET" {
		t.Fatalf("stored incident: user=%v source=%s class=%s", userID, source, class)
	}
	recent, err := db.GetRecentAlerts(ctx, 50, "TOP_SECRET")
	if err != nil {
		t.Fatalf("dashboard query with a sensor incident: %v", err)
	}
	found := false
	for _, x := range recent {
		found = found || x.ID == alertID
	}
	if !found {
		t.Fatal("sensor incident missing from recent alerts")
	}

	if r := ingest(t, st, c, "g3", "acoustic.gunshot", now.Add(2*time.Minute), 0.95, nil); r.Decision.Action != ActionAttach || r.Decision.AlertID != alertID {
		t.Fatalf("third sensor: %+v", r.Decision)
	}
	var linked int
	if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM sensor_events WHERE alert_id = $1`, alertID).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	if linked != 3 {
		t.Fatalf("linked detections = %d, want 3", linked)
	}
	var audits int
	if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE entity_id = $1 AND action = 'SENSOR_INCIDENT' AND actor_id IS NULL`, alertID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("audit entries = %d, want 1", audits)
	}

	events, err := st.Events(ctx, a.ID, 10)
	if err != nil || len(events) != 1 || events[0].AlertID == nil || *events[0].AlertID != alertID {
		t.Fatalf("events = %+v, %v", events, err)
	}
}

func TestPGStoreSimultaneousDetectionsOpenOneIncident(t *testing.T) {
	st := requireDB(t)
	var sensors []*Sensor
	for i := 0; i < 4; i++ {
		sensors = append(sensors, register(t, st, uniq(fmt.Sprintf("it-sim-%d", i)), "acoustic", 0.05+float64(i)*0.001, nil))
	}
	now := time.Now().UTC()
	var wg sync.WaitGroup
	results := make([]*EventResult, len(sensors))
	errs := make([]error, len(sensors))
	rule := Rules["acoustic.gunshot"]
	for i, s := range sensors {
		wg.Add(1)
		go func(i int, s *Sensor) {
			defer wg.Done()
			at, conf := now.Add(time.Duration(i)*100*time.Millisecond), 0.9
			p := &Payload{V: 1, EID: "sim", SID: s.ID, Ten: s.Tenant, TS: at, Kind: rule.Kind, Conf: &conf}
			d := Detection{SensorID: s.ID, EventID: "sim", Kind: rule.Kind, At: at, Lat: *s.Latitude, Lon: *s.Longitude, Conf: conf}
			results[i], errs[i] = st.IngestEvent(context.Background(), s, d, p, &rule, signedEnvelope(s, p))
		}(i, s)
	}
	wg.Wait()
	opened := map[uuid.UUID]bool{}
	for i, r := range results {
		if errs[i] != nil {
			t.Fatalf("sensor %d: %v", i, errs[i])
		}
		if r.Alert != nil {
			opened[r.Alert.ID] = true
		}
	}
	if len(opened) != 1 {
		t.Fatalf("simultaneous detections opened %d incidents, want 1", len(opened))
	}
}

func TestPGStoreThresholdRegistryAndStatus(t *testing.T) {
	st := requireDB(t)
	ctx := context.Background()
	wl := register(t, st, uniq("it-wl"), "water_level", 0.2, f(3))
	now := time.Now().UTC()
	opened := 0
	for i, level := range []float64{2.5, 3.2, 3.5, 2.8, 3.3, 2.5, 3.1} {
		if r := ingest(t, st, wl, fmt.Sprintf("w%d", i), "water.level", now.Add(time.Duration(i)*time.Second), 1, f(level)); r.Alert != nil {
			opened++
		}
	}
	// 3.2 opens; 3.5 and 3.3 are the same flood; 2.5 re-arms; 3.1 is within
	// the attach window of the first flood, so it joins it.
	if opened != 1 {
		t.Fatalf("floods opened = %d, want 1", opened)
	}

	name := "Renamed gauge"
	s, err := st.Apply(ctx, wl.ID, Update{Name: &name, Threshold: f(4)}, uuid.Nil)
	if err != nil || s.Name != name || s.Threshold == nil || *s.Threshold != 4 || !s.Armed {
		t.Fatalf("apply: %+v, %v", s, err)
	}
	bad := "PAUSED"
	if _, err := st.Apply(ctx, wl.ID, Update{Status: &bad}, uuid.Nil); err == nil {
		t.Fatal("invalid status accepted")
	}
	if _, err := st.Apply(ctx, "it-missing-sensor", Update{Name: &name}, uuid.Nil); err != ErrUnknownSensor {
		t.Fatalf("missing sensor: %v", err)
	}
	if _, _, err := st.Register(ctx, Registration{ID: wl.ID, Tenant: "ng", DeviceClass: "water_level", Name: "dup"}, uuid.Nil); err != ErrSensorExists {
		t.Fatalf("duplicate ID: %v", err)
	}

	proof, err := st.Prove(ctx, wl.ID, "w1")
	if err != nil || !proof.Verified || proof.SecretVersion != 1 {
		t.Fatalf("proof before rotation = %+v, %v", proof, err)
	}
	old := wl.Secret
	secret, err := st.RotateSecret(ctx, wl.ID, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	fresh, _ := st.Sensor(ctx, wl.ID)
	if hex.EncodeToString(fresh.Secret) != secret || hex.EncodeToString(old) == secret || fresh.SecretVersion != 2 {
		t.Fatal("secret not rotated")
	}
	// Events signed with the old secret still prove after rotation.
	if proof, err := st.Prove(ctx, wl.ID, "w1"); err != nil || !proof.Verified || proof.SecretVersion != 1 {
		t.Fatalf("proof after rotation = %+v, %v", proof, err)
	}
	if _, _, err := st.Register(ctx, Registration{ID: uniq("it-gh"), Tenant: "gh", DeviceClass: "acoustic", Name: "Accra"}, uuid.Nil); err == nil {
		t.Fatal("registered a sensor for another tenant")
	}

	t1 := time.Now().UTC()
	if ok, err := st.RecordStatus(ctx, wl, "ONLINE", t1); !ok || err != nil {
		t.Fatalf("online: %v %v", ok, err)
	}
	if ok, _ := st.RecordStatus(ctx, wl, "OFFLINE", t1.Add(-time.Minute)); ok {
		t.Fatal("an older status overwrote a newer one")
	}
	if ok, _ := st.RecordStatus(ctx, wl, "OFFLINE", t1.Add(time.Millisecond)); !ok {
		t.Fatal("newer status not applied")
	}
	if err := st.RecordTelemetry(ctx, wl, &Payload{}, Telemetry{BatteryPct: func() *int { v := 140; return &v }()}); err != nil {
		t.Fatal(err)
	}
	list, err := st.List(ctx, "ng", 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list {
		if x.ID == wl.ID {
			if x.Connection != "OFFLINE" || x.BatteryPct == nil || *x.BatteryPct != 100 {
				t.Fatalf("listed sensor = %+v", x)
			}
			return
		}
	}
	t.Fatal("sensor missing from list")
}

// TestNATSStreamToIngestor publishes signed messages on the sensor subjects
// and checks the SENSORS stream delivers them to the ingestor, and that
// rejected messages leave the stream instead of being redelivered.
func TestNATSStreamToIngestor(t *testing.T) {
	url := os.Getenv("NSP_TEST_NATS_URL")
	if url == "" {
		t.Skip("NSP_TEST_NATS_URL not set")
	}
	os.Setenv("NATS_URL", url)
	if err := mq.InitNATS(); err != nil {
		t.Fatal(err)
	}
	defer mq.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := mq.EnsureSensorStream(ctx, StreamSubjects); err != nil {
		t.Fatal(err)
	}

	store := newMemStore(acoustic("nats-pb-001", 0))
	var mu sync.Mutex
	var opened []*models.Alert
	in := NewIngestor(store, func(_ context.Context, a *models.Alert) {
		mu.Lock()
		opened = append(opened, a)
		mu.Unlock()
	})
	ccs, err := mq.ConsumeSensors(ctx, mq.SensorConsumers(EventSubjects, RoutineSubjects), in.Handle)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, cc := range ccs {
			cc.Stop()
		}
	}()

	body, _ := json.Marshal(map[string]any{"v": 1, "eid": uniq("nats"), "sid": "nats-pb-001", "ten": "ng", "ts": time.Now().UTC(), "kind": "panic.button"})
	good, _ := json.Marshal(Sign(body, testSecret))
	forged, _ := json.Marshal(Sign(body, []byte("forged-forged-forged-forged-forg")))
	subj := Subject("ng", "nats-pb-001", ChannelEvents)
	if err := mq.NC.Publish(subj, forged); err != nil {
		t.Fatal(err)
	}
	if err := mq.NC.Publish(subj, good); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(opened)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(opened) != 1 {
		t.Fatalf("incidents opened from the stream = %d, want 1 (stats %+v)", len(opened), in.Stats())
	}
	stream, err := mq.JS.Stream(ctx, "SENSORS")
	if err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		info, err := stream.Info(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if info.State.Msgs == 0 {
			if got := in.Stats().Rejected["signature"]; got != 1 {
				t.Fatalf("forged messages rejected = %d, want 1", got)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("messages left in the SENSORS stream: rejected or processed messages must be removed")
}

func TestPGStoreAttentionAndSharedCounts(t *testing.T) {
	st := requireDB(t)
	ctx := context.Background()
	s := register(t, st, uniq("it-att"), "panic_button", 0.3, nil)
	low := 9
	if err := st.RecordTelemetry(ctx, s, &Payload{}, Telemetry{BatteryPct: &low}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordStatus(ctx, s, "OFFLINE", time.Now()); err != nil {
		t.Fatal(err)
	}
	claim := func() map[string]bool {
		got := map[string]bool{}
		list, err := st.ClaimAttention(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range list {
			if a.SensorID == s.ID {
				got[a.Reason] = true
			}
		}
		return got
	}
	if got := claim(); !got["offline"] || !got["battery"] {
		t.Fatalf("first claim = %v, want offline and battery", got)
	}
	if got := claim(); len(got) != 0 {
		t.Fatalf("second claim = %v: each problem must be reported once", got)
	}
	// Back online with a charged battery, then offline again: reported again.
	full := 95
	_, _ = st.RecordStatus(ctx, s, "ONLINE", time.Now().Add(time.Second))
	_ = st.RecordTelemetry(ctx, s, &Payload{}, Telemetry{BatteryPct: &full})
	_, _ = st.RecordStatus(ctx, s, "OFFLINE", time.Now().Add(2*time.Second))
	if got := claim(); !got["offline"] || got["battery"] {
		t.Fatalf("after recovery = %v", got)
	}

	before, err := st.IngestSummary(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddCounts(ctx, map[string]int64{"accepted": 5, "rejected:signature": 2, "opened": 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddCounts(ctx, map[string]int64{"accepted": 3}); err != nil { // another replica
		t.Fatal(err)
	}
	after, err := st.IngestSummary(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if after.Accepted-before.Accepted != 8 || after.Rejected["signature"]-before.Rejected["signature"] != 2 || after.Opened-before.Opened != 1 {
		t.Fatalf("summary before %+v after %+v", before, after)
	}
}

// TestEventLatencyUnderTelemetryLoad floods the stream with telemetry and
// checks that panic presses are still handled within the 2-second budget:
// events have their own consumer and workers, so routine traffic cannot
// queue in front of them. Needs both the database and NATS.
func TestEventLatencyUnderTelemetryLoad(t *testing.T) {
	st := requireDB(t)
	url := os.Getenv("NSP_TEST_NATS_URL")
	if url == "" {
		t.Skip("NSP_TEST_NATS_URL not set")
	}
	os.Setenv("NATS_URL", url)
	if err := mq.InitNATS(); err != nil {
		t.Fatal(err)
	}
	defer mq.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := mq.EnsureSensorStream(ctx, StreamSubjects); err != nil {
		t.Fatal(err)
	}
	// Events go through the SOS fast lane, as in production.
	if db.FastPool == nil {
		if err := db.InitFastPool(); err != nil {
			t.Fatal(err)
		}
	}
	st = &PGStore{Pool: st.Pool, EventPool: db.FastPool, Tenant: st.Tenant}
	button := register(t, st, uniq("load-pb"), "panic_button", 1.0, nil)
	chatty := register(t, st, uniq("load-tm"), "air_quality", 1.1, nil)

	var mu sync.Mutex
	done := map[string]time.Time{}
	in := NewIngestor(st, nil)
	handler := func(ctx context.Context, subject string, data []byte) error {
		err := in.Handle(ctx, subject, data)
		mu.Lock()
		done[string(data)] = time.Now()
		mu.Unlock()
		return err
	}
	ccs, err := mq.ConsumeSensors(ctx, mq.SensorConsumers(EventSubjects, RoutineSubjects), handler)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, cc := range ccs {
			cc.Stop()
		}
	}()

	msg := func(s *Sensor, kind string, n int) []byte {
		body, _ := json.Marshal(map[string]any{"v": 1, "eid": fmt.Sprintf("%s-%d", kind, n), "sid": s.ID, "ten": "ng", "ts": time.Now().UTC(), "kind": kind})
		raw, _ := json.Marshal(Sign(body, s.Secret))
		return raw
	}
	const telemetry, presses = 3000, 20
	sent := map[string]time.Time{}
	var events [][]byte
	for i := 0; i < telemetry; i++ {
		raw := msg(chatty, "device.health", i)
		sent[string(raw)] = time.Now()
		if err := mq.NC.Publish(Subject("ng", chatty.ID, ChannelTelemetry), raw); err != nil {
			t.Fatal(err)
		}
		if i%(telemetry/presses) == telemetry/presses/2 {
			raw := msg(button, "panic.button", i)
			sent[string(raw)] = time.Now()
			events = append(events, raw)
			if err := mq.NC.Publish(Subject("ng", button.ID, ChannelEvents), raw); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = mq.NC.Flush()

	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(done)
		mu.Unlock()
		if n >= len(sent) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	var eventLat, teleLat []time.Duration
	for raw, at := range sent {
		d, ok := done[raw]
		if !ok {
			continue
		}
		if containsBytes(events, raw) {
			eventLat = append(eventLat, d.Sub(at))
		} else {
			teleLat = append(teleLat, d.Sub(at))
		}
	}
	if len(eventLat) != len(events) {
		t.Fatalf("handled %d of %d panic presses (and %d of %d telemetry)", len(eventLat), len(events), len(teleLat), telemetry)
	}
	p := func(l []time.Duration, q float64) time.Duration {
		sort.Slice(l, func(i, j int) bool { return l[i] < l[j] })
		return l[int(float64(len(l)-1)*q)]
	}
	t.Logf("panic presses: p50 %s, p95 %s, max %s", p(eventLat, .5), p(eventLat, .95), p(eventLat, 1))
	if len(teleLat) > 0 {
		t.Logf("telemetry (%d handled): p50 %s, p95 %s, max %s", len(teleLat), p(teleLat, .5), p(teleLat, .95), p(teleLat, 1))
	}
	if got := p(eventLat, .95); got > 2*time.Second {
		t.Fatalf("panic presses p95 %s, budget 2 s", got)
	}
}

func containsBytes(list [][]byte, b string) bool {
	for _, x := range list {
		if string(x) == b {
			return true
		}
	}
	return false
}
