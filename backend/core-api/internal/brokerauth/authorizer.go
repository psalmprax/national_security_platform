package brokerauth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nkeys"

	"national_security_platform/backend/core-api/internal/sensors"
)

// UserPrefix marks an app user's MQTT username: "user:<user ID>". Any other
// username is a sensor ID.
const UserPrefix = "user:"

// PasswordSkew is how old (or early) a sensor's connect password may be.
const PasswordSkew = 5 * time.Minute

// SensorSessionTTL is how long a sensor's broker login lasts before the
// device must sign in again with a fresh password.
const SensorSessionTTL = 24 * time.Hour

// Grant is what a client may do once connected.
type Grant struct {
	Name    string
	Pub     []string
	Sub     []string
	Expires time.Time
}

// ErrDenied is returned for any credentials that do not check out. The
// reason is logged, not sent to the client.
var ErrDenied = errors.New("not authorized")

// Authorizer decides who may connect.
type Authorizer struct {
	Tenant string
	Now    func() time.Time
	// Sensor looks up a registered sensor with its secret.
	Sensor func(ctx context.Context, id string) (*sensors.Sensor, error)
	// User checks an app session token and returns the user ID it belongs
	// to and when it expires. It must refuse suspended or unknown users.
	User func(ctx context.Context, token string) (uuid.UUID, time.Time, error)
}

// SensorPassword is the MQTT password a sensor presents: a timestamp and an
// HMAC of it under the sensor's secret. The secret itself never leaves the
// device. Devices compute a fresh one on every connect.
func SensorPassword(secret []byte, tenant, sensorID string, at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	return "v1:" + ts + ":" + sensorMAC(secret, tenant, sensorID, ts)
}

func sensorMAC(secret []byte, tenant, sensorID, ts string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("mqtt-connect:" + tenant + ":" + sensorID + ":" + ts))
	return hex.EncodeToString(m.Sum(nil))
}

// UserInbox is the subject an app user's messages arrive on.
func UserInbox(tenant string, userID uuid.UUID) string {
	return fmt.Sprintf("nsp.v1.%s.users.%s.inbox", tenant, userID)
}

// UserPresence is the one subject an app user may publish to.
func UserPresence(tenant string, userID uuid.UUID) string {
	return fmt.Sprintf("nsp.v1.%s.users.%s.presence", tenant, userID)
}

// Authorize checks the credentials of a connecting MQTT client.
func (a *Authorizer) Authorize(ctx context.Context, req *AuthRequest) (*Grant, error) {
	if !strings.EqualFold(req.Client.Kind, "Client") && req.Client.Kind != "" {
		return nil, fmt.Errorf("%w: kind %s", ErrDenied, req.Client.Kind)
	}
	if req.Client.Type != "" && !strings.EqualFold(req.Client.Type, "mqtt") {
		return nil, fmt.Errorf("%w: only MQTT clients sign in through the callout (got %s)", ErrDenied, req.Client.Type)
	}
	user, pass := req.Connect.Username, req.Connect.Password
	if strings.HasPrefix(user, UserPrefix) {
		return a.authorizeUser(ctx, strings.TrimPrefix(user, UserPrefix), pass)
	}
	return a.authorizeSensor(ctx, user, pass)
}

