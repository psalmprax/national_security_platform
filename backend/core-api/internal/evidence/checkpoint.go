package evidence

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Checkpoint is a detached, signed statement of the evidence-chain head at a
// point in time. It is designed to be copied to independently administered,
// immutable storage. The database alone is not an independent trust anchor.
type Checkpoint struct {
	Version       int       `json:"version"`
	ChainID       string    `json:"chain_id"`
	Sequence      int64     `json:"sequence"`
	RecordCount   int64     `json:"record_count"`
	HeadHash      string    `json:"head_hash"`
	LegacyAnchor  bool      `json:"legacy_anchor"`
	KeyID         string    `json:"key_id"`
	PublicKey     string    `json:"public_key"`
	CreatedAt     time.Time `json:"created_at"`
	Signature     string    `json:"signature"`
}

type checkpointPayload struct {
	Version      int       `json:"version"`
	ChainID      string    `json:"chain_id"`
	Sequence     int64     `json:"sequence"`
	RecordCount  int64     `json:"record_count"`
	HeadHash     string    `json:"head_hash"`
	LegacyAnchor bool      `json:"legacy_anchor"`
	KeyID        string    `json:"key_id"`
	PublicKey    string    `json:"public_key"`
	CreatedAt    time.Time `json:"created_at"`
}

// NewCheckpoint signs the current global chain head. Sequence and record count
// must match because the ledger uses a gap-free, monotonically increasing
// global sequence. A legacy anchor remains explicitly marked as unverified.
func NewCheckpoint(sequence, recordCount int64, headHash string, legacyAnchor bool, signer Signer, createdAt time.Time) (Checkpoint, error) {
	if sequence < 0 || recordCount < 0 || sequence != recordCount {
		return Checkpoint{}, fmt.Errorf("checkpoint sequence and record count must be equal and non-negative")
	}
	if strings.TrimSpace(headHash) == "" {
		return Checkpoint{}, fmt.Errorf("checkpoint head hash is required")
	}
	if sequence == 0 && headHash != "GENESIS" {
		return Checkpoint{}, fmt.Errorf("empty evidence chain must use GENESIS as its head")
	}
	if len(signer.PrivateKey) != ed25519.PrivateKeySize || len(signer.PublicKey) != ed25519.PublicKeySize || strings.TrimSpace(signer.KeyID) == "" {
		return Checkpoint{}, fmt.Errorf("valid evidence signing key and key id are required")
	}
	if !signer.PrivateKey.Public().(ed25519.PublicKey).Equal(signer.PublicKey) {
		return Checkpoint{}, fmt.Errorf("evidence signing public key does not match private key")
	}
	if createdAt.IsZero() {
		return Checkpoint{}, fmt.Errorf("checkpoint creation time is required")
	}
	payload := checkpointPayload{
		Version: 1, ChainID: "GLOBAL", Sequence: sequence, RecordCount: recordCount,
		HeadHash: headHash, LegacyAnchor: legacyAnchor, KeyID: signer.KeyID,
		PublicKey: base64.StdEncoding.EncodeToString(signer.PublicKey),
		CreatedAt: createdAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return Checkpoint{}, fmt.Errorf("encode checkpoint: %w", err)
	}
	signature := ed25519.Sign(signer.PrivateKey, encoded)
	return Checkpoint{
		Version: payload.Version, ChainID: payload.ChainID, Sequence: payload.Sequence,
		RecordCount: payload.RecordCount, HeadHash: payload.HeadHash,
		LegacyAnchor: payload.LegacyAnchor, KeyID: payload.KeyID,
		PublicKey: payload.PublicKey, CreatedAt: payload.CreatedAt,
		Signature: base64.StdEncoding.EncodeToString(signature),
	}, nil
}

// VerifyCheckpoint verifies the detached signature and structural invariants.
// It does not prove that the checkpoint was stored immutably; that is an
// operational property of the independent destination holding the file.
func VerifyCheckpoint(checkpoint Checkpoint) error {
	if checkpoint.Version != 1 || checkpoint.ChainID != "GLOBAL" {
		return fmt.Errorf("unsupported evidence checkpoint version or chain")
	}
	if checkpoint.Sequence < 0 || checkpoint.RecordCount != checkpoint.Sequence {
		return fmt.Errorf("checkpoint sequence and record count are inconsistent")
	}
	if strings.TrimSpace(checkpoint.KeyID) == "" || strings.TrimSpace(checkpoint.HeadHash) == "" || checkpoint.CreatedAt.IsZero() {
		return fmt.Errorf("checkpoint is missing required fields")
	}
	if checkpoint.Sequence == 0 && checkpoint.HeadHash != "GENESIS" {
		return fmt.Errorf("empty evidence checkpoint must use GENESIS")
	}
	publicKey, err := DecodePublicKey(checkpoint.PublicKey)
	if err != nil {
		return err
	}
	signature, err := base64.StdEncoding.DecodeString(checkpoint.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return fmt.Errorf("checkpoint signature is malformed")
	}
	payload := checkpointPayload{
		Version: checkpoint.Version, ChainID: checkpoint.ChainID,
		Sequence: checkpoint.Sequence, RecordCount: checkpoint.RecordCount,
		HeadHash: checkpoint.HeadHash, LegacyAnchor: checkpoint.LegacyAnchor,
		KeyID: checkpoint.KeyID, PublicKey: checkpoint.PublicKey,
		CreatedAt: checkpoint.CreatedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode checkpoint for verification: %w", err)
	}
	if !ed25519.Verify(publicKey, encoded, signature) {
		return fmt.Errorf("evidence checkpoint signature verification failed")
	}
	return nil
}
