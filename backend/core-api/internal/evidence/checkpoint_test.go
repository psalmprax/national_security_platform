package evidence

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"
)

func TestCheckpointRoundTripAndTamperDetection(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer := Signer{PrivateKey: privateKey, PublicKey: publicKey, KeyID: "ci-key-1"}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	checkpoint, err := NewCheckpoint(12, 12, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", false, signer, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyCheckpoint(checkpoint); err != nil {
		t.Fatalf("valid checkpoint rejected: %v", err)
	}
	checkpoint.HeadHash = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if err := VerifyCheckpoint(checkpoint); err == nil {
		t.Fatal("tampered checkpoint head was accepted")
	}
}

func TestCheckpointRejectsInconsistentSequenceAndWrongPublicKey(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	signer := Signer{PrivateKey: privateKey, PublicKey: publicKey, KeyID: "ci-key-2"}
	if _, err := NewCheckpoint(2, 1, "abc", false, signer, now); err == nil {
		t.Fatal("inconsistent sequence and count were accepted")
	}
	signer.PublicKey = otherPublic
	if _, err := NewCheckpoint(1, 1, "abc", false, signer, now); err == nil {
		t.Fatal("mismatched public and private keys were accepted")
	}
	if _, err := DecodePublicKey(base64.StdEncoding.EncodeToString(make([]byte, 12))); err == nil {
		t.Fatal("invalid public key length was accepted")
	}
}

func TestEmptyCheckpointUsesGenesisAndPreservesLegacyFlag(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer := Signer{PrivateKey: privateKey, PublicKey: publicKey, KeyID: "ci-key-3"}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	empty, err := NewCheckpoint(0, 0, "GENESIS", false, signer, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyCheckpoint(empty); err != nil {
		t.Fatal(err)
	}
	legacy, err := NewCheckpoint(5, 5, "abc", true, signer, now)
	if err != nil {
		t.Fatal(err)
	}
	if !legacy.LegacyAnchor {
		t.Fatal("legacy anchor state was not preserved")
	}
	if err := VerifyCheckpoint(legacy); err != nil {
		t.Fatal(err)
	}
}
