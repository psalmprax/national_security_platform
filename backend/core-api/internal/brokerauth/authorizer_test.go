package brokerauth

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nkeys"

	"national_security_platform/backend/core-api/internal/sensors"
)

var now0 = time.Date(2026, 12, 1, 9, 12, 44, 0, time.UTC) // unix 1796116364

func secretBytes(t *testing.T) []byte {
	b, err := hex.DecodeString("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Shared with tools/sensor-sim/test_signing.py.
func TestSensorPasswordMatchesCrossLanguageVector(t *testing.T) {
	got := SensorPassword(secretBytes(t), "ng", "lagos-pb-001", now0)
	want := "v1:1796116364:49b7e9f64d2248b8dcfadd56857be7aa4076f4ce0d2b2c631b8cf0e0322be3bc"
	if got != want {
		t.Fatalf("password = %s, want %s", got, want)
	}
}

type fixture struct {
	authz   *Authorizer
	sensors map[string]*sensors.Sensor
	users   map[string]uuid.UUID // token → user
	expiry  time.Time
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{sensors: map[string]*sensors.Sensor{}, users: map[string]uuid.UUID{}, expiry: now0.Add(time.Hour)}
	f.sensors["lagos-pb-001"] = &sensors.Sensor{ID: "lagos-pb-001", Tenant: "ng", Status: sensors.StatusActive, Secret: secretBytes(t)}
	f.sensors["lagos-pb-002"] = &sensors.Sensor{ID: "lagos-pb-002", Tenant: "ng", Status: sensors.StatusDisabled, Secret: secretBytes(t)}
	f.sensors["accra-pb-001"] = &sensors.Sensor{ID: "accra-pb-001", Tenant: "gh", Status: sensors.StatusActive, Secret: secretBytes(t)}
	f.authz = &Authorizer{
		Tenant: "ng",
		Now:    func() time.Time { return now0 },
		Sensor: func(_ context.Context, id string) (*sensors.Sensor, error) {
			if s, ok := f.sensors[id]; ok {
				return s, nil
			}
			return nil, sensors.ErrUnknownSensor
		},
		User: func(_ context.Context, token string) (uuid.UUID, time.Time, error) {
			if id, ok := f.users[token]; ok {
				return id, f.expiry, nil
			}
			return uuid.Nil, time.Time{}, errors.New("invalid session token")
		},
	}
	return f
}

func mqttReq(user, pass string) *AuthRequest {
	return &AuthRequest{Client: ClientInfo{Kind: "Client", Type: "mqtt"}, Connect: ConnectOptions{Username: user, Password: pass}}
}

func TestSensorLoginGrantsOnlyItsOwnTopics(t *testing.T) {
	f := newFixture(t)
	g, err := f.authz.Authorize(context.Background(), mqttReq("lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-001", now0.Add(-time.Minute))))
	if err != nil {
		t.Fatal(err)
	}
	wantPub := []string{"nsp.v1.ng.sensors.lagos-pb-001.events", "nsp.v1.ng.sensors.lagos-pb-001.telemetry", "nsp.v1.ng.sensors.lagos-pb-001.status"}
	if strings.Join(g.Pub, ",") != strings.Join(wantPub, ",") || strings.Join(g.Sub, ",") != "nsp.v1.ng.sensors.lagos-pb-001.config,nsp.v1.ng.time" {
		t.Fatalf("grant = %+v", g)
	}
	if !g.Expires.Equal(now0.Add(SensorSessionTTL)) {
		t.Fatalf("expires %v", g.Expires)
	}
}

func TestSensorLoginRefusals(t *testing.T) {
	f := newFixture(t)
	other := make([]byte, 32)
	cases := map[string]*AuthRequest{
		"wrong secret":       mqttReq("lagos-pb-001", SensorPassword(other, "ng", "lagos-pb-001", now0)),
		"another sensor's":   mqttReq("lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-009", now0)),
		"stale password":     mqttReq("lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-001", now0.Add(-6*time.Minute))),
		"future password":    mqttReq("lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-001", now0.Add(6*time.Minute))),
		"plain secret":       mqttReq("lagos-pb-001", hex.EncodeToString(secretBytes(t))),
		"disabled sensor":    mqttReq("lagos-pb-002", SensorPassword(secretBytes(t), "ng", "lagos-pb-002", now0)),
		"other tenant":       mqttReq("accra-pb-001", SensorPassword(secretBytes(t), "gh", "accra-pb-001", now0)),
		"unknown sensor":     mqttReq("lagos-pb-404", SensorPassword(secretBytes(t), "ng", "lagos-pb-404", now0)),
		"bad sensor ID":      mqttReq("Lagos PB", "v1:1:00"),
		"not MQTT":           {Client: ClientInfo{Kind: "Client", Type: "nats"}, Connect: ConnectOptions{Username: "lagos-pb-001", Password: SensorPassword(secretBytes(t), "ng", "lagos-pb-001", now0)}},
		"leaf node":          {Client: ClientInfo{Kind: "Leafnode"}, Connect: ConnectOptions{Username: "lagos-pb-001", Password: SensorPassword(secretBytes(t), "ng", "lagos-pb-001", now0)}},
		"shared device user": mqttReq("devices", "device_password_change_immediately"),
	}
	for name, req := range cases {
		if _, err := f.authz.Authorize(context.Background(), req); !errors.Is(err, ErrDenied) {
			t.Errorf("%s: err = %v, want denial", name, err)
		}
	}
}

