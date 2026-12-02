// Package sensors ingests detections, readings and status from field sensors
// that publish over MQTT. NATS has MQTT built in: a device publishing to
// nsp/v1/{tenant}/sensors/{sensorId}/events arrives on the NATS subject
// nsp.v1.{tenant}.sensors.{sensorId}.events, where a JetStream stream keeps
// it until core-api has processed it.
//
// Every message is signed with the sensor's own secret, on top of the
// per-sensor broker login (internal/brokerauth). Accepted
// events are stored; the rules in rules.go decide when they open an incident.
// The contract is in docs/use-cases-and-realtime.md.
package sensors

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"national_security_platform/backend/core-api/internal/mq"
)

// Channels a sensor publishes on.
const (
	ChannelEvents    = "events"
	ChannelTelemetry = "telemetry"
	ChannelStatus    = "status"
	ChannelConfig    = "config" // platform → device
)

// SubjectRoot is the NATS form of the MQTT topic root nsp/v1.
const SubjectRoot = "nsp.v1"

// MaxSkew is how far ahead of server time a message may be, and how old a
// telemetry message may be.
const MaxSkew = 5 * time.Minute

// MaxEventAge is how old an event may be when it arrives. Sensors without
// coverage store events and send them later; replays are stopped by the
// database key (sensor, eid), not by age, so a long window is safe as long
// as stored events are kept longer than this (see migration 000039).
const MaxEventAge = 24 * time.Hour

// MaxAge returns how old a message on channel may be (0: no limit, for
// status messages, which are ordered by timestamp instead).
func MaxAge(channel string) time.Duration {
	switch channel {
	case ChannelEvents:
		return MaxEventAge
	case ChannelStatus:
		return 0
	default:
		return MaxSkew
	}
}

// MaxMessageBytes bounds a single envelope.
const MaxMessageBytes = 16 * 1024

var (
	tenantRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,15}$`)
	sensorRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,63}$`)
	kindRe   = regexp.MustCompile(`^[a-z]+(\.[a-z0-9_]+){0,3}$`)
)

// ValidTenant reports whether s is an acceptable tenant code.
func ValidTenant(s string) bool { return tenantRe.MatchString(s) }

// ValidSensorID reports whether s is an acceptable sensor ID.
func ValidSensorID(s string) bool { return sensorRe.MatchString(s) }

// Address is where a message came from, taken from its subject.
type Address struct {
	Tenant   string
	SensorID string
	Channel  string
}

// Subject returns the NATS subject for a sensor channel.
func Subject(tenant, sensorID, channel string) string {
	return fmt.Sprintf("%s.%s.sensors.%s.%s", SubjectRoot, tenant, sensorID, channel)
}

// EventSubjects and RoutineSubjects split the SENSORS stream between its
// two consumers; StreamSubjects is all of them.
var (
	EventSubjects   = []string{SubjectRoot + ".*.sensors.*." + ChannelEvents}
	RoutineSubjects = []string{
		SubjectRoot + ".*.sensors.*." + ChannelTelemetry,
		SubjectRoot + ".*.sensors.*." + ChannelStatus,
	}
	StreamSubjects = append(append([]string{}, EventSubjects...), RoutineSubjects...)
)

// ParseSubject splits nsp.v1.{tenant}.sensors.{sensorId}.{channel}.
func ParseSubject(subject string) (Address, error) {
	parts := strings.Split(subject, ".")
	if len(parts) != 6 || parts[0] != "nsp" || parts[1] != "v1" || parts[3] != "sensors" {
		return Address{}, reject("subject", "not a sensor subject: %q", subject)
	}
	a := Address{Tenant: parts[2], SensorID: parts[4], Channel: parts[5]}
	if !ValidTenant(a.Tenant) || !ValidSensorID(a.SensorID) {
		return Address{}, reject("subject", "bad tenant or sensor ID in %q", subject)
	}
	switch a.Channel {
	case ChannelEvents, ChannelTelemetry, ChannelStatus:
	default:
		return Address{}, reject("subject", "unknown channel %q", a.Channel)
	}
	return a, nil
}

// Envelope is what a device publishes: the payload's exact bytes and their
// HMAC-SHA256 under the sensor's secret.
type Envelope struct {
	P string `json:"p"`
	S string `json:"s"`
}

