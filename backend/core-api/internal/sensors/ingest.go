package sensors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/models"
)

// Sensor statuses.
const (
	StatusActive   = "ACTIVE"
	StatusDisabled = "DISABLED"
	StatusRetired  = "RETIRED"
)

// Sensor is a registered device.
type Sensor struct {
	ID          string     `json:"id"`
	Tenant      string     `json:"tenant"`
	DeviceClass string     `json:"device_class"`
	Name        string     `json:"name"`
	Latitude    *float64   `json:"latitude,omitempty"`
	Longitude   *float64   `json:"longitude,omitempty"`
	Status      string     `json:"status"`
	Threshold   *float64   `json:"threshold,omitempty"`
	Armed       bool       `json:"armed"`
	Connection  string     `json:"connection"`
	LastSeenAt  *time.Time `json:"last_seen_at,omitempty"`
	BatteryPct  *int       `json:"battery_pct,omitempty"`
	SignalDBM   *int       `json:"signal_dbm,omitempty"`
	Firmware    *string    `json:"firmware,omitempty"`
	AssetID     *uuid.UUID `json:"asset_id,omitempty"` // vehicle or vessel a tracker is fitted to
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	Secret        []byte `json:"-"`
	SecretVersion int    `json:"secret_version"`
}

// EventResult is what storing an event led to.
type EventResult struct {
	Duplicate bool
	Decision  Decision
	Alert     *models.Alert // set when a new incident was opened
}

// Store is the persistence the ingestor needs. PGStore is the real one.
type Store interface {
	// Sensor returns a registered sensor with its secret, or ErrUnknownSensor.
	Sensor(ctx context.Context, id string) (*Sensor, error)
	// IngestEvent stores an accepted event and applies rule r in one
	// transaction. A repeated (sensor, eid) is reported as Duplicate.
	// raw is the envelope exactly as received, kept as evidence.
	IngestEvent(ctx context.Context, s *Sensor, d Detection, p *Payload, r *Rule, raw []byte) (*EventResult, error)
	// RecordTelemetry updates the sensor's last-seen state.
	RecordTelemetry(ctx context.Context, s *Sensor, p *Payload, t Telemetry) error
	// RecordStatus applies a status message if it is newer than the last one.
	RecordStatus(ctx context.Context, s *Sensor, connection string, at time.Time) (bool, error)
}

// ErrUnknownSensor is returned by Store.Sensor for an unregistered ID.
var ErrUnknownSensor = errors.New("unknown sensor")

// Telemetry fields read from a telemetry payload's data object.
type Telemetry struct {
	BatteryPct *int    `json:"battery_pct"`
	SignalDBM  *int    `json:"signal_dbm"`
	Firmware   *string `json:"firmware"`
}

// Stats counts what the ingestor has done since start.
type Stats struct {
	Accepted   map[string]int64 `json:"accepted"`
	Rejected   map[string]int64 `json:"rejected"`
	Opened     int64            `json:"incidents_opened"`
	Attached   int64            `json:"detections_attached"`
	Duplicates int64            `json:"duplicates"`
	LastAt     *time.Time       `json:"last_message_at,omitempty"`
}

// Ingestor turns stream messages into stored events and incidents.
type Ingestor struct {
	Store Store
	Now   func() time.Time
	// Opened is called after a new incident is committed (publish to the
	// live feed, notify responders).
	Opened func(ctx context.Context, a *models.Alert)

	cache  sync.Map // sensor ID → cachedSensor
	replay *replayGuard

	mu       sync.Mutex
	accepted map[string]int64
	rejected map[string]int64
	pending  map[string]int64 // not yet flushed to the shared totals
	opened   atomic.Int64
	attached atomic.Int64
	dups     atomic.Int64
	lastAt   atomic.Int64
}

type cachedSensor struct {
	s   *Sensor
	exp time.Time
}

// SensorCacheTTL bounds how long a registry change (disable, new secret)
// takes to reach a running ingestor on another replica.
const SensorCacheTTL = 30 * time.Second

// NewIngestor returns an ingestor over store.
func NewIngestor(store Store, opened func(context.Context, *models.Alert)) *Ingestor {
	return &Ingestor{
		Store:    store,
		Now:      time.Now,
		Opened:   opened,
		replay:   newReplayGuard(2*MaxSkew, 100000),
		accepted: map[string]int64{},
		rejected: map[string]int64{},
	}
}

// Forget drops a sensor from the cache (after it is edited on this replica).
func (in *Ingestor) Forget(id string) { in.cache.Delete(id) }

func (in *Ingestor) sensor(ctx context.Context, id string) (*Sensor, error) {
	now := in.Now()
	if v, ok := in.cache.Load(id); ok {
		c := v.(cachedSensor)
		if now.Before(c.exp) {
			return c.s, nil
		}
	}
	s, err := in.Store.Sensor(ctx, id)
	if err != nil {
		return nil, err
	}
	in.cache.Store(id, cachedSensor{s: s, exp: now.Add(SensorCacheTTL)})
	return s, nil
}

