package evidence

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"
)

func TestSignedEvidenceRecordVerifiesAndDetectsTampering(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	record := Record{
		ID: "evidence-1", EntityType: "alert", EntityID: "entity-1",
		ContentHash: "content-hash", PreviousHash: "GENESIS",
		Metadata: json.RawMessage(`{"z":2,"a":1}`),
		CreatedAt: time.Date(2026, 12, 6, 12, 0, 0, 0, time.FixedZone("CET", 3600)),
	}
	signed, err := Sign(record, priv, "test-key-1")
	if err != nil { t.Fatal(err) }
	if err := Verify(signed, "GENESIS", pub); err != nil { t.Fatalf("valid record rejected: %v", err) }
	signed.Metadata = json.RawMessage(`{"a":1,"z":3}`)
	if err := Verify(signed, "GENESIS", pub); err == nil { t.Fatal("tampered metadata must be rejected") }
}

func TestCanonicalMetadataIgnoresWhitespaceAndObjectKeyOrder(t *testing.T) {
	base := Record{ID:"id", EntityType:"alert", EntityID:"e", ContentHash:"h", PreviousHash:"GENESIS", CreatedAt:time.Unix(1,0)}
	a := base; a.Metadata = json.RawMessage(`{"b":2,"a":1}`)
	b := base; b.Metadata = json.RawMessage(` { "a" : 1, "b" : 2 } `)
	ha, err := Hash(a); if err != nil { t.Fatal(err) }
	hb, err := Hash(b); if err != nil { t.Fatal(err) }
	if ha != hb { t.Fatalf("canonical hashes differ: %s != %s", ha, hb) }
}

func TestVerifyRejectsWrongChainPredecessor(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	record, err := Sign(Record{ID:"id", EntityType:"alert", EntityID:"e", ContentHash:"h", PreviousHash:"GENESIS", CreatedAt:time.Now()}, priv, "key")
	if err != nil { t.Fatal(err) }
	if err := Verify(record, "unexpected", pub); err == nil { t.Fatal("wrong predecessor must be rejected") }
}

func TestCanonicalBytesRejectsMalformedMetadata(t *testing.T) {
	_, err := CanonicalBytes(Record{ID:"id", EntityType:"alert", EntityID:"e", ContentHash:"h", PreviousHash:"GENESIS", Metadata:json.RawMessage(`{"x":`), CreatedAt:time.Now()})
	if err == nil { t.Fatal("malformed metadata must be rejected") }
}
