package brokerauth

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"

	"national_security_platform/backend/core-api/internal/middleware"
	"national_security_platform/backend/core-api/internal/security"
	"national_security_platform/backend/core-api/internal/sensors"
)

// DevCalloutIssuer is the public half of the development key in
// docker-compose.yml. Its seed is public, so production refuses it.
const DevCalloutIssuer = "ABNRODBD5AWQ542WVHZFTWFJMGOOZXCDHOK3R3FSMEEUUGDK2XF2GP36"

// CalloutSubject is where the NATS server sends authorization requests.
const CalloutSubject = "$SYS.REQ.USER.AUTH"

// Service answers auth callout requests.
type Service struct {
	Authz   *Authorizer
	Key     nkeys.KeyPair
	Account string // account connected clients are placed in (nats.conf)

	allowed atomic.Int64
	denied  atomic.Int64
	live    sessions
}

// Stats counts decisions since start.
func (s *Service) Stats() map[string]int64 {
	return map[string]int64{"allowed": s.allowed.Load(), "denied": s.denied.Load()}
}

// Handle turns one authorization request into a signed response. It fails
// only when the request itself cannot be read, in which case no response is
// sent and the server refuses the client when the callout times out.
func (s *Service) Handle(ctx context.Context, data []byte) ([]byte, error) {
	req, err := decodeRequest(string(data))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	grant, denial := s.Authz.Authorize(ctx, &req.Nats)
	kind := "sensor"
	if strings.HasPrefix(req.Nats.Connect.Username, UserPrefix) {
		kind = "user"
	}
	if denial != nil {
		s.denied.Add(1)
		loginsTotal.WithLabelValues(kind, "denied").Inc()
		log.Printf("🔒 Broker login refused (%s from %s): %v", req.Nats.Connect.Username, req.Nats.Client.Host, denial)
	} else {
		s.allowed.Add(1)
		loginsTotal.WithLabelValues(kind, "allowed").Inc()
		key := SensorKey(req.Nats.Connect.Username)
		if kind == "user" {
			key = UserKey(strings.TrimPrefix(req.Nats.Connect.Username, UserPrefix))
		}
		s.live.add(key, req.Nats.Server.ID, req.Nats.Client.ID, grant.Expires)
	}
	resp, err := SignedResponse(req, grant, denial, s.Account, s.Key, s.Authz.Now())
	if err != nil {
		return nil, err
	}
	return []byte(resp), nil
}

// Start answers requests on nc until it is closed. Replicas share the work
// through a queue group.
func (s *Service) Start(ctx context.Context, nc *nats.Conn) error {
	_, err := nc.QueueSubscribe(CalloutSubject, "nsp-broker-auth", func(m *nats.Msg) {
		resp, err := s.Handle(ctx, m.Data)
		if err != nil {
			log.Printf("⚠️ Broker auth request unreadable: %v", err)
			return
		}
		if err := m.Respond(resp); err != nil {
			log.Printf("⚠️ Broker auth response not sent: %v", err)
		}
	})
	return err
}

// Config is read from the environment.
type Config struct {
	URL     string // NATS_AUTH_URL, e.g. nats://auth:<password>@nats:4222
	Seed    string // NATS_CALLOUT_SEED, the account seed whose public key is the issuer in nats.conf
	Tenant  string // NSP_TENANT
	Account string // NATS_APP_ACCOUNT
}

// ConfigFromEnv reads Config; ok is false when the callout is not configured.
func ConfigFromEnv() (Config, bool) {
	c := Config{
		URL: os.Getenv("NATS_AUTH_URL"), Seed: os.Getenv("NATS_CALLOUT_SEED"),
		Tenant: os.Getenv("NSP_TENANT"), Account: os.Getenv("NATS_APP_ACCOUNT"),
	}
	if c.Tenant == "" {
		c.Tenant = "ng"
	}
	if c.Account == "" {
		c.Account = "APP"
	}
	return c, c.URL != "" && c.Seed != ""
}

// SessionUser checks an app session token the way the HTTP API does: a
// valid signature, and a user whose account is still ACTIVE.
func SessionUser(ctx context.Context, token string) (uuid.UUID, time.Time, error) {
	claims, err := security.VerifyToken(token)
	if err != nil {
		return uuid.Nil, time.Time{}, errors.New("invalid session token")
	}
	id, err := uuid.Parse(claims.UserID)
	if err != nil {
		return uuid.Nil, time.Time{}, errors.New("token has no user")
	}
	if claims.ExpiresAt == nil {
		return uuid.Nil, time.Time{}, errors.New("token has no expiry")
	}
	if middleware.SessionLookup != nil {
		st, err := middleware.SessionLookup(ctx, id.String())
		if err != nil {
			return uuid.Nil, time.Time{}, fmt.Errorf("session lookup: %w", err)
		}
		if st.Status != "ACTIVE" {
			return uuid.Nil, time.Time{}, fmt.Errorf("account is %s", st.Status)
		}
	}
	return id, claims.ExpiresAt.Time, nil
}

// StartFromEnv connects as the callout user and starts answering. It
// returns the service, or nil when the callout is not configured.
func StartFromEnv(ctx context.Context, core *nats.Conn, lookup func(context.Context, string) (*sensors.Sensor, error)) (*Service, error) {
	cfg, ok := ConfigFromEnv()
	if !ok {
		return nil, nil
	}
	kp, err := nkeys.FromSeed([]byte(cfg.Seed))
	if err != nil {
		return nil, fmt.Errorf("NATS_CALLOUT_SEED: %w", err)
	}
	pub, _ := kp.PublicKey()
	if !nkeys.IsValidPublicAccountKey(pub) {
		return nil, errors.New("NATS_CALLOUT_SEED must be an account seed (starts with SA)")
	}
	if pub == DevCalloutIssuer && os.Getenv("ENV") == "production" {
		return nil, errors.New("NATS_CALLOUT_SEED is the published development key; generate your own with cmd/nats-callout-key")
	}
	nc, err := nats.Connect(cfg.URL, nats.Name("core-api broker auth"), nats.MaxReconnects(-1))
	if err != nil {
		return nil, fmt.Errorf("connect as callout user: %w", err)
	}
	svc := &Service{
		Authz:   &Authorizer{Tenant: cfg.Tenant, Now: time.Now, Sensor: lookup, User: SessionUser},
		Key:     kp,
		Account: cfg.Account,
	}
	if err := svc.Start(ctx, nc); err != nil {
		nc.Close()
		return nil, err
	}
	// Dropping clients needs the system account (NATS_SYS_URL); without it,
	// a withdrawn client keeps its connection until its login expires.
	if core != nil {
		var sys *nats.Conn
		if u := os.Getenv("NATS_SYS_URL"); u != "" {
			if sys, err = nats.Connect(u, nats.Name("core-api broker kicks"), nats.MaxReconnects(-1)); err != nil {
				log.Printf("⚠️ NATS_SYS_URL: %v (withdrawn clients stay connected until their login expires)", err)
				sys = nil
			}
		}
		if err := svc.ListenForKicks(core, sys); err != nil {
			log.Printf("⚠️ Broker kicks not available: %v", err)
		}
	}
	log.Printf("🔐 Broker auth callout answering for tenant %s (account %s)", cfg.Tenant, cfg.Account)
	return svc, nil
}
