package sensors

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/security"
	"national_security_platform/backend/core-api/internal/service"
)

// PGStore keeps sensors and their events in CockroachDB.
type PGStore struct {
	Pool *pgxpool.Pool
	// EventPool, when set, carries events (panic presses, gunshots…):
	// the SOS fast lane (db.FastPool), apart from routine telemetry.
	EventPool *pgxpool.Pool
	// Tenant is the deployment's own tenant code (NSP_TENANT). Sensors can
	// only be registered for it.
	Tenant string
}

const sensorColumns = `id, tenant, device_class, name, latitude, longitude, status, threshold, armed,
	connection, last_seen_at, battery_pct, signal_dbm, firmware, asset_id, created_at, updated_at, secret_version`

type rowScanner interface{ Scan(dest ...any) error }

func scanSensor(row rowScanner, secretEnc *string) (*Sensor, error) {
	s := &Sensor{}
	dest := []any{&s.ID, &s.Tenant, &s.DeviceClass, &s.Name, &s.Latitude, &s.Longitude, &s.Status, &s.Threshold, &s.Armed,
		&s.Connection, &s.LastSeenAt, &s.BatteryPct, &s.SignalDBM, &s.Firmware, &s.AssetID, &s.CreatedAt, &s.UpdatedAt, &s.SecretVersion}
	if secretEnc != nil {
		dest = append(dest, secretEnc)
	}
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	return s, nil
}

// Sensor implements Store.
func (st *PGStore) Sensor(ctx context.Context, id string) (*Sensor, error) {
	var enc string
	s, err := scanSensor(st.Pool.QueryRow(ctx, `SELECT `+sensorColumns+`, secret_enc FROM sensors WHERE id = $1`, id), &enc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnknownSensor
	}
	if err != nil {
		return nil, err
	}
	hexSecret, err := security.Decrypt(enc)
	if err != nil {
		return nil, fmt.Errorf("decrypt secret of sensor %s: %w", id, err)
	}
	if s.Secret, err = hex.DecodeString(hexSecret); err != nil {
		return nil, fmt.Errorf("secret of sensor %s is corrupt: %w", id, err)
	}
	return s, nil
}

// retryTx runs fn in a transaction, retrying CockroachDB serialization
// conflicts (SQLSTATE 40001). Concurrent detections near each other conflict
// by design: one commits, the other re-reads and attaches to its incident.
func (st *PGStore) retryTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return retryTxOn(ctx, st.Pool, fn)
}

func retryTxOn(ctx context.Context, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	var err error
	for attempt := 0; attempt < 6; attempt++ {
		err = pgx.BeginFunc(ctx, pool, fn)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "40001" {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 20 * time.Millisecond):
		}
	}
	return err
}

