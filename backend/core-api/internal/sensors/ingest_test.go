package sensors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/mq"
)

// memStore is an in-memory Store that applies the same rules as PGStore.
type memStore struct {
	mu      sync.Mutex
	sensors map[string]*Sensor
	events  map[string]Detection // key sensor/eid
	alerts  []*models.Alert
	status  map[string]time.Time
	conn    map[string]string
	tele    map[string]Telemetry
	fail    error
	lookups int
}

func newMemStore(s ...*Sensor) *memStore {
	m := &memStore{sensors: map[string]*Sensor{}, events: map[string]Detection{}, status: map[string]time.Time{}, conn: map[string]string{}, tele: map[string]Telemetry{}}
	for _, x := range s {
		m.sensors[x.ID] = x
	}
	return m
}

func (m *memStore) Sensor(_ context.Context, id string) (*Sensor, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lookups++
	if m.fail != nil {
		return nil, m.fail
	}
	s, ok := m.sensors[id]
	if !ok {
		return nil, ErrUnknownSensor
	}
	c := *s
	return &c, nil
}

func (m *memStore) IngestEvent(_ context.Context, s *Sensor, d Detection, p *Payload, r *Rule, _ []byte) (*EventResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	key := s.ID + "/" + p.EID
	if _, dup := m.events[key]; dup {
		return &EventResult{Duplicate: true}, nil
	}
	reg := m.sensors[s.ID]
	state := SensorState{Threshold: reg.Threshold, Armed: reg.Armed}
	reg.Armed = NextArmed(reg.Armed, reg.Threshold, d.Value)
	res := &EventResult{Decision: Decision{Action: ActionStore}}
	if r != nil {
		var recent []Detection
		for _, e := range m.events {
			if Rules[e.Kind].AlertType == r.AlertType {
				recent = append(recent, e)
			}
		}
		res.Decision = Decide(*r, d, recent, state)
		switch res.Decision.Action {
		case ActionAttach:
			id := res.Decision.AlertID
			d.AlertID = &id
		case ActionOpen:
			a := &models.Alert{ID: uuid.New(), AlertType: r.AlertType, PriorityClass: r.Priority, Latitude: d.Lat, Longitude: d.Lon, LocationSource: "SENSOR"}
			text := IncidentText(r, s, d, res.Decision.Members, 0)
			a.ContentText = &text
			m.alerts = append(m.alerts, a)
			res.Alert = a
			d.AlertID = &a.ID
			for _, mem := range res.Decision.Members {
				e := m.events[mem.SensorID+"/"+mem.EventID]
				e.AlertID = &a.ID
				m.events[mem.SensorID+"/"+mem.EventID] = e
			}
		}
	}
	m.events[key] = d
	return res, nil
}

func (m *memStore) RecordTelemetry(_ context.Context, s *Sensor, _ *Payload, t Telemetry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tele[s.ID] = t
	return m.fail
}

func (m *memStore) RecordStatus(_ context.Context, s *Sensor, conn string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if last, ok := m.status[s.ID]; ok && !at.After(last) {
		return false, nil
	}
	m.status[s.ID], m.conn[s.ID] = at, conn
	return true, nil
}

type harness struct {
	t      *testing.T
	in     *Ingestor
	store  *memStore
	opened []*models.Alert
	now    time.Time
	n      int
}

var testSecret = []byte("0123456789abcdef0123456789abcdef")

func newHarness(t *testing.T, sensors ...*Sensor) *harness {
	h := &harness{t: t, store: newMemStore(sensors...), now: t0}
	h.in = NewIngestor(h.store, func(_ context.Context, a *models.Alert) { h.opened = append(h.opened, a) })
	h.in.Now = func() time.Time { return h.now }
	return h
}

func acoustic(id string, dLat float64) *Sensor {
	return &Sensor{ID: id, Tenant: "ng", Name: "Acoustic " + id, DeviceClass: "acoustic", Status: StatusActive,
		Latitude: f(lat0 + dLat), Longitude: f(lon0), Armed: true, Secret: testSecret}
}

