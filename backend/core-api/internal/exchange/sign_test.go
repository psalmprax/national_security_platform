package exchange

import (
	"bytes"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSignedRequests(t *testing.T) {
	seed, pubText, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NSP_EXCHANGE_KEY", seed)
	key, err := LoadKey()
	if err != nil || PublicKey(key) != pubText {
		t.Fatalf("key round trip: %v", err)
	}
	// The same key without its base64 padding (as "cut -d= -f2" leaves it).
	t.Setenv("NSP_EXCHANGE_KEY", strings.TrimRight(seed, "="))
	if k, err := LoadKey(); err != nil || PublicKey(k) != pubText {
		t.Fatalf("key without padding: %v", err)
	}
	pub, _ := ParsePublicKey(pubText)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	body := []byte(`{"id":"x"}`)
	req := httptest.NewRequest("POST", "https://tg.example/api/v1/exchange/incidents", bytes.NewReader(body))
	Sign(req, "gh", key, body, now)
	if req.Header.Get(HeaderPeer) != "gh" {
		t.Fatal("sender not named")
	}
	if err := Verify(req, pub, body, now.Add(time.Minute)); err != nil {
		t.Fatalf("own signature: %v", err)
	}
	if err := Verify(req, pub, []byte(`{"id":"y"}`), now); !errors.Is(err, ErrBadSignature) {
		t.Fatal("a changed body verified")
	}
	if err := Verify(req, pub, body, now.Add(10*time.Minute)); !errors.Is(err, ErrBadSignature) {
		t.Fatal("an old request verified")
	}
	other := httptest.NewRequest("POST", "https://tg.example/api/v1/exchange/acks", bytes.NewReader(body))
	other.Header = req.Header.Clone()
	if err := Verify(other, pub, body, now); !errors.Is(err, ErrBadSignature) {
		t.Fatal("a signature for one path verified on another")
	}
	_, strangerText, _ := NewKey()
	stranger, _ := ParsePublicKey(strangerText)
	if err := Verify(req, stranger, body, now); !errors.Is(err, ErrBadSignature) {
		t.Fatal("verified with someone else's key")
	}
	t.Setenv("NSP_EXCHANGE_KEY", "short")
	if _, err := LoadKey(); err == nil {
		t.Fatal("a bad key was accepted")
	}
	if _, err := ParsePublicKey("nope"); err == nil {
		t.Fatal("a bad public key was accepted")
	}
}

func TestBackoff(t *testing.T) {
	if backoff(0) != 10*time.Second || backoff(1) != 20*time.Second || backoff(30) != 6*time.Hour {
		t.Fatal(backoff(0), backoff(1), backoff(30))
	}
}