// Payload is the signed content of a message.
type Payload struct {
	V    int             `json:"v"`
	EID  string          `json:"eid"`
	SID  string          `json:"sid"`
	Ten  string          `json:"ten"`
	TS   time.Time       `json:"ts"`
	Kind string          `json:"kind"`
	Conf *float64        `json:"conf,omitempty"`
	Lat  *float64        `json:"lat,omitempty"`
	Lon  *float64        `json:"lon,omitempty"`
	Acc  *float64        `json:"acc,omitempty"`
	Val  *float64        `json:"val,omitempty"`
	Unit *string         `json:"unit,omitempty"`
	Seq  *int64          `json:"seq,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

// Confidence returns conf, or 1 when the device sent none (a button press).
func (p *Payload) Confidence() float64 {
	if p.Conf == nil {
		return 1
	}
	return *p.Conf
}

// Sign builds the envelope for payload bytes. Devices and the simulator do
// the same; the platform uses it in tests.
func Sign(payload, secret []byte) Envelope {
	m := hmac.New(sha256.New, secret)
	m.Write(payload)
	return Envelope{P: base64.StdEncoding.EncodeToString(payload), S: hex.EncodeToString(m.Sum(nil))}
}

// ErrReject marks a message that can never be accepted (bad signature,
// unknown sensor, malformed). It is removed from the stream, not retried.
var ErrReject = fmt.Errorf("sensor message rejected: %w", mq.ErrDiscard)

// RejectError carries the reason a message was rejected, for counting.
type RejectError struct {
	Reason string
	Detail string
}

func (e *RejectError) Error() string {
	return "sensor message rejected (" + e.Reason + "): " + e.Detail
}
func (e *RejectError) Unwrap() error { return ErrReject }

func reject(reason, format string, args ...any) error {
	return &RejectError{Reason: reason, Detail: fmt.Sprintf(format, args...)}
}

// RejectReason returns the reason of a rejection, or "" for other errors.
func RejectReason(err error) string {
	var r *RejectError
	if errors.As(err, &r) {
		return r.Reason
	}
	return ""
}

// Open verifies an envelope from addr and returns its payload. maxAge is
// how old the payload may be (0: any age). Status messages have no limit: a
// last-will "offline" is signed when the device connects and published by
// the broker later, so status messages are ordered by timestamp instead (see
// Store.RecordStatus). Nothing may be more than MaxSkew in the future.
func Open(raw []byte, addr Address, secret []byte, now time.Time, maxAge time.Duration) (*Payload, error) {
	if len(raw) > MaxMessageBytes {
		return nil, reject("too_large", "%d bytes", len(raw))
	}
	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil || env.P == "" || env.S == "" {
		return nil, reject("envelope", "not a signed envelope")
	}
	body, err := base64.StdEncoding.DecodeString(env.P)
	if err != nil {
		return nil, reject("envelope", "payload is not base64")
	}
	sig, err := hex.DecodeString(env.S)
	if err != nil || len(sig) != sha256.Size {
		return nil, reject("signature", "signature is not a hex SHA-256 HMAC")
	}
	m := hmac.New(sha256.New, secret)
	m.Write(body)
	if !hmac.Equal(sig, m.Sum(nil)) {
		return nil, reject("signature", "signature does not verify")
	}

	var p Payload
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&p); err != nil {
		return nil, reject("payload", "payload is not valid JSON: %v", err)
	}
	if p.V != 1 {
		return nil, reject("payload", "unsupported version %d", p.V)
	}
	if p.SID != addr.SensorID || p.Ten != addr.Tenant {
		return nil, reject("mismatch", "payload names %s/%s but arrived on %s/%s", p.Ten, p.SID, addr.Tenant, addr.SensorID)
	}
	if p.EID == "" || len(p.EID) > 64 {
		return nil, reject("payload", "eid must be 1–64 characters")
	}
	if p.TS.IsZero() {
		return nil, reject("payload", "ts is required")
	}
	if maxAge > 0 {
		d := now.Sub(p.TS)
		if d < -MaxSkew {
			return nil, reject("stale", "ts %s is %s ahead of server time", p.TS.Format(time.RFC3339), (-d).Round(time.Second))
		}
		if d > maxAge {
			return nil, reject("stale", "ts %s is %s old (limit %s)", p.TS.Format(time.RFC3339), d.Round(time.Second), maxAge)
		}
	}
	if !kindRe.MatchString(p.Kind) {
		return nil, reject("payload", "bad kind %q", p.Kind)
	}
	if p.Conf != nil && (*p.Conf < 0 || *p.Conf > 1 || math.IsNaN(*p.Conf)) {
		return nil, reject("payload", "conf must be between 0 and 1")
	}
	if (p.Lat == nil) != (p.Lon == nil) {
		return nil, reject("payload", "lat and lon go together")
	}
	if p.Lat != nil && (*p.Lat < -90 || *p.Lat > 90 || *p.Lon < -180 || *p.Lon > 180) {
		return nil, reject("payload", "position out of range")
	}
	if p.Val != nil && (math.IsNaN(*p.Val) || math.IsInf(*p.Val, 0)) {
		return nil, reject("payload", "val must be a number")
	}
	return &p, nil
}