// send publishes a signed message from sensor on channel with payload fields.
func (h *harness) send(sensor, channel string, fields map[string]any) error {
	h.n++
	p := map[string]any{"v": 1, "eid": fmt.Sprintf("e-%d", h.n),
		"sid": sensor, "ten": "ng", "ts": h.now.Format(time.RFC3339Nano)}
	for k, v := range fields {
		p[k] = v
	}
	body, _ := json.Marshal(p)
	raw, _ := json.Marshal(Sign(body, testSecret))
	return h.in.Handle(context.Background(), Subject("ng", sensor, channel), raw)
}

func TestTwoAcousticSensorsOpenOneGunfireIncident(t *testing.T) {
	h := newHarness(t, acoustic("lagos-ac-001", 0), acoustic("lagos-ac-002", 0.004), acoustic("lagos-ac-003", 0.006))

	if err := h.send("lagos-ac-001", ChannelEvents, map[string]any{"kind": "acoustic.gunshot", "conf": 0.91}); err != nil {
		t.Fatal(err)
	}
	if len(h.opened) != 0 {
		t.Fatal("one sensor alone must not open an incident at 0.91")
	}
	h.now = h.now.Add(1500 * time.Millisecond)
	if err := h.send("lagos-ac-002", ChannelEvents, map[string]any{"kind": "acoustic.gunshot", "conf": 0.88}); err != nil {
		t.Fatal(err)
	}
	if len(h.opened) != 1 {
		t.Fatalf("incidents opened = %d, want 1", len(h.opened))
	}
	a := h.opened[0]
	if a.AlertType != "GUNFIRE" || a.PriorityClass != "CRITICAL" || a.LocationSource != "SENSOR" {
		t.Fatalf("incident = %+v", a)
	}
	if !strings.Contains(*a.ContentText, "2 sensors agree") {
		t.Fatalf("incident text = %q", *a.ContentText)
	}
	// Both detections belong to the incident.
	for k, e := range h.store.events {
		if e.AlertID == nil || *e.AlertID != a.ID {
			t.Fatalf("event %s not linked to the incident", k)
		}
	}

	// A third sensor a minute later joins the same incident.
	h.now = h.now.Add(time.Minute)
	if err := h.send("lagos-ac-003", ChannelEvents, map[string]any{"kind": "acoustic.gunshot", "conf": 0.95}); err != nil {
		t.Fatal(err)
	}
	if len(h.opened) != 1 {
		t.Fatalf("a nearby detection opened a second incident")
	}
	st := h.in.Stats()
	if st.Opened != 1 || st.Attached != 1 || st.Accepted["ok"] != 3 {
		t.Fatalf("stats = %+v", st)
	}
	var flushed map[string]int64
	if err := h.in.FlushCounts(context.Background(), func(_ context.Context, c map[string]int64) error { flushed = c; return nil }); err != nil {
		t.Fatal(err)
	}
	if flushed["accepted"] != 3 || flushed["opened"] != 1 || flushed["attached"] != 1 {
		t.Fatalf("flushed = %v", flushed)
	}
	// A failed flush keeps the counts for next time.
	_ = h.send("lagos-ac-404", ChannelEvents, map[string]any{"kind": "panic.button"})
	_ = h.in.FlushCounts(context.Background(), func(context.Context, map[string]int64) error { return errors.New("db down") })
	_ = h.in.FlushCounts(context.Background(), func(_ context.Context, c map[string]int64) error { flushed = c; return nil })
	if flushed["rejected:unknown_sensor"] != 1 {
		t.Fatalf("after a failed flush = %v", flushed)
	}
}