func TestAppUserLoginGrantsOnlyTheirInboxAndPublicWarnings(t *testing.T) {
	f := newFixture(t)
	alice, bob := uuid.New(), uuid.New()
	f.users["alice-token"] = alice

	g, err := f.authz.Authorize(context.Background(), mqttReq(UserPrefix+alice.String(), "alice-token"))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Sub) != 2 || g.Sub[0] != "nsp.v1.ng.users."+alice.String()+".inbox" || g.Sub[1] != "nsp.v1.ng.warnings" ||
		len(g.Pub) != 1 || !strings.HasSuffix(g.Pub[0], alice.String()+".presence") {
		t.Fatalf("grant = %+v", g)
	}
	if !g.Expires.Equal(f.expiry) {
		t.Fatal("app login must end when the session token does")
	}
	if _, err := f.authz.Authorize(context.Background(), mqttReq(UserPrefix+bob.String(), "alice-token")); !errors.Is(err, ErrDenied) {
		t.Fatalf("Alice's token as Bob: %v", err)
	}
	if _, err := f.authz.Authorize(context.Background(), mqttReq(UserPrefix+alice.String(), "forged")); !errors.Is(err, ErrDenied) {
		t.Fatalf("bad token: %v", err)
	}
	f.expiry = now0.Add(-time.Second)
	if _, err := f.authz.Authorize(context.Background(), mqttReq(UserPrefix+alice.String(), "alice-token")); !errors.Is(err, ErrDenied) {
		t.Fatalf("expired session: %v", err)
	}
}

// serverRequest builds the request JWT a NATS server would send.
func serverRequest(t *testing.T, server nkeys.KeyPair, user, pass string) ([]byte, string) {
	t.Helper()
	spub, _ := server.PublicKey()
	ukp, _ := nkeys.CreateUser()
	upub, _ := ukp.PublicKey()
	c := &authRequestClaims{
		ClaimsData: ClaimsData{Issuer: spub, Subject: spub, Audience: "nats-authorization-request", IssuedAt: now0.Unix()},
		Nats: AuthRequest{
			Server: ServerID{Name: "nsp-nats-1", ID: spub}, UserNkey: upub,
			Client:  ClientInfo{Kind: "Client", Type: "mqtt", Host: "10.0.0.7"},
			Connect: ConnectOptions{Username: user, Password: pass}, Type: "authorization_request", Version: 2,
		},
	}
	tok, err := encode(c, func(id string) { c.ID = id }, server)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(tok), upub
}

func TestCalloutResponseIsASignedUserJWT(t *testing.T) {
	f := newFixture(t)
	issuer, _ := nkeys.CreateAccount()
	ipub, _ := issuer.PublicKey()
	server, _ := nkeys.CreateServer()
	spub, _ := server.PublicKey()
	svc := &Service{Authz: f.authz, Key: issuer, Account: "APP"}

	req, upub := serverRequest(t, server, "lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-001", now0))
	raw, err := svc.Handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	verify(t, string(raw), issuer)
	var resp authResponseClaims
	if err := decodeClaims(string(raw), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Issuer != ipub || resp.Audience != spub || resp.Subject != upub || resp.Nats.Type != "authorization_response" || resp.Nats.Error != "" || resp.ID == "" {
		t.Fatalf("response claims = %+v", resp)
	}
	verify(t, resp.Nats.JWT, issuer)
	var uc userClaims
	if err := decodeClaims(resp.Nats.JWT, &uc); err != nil {
		t.Fatal(err)
	}
	if uc.Audience != "APP" || uc.Subject != upub || uc.Issuer != ipub || uc.Nats.Type != "user" || uc.Nats.Subs != -1 ||
		len(uc.Nats.Pub.Allow) != 3 || uc.Nats.AllowedConnectionTypes[0] != "MQTT" || uc.Expires != now0.Add(SensorSessionTTL).Unix() {
		t.Fatalf("user claims = %+v", uc)
	}

	// A refusal is signed too, carries no JWT and does not say why.
	req, _ = serverRequest(t, server, "lagos-pb-001", "v1:1:deadbeef")
	raw, err = svc.Handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	verify(t, string(raw), issuer)
	resp = authResponseClaims{}
	_ = decodeClaims(string(raw), &resp)
	if resp.Nats.JWT != "" || resp.Nats.Error != "not authorized" {
		t.Fatalf("refusal = %+v", resp.Nats)
	}
	if st := svc.Stats(); st["allowed"] != 1 || st["denied"] != 1 {
		t.Fatalf("stats = %v", st)
	}
}

func TestForgedRequestIsIgnored(t *testing.T) {
	f := newFixture(t)
	issuer, _ := nkeys.CreateAccount()
	svc := &Service{Authz: f.authz, Key: issuer, Account: "APP"}
	server, _ := nkeys.CreateServer()
	req, _ := serverRequest(t, server, "lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-001", now0))
	parts := strings.Split(string(req), ".")
	body, _ := base64.RawURLEncoding.DecodeString(parts[1])
	tampered := strings.Replace(string(body), `"user":"lagos-pb-001"`, `"user":"lagos-pb-002"`, 1)
	forged := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(tampered)) + "." + parts[2]
	if _, err := svc.Handle(context.Background(), []byte(forged)); err == nil {
		t.Fatal("tampered request was answered")
	}
	if _, err := svc.Handle(context.Background(), []byte("not a jwt")); err == nil {
		t.Fatal("garbage was answered")
	}
}

func verify(t *testing.T, token string, kp nkeys.KeyPair) {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %q", token)
	}
	if h, _ := base64.RawURLEncoding.DecodeString(parts[0]); string(h) != jwtHeader {
		t.Fatalf("header = %s", h)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	if err := kp.Verify([]byte(parts[0]+"."+parts[1]), sig); err != nil {
		t.Fatalf("signature: %v", err)
	}
}
