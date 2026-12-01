package brokerauth

// Runs against a NATS server started from infra/nats/nats.conf (CI does):
//
//	NSP_TEST_NATS_URL=nats://core:<pw>@localhost:4222   platform services
//	NSP_TEST_AUTH_URL=nats://auth:<pw>@localhost:4222   callout user
//	NSP_TEST_CALLOUT_SEED=SA...                          matches NATS_CALLOUT_ISSUER
//	NSP_TEST_MQTT_ADDR=localhost:1883
//	NSP_TEST_SIMULATOR=../../../../tools/sensor-sim/sensorsim.py (optional)

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"

	"national_security_platform/backend/core-api/internal/sensors"
)

// ---- a minimal MQTT 3.1.1 client, enough to test the broker ----

type mqttConn struct {
	c  net.Conn
	r  *bufio.Reader
	id uint16
}

func mqttString(s string) []byte {
	b := make([]byte, 2+len(s))
	binary.BigEndian.PutUint16(b, uint16(len(s)))
	copy(b[2:], s)
	return b
}

func packet(header byte, body []byte) []byte {
	out := []byte{header}
	n := len(body)
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		out = append(out, d)
		if n == 0 {
			break
		}
	}
	return append(out, body...)
}

func (m *mqttConn) read() (byte, []byte, error) {
	_ = m.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	h, err := m.r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n, mult := 0, 1
	for {
		d, err := m.r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		n += int(d&0x7f) * mult
		if d&0x80 == 0 {
			break
		}
		mult *= 128
	}
	body := make([]byte, n)
	_, err = io.ReadFull(m.r, body)
	return h, body, err
}

// dialBroker opens TCP, or TLS when NSP_TEST_MQTT_CA names the CA that
// signed the broker's certificate (the production listener).
func dialBroker() (net.Conn, error) {
	addr := os.Getenv("NSP_TEST_MQTT_ADDR")
	ca := os.Getenv("NSP_TEST_MQTT_CA")
	if ca == "" {
		return net.DialTimeout("tcp", addr, 5*time.Second)
	}
	pemBytes, err := os.ReadFile(ca)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pemBytes)
	host := strings.Split(addr, ":")[0]
	return tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr, &tls.Config{RootCAs: pool, ServerName: host, MinVersion: tls.VersionTLS12})
}

// mqttDial connects and returns the CONNACK return code (0 = accepted).
func mqttDial(t *testing.T, clientID, user, pass string) (*mqttConn, byte, error) {
	t.Helper()
	c, err := dialBroker()
	if err != nil {
		t.Fatalf("dial MQTT: %v", err)
	}
	var body []byte
	body = append(body, mqttString("MQTT")...)
	body = append(body, 4, 0x80|0x40|0x02, 0, 30) // level 4; username, password, clean session; keepalive 30 s
	body = append(body, mqttString(clientID)...)
	body = append(body, mqttString(user)...)
	body = append(body, mqttString(pass)...)
	if _, err := c.Write(packet(0x10, body)); err != nil {
		return nil, 0, err
	}
	m := &mqttConn{c: c, r: bufio.NewReader(c)}
	h, b, err := m.read()
	if err != nil {
		c.Close()
		return nil, 0, err // the server may just close the connection
	}
	if h != 0x20 || len(b) != 2 {
		c.Close()
		return nil, 0, fmt.Errorf("expected CONNACK, got %#x", h)
	}
	if b[1] != 0 {
		c.Close()
	}
	return m, b[1], nil
}

func (m *mqttConn) publish(topic string, payload []byte) error {
	m.id++
	body := append(mqttString(topic), byte(m.id>>8), byte(m.id))
	body = append(body, payload...)
	if _, err := m.c.Write(packet(0x32, body)); err != nil { // QoS 1
		return err
	}
	h, _, err := m.read()
	if err != nil {
		return err
	}
	if h&0xf0 != 0x40 {
		return fmt.Errorf("expected PUBACK, got %#x", h)
	}
	return nil
}

// subscribe returns the granted QoS (0x80 = refused).
func (m *mqttConn) subscribe(filter string) (byte, error) {
	m.id++
	body := append([]byte{byte(m.id >> 8), byte(m.id)}, mqttString(filter)...)
	body = append(body, 1)
	if _, err := m.c.Write(packet(0x82, body)); err != nil {
		return 0, err
	}
	for {
		h, b, err := m.read()
		if err != nil {
			return 0, err
		}
		if h&0xf0 == 0x90 && len(b) >= 3 {
			return b[2], nil
		}
	}
}

