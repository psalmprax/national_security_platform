package sensors

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"national_security_platform/backend/core-api/internal/mq"
)

// The same vector is checked by tools/sensor-sim/test_signing.py, so the
// simulator (and any device firmware written from it) signs exactly as the
// platform verifies.
const (
	vectorSecretHex = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	vectorPayload   = `{"v":1,"eid":"e1","sid":"lagos-pb-001","ten":"ng","ts":"2026-12-01T09:12:44.120Z","kind":"panic.button"}`
	vectorSig       = "6ddbe53b05ed9294516231dfcd07454551d438219948e72c3a3bfb55d7ba37f7"
)

func vectorSecret(t *testing.T) []byte {
	b, err := hex.DecodeString(vectorSecretHex)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSignMatchesCrossLanguageVector(t *testing.T) {
	env := Sign([]byte(vectorPayload), vectorSecret(t))
	if env.S != vectorSig {
		t.Fatalf("signature = %s, want %s", env.S, vectorSig)
	}
	raw, _ := json.Marshal(env)
	now := time.Date(2026, 12, 1, 9, 13, 0, 0, time.UTC)
	p, err := Open(raw, Address{Tenant: "ng", SensorID: "lagos-pb-001", Channel: ChannelEvents}, vectorSecret(t), now, MaxEventAge)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if p.Kind != "panic.button" || p.Confidence() != 1 {
		t.Fatalf("payload = %+v", p)
	}
}

func TestParseSubject(t *testing.T) {
	a, err := ParseSubject("nsp.v1.ng.sensors.lagos-ac-014.events")
	if err != nil || a.Tenant != "ng" || a.SensorID != "lagos-ac-014" || a.Channel != ChannelEvents {
		t.Fatalf("got %+v, %v", a, err)
	}
	if got := Subject("ng", "lagos-ac-014", ChannelEvents); got != "nsp.v1.ng.sensors.lagos-ac-014.events" {
		t.Fatalf("Subject = %s", got)
	}
	for _, bad := range []string{
		"alerts.new",
		"nsp.v1.ng.sensors.lagos-ac-014.config",     // platform → device only
		"nsp.v1.NG.sensors.lagos-ac-014.events",     // upper-case tenant
		"nsp.v1.ng.sensors.x.events",                // ID too short
		"nsp.v2.ng.sensors.lagos-ac-014.events",     // other version
		"nsp.v1.ng.devices.lagos-ac-014.events",     // not sensors
		"nsp.v1.ng.sensors.lagos-ac-014.events.foo", // extra token
	} {
		if _, err := ParseSubject(bad); !errors.Is(err, ErrReject) {
			t.Errorf("ParseSubject(%q) = %v, want rejection", bad, err)
		}
	}
}

func envelope(t *testing.T, secret []byte, p map[string]any) []byte {
	t.Helper()
	body, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(Sign(body, secret))
	return raw
}

func basePayload(now time.Time) map[string]any {
	return map[string]any{"v": 1, "eid": "e-1", "sid": "lagos-ac-014", "ten": "ng", "ts": now.Format(time.RFC3339Nano), "kind": "acoustic.gunshot", "conf": 0.9}
}

func TestOpenRejects(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	addr := Address{Tenant: "ng", SensorID: "lagos-ac-014", Channel: ChannelEvents}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	with := func(k string, v any) map[string]any {
		p := basePayload(now)
		if v == nil {
			delete(p, k)
		} else {
			p[k] = v
		}
		return p
	}
	cases := []struct {
		name   string
		raw    []byte
		secret []byte
		reason string
	}{
		{"not json", []byte("hello"), secret, "envelope"},
		{"wrong secret", envelope(t, []byte("another-secret-another-secret-00"), basePayload(now)), secret, "signature"},
		{"other sensor", envelope(t, secret, with("sid", "lagos-ac-015")), secret, "mismatch"},
		{"other tenant", envelope(t, secret, with("ten", "gh")), secret, "mismatch"},
		{"stale", envelope(t, secret, with("ts", now.Add(-25*time.Hour).Format(time.RFC3339))), secret, "stale"},
		{"future", envelope(t, secret, with("ts", now.Add(6*time.Minute).Format(time.RFC3339))), secret, "stale"},
		{"version", envelope(t, secret, with("v", 2)), secret, "payload"},
		{"no eid", envelope(t, secret, with("eid", nil)), secret, "payload"},
		{"bad kind", envelope(t, secret, with("kind", "Gunshot!")), secret, "payload"},
		{"conf > 1", envelope(t, secret, with("conf", 1.5)), secret, "payload"},
		{"lat only", envelope(t, secret, with("lat", 6.5)), secret, "payload"},
		{"too large", []byte(`{"p":"` + strings.Repeat("A", MaxMessageBytes) + `","s":"00"}`), secret, "too_large"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Open(c.raw, addr, c.secret, now, MaxEventAge)
			if !errors.Is(err, ErrReject) {
				t.Fatalf("err = %v, want rejection", err)
			}
			if !errors.Is(err, mq.ErrDiscard) {
				t.Fatalf("rejection must remove the message from the stream: %v", err)
			}
			if got := RejectReason(err); got != c.reason {
				t.Fatalf("reason = %q, want %q (%v)", got, c.reason, err)
			}
		})
	}
}

func TestMessageAgeLimitsByChannel(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	p := basePayload(now.Add(-3 * time.Hour)) // a last will signed at connect time
	p["kind"] = "status.offline"
	raw := envelope(t, secret, p)
	addr := Address{Tenant: "ng", SensorID: "lagos-ac-014", Channel: ChannelStatus}
	if _, err := Open(raw, addr, secret, now, MaxAge(ChannelStatus)); err != nil {
		t.Fatalf("status without age check: %v", err)
	}
	if _, err := Open(raw, addr, secret, now, MaxAge(ChannelTelemetry)); RejectReason(err) != "stale" {
		t.Fatalf("telemetry three hours old: %v", err)
	}
	// An event stored by a sensor without coverage and sent hours later is accepted.
	p["kind"] = "panic.button"
	if _, err := Open(envelope(t, secret, p), Address{Tenant: "ng", SensorID: "lagos-ac-014", Channel: ChannelEvents}, secret, now, MaxAge(ChannelEvents)); err != nil {
		t.Fatalf("event three hours old: %v", err)
	}
}
