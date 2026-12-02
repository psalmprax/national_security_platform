// Package brokerauth gives every sensor and every app user its own broker
// login. NATS asks this service (auth callout) about each MQTT connection;
// the service checks the credentials and answers with a short-lived user
// JWT whose permissions cover only that sensor's or that user's topics.
//
// Only the few JWT claims the callout needs are implemented here, in the
// format of github.com/nats-io/jwt/v2, signed with an nkey.
package brokerauth

import (
	"crypto/sha512"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nats-io/nkeys"
)

const jwtHeader = `{"typ":"JWT","alg":"ed25519-nkey"}`

// ClaimsData are the standard claims.
type ClaimsData struct {
	Audience  string `json:"aud,omitempty"`
	Expires   int64  `json:"exp,omitempty"`
	ID        string `json:"jti,omitempty"`
	IssuedAt  int64  `json:"iat,omitempty"`
	Issuer    string `json:"iss,omitempty"`
	Name      string `json:"name,omitempty"`
	NotBefore int64  `json:"nbf,omitempty"`
	Subject   string `json:"sub,omitempty"`
}

// ServerID identifies the NATS server that asks.
type ServerID struct {
	Name string `json:"name"`
	Host string `json:"host"`
	ID   string `json:"id"`
}

// ClientInfo describes the connecting client.
type ClientInfo struct {
	Host string `json:"host,omitempty"`
	ID   uint64 `json:"id,omitempty"`
	Kind string `json:"kind,omitempty"`
	Type string `json:"type,omitempty"`
	MQTT string `json:"mqtt_id,omitempty"`
}

// ConnectOptions are the credentials the client presented.
type ConnectOptions struct {
	Username string `json:"user,omitempty"`
	Password string `json:"pass,omitempty"`
	Token    string `json:"auth_token,omitempty"`
	Name     string `json:"name,omitempty"`
}

// AuthRequest is the "nats" section of an authorization request.
type AuthRequest struct {
	Server   ServerID       `json:"server_id"`
	UserNkey string         `json:"user_nkey"`
	Client   ClientInfo     `json:"client_info"`
	Connect  ConnectOptions `json:"connect_opts"`
	Type     string         `json:"type,omitempty"`
	Version  int            `json:"version,omitempty"`
}

type authRequestClaims struct {
	ClaimsData
	Nats AuthRequest `json:"nats"`
}

// Permission lists subjects allowed (everything else is denied when Allow
// is not empty).
type Permission struct {
	Allow []string `json:"allow,omitempty"`
	Deny  []string `json:"deny,omitempty"`
}

// UserNats is the "nats" section of a user JWT.
type UserNats struct {
	Pub                    Permission `json:"pub,omitempty"`
	Sub                    Permission `json:"sub,omitempty"`
	Subs                   int64      `json:"subs"`
	Data                   int64      `json:"data"`
	Payload                int64      `json:"payload"`
	AllowedConnectionTypes []string   `json:"allowed_connection_types,omitempty"`
	Type                   string     `json:"type"`
	Version                int        `json:"version"`
}

type userClaims struct {
	ClaimsData
	Nats UserNats `json:"nats"`
}

type authResponse struct {
	JWT     string `json:"jwt,omitempty"`
	Error   string `json:"error,omitempty"`
	Type    string `json:"type"`
	Version int    `json:"version"`
}

type authResponseClaims struct {
	ClaimsData
	Nats authResponse `json:"nats"`
}

// encode signs claims with kp. setID fills the jti the way the jwt library
// does (base32 of SHA-512/256 of the claims without it).
func encode(claims any, setID func(string), kp nkeys.KeyPair) (string, error) {
	setID("")
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	h := sha512.Sum512_256(body)
	setID(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(h[:]))
	if body, err = json.Marshal(claims); err != nil {
		return "", err
	}
	signing := base64.RawURLEncoding.EncodeToString([]byte(jwtHeader)) + "." + base64.RawURLEncoding.EncodeToString(body)
	sig, err := kp.Sign([]byte(signing))
	if err != nil {
		return "", err
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// decodeRequest verifies an authorization request signed by the server and
// returns its contents.
func decodeRequest(token string) (*authRequestClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("request is not a JWT")
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("request body: %w", err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("request signature: %w", err)
	}
	var c authRequestClaims
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("request claims: %w", err)
	}
	if c.Nats.Type != "" && c.Nats.Type != "authorization_request" {
		return nil, fmt.Errorf("unexpected request type %q", c.Nats.Type)
	}
	// The server signs with its own key; its ID is that key.
	if c.Issuer == "" || c.Issuer != c.Nats.Server.ID {
		return nil, errors.New("request not issued by the server it names")
	}
	pub, err := nkeys.FromPublicKey(c.Issuer)
	if err != nil {
		return nil, fmt.Errorf("request issuer: %w", err)
	}
	if err := pub.Verify([]byte(parts[0]+"."+parts[1]), sig); err != nil {
		return nil, errors.New("request signature does not verify")
	}
	if !nkeys.IsValidPublicUserKey(c.Nats.UserNkey) {
		return nil, errors.New("request has no valid user key")
	}
	return &c, nil
}

// decodeClaims returns the claims of a JWT without verifying it (tests).
func decodeClaims(token string, into any) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errors.New("not a JWT")
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return err
	}
	return json.Unmarshal(body, into)
}