// next returns the next message delivered to the client.
func (m *mqttConn) next() (string, []byte, error) {
	for {
		h, b, err := m.read()
		if err != nil {
			return "", nil, err
		}
		if h&0xf0 != 0x30 {
			continue
		}
		tl := int(binary.BigEndian.Uint16(b))
		topic := string(b[2 : 2+tl])
		rest := b[2+tl:]
		if qos := (h >> 1) & 3; qos > 0 {
			_, _ = m.c.Write(packet(0x40, rest[:2]))
			rest = rest[2:]
		}
		return topic, rest, nil
	}
}

func (m *mqttConn) close() {
	_, _ = m.c.Write([]byte{0xe0, 0})
	m.c.Close()
}

// ---- the test ----

func TestBrokerGivesEachClientItsOwnTopics(t *testing.T) {
	if os.Getenv("NSP_TEST_MQTT_ADDR") == "" || os.Getenv("NSP_TEST_AUTH_URL") == "" {
		t.Skip("NSP_TEST_MQTT_ADDR / NSP_TEST_AUTH_URL not set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	f := newFixture(t)
	f.authz.Now = time.Now
	f.expiry = time.Now().Add(time.Hour)
	simSecret := make([]byte, 32)
	for i := range simSecret {
		simSecret[i] = byte(200 - i)
	}
	f.sensors["it-sim-001"] = &sensors.Sensor{ID: "it-sim-001", Tenant: "ng", Status: sensors.StatusActive, Secret: simSecret}
	alice, bob := uuid.New(), uuid.New()
	f.users["alice-session"] = alice

	kp, err := nkeys.FromSeed([]byte(os.Getenv("NSP_TEST_CALLOUT_SEED")))
	if err != nil {
		t.Fatal(err)
	}
	authNC, err := nats.Connect(os.Getenv("NSP_TEST_AUTH_URL"))
	if err != nil {
		t.Fatalf("callout user: %v", err)
	}
	defer authNC.Close()
	svc := &Service{Authz: f.authz, Key: kp, Account: "APP"}
	if err := svc.Start(ctx, authNC); err != nil {
		t.Fatal(err)
	}
	_ = authNC.Flush()

	core, err := nats.Connect(os.Getenv("NSP_TEST_NATS_URL"))
	if err != nil {
		t.Fatalf("core user: %v", err)
	}
	defer core.Close()
	seen := make(chan *nats.Msg, 64)
	if _, err := core.ChanSubscribe("nsp.v1.ng.>", seen); err != nil {
		t.Fatal(err)
	}
	leaked := make(chan *nats.Msg, 8)
	if _, err := core.ChanSubscribe("alerts.>", leaked); err != nil {
		t.Fatal(err)
	}
	_ = core.Flush()
	expect := func(subject string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case m := <-seen:
				if m.Subject == subject {
					return
				}
			case <-deadline:
				t.Fatalf("nothing arrived on %s", subject)
			}
		}
	}
	refuse := func(name string, rc byte, err error) {
		t.Helper()
		if err == nil && rc == 0 {
			t.Fatalf("%s: broker accepted the login", name)
		}
	}

	// A sensor with a fresh password gets in and can publish its own events.
	a, rc, err := mqttDial(t, "it-a", "lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-001", time.Now()))
	if err != nil || rc != 0 {
		t.Fatalf("sensor login: rc=%d err=%v (callout stats %v)", rc, err, svc.Stats())
	}
	if err := a.publish("nsp/v1/ng/sensors/lagos-pb-001/events", []byte(`{"p":"","s":""}`)); err != nil {
		t.Fatal(err)
	}
	expect("nsp.v1.ng.sensors.lagos-pb-001.events")
	// It cannot speak for another sensor or reach the alert feed.
	_ = a.publish("nsp/v1/ng/sensors/lagos-pb-002/events", []byte(`{}`))
	_ = a.publish("alerts/new", []byte(`{"alert_type":"FAKE"}`))
	a.close()

	// Wrong secret, old password, the retired shared login: refused.
	_, rc, err = mqttDial(t, "it-b", "lagos-pb-001", SensorPassword(make([]byte, 32), "ng", "lagos-pb-001", time.Now()))
	refuse("wrong secret", rc, err)
	_, rc, err = mqttDial(t, "it-c", "lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-001", time.Now().Add(-time.Hour)))
	refuse("old password", rc, err)
	_, rc, err = mqttDial(t, "it-d", "devices", "ci_device_password")
	refuse("shared device login", rc, err)
	_, rc, err = mqttDial(t, "it-e", "lagos-pb-002", SensorPassword(secretBytes(t), "ng", "lagos-pb-002", time.Now()))
	refuse("disabled sensor", rc, err)

	// Sensor credentials do not work over the plain NATS protocol.
	host := strings.Split(os.Getenv("NSP_TEST_MQTT_ADDR"), ":")[0]
	if nc, err := nats.Connect(fmt.Sprintf("nats://%s:4222", host), nats.UserInfo("lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-001", time.Now())), nats.MaxReconnects(0)); err == nil {
		nc.Close()
		t.Fatal("a sensor login was accepted on the NATS port")
	}

	// An app user receives their own inbox and nobody else's.
	u, rc, err := mqttDial(t, "it-alice", UserPrefix+alice.String(), "alice-session")
	if err != nil || rc != 0 {
		t.Fatalf("app login: rc=%d err=%v", rc, err)
	}
	if q, err := u.subscribe("nsp/v1/ng/users/" + alice.String() + "/inbox"); err != nil || q == 0x80 {
		t.Fatalf("own inbox subscription: qos=%#x err=%v", q, err)
	}
	q, _ := u.subscribe("nsp/v1/ng/users/" + bob.String() + "/inbox")
	time.Sleep(300 * time.Millisecond)
	_ = core.Publish("nsp.v1.ng.users."+bob.String()+".inbox", []byte(`{"for":"bob"}`))
	_ = core.Publish("nsp.v1.ng.users."+alice.String()+".inbox", []byte(`{"for":"alice"}`))
	_ = core.Flush()
	topic, payload, err := u.next()
	if err != nil {
		t.Fatalf("inbox delivery: %v", err)
	}
	if topic != "nsp/v1/ng/users/"+alice.String()+"/inbox" || string(payload) != `{"for":"alice"}` {
		t.Fatalf("delivered %s %s (Bob's inbox subscription returned %#x)", topic, payload, q)
	}
	u.close()
	_, rc, err = mqttDial(t, "it-mallory", UserPrefix+bob.String(), "alice-session")
	refuse("another user's token", rc, err)

	select {
	case m := <-leaked:
		t.Fatalf("a device reached %s", m.Subject)
	case <-time.After(300 * time.Millisecond):
	}
	for {
		select {
		case m := <-seen:
			if strings.Contains(m.Subject, "lagos-pb-002") {
				t.Fatalf("sensor 001 published as sensor 002")
			}
			continue
		default:
		}
		break
	}

	// A sensor may read the platform's time.
	tm, rc, err := mqttDial(t, "it-time", "lagos-pb-001", SensorPassword(secretBytes(t), "ng", "lagos-pb-001", time.Now()))
	if err != nil || rc != 0 {
		t.Fatalf("sensor login for time: rc=%d err=%v", rc, err)
	}
	if q, err := tm.subscribe("nsp/v1/ng/time"); err != nil || q == 0x80 {
		t.Fatalf("time subscription: qos=%#x err=%v", q, err)
	}

	// Withdrawing a sensor drops its open connection at once.
	if sysURL := os.Getenv("NSP_TEST_SYS_URL"); sysURL != "" {
		sys, err := nats.Connect(sysURL)
		if err != nil {
			t.Fatalf("system user: %v", err)
		}
		defer sys.Close()
		if err := svc.ListenForKicks(core, sys); err != nil {
			t.Fatal(err)
		}
		_ = core.Flush()
		svc.Kick(core, SensorKey("lagos-pb-001"))
		_ = tm.c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, _, err := tm.read(); err == nil {
			t.Fatal("the withdrawn sensor's connection is still open")
		} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatalf("the withdrawn sensor's connection is still open after 5 s (kicks %v)", svc.Stats())
		}
	}
	tm.c.Close()

	// The simulator (paho-mqtt) signs in and reports like a device.
	if sim := os.Getenv("NSP_TEST_SIMULATOR"); sim != "" {
		args := []string{sim, "--host", host, "--sensor", "it-sim-001", "--secret", hex.EncodeToString(simSecret)}
		if ca := os.Getenv("NSP_TEST_MQTT_CA"); ca != "" {
			args = append(args, "--port", strings.Split(os.Getenv("NSP_TEST_MQTT_ADDR"), ":")[1], "--tls", "--ca", ca)
		}
		cmd := exec.Command("python3", append(args, "--lat", "6.6", "--lon", "3.35", "press")...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("simulator: %v\n%s", err, out)
		}
		expect("nsp.v1.ng.sensors.it-sim-001.events")
	}
	if st := svc.Stats(); st["allowed"] < 2 || st["denied"] < 4 {
		t.Fatalf("callout stats = %v", st)
	}
}
