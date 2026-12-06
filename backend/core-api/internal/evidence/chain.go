// Package evidence implements deterministic, independently verifiable
// evidence-record hashing and Ed25519 signatures. Persistence and key custody
// are deliberately owned by callers; private keys must come from a secret
// manager and must never be stored in the evidence database.
package evidence

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

type Record struct {
	Sequence     int64           `json:"sequence"`
	ID           string          `json:"id"`
	EntityType   string          `json:"entity_type"`
	EntityID     string          `json:"entity_id"`
	ContentHash  string          `json:"content_hash"`
	PreviousHash string          `json:"previous_hash"`
	RecordedBy   string          `json:"recorded_by,omitempty"`
	Metadata     json.RawMessage `json:"metadata"`
	CreatedAt    time.Time       `json:"created_at"`
	RecordHash   string          `json:"record_hash"`
	Signature    string          `json:"signature,omitempty"`
	KeyID        string          `json:"key_id,omitempty"`
}

type canonicalRecord struct {
	Sequence     int64           `json:"sequence"`
	ID           string          `json:"id"`
	EntityType   string          `json:"entity_type"`
	EntityID     string          `json:"entity_id"`
	ContentHash  string          `json:"content_hash"`
	PreviousHash string          `json:"previous_hash"`
	RecordedBy   string          `json:"recorded_by,omitempty"`
	Metadata     json.RawMessage `json:"metadata"`
	CreatedAt    string          `json:"created_at"`
	KeyID        string          `json:"key_id,omitempty"`
}


type Signer struct {
	PrivateKey ed25519.PrivateKey
	PublicKey  ed25519.PublicKey
	KeyID      string
}

// LoadSigner validates that the public key corresponds to the private key.
// Encoded keys are base64; private material must be injected by Vault/KMS and
// is never persisted by this package.
func LoadSigner(privateEncoded, publicEncoded, keyID string) (Signer, error) {
	if strings.TrimSpace(privateEncoded) == "" || strings.TrimSpace(keyID) == "" {
		return Signer{}, fmt.Errorf("evidence signing private key and key id are required")
	}
	privateKey, err := DecodePrivateKey(strings.TrimSpace(privateEncoded))
	if err != nil { return Signer{}, err }
	derived := privateKey.Public().(ed25519.PublicKey)
	var publicKey ed25519.PublicKey
	if strings.TrimSpace(publicEncoded) == "" {
		publicKey = derived
	} else {
		publicKey, err = DecodePublicKey(strings.TrimSpace(publicEncoded))
		if err != nil { return Signer{}, err }
		if !bytes.Equal(publicKey, derived) {
			return Signer{}, fmt.Errorf("evidence signing public key does not match private key")
		}
	}
	return Signer{PrivateKey: privateKey, PublicKey: publicKey, KeyID: strings.TrimSpace(keyID)}, nil
}

func LoadSignerFromEnv() (Signer, error) {
	return LoadSigner(os.Getenv("EVIDENCE_SIGNING_PRIVATE_KEY"), os.Getenv("EVIDENCE_SIGNING_PUBLIC_KEY"), os.Getenv("EVIDENCE_SIGNING_KEY_ID"))
}

func (s Signer) Sign(record Record) (Record, error) {
	return Sign(record, s.PrivateKey, s.KeyID)
}

func CanonicalMetadata(raw json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 { raw = json.RawMessage(`{}`) }
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil { return nil, fmt.Errorf("invalid evidence metadata: %w", err) }
	var extra any
	if err := dec.Decode(&extra); err != io.EOF { return nil, fmt.Errorf("evidence metadata contains trailing JSON") }
	encoded, err := json.Marshal(value)
	if err != nil { return nil, fmt.Errorf("canonicalize evidence metadata: %w", err) }
	return encoded, nil
}

func CanonicalBytes(record Record) ([]byte, error) {
	if record.Sequence < 1 { return nil, fmt.Errorf("evidence record requires a positive sequence") }
	if record.ID == "" || record.EntityType == "" || record.EntityID == "" || record.ContentHash == "" {
		return nil, fmt.Errorf("evidence record requires id, entity_type, entity_id and content_hash")
	}
	if record.PreviousHash == "" { return nil, fmt.Errorf("evidence record requires previous_hash") }
	metadata, err := CanonicalMetadata(record.Metadata)
	if err != nil { return nil, err }
	payload := canonicalRecord{
		Sequence: record.Sequence, ID: record.ID, EntityType: record.EntityType, EntityID: record.EntityID,
		ContentHash: record.ContentHash, PreviousHash: record.PreviousHash,
		RecordedBy: record.RecordedBy, Metadata: metadata,
		CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339Nano), KeyID: record.KeyID,
	}
	return json.Marshal(payload)
}

func Hash(record Record) (string, error) {
	payload, err := CanonicalBytes(record)
	if err != nil { return "", err }
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func Sign(record Record, privateKey ed25519.PrivateKey, keyID string) (Record, error) {
	if len(privateKey) != ed25519.PrivateKeySize { return Record{}, fmt.Errorf("invalid Ed25519 private key length") }
	if strings.TrimSpace(keyID) == "" { return Record{}, fmt.Errorf("evidence signing key id is required") }
	record.KeyID = keyID
	hash, err := Hash(record)
	if err != nil { return Record{}, err }
	record.RecordHash = hash
	record.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, []byte(hash)))
	return record, nil
}

func Verify(record Record, expectedPreviousHash string, publicKey ed25519.PublicKey) error {
	if record.PreviousHash != expectedPreviousHash {
		return fmt.Errorf("chain link mismatch: expected previous hash %s, got %s", expectedPreviousHash, record.PreviousHash)
	}
	hash, err := Hash(record)
	if err != nil { return err }
	if !equalHex(hash, record.RecordHash) { return fmt.Errorf("record hash mismatch for %s", record.ID) }
	if len(publicKey) != ed25519.PublicKeySize { return fmt.Errorf("invalid Ed25519 public key length") }
	signature, err := base64.StdEncoding.DecodeString(record.Signature)
	if err != nil { return fmt.Errorf("invalid evidence signature encoding: %w", err) }
	if !ed25519.Verify(publicKey, []byte(hash), signature) { return fmt.Errorf("evidence signature verification failed for %s", record.ID) }
	return nil
}

func DecodePrivateKey(encoded string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil { return nil, fmt.Errorf("decode evidence signing private key: %w", err) }
	if len(raw) == ed25519.SeedSize { return ed25519.NewKeyFromSeed(raw), nil }
	if len(raw) != ed25519.PrivateKeySize { return nil, fmt.Errorf("evidence signing private key must be a 32-byte seed or 64-byte Ed25519 private key") }
	return ed25519.PrivateKey(raw), nil
}

func DecodePublicKey(encoded string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil { return nil, fmt.Errorf("decode evidence signing public key: %w", err) }
	if len(raw) != ed25519.PublicKeySize { return nil, fmt.Errorf("evidence signing public key must decode to 32 bytes") }
	return ed25519.PublicKey(raw), nil
}

func equalHex(a, b string) bool {
	decodedA, errA := hex.DecodeString(a)
	decodedB, errB := hex.DecodeString(b)
	return errA == nil && errB == nil && bytes.Equal(decodedA, decodedB)
}