// Handle processes one message. It returns nil when the message is done
// with, an error wrapping ErrReject when it can never be accepted, and any
// other error when it should be retried (database unavailable).
func (in *Ingestor) Handle(ctx context.Context, subject string, data []byte) error {
	start := time.Now()
	err := in.handle(ctx, subject, data)
	channel := channelOf(subject)
	in.count(channel, err)
	processingSeconds.WithLabelValues(channel).Observe(time.Since(start).Seconds())
	return err
}

func channelOf(subject string) string {
	if a, err := ParseSubject(subject); err == nil {
		return a.Channel
	}
	return "invalid"
}

func (in *Ingestor) handle(ctx context.Context, subject string, data []byte) error {
	addr, err := ParseSubject(subject)
	if err != nil {
		return err
	}
	s, err := in.sensor(ctx, addr.SensorID)
	if errors.Is(err, ErrUnknownSensor) {
		return reject("unknown_sensor", "sensor %s is not registered", addr.SensorID)
	}
	if err != nil {
		return fmt.Errorf("look up sensor: %w", err)
	}
	if s.Tenant != addr.Tenant {
		return reject("mismatch", "sensor %s belongs to %s, not %s", s.ID, s.Tenant, addr.Tenant)
	}
	if s.Status != StatusActive {
		return reject("inactive", "sensor %s is %s", s.ID, s.Status)
	}
	now := in.Now()
	p, err := Open(data, addr, s.Secret, now, MaxAge(addr.Channel))
	if err != nil {
		return err
	}
	if addr.Channel != ChannelEvents && !in.replay.firstSeen(s.ID+"/"+p.EID, now) {
		return reject("replay", "eid %s already received", p.EID)
	}

	switch addr.Channel {
	case ChannelTelemetry:
		var t Telemetry
		if len(p.Data) > 0 {
			_ = json.Unmarshal(p.Data, &t) // unknown or malformed fields are ignored
		}
		return in.Store.RecordTelemetry(ctx, s, p, t)

	case ChannelStatus:
		var conn string
		switch p.Kind {
		case "status.online":
			conn = "ONLINE"
		case "status.offline":
			conn = "OFFLINE"
		default:
			return reject("payload", "status kind must be status.online or status.offline")
		}
		if _, err := in.Store.RecordStatus(ctx, s, conn, p.TS); err != nil {
			return fmt.Errorf("record status: %w", err)
		}
		return nil
	}

	// Events.
	if why, refused := Refused(p.Kind); refused {
		return reject("refused", "%s", why)
	}
	d := Detection{SensorID: s.ID, EventID: p.EID, Kind: p.Kind, At: p.TS, Conf: p.Confidence(), Value: p.Val}
	if p.Val != nil {
		unit := ""
		if p.Unit != nil {
			unit = *p.Unit
		}
		v, ok := NormalizeUnit(p.Kind, *p.Val, unit)
		if !ok {
			return reject("payload", "unit %q is not understood for %s (expected %s)", unit, p.Kind, Rules[p.Kind].Unit)
		}
		d.Value = &v
	}
	switch {
	case p.Lat != nil:
		d.Lat, d.Lon = *p.Lat, *p.Lon
	case s.Latitude != nil && s.Longitude != nil:
		d.Lat, d.Lon = *s.Latitude, *s.Longitude
	default:
		return reject("payload", "no position: the event has none and the sensor has no registered position")
	}
	var rule *Rule
	if r, ok := Rules[p.Kind]; ok {
		rule = &r
	}
	res, err := in.Store.IngestEvent(ctx, s, d, p, rule, data)
	if err != nil {
		return fmt.Errorf("store event: %w", err)
	}
	switch {
	case res.Duplicate:
		in.dups.Add(1)
		return reject("replay", "event %s already stored", p.EID)
	case res.Alert != nil:
		in.opened.Add(1)
		in.bump("opened")
		incidentsTotal.WithLabelValues(res.Alert.AlertType).Inc()
		log.Printf("📡 Sensor incident %s opened: %s from %s (%s)", res.Alert.ID, res.Alert.AlertType, s.ID, res.Decision.Reason)
		if in.Opened != nil {
			in.Opened(ctx, res.Alert)
		}
	case res.Decision.Action == ActionAttach:
		in.attached.Add(1)
		in.bump("attached")
	}
	if delay := now.Sub(p.TS); delay > 0 {
		eventDelaySeconds.Observe(delay.Seconds())
	}
	return nil
}