func (a *Authorizer) authorizeSensor(ctx context.Context, id, pass string) (*Grant, error) {
	if !sensors.ValidSensorID(id) {
		return nil, fmt.Errorf("%w: bad sensor ID %q", ErrDenied, id)
	}
	parts := strings.Split(pass, ":")
	if len(parts) != 3 || parts[0] != "v1" {
		return nil, fmt.Errorf("%w: sensor %s: password is not v1:<time>:<mac>", ErrDenied, id)
	}
	sec, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: sensor %s: bad password time", ErrDenied, id)
	}
	now := a.Now()
	if d := now.Sub(time.Unix(sec, 0)); d > PasswordSkew || d < -PasswordSkew {
		return nil, fmt.Errorf("%w: sensor %s: password time is %s from server time", ErrDenied, id, d.Round(time.Second))
	}
	s, err := a.Sensor(ctx, id)
	if errors.Is(err, sensors.ErrUnknownSensor) {
		return nil, fmt.Errorf("%w: sensor %s is not registered", ErrDenied, id)
	}
	if err != nil {
		return nil, fmt.Errorf("look up sensor %s: %w", id, err)
	}
	if s.Tenant != a.Tenant {
		return nil, fmt.Errorf("%w: sensor %s belongs to tenant %s", ErrDenied, id, s.Tenant)
	}
	if s.Status != sensors.StatusActive {
		return nil, fmt.Errorf("%w: sensor %s is %s", ErrDenied, id, s.Status)
	}
	want := sensorMAC(s.Secret, s.Tenant, s.ID, parts[1])
	if !hmac.Equal([]byte(want), []byte(strings.ToLower(parts[2]))) {
		return nil, fmt.Errorf("%w: sensor %s: password does not verify", ErrDenied, id)
	}
	return &Grant{
		Name: "sensor " + id,
		Pub: []string{
			sensors.Subject(s.Tenant, id, sensors.ChannelEvents),
			sensors.Subject(s.Tenant, id, sensors.ChannelTelemetry),
			sensors.Subject(s.Tenant, id, sensors.ChannelStatus),
		},
		// Its settings, and the time for sensors without a clock of their own.
		Sub:     []string{sensors.Subject(s.Tenant, id, sensors.ChannelConfig), fmt.Sprintf("nsp.v1.%s.time", s.Tenant)},
		Expires: now.Add(SensorSessionTTL),
	}, nil
}

func (a *Authorizer) authorizeUser(ctx context.Context, idText, token string) (*Grant, error) {
	id, err := uuid.Parse(idText)
	if err != nil {
		return nil, fmt.Errorf("%w: bad user ID", ErrDenied)
	}
	owner, exp, err := a.User(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("%w: user %s: %v", ErrDenied, id, err)
	}
	if owner != id {
		return nil, fmt.Errorf("%w: token belongs to another user", ErrDenied)
	}
	now := a.Now()
	if !exp.After(now) {
		return nil, fmt.Errorf("%w: user %s: session expired", ErrDenied, id)
	}
	return &Grant{
		Name: "user " + id.String(),
		Pub:  []string{UserPresence(a.Tenant, id)},
		// Their own inbox, and the country's public warnings.
		Sub:     []string{UserInbox(a.Tenant, id), fmt.Sprintf("nsp.v1.%s.warnings", a.Tenant)},
		Expires: exp,
	}, nil
}

// SignedResponse answers an authorization request: a user JWT for grant
// (placed in account), or a refusal when denial is set. Both are signed
// with kp, whose public key is the callout issuer in nats.conf.
func SignedResponse(req *authRequestClaims, grant *Grant, denial error, account string, kp nkeys.KeyPair, now time.Time) (string, error) {
	pub, err := kp.PublicKey()
	if err != nil {
		return "", err
	}
	resp := &authResponseClaims{
		ClaimsData: ClaimsData{Audience: req.Nats.Server.ID, IssuedAt: now.Unix(), Issuer: pub, Subject: req.Nats.UserNkey},
		Nats:       authResponse{Type: "authorization_response", Version: 2},
	}
	if denial != nil {
		resp.Nats.Error = ErrDenied.Error()
	} else {
		uc := &userClaims{
			ClaimsData: ClaimsData{
				Audience: account, IssuedAt: now.Unix(), Issuer: pub, Subject: req.Nats.UserNkey,
				Name: grant.Name, Expires: grant.Expires.Unix(),
			},
			Nats: UserNats{
				Pub: Permission{Allow: grant.Pub}, Sub: Permission{Allow: grant.Sub},
				Subs: -1, Data: -1, Payload: -1,
				AllowedConnectionTypes: []string{"MQTT"},
				Type:                   "user", Version: 2,
			},
		}
		userJWT, err := encode(uc, func(id string) { uc.ID = id }, kp)
		if err != nil {
			return "", err
		}
		resp.Nats.JWT = userJWT
	}
	return encode(resp, func(id string) { resp.ID = id }, kp)
}