func TestRejectedMessagesAreDiscardedNotRetried(t *testing.T) {
	disabled := acoustic("lagos-ac-009", 0)
	disabled.Status = StatusDisabled
	h := newHarness(t, acoustic("lagos-ac-001", 0), disabled)

	cases := map[string]func() error{
		"unknown sensor": func() error {
			return h.send("lagos-ac-404", ChannelEvents, map[string]any{"kind": "panic.button", "sid": "lagos-ac-404"})
		},
		"disabled sensor": func() error { return h.send("lagos-ac-009", ChannelEvents, map[string]any{"kind": "panic.button"}) },
		"bad subject":     func() error { return h.in.Handle(context.Background(), "alerts.new", []byte(`{}`)) },
		"forged signature": func() error {
			body, _ := json.Marshal(map[string]any{"v": 1, "eid": "x1", "sid": "lagos-ac-001", "ten": "ng", "ts": h.now, "kind": "panic.button"})
			raw, _ := json.Marshal(Sign(body, []byte("not-the-sensor-secret-not-the-se")))
			return h.in.Handle(context.Background(), Subject("ng", "lagos-ac-001", ChannelEvents), raw)
		},
		"face recognition": func() error {
			return h.send("lagos-ac-001", ChannelEvents, map[string]any{"kind": "camera.face_match", "conf": 0.99})
		},
		"plates while recognition is off": func() error {
			t.Setenv("NSP_LPR", "")
			return h.send("lagos-ac-001", ChannelEvents, map[string]any{"kind": "camera.plate_match", "conf": 0.99, "data": map[string]any{"plate": "ABC123"}})
		},
		"unit that cannot be converted": func() error {
			return h.send("lagos-ac-001", ChannelEvents, map[string]any{"kind": "air.pm25", "val": 3, "unit": "ppm"})
		},
		"wrong tenant in topic": func() error {
			body, _ := json.Marshal(map[string]any{"v": 1, "eid": "x2", "sid": "lagos-ac-001", "ten": "gh", "ts": h.now, "kind": "panic.button"})
			raw, _ := json.Marshal(Sign(body, testSecret))
			return h.in.Handle(context.Background(), Subject("gh", "lagos-ac-001", ChannelEvents), raw)
		},
	}
	for name, fn := range cases {
		err := fn()
		if !errors.Is(err, mq.ErrDiscard) {
			t.Errorf("%s: err = %v, want a discard", name, err)
		}
	}
	if len(h.opened) != 0 || len(h.store.events) != 0 {
		t.Fatalf("rejected messages were stored: %d events, %d incidents", len(h.store.events), len(h.opened))
	}
}

func TestReplayedEventIsRejected(t *testing.T) {
	h := newHarness(t, acoustic("lagos-pb-001", 0))
	body, _ := json.Marshal(map[string]any{"v": 1, "eid": "press-1", "sid": "lagos-pb-001", "ten": "ng", "ts": h.now, "kind": "panic.button"})
	raw, _ := json.Marshal(Sign(body, testSecret))
	subj := Subject("ng", "lagos-pb-001", ChannelEvents)
	if err := h.in.Handle(context.Background(), subj, raw); err != nil {
		t.Fatal(err)
	}
	if err := h.in.Handle(context.Background(), subj, raw); RejectReason(err) != "replay" {
		t.Fatalf("replay: %v", err)
	}
	if len(h.opened) != 1 {
		t.Fatalf("incidents = %d, want 1", len(h.opened))
	}
}

func TestTransientFailureIsRetried(t *testing.T) {
	h := newHarness(t, acoustic("lagos-pb-001", 0))
	h.store.fail = errors.New("database unavailable")
	err := h.send("lagos-pb-001", ChannelEvents, map[string]any{"kind": "panic.button"})
	if err == nil || errors.Is(err, mq.ErrDiscard) {
		t.Fatalf("err = %v, want a retryable error", err)
	}
	if h.in.Stats().Rejected["retry"] != 1 {
		t.Fatalf("stats = %+v", h.in.Stats())
	}
}

func TestEventPositionFallsBackToRegisteredPosition(t *testing.T) {
	mobile := acoustic("lagos-wr-001", 0)
	mobile.Latitude, mobile.Longitude = nil, nil
	h := newHarness(t, acoustic("lagos-pb-001", 0), mobile)

	if err := h.send("lagos-pb-001", ChannelEvents, map[string]any{"kind": "panic.button"}); err != nil {
		t.Fatal(err)
	}
	if a := h.opened[0]; a.Latitude != lat0 || a.Longitude != lon0 {
		t.Fatalf("incident at %v,%v, want the button's registered position", a.Latitude, a.Longitude)
	}
	if err := h.send("lagos-wr-001", ChannelEvents, map[string]any{"kind": "wearable.man_down"}); RejectReason(err) != "payload" {
		t.Fatalf("event with no position anywhere: %v", err)
	}
	if err := h.send("lagos-wr-001", ChannelEvents, map[string]any{"kind": "wearable.man_down", "lat": 9.07, "lon": 7.39}); err != nil {
		t.Fatal(err)
	}
	if a := h.opened[1]; a.AlertType != "OFFICER_DOWN" || a.Latitude != 9.07 {
		t.Fatalf("wearable incident = %+v", a)
	}
}

