// Package exchange shares incidents between deployments: a country's
// deployment and its neighbour's, or two tenants of a shared installation.
// Each deployment has an Ed25519 key; partners are added by hand with
// their public key (exchange_peers). Messages are signed, timestamped and
// carry only what the other side needs: the kind of incident, its priority,
// where and when, and a note the operator writes. Never the reporter's
// identity or words. Outgoing messages wait in an outbox until the partner
// has them.
package exchange

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// Header names on signed requests.
const (
	HeaderPeer      = "X-NSP-Peer"
	HeaderDate      = "X-NSP-Date"
	HeaderSignature = "X-NSP-Signature"
)

// MaxSkew is how far a request's date may be from the receiver's clock.
const MaxSkew = 5 * time.Minute

// LoadKey reads NSP_EXCHANGE_KEY: the 32-byte Ed25519 seed, base64.
func LoadKey() (ed25519.PrivateKey, error) {
	v := strings.TrimSpace(os.Getenv("NSP_EXCHANGE_KEY"))
	if v == "" {
		return nil, errors.New("NSP_EXCHANGE_KEY not set (make one with: nsp-admin exchange-key)")
	}
	// Padding is optional: keys lose their trailing "=" when cut out of
	// "NAME=value" lines.
	seed, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("NSP_EXCHANGE_KEY must be a 32-byte Ed25519 seed in base64")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// NewKey makes a key and returns its seed (for NSP_EXCHANGE_KEY) and its
// public key (for partners), both base64.
func NewKey() (seed, public string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Seed()), base64.StdEncoding.EncodeToString(pub), nil
}

// PublicKey is a key's public half, base64.
func PublicKey(k ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
}

// ParsePublicKey reads a partner's base64 public key.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("public key must be a 32-byte Ed25519 key in base64")
	}
	return ed25519.PublicKey(b), nil
}

// signedText is what a signature covers: the method, path, date and the
// body's hash, so nothing can be changed or replayed elsewhere.
func signedText(method, path, date string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(method + "\n" + path + "\n" + date + "\n" + hex.EncodeToString(sum[:]))
}

// Sign adds the signature headers to a request about to be sent.
func Sign(r *http.Request, from string, key ed25519.PrivateKey, body []byte, now time.Time) {
	date := now.UTC().Format(time.RFC3339)
	r.Header.Set(HeaderPeer, from)
	r.Header.Set(HeaderDate, date)
	r.Header.Set(HeaderSignature, base64.StdEncoding.EncodeToString(ed25519.Sign(key, signedText(r.Method, r.URL.Path, date, body))))
}

// ErrBadSignature means a request did not come from the partner it names,
// was changed on the way, or is too old.
var ErrBadSignature = errors.New("bad or missing signature")

// Verify checks a received request against the partner's public key.
func Verify(r *http.Request, pub ed25519.PublicKey, body []byte, now time.Time) error {
	date := r.Header.Get(HeaderDate)
	t, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return fmt.Errorf("%w: no date", ErrBadSignature)
	}
	if d := now.Sub(t); d > MaxSkew || d < -MaxSkew {
		return fmt.Errorf("%w: date %s is more than %s from ours", ErrBadSignature, date, MaxSkew)
	}
	sig, err := base64.StdEncoding.DecodeString(r.Header.Get(HeaderSignature))
	if err != nil || !ed25519.Verify(pub, signedText(r.Method, r.URL.Path, date, body), sig) {
		return ErrBadSignature
	}
	return nil
}