// IngestEvent implements Store.
func (st *PGStore) IngestEvent(ctx context.Context, s *Sensor, d Detection, p *Payload, r *Rule, raw []byte) (*EventResult, error) {
	var res *EventResult
	pool := st.Pool
	if st.EventPool != nil {
		pool = st.EventPool
	}
	// Only threshold rules need the sensor's armed state, read and changed
	// under a lock. Other events leave the sensor's row alone inside the
	// transaction, so a burst from one device does not queue on it.
	threshold := r != nil && r.Threshold
	err := retryTxOn(ctx, pool, func(tx pgx.Tx) error {
		res = &EventResult{Decision: Decision{Action: ActionStore, Reason: "no rule for this kind"}}
		var data []byte
		if len(p.Data) > 0 {
			data = p.Data
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO sensor_events (sensor_id, event_id, tenant, kind, observed_at, confidence, latitude, longitude, value, unit, seq, data, envelope, secret_version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			ON CONFLICT (sensor_id, event_id) DO NOTHING`,
			s.ID, p.EID, s.Tenant, p.Kind, p.TS, d.Conf, d.Lat, d.Lon, p.Val, p.Unit, p.Seq, data, string(raw), s.SecretVersion)
		if err != nil {
			return fmt.Errorf("insert event: %w", err)
		}
		if tag.RowsAffected() == 0 {
			res.Duplicate = true
			return nil
		}

		state := SensorState{Threshold: s.Threshold, Armed: true}
		if threshold {
			if err := tx.QueryRow(ctx, `SELECT threshold, armed FROM sensors WHERE id = $1 FOR UPDATE`, s.ID).Scan(&state.Threshold, &state.Armed); err != nil {
				return fmt.Errorf("read sensor state: %w", err)
			}
			level := state.Threshold
			if level == nil && r.Level > 0 {
				l := r.Level
				level = &l
			}
			armed := NextArmed(state.Armed, level, d.Value)
			if _, err := tx.Exec(ctx, `UPDATE sensors SET armed = $2 WHERE id = $1`, s.ID, armed); err != nil {
				return fmt.Errorf("update sensor: %w", err)
			}
		}
		if strings.HasPrefix(d.Kind, "tracker.") || strings.HasPrefix(d.Kind, "crash.") {
			// A tracker moves the vehicle or vessel it is fitted to.
			if _, err := tx.Exec(ctx, `
				UPDATE assets SET location = ST_SetSRID(ST_MakePoint($2, $3), 4326), last_updated_at = now()
				WHERE id = (SELECT asset_id FROM sensors WHERE id = $1)`, s.ID, d.Lon, d.Lat); err != nil {
				return fmt.Errorf("move asset: %w", err)
			}
		}
		if d.Kind == "tracker.position" {
			alert, dec, err := checkGeofences(ctx, tx, s, d, raw)
			if err != nil {
				return err
			}
			if alert != nil {
				res.Alert, res.Decision = alert, dec
			}
			return nil
		}
		if r == nil {
			return nil
		}

		recent, err := recentDetections(ctx, tx, s.Tenant, *r, d)
		if err != nil {
			return err
		}
		dec := Decide(*r, d, recent, state)
		res.Decision = dec
		switch dec.Action {
		case ActionAttach:
			_, err := tx.Exec(ctx, `UPDATE sensor_events SET alert_id = $3 WHERE sensor_id = $1 AND event_id = $2`, s.ID, p.EID, dec.AlertID)
			return err
		case ActionOpen:
			sCopy := *s
			sCopy.Threshold = state.Threshold
			alert, err := openIncident(ctx, tx, r, &sCopy, d, dec.Members, raw)
			if err != nil {
				return err
			}
			res.Alert = alert
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !res.Duplicate {
		// Seen now, and back from offline if it was; best effort, outside the
		// event's transaction.
		if _, err := pool.Exec(ctx, `UPDATE sensors SET last_seen_at = greatest(COALESCE(last_seen_at, $2), $2), offline_notified_at = NULL, updated_at = now() WHERE id = $1`,
			s.ID, time.Now()); err != nil {
			log.Printf("sensor %s last seen: %v", s.ID, err)
		}
	}
	return res, nil
}

// checkGeofences records which of the tenant's geofences a tracker is in
// and opens an incident for each breach (GeofenceBreach). Several zones
// broken by one position open one incident, named after the first.
func checkGeofences(ctx context.Context, tx pgx.Tx, s *Sensor, d Detection, raw []byte) (*models.Alert, Decision, error) {
	rows, err := tx.Query(ctx, `
		SELECT g.id, g.name, g.kind,
		       ST_Contains(g.area, ST_SetSRID(ST_MakePoint($3, $4), 4326)),
		       p.inside
		FROM geofences g
		LEFT JOIN geofence_presence p ON p.geofence_id = g.id AND p.sensor_id = $2
		WHERE g.tenant = $1 AND g.active AND (g.sensor_ids IS NULL OR $2 = ANY(g.sensor_ids))
		ORDER BY g.name`, s.Tenant, s.ID, d.Lon, d.Lat)
	if err != nil {
		return nil, Decision{}, fmt.Errorf("query geofences: %w", err)
	}
	type zone struct {
		id         uuid.UUID
		name, kind string
		inside     bool
		wasInside  *bool
	}
	var zones []zone
	for rows.Next() {
		var z zone
		if err := rows.Scan(&z.id, &z.name, &z.kind, &z.inside, &z.wasInside); err != nil {
			rows.Close()
			return nil, Decision{}, err
		}
		zones = append(zones, z)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, Decision{}, err
	}
	var breached []zone
	for _, z := range zones {
		if GeofenceBreach(z.kind, z.inside, z.wasInside) {
			breached = append(breached, z)
		}
		if _, err := tx.Exec(ctx, `
			UPSERT INTO geofence_presence (sensor_id, geofence_id, inside, updated_at)
			VALUES ($1, $2, $3, now())`, s.ID, z.id, z.inside); err != nil {
			return nil, Decision{}, fmt.Errorf("record geofence presence: %w", err)
		}
	}
	if len(breached) == 0 {
		return nil, Decision{Action: ActionStore, Reason: "within its geofences"}, nil
	}
	rule := GeofenceRule(breached[0].name, breached[0].kind)
	alert, err := openIncident(ctx, tx, &rule, s, d, nil, raw)
	if err != nil {
		return nil, Decision{}, err
	}
	return alert, Decision{Action: ActionOpen, Reason: "geofence " + breached[0].name}, nil
}

func recentDetections(ctx context.Context, tx pgx.Tx, tenant string, r Rule, d Detection) ([]Detection, error) {
	minLat, maxLat, minLon, maxLon := BoundingBox(d.Lat, d.Lon, r.SearchRadiusM())
	rows, err := tx.Query(ctx, `
		SELECT sensor_id, event_id, kind, observed_at, latitude, longitude, COALESCE(confidence, 1), value, alert_id
		FROM sensor_events
		WHERE tenant = $1 AND kind = ANY($2)
		  AND observed_at BETWEEN $3 AND $4
		  AND latitude BETWEEN $5 AND $6 AND longitude BETWEEN $7 AND $8
		  AND NOT (sensor_id = $9 AND event_id = $10)
		ORDER BY observed_at DESC
		LIMIT 500`,
		tenant, KindsFor(r.AlertType), d.At.Add(-r.SearchBefore()), d.At.Add(r.SearchAfter()),
		minLat, maxLat, minLon, maxLon, d.SensorID, d.EventID)
	if err != nil {
		return nil, fmt.Errorf("query recent detections: %w", err)
	}
	defer rows.Close()
	var out []Detection
	for rows.Next() {
		var x Detection
		if err := rows.Scan(&x.SensorID, &x.EventID, &x.Kind, &x.At, &x.Lat, &x.Lon, &x.Conf, &x.Value, &x.AlertID); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func openIncident(ctx context.Context, tx pgx.Tx, r *Rule, s *Sensor, d Detection, members []Detection, raw []byte) (*models.Alert, error) {
	enc, err := security.Encrypt(IncidentText(r, s, d, members, time.Since(d.At)))
	if err != nil {
		return nil, fmt.Errorf("encrypt incident text: %w", err)
	}
	a := &models.Alert{
		ID:                  uuid.New(),
		Status:              "PENDING",
		PriorityClass:       r.Priority,
		ClassificationLevel: service.ClassifyAlert(r.Priority, r.AlertType),
		Latitude:            d.Lat,
		Longitude:           d.Lon,
		LocationSource:      "SENSOR",
		ImpactRadiusMeters:  r.ImpactRadiusM,
		AlertType:           r.AlertType,
		ContentText:         &enc,
		CreatedAt:           time.Now().UTC(),
	}
	a.UpdatedAt = a.CreatedAt
	// No person reported this, so user_id is NULL.
	if _, err := tx.Exec(ctx, `
		INSERT INTO alerts (id, user_id, status, priority_class, location, impact_radius_meters, alert_type,
			content_text, verification_count, location_source, classification_level)
		VALUES ($1, NULL, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), $6, $7, $8, 0, $9, $10)`,
		a.ID, a.Status, a.PriorityClass, a.Longitude, a.Latitude, a.ImpactRadiusMeters, a.AlertType,
		a.ContentText, a.LocationSource, a.ClassificationLevel); err != nil {
		return nil, fmt.Errorf("insert incident: %w", err)
	}

	link := []string{d.SensorID + "\x00" + d.EventID}
	sensorIDs := []string{d.SensorID}
	for _, m := range members {
		link = append(link, m.SensorID+"\x00"+m.EventID)
		sensorIDs = append(sensorIDs, m.SensorID)
	}
	for _, k := range link {
		parts := strings.SplitN(k, "\x00", 2)
		if _, err := tx.Exec(ctx, `UPDATE sensor_events SET alert_id = $3 WHERE sensor_id = $1 AND event_id = $2`, parts[0], parts[1], a.ID); err != nil {
			return nil, fmt.Errorf("link detection: %w", err)
		}
	}
	err = db.InsertAudit(ctx, tx, db.AuditRecord{
		EntityID: a.ID,
		Action:   "SENSOR_INCIDENT",
		Changes: map[string]any{
			"rule": r.Kind, "alert_type": r.AlertType, "priority": r.Priority,
			"sensors": sensorIDs, "event_id": d.EventID, "tenant": s.Tenant,
			// Hash of the signed message as received: ties this record to
			// the stored envelope, which the proof endpoint re-verifies.
			"envelope_sha256": fmt.Sprintf("%x", sha256.Sum256(raw)), "secret_version": s.SecretVersion,
		},
		Classification: "RESTRICTED",
	})
	if err != nil {
		return nil, err
	}
	return a, nil
}

// RecordTelemetry implements Store.
func (st *PGStore) RecordTelemetry(ctx context.Context, s *Sensor, p *Payload, t Telemetry) error {
	_, err := st.Pool.Exec(ctx, `
		UPDATE sensors SET
			last_seen_at = greatest(COALESCE(last_seen_at, $2), $2),
			battery_pct = COALESCE($3, battery_pct),
			signal_dbm = COALESCE($4, signal_dbm),
			firmware = COALESCE($5, firmware),
			offline_notified_at = NULL,
			battery_notified_at = CASE WHEN COALESCE($3, battery_pct, 100) >= 30 THEN NULL ELSE battery_notified_at END,
			updated_at = now()
		WHERE id = $1`, s.ID, time.Now(), clampPct(t.BatteryPct), t.SignalDBM, t.Firmware)
	return err
}

func clampPct(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return &v
}

// RecordStatus implements Store. Only a status newer than the last one is
// applied, so a replayed old "online" cannot hide a sensor that went offline.
func (st *PGStore) RecordStatus(ctx context.Context, s *Sensor, connection string, at time.Time) (bool, error) {
	seen, notified := "last_seen_at", "offline_notified_at"
	if connection == "ONLINE" {
		seen, notified = "greatest(COALESCE(last_seen_at, now()), now())", "NULL"
	}
	tag, err := st.Pool.Exec(ctx, `
		UPDATE sensors SET connection = $2, status_at = $3, last_seen_at = `+seen+`, offline_notified_at = `+notified+`, updated_at = now()
		WHERE id = $1 AND (status_at IS NULL OR status_at < $3)`, s.ID, connection, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ---- Registry (used by the HTTP API) ----

// NewSecret returns a random 32-byte sensor secret, hex-encoded.
func NewSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Registration is what an operator supplies to register a sensor.
type Registration struct {
	ID          string   `json:"id"`
	Tenant      string   `json:"tenant"`
	DeviceClass string   `json:"device_class"`
	Name        string   `json:"name"`
	Latitude    *float64 `json:"latitude"`
	Longitude   *float64 `json:"longitude"`
	Threshold   *float64 `json:"threshold"`
	// AssetID links a tracker to the vehicle or vessel it is fitted to.
	AssetID *uuid.UUID `json:"asset_id"`
}

// DeviceClasses are the sensor types the registry accepts.
var DeviceClasses = []string{
	"acoustic", "panic_button", "wearable", "water_level", "rain_gauge", "seismic", "smoke", "heat",
	"gas", "radiation", "air_quality", "perimeter", "vehicle_tracker", "crash_detector", "infrastructure", "camera_analytics",
}

var deviceClassSet = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range DeviceClasses {
		m[c] = true
	}
	return m
}()

// InvalidError is a problem with what the operator supplied.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

func invalid(msg string) error { return &InvalidError{Msg: msg} }

// ErrSensorExists is returned when registering a taken ID.
var ErrSensorExists = errors.New("a sensor with that ID already exists")

// Validate checks a registration.
func (r *Registration) Validate() error {
	r.ID, r.Tenant, r.Name = strings.TrimSpace(r.ID), strings.TrimSpace(r.Tenant), strings.TrimSpace(r.Name)
	switch {
	case !ValidSensorID(r.ID):
		return invalid("sensor ID must be 3–64 lower-case letters, digits, '-' or '_'")
	case !ValidTenant(r.Tenant):
		return invalid("tenant must be a lower-case code such as 'ng'")
	case !deviceClassSet[r.DeviceClass]:
		return invalid(fmt.Sprintf("unknown device class %q", r.DeviceClass))
	case r.Name == "" || len(r.Name) > 120:
		return invalid("name is required (up to 120 characters)")
	}
	return validPosition(r.Latitude, r.Longitude)
}

func validPosition(lat, lon *float64) error {
	if (lat == nil) != (lon == nil) {
		return invalid("latitude and longitude go together")
	}
	if lat != nil && (*lat < -90 || *lat > 90 || *lon < -180 || *lon > 180) {
		return invalid("position out of range")
	}
	return nil
}

// Register stores a new sensor and returns it with its secret (shown once).
func (st *PGStore) Register(ctx context.Context, reg Registration, actor uuid.UUID) (*Sensor, string, error) {
	if reg.Tenant == "" {
		reg.Tenant = st.Tenant
	}
	if st.Tenant != "" && reg.Tenant != st.Tenant {
		return nil, "", invalid(fmt.Sprintf("this deployment serves tenant %q; register %q sensors in that tenant's deployment", st.Tenant, reg.Tenant))
	}
	if err := reg.Validate(); err != nil {
		return nil, "", err
	}
	secret, err := NewSecret()
	if err != nil {
		return nil, "", err
	}
	enc, err := security.Encrypt(secret)
	if err != nil {
		return nil, "", err
	}
	var s *Sensor
	err = st.retryTx(ctx, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `
			INSERT INTO sensors (id, tenant, device_class, name, latitude, longitude, threshold, secret_enc, created_by, asset_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			ON CONFLICT (id) DO NOTHING
			RETURNING `+sensorColumns,
			reg.ID, reg.Tenant, reg.DeviceClass, reg.Name, reg.Latitude, reg.Longitude, reg.Threshold, enc, nullUUID(actor), reg.AssetID)
		var err error
		s, err = scanSensor(row, nil)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSensorExists
		}
		if err != nil {
			return err
		}
		return db.InsertAudit(ctx, tx, db.AuditRecord{
			ActorID: actor, EntityID: EntityID(s.ID), Action: "REGISTER_SENSOR",
			Changes:        map[string]any{"sensor_id": s.ID, "tenant": s.Tenant, "device_class": s.DeviceClass, "name": s.Name},
			Classification: "RESTRICTED",
		})
	})
	if err != nil {
		return nil, "", err
	}
	return s, secret, nil
}

// Update is a partial change to a sensor.
type Update struct {
	Name      *string  `json:"name"`
	Status    *string  `json:"status"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Threshold *float64 `json:"threshold"`
	// AssetID links a tracker to a vehicle or vessel; "" unlinks it.
	AssetID *string `json:"asset_id"`
}

// Apply changes a sensor and records who did it.
func (st *PGStore) Apply(ctx context.Context, id string, u Update, actor uuid.UUID) (*Sensor, error) {
	if u.Status != nil {
		switch *u.Status {
		case StatusActive, StatusDisabled, StatusRetired:
		default:
			return nil, invalid("status must be ACTIVE, DISABLED or RETIRED")
		}
	}
	if u.Name != nil && (strings.TrimSpace(*u.Name) == "" || len(*u.Name) > 120) {
		return nil, invalid("name is required (up to 120 characters)")
	}
	if err := validPosition(u.Latitude, u.Longitude); err != nil {
		return nil, err
	}
	if u.AssetID != nil && *u.AssetID != "" {
		if _, err := uuid.Parse(*u.AssetID); err != nil {
			return nil, invalid("asset_id must be an asset's ID")
		}
	}
	var s *Sensor
	err := st.retryTx(ctx, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `
			UPDATE sensors SET
				name = COALESCE($2, name),
				status = COALESCE($3, status),
				latitude = COALESCE($4, latitude),
				longitude = COALESCE($5, longitude),
				threshold = COALESCE($6, threshold),
				armed = CASE WHEN $6 IS NULL THEN armed ELSE true END,
				asset_id = CASE WHEN $7::STRING IS NULL THEN asset_id WHEN $7::STRING = '' THEN NULL ELSE $7::STRING::UUID END,
				updated_at = now()
			WHERE id = $1
			RETURNING `+sensorColumns, id, u.Name, u.Status, u.Latitude, u.Longitude, u.Threshold, u.AssetID)
		var err error
		s, err = scanSensor(row, nil)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknownSensor
		}
		if err != nil {
			return err
		}
		return db.InsertAudit(ctx, tx, db.AuditRecord{
			ActorID: actor, EntityID: EntityID(id), Action: "UPDATE_SENSOR",
			Changes: map[string]any{"sensor_id": id, "change": u}, Classification: "RESTRICTED",
		})
	})
	return s, err
}

// RotateSecret issues a new secret; the old one stops working at once on
// this replica and within SensorCacheTTL on the others.
func (st *PGStore) RotateSecret(ctx context.Context, id string, actor uuid.UUID) (string, error) {
	secret, err := NewSecret()
	if err != nil {
		return "", err
	}
	enc, err := security.Encrypt(secret)
	if err != nil {
		return "", err
	}
	err = st.retryTx(ctx, func(tx pgx.Tx) error {
		// Keep the old secret (still encrypted) so events it signed can be
		// re-verified later; it no longer works for new messages.
		tag, err := tx.Exec(ctx, `
			INSERT INTO sensor_secret_history (sensor_id, version, secret_enc, created_at, retired_at)
			SELECT id, secret_version, secret_enc, updated_at, now() FROM sensors WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrUnknownSensor
		}
		if _, err := tx.Exec(ctx, `UPDATE sensors SET secret_enc = $2, secret_version = secret_version + 1, updated_at = now() WHERE id = $1`, id, enc); err != nil {
			return err
		}
		return db.InsertAudit(ctx, tx, db.AuditRecord{
			ActorID: actor, EntityID: EntityID(id), Action: "ROTATE_SENSOR_SECRET",
			Changes: map[string]any{"sensor_id": id}, Classification: "RESTRICTED",
		})
	})
	if err != nil {
		return "", err
	}
	return secret, nil
}

// List returns registered sensors, newest first.
func (st *PGStore) List(ctx context.Context, tenant string, limit int) ([]Sensor, error) {
	rows, err := st.Pool.Query(ctx, `SELECT `+sensorColumns+` FROM sensors WHERE ($1 = '' OR tenant = $1) ORDER BY created_at DESC LIMIT $2`, tenant, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Sensor{}
	for rows.Next() {
		s, err := scanSensor(rows, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// StoredEvent is an event as the API returns it.
type StoredEvent struct {
	EventID    string          `json:"event_id"`
	Kind       string          `json:"kind"`
	ObservedAt time.Time       `json:"observed_at"`
	ReceivedAt time.Time       `json:"received_at"`
	Confidence *float64        `json:"confidence,omitempty"`
	Latitude   float64         `json:"latitude"`
	Longitude  float64         `json:"longitude"`
	Value      *float64        `json:"value,omitempty"`
	Unit       *string         `json:"unit,omitempty"`
	AlertID    *uuid.UUID      `json:"alert_id,omitempty"`
	Data       json.RawMessage `json:"data,omitempty"`
}

// Events returns a sensor's most recent events.
func (st *PGStore) Events(ctx context.Context, id string, limit int) ([]StoredEvent, error) {
	rows, err := st.Pool.Query(ctx, `
		SELECT event_id, kind, observed_at, received_at, confidence, latitude, longitude, value, unit, alert_id, data
		FROM sensor_events WHERE sensor_id = $1 ORDER BY observed_at DESC LIMIT $2`, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoredEvent{}
	for rows.Next() {
		var e StoredEvent
		var data []byte
		if err := rows.Scan(&e.EventID, &e.Kind, &e.ObservedAt, &e.ReceivedAt, &e.Confidence, &e.Latitude, &e.Longitude, &e.Value, &e.Unit, &e.AlertID, &data); err != nil {
			return nil, err
		}
		if len(data) > 0 {
			e.Data = data
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func nullUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

// Proof is a stored event's signed message and whether it still verifies
// under the secret the sensor held when it sent it.
type Proof struct {
	SensorID       string `json:"sensor_id"`
	EventID        string `json:"event_id"`
	Envelope       string `json:"envelope"`
	EnvelopeSHA256 string `json:"envelope_sha256"`
	SecretVersion  int    `json:"secret_version"`
	Verified       bool   `json:"verified"`
	Detail         string `json:"detail"`
}

// ErrNoEnvelope is returned for events stored before envelopes were kept.
var ErrNoEnvelope = errors.New("this event was stored without its signed message")

// Prove re-verifies a stored event's signature.
func (st *PGStore) Prove(ctx context.Context, sensorID, eventID string) (*Proof, error) {
	var env *string
	var version *int
	var tenant string
	err := st.Pool.QueryRow(ctx, `SELECT envelope, secret_version, tenant FROM sensor_events WHERE sensor_id = $1 AND event_id = $2`, sensorID, eventID).Scan(&env, &version, &tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnknownSensor
	}
	if err != nil {
		return nil, err
	}
	if env == nil || version == nil {
		return nil, ErrNoEnvelope
	}
	p := &Proof{SensorID: sensorID, EventID: eventID, Envelope: *env, SecretVersion: *version,
		EnvelopeSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(*env)))}
	var enc string
	err = st.Pool.QueryRow(ctx, `
		SELECT secret_enc FROM sensors WHERE id = $1 AND secret_version = $2
		UNION ALL
		SELECT secret_enc FROM sensor_secret_history WHERE sensor_id = $1 AND version = $2
		LIMIT 1`, sensorID, *version).Scan(&enc)
	if err != nil {
		p.Detail = "the secret that signed this event is no longer held"
		return p, nil
	}
	hexSecret, err := security.Decrypt(enc)
	if err != nil {
		return nil, err
	}
	secret, err := hex.DecodeString(hexSecret)
	if err != nil {
		return nil, err
	}
	payload, err := Open([]byte(*env), Address{Tenant: tenant, SensorID: sensorID, Channel: ChannelEvents}, secret, time.Now(), 0)
	switch {
	case err != nil:
		p.Detail = err.Error()
	case payload.EID != eventID:
		p.Detail = "the signed message names another event"
	default:
		p.Verified = true
		p.Detail = fmt.Sprintf("signed by sensor %s with secret version %d", sensorID, *version)
	}
	return p, nil
}

// AddCounts adds one replica's ingest counts to the shared hourly totals.
func (st *PGStore) AddCounts(ctx context.Context, counts map[string]int64) error {
	bucket := time.Now().UTC().Truncate(time.Hour)
	for k, n := range counts {
		if _, err := st.Pool.Exec(ctx, `
			INSERT INTO sensor_ingest_counts (bucket, key, n) VALUES ($1, $2, $3)
			ON CONFLICT (bucket, key) DO UPDATE SET n = sensor_ingest_counts.n + excluded.n`, bucket, k, n); err != nil {
			return err
		}
	}
	return nil
}

// Summary is the last 24 hours across all replicas.
type Summary struct {
	Since      time.Time        `json:"since"`
	Accepted   int64            `json:"accepted"`
	Rejected   map[string]int64 `json:"rejected"`
	Retried    int64            `json:"retried"`
	Opened     int64            `json:"incidents_opened"`
	Attached   int64            `json:"detections_attached"`
	Detections int64            `json:"detections"`
}

// IngestSummary totals the shared counts since since.
func (st *PGStore) IngestSummary(ctx context.Context, since time.Time) (*Summary, error) {
	sum := &Summary{Since: since, Rejected: map[string]int64{}}
	rows, err := st.Pool.Query(ctx, `SELECT key, sum(n)::INT8 FROM sensor_ingest_counts WHERE bucket >= $1 GROUP BY key`, since.Truncate(time.Hour))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int64
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		switch {
		case k == "accepted":
			sum.Accepted = n
		case k == "retry":
			sum.Retried = n
		case k == "opened":
			sum.Opened = n
		case k == "attached":
			sum.Attached = n
		case strings.HasPrefix(k, "rejected:"):
			sum.Rejected[strings.TrimPrefix(k, "rejected:")] = n
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	err = st.Pool.QueryRow(ctx, `SELECT count(*) FROM sensor_events WHERE received_at >= $1`, since).Scan(&sum.Detections)
	return sum, err
}

// Attention is a sensor someone should look at, reported once until it
// recovers.
type Attention struct {
	SensorID string
	Name     string
	Reason   string // offline, silent, battery
	Battery  *int
}

// SilentAfter is how long an online sensor may send nothing before it counts
// as silent (the dashboard uses the same rule).
const SilentAfter = 30 * time.Minute

// ClaimAttention marks and returns sensors that went offline or silent, or
// whose battery fell below 20%, since they were last reported. Each is
// returned to one caller only, however many replicas ask.
func (st *PGStore) ClaimAttention(ctx context.Context) ([]Attention, error) {
	var out []Attention
	rows, err := st.Pool.Query(ctx, `
		UPDATE sensors SET offline_notified_at = now()
		WHERE status = 'ACTIVE' AND offline_notified_at IS NULL AND last_seen_at IS NOT NULL
		  AND (connection = 'OFFLINE' OR last_seen_at < $1)
		RETURNING id, name, CASE WHEN connection = 'OFFLINE' THEN 'offline' ELSE 'silent' END, battery_pct`, time.Now().Add(-SilentAfter))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var a Attention
		if err := rows.Scan(&a.SensorID, &a.Name, &a.Reason, &a.Battery); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, a)
	}
	rows.Close()
	rows, err = st.Pool.Query(ctx, `
		UPDATE sensors SET battery_notified_at = now()
		WHERE status = 'ACTIVE' AND battery_notified_at IS NULL AND battery_pct < 20
		RETURNING id, name, 'battery', battery_pct`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var a Attention
		if err := rows.Scan(&a.SensorID, &a.Name, &a.Reason, &a.Battery); err != nil {
			return out, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