func TestStatusAndTelemetry(t *testing.T) {
	h := newHarness(t, acoustic("lagos-ac-001", 0))
	connectedAt := h.now

	// The device announces itself and registers a last will signed now.
	if err := h.send("lagos-ac-001", ChannelStatus, map[string]any{"kind": "status.online"}); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(2 * time.Hour) // the broker publishes the will much later
	will := map[string]any{"v": 1, "eid": "will-1", "sid": "lagos-ac-001", "ten": "ng", "kind": "status.offline",
		"ts": connectedAt.Add(time.Millisecond).Format(time.RFC3339Nano)}
	body, _ := json.Marshal(will)
	raw, _ := json.Marshal(Sign(body, testSecret))
	if err := h.in.Handle(context.Background(), Subject("ng", "lagos-ac-001", ChannelStatus), raw); err != nil {
		t.Fatalf("last will: %v", err)
	}
	if h.store.conn["lagos-ac-001"] != "OFFLINE" {
		t.Fatalf("connection = %s", h.store.conn["lagos-ac-001"])
	}
	// The same will again is a replay.
	if err := h.in.Handle(context.Background(), Subject("ng", "lagos-ac-001", ChannelStatus), raw); RejectReason(err) != "replay" {
		t.Fatalf("repeated will: %v", err)
	}
	if err := h.send("lagos-ac-001", ChannelStatus, map[string]any{"kind": "status.sleeping"}); RejectReason(err) != "payload" {
		t.Fatalf("unknown status kind: %v", err)
	}

	if err := h.send("lagos-ac-001", ChannelTelemetry, map[string]any{"kind": "device.health", "data": map[string]any{"battery_pct": 81, "signal_dbm": -97}}); err != nil {
		t.Fatal(err)
	}
	if tel := h.store.tele["lagos-ac-001"]; tel.BatteryPct == nil || *tel.BatteryPct != 81 {
		t.Fatalf("telemetry = %+v", tel)
	}
	// Telemetry is checked for freshness like events.
	stale := map[string]any{"kind": "device.health", "ts": h.now.Add(-time.Hour).Format(time.RFC3339)}
	if err := h.send("lagos-ac-001", ChannelTelemetry, stale); RejectReason(err) != "stale" {
		t.Fatalf("stale telemetry: %v", err)
	}
}

func TestSensorLookupsAreCached(t *testing.T) {
	h := newHarness(t, acoustic("lagos-ac-001", 0))
	for i := 0; i < 5; i++ {
		_ = h.send("lagos-ac-001", ChannelTelemetry, map[string]any{"kind": "device.health"})
	}
	if h.store.lookups != 1 {
		t.Fatalf("lookups = %d, want 1 within the cache TTL", h.store.lookups)
	}
	h.in.Forget("lagos-ac-001")
	_ = h.send("lagos-ac-001", ChannelTelemetry, map[string]any{"kind": "device.health"})
	h.now = h.now.Add(SensorCacheTTL + time.Second)
	_ = h.send("lagos-ac-001", ChannelTelemetry, map[string]any{"kind": "device.health"})
	if h.store.lookups != 3 {
		t.Fatalf("lookups = %d, want 3 after Forget and expiry", h.store.lookups)
	}
}

func TestIncidentTextNamesSensorsNotSecrets(t *testing.T) {
	s := acoustic("lagos-wl-001", 0)
	s.Threshold = f(3)
	r := Rules["water.level"]
	d := det("lagos-wl-001", "water.level", 0, 0, 1)
	d.Value = f(3.4)
	text := IncidentText(&r, s, d, nil, 0)
	if strings.Contains(text, "out of coverage") {
		t.Fatal("a prompt detection was described as delayed")
	}
	if late := IncidentText(&r, s, d, nil, 2*time.Hour+14*time.Minute); !strings.Contains(late, "Detected 2 h 14 min before it reached the platform") {
		t.Fatalf("late detection text = %q", late)
	}
	for _, want := range []string{"Water above flood threshold", "lagos-wl-001", "3.40", "threshold 3.00", "not yet confirmed"} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q lacks %q", text, want)
		}
	}
	if strings.Contains(text, string(testSecret)) {
		t.Fatal("incident text contains the sensor secret")
	}
	if EntityID("lagos-wl-001") != EntityID("lagos-wl-001") || EntityID("a-1") == EntityID("a-2") {
		t.Fatal("EntityID must be stable and distinct per sensor")
	}
}