func (in *Ingestor) count(channel string, err error) {
	in.lastAt.Store(in.Now().UnixMilli())
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.pending == nil {
		in.pending = map[string]int64{}
	}
	switch {
	case err == nil:
		in.accepted["ok"]++
		in.pending["accepted"]++
		messagesTotal.WithLabelValues(channel, "accepted").Inc()
	case errors.Is(err, ErrReject):
		reason := RejectReason(err)
		in.rejected[reason]++
		in.pending["rejected:"+reason]++
		messagesTotal.WithLabelValues(channel, "rejected_"+reason).Inc()
	default:
		in.rejected["retry"]++
		in.pending["retry"]++
		messagesTotal.WithLabelValues(channel, "retry").Inc()
	}
}

// FlushCounts hands the counts gathered since the last flush to sink (which
// adds them to the shared totals in the database) so every replica's work
// shows on the dashboard. Counts are kept for the next flush if sink fails.
func (in *Ingestor) FlushCounts(ctx context.Context, sink func(context.Context, map[string]int64) error) error {
	in.mu.Lock()
	batch := in.pending
	in.pending = map[string]int64{}
	in.mu.Unlock()
	if len(batch) == 0 {
		return nil
	}
	if err := sink(ctx, batch); err != nil {
		in.mu.Lock()
		for k, v := range batch {
			in.pending[k] += v
		}
		in.mu.Unlock()
		return err
	}
	return nil
}

func (in *Ingestor) bump(key string) {
	in.mu.Lock()
	if in.pending == nil {
		in.pending = map[string]int64{}
	}
	in.pending[key]++
	in.mu.Unlock()
}

// Stats returns a snapshot of the counters.
func (in *Ingestor) Stats() Stats {
	in.mu.Lock()
	st := Stats{Accepted: map[string]int64{}, Rejected: map[string]int64{}}
	for k, v := range in.accepted {
		st.Accepted[k] = v
	}
	for k, v := range in.rejected {
		st.Rejected[k] = v
	}
	in.mu.Unlock()
	st.Opened, st.Attached, st.Duplicates = in.opened.Load(), in.attached.Load(), in.dups.Load()
	if ms := in.lastAt.Load(); ms > 0 {
		t := time.UnixMilli(ms)
		st.LastAt = &t
	}
	return st
}

// IncidentText is the stored (then encrypted) description of a sensor incident.
// delay is how long the detection took to reach the platform.
func IncidentText(r *Rule, s *Sensor, d Detection, members []Detection, delay time.Duration) string {
	ids := []string{s.ID}
	seen := map[string]bool{s.ID: true}
	maxConf := d.Conf
	for _, m := range members {
		if !seen[m.SensorID] {
			seen[m.SensorID] = true
			ids = append(ids, m.SensorID)
		}
		if m.Conf > maxConf {
			maxConf = m.Conf
		}
	}
	text := fmt.Sprintf("%s: reported by sensor %s (%s)", r.Label, s.ID, s.Name)
	if len(ids) > 1 {
		text = fmt.Sprintf("%s: %d sensors agree (%s)", r.Label, len(ids), joinIDs(ids))
	}
	if d.Value != nil {
		text += fmt.Sprintf(". Reading %.2f", *d.Value)
		if r.Threshold && s.Threshold != nil {
			text += fmt.Sprintf(" against threshold %.2f", *s.Threshold)
		}
	}
	text += fmt.Sprintf(". Highest confidence %.2f.", maxConf)
	if delay > MaxSkew {
		text += fmt.Sprintf(" Detected %s before it reached the platform (the sensor was out of coverage).", humanDuration(delay))
	}
	return text + " Automatic sensor report; not yet confirmed by a person."
}

func humanDuration(d time.Duration) string {
	if d >= time.Hour {
		return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}

func joinIDs(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ", "
		}
		out += id
	}
	return out
}

// EntityID is the audit-log entity for a sensor (audit entities are UUIDs).
func EntityID(sensorID string) uuid.UUID {
	return uuid.NewSHA1(sensorNamespace, []byte(sensorID))
}

var sensorNamespace = uuid.MustParse("5f0b8f62-3c1e-4d8a-9a57-6a7c4f1e2b90")

// replayGuard remembers recent (sensor, eid) pairs for telemetry and status.
// Events are protected by the database's primary key instead, which holds
// across replicas.
type replayGuard struct {
	mu   sync.Mutex
	ttl  time.Duration
	max  int
	seen map[string]time.Time
}

func newReplayGuard(ttl time.Duration, max int) *replayGuard {
	return &replayGuard{ttl: ttl, max: max, seen: map[string]time.Time{}}
}

func (g *replayGuard) firstSeen(key string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if t, ok := g.seen[key]; ok && now.Sub(t) < g.ttl {
		return false
	}
	if len(g.seen) >= g.max {
		for k, t := range g.seen {
			if now.Sub(t) >= g.ttl {
				delete(g.seen, k)
			}
		}
		if len(g.seen) >= g.max {
			g.seen = map[string]time.Time{}
		}
	}
	g.seen[key] = now
	return true
}
