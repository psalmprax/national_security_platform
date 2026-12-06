// Command nsp-evidence-anchor creates and verifies detached signatures of
// the current evidence-chain head. Copy created checkpoints and the trusted
// public-key fingerprint to a separately administered immutable destination.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"national_security_platform/backend/core-api/internal/evidence"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	mode := flag.String("mode", "create", "create or verify")
	out := flag.String("out", "", "checkpoint output file (create mode)")
	in := flag.String("in", "", "checkpoint input file (verify mode)")
	expectedFingerprint := flag.String("expected-public-key-sha256", "", "independently recorded SHA-256 fingerprint of the trusted Ed25519 public key (verify mode)")
	flag.Parse()

	var err error
	switch strings.ToLower(strings.TrimSpace(*mode)) {
	case "create":
		err = createCheckpoint(*out)
	case "verify":
		err = verifyCheckpoint(*in, *expectedFingerprint)
	default:
		err = fmt.Errorf("mode must be create or verify")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "nsp-evidence-anchor:", err)
		os.Exit(1)
	}
}

func createCheckpoint(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("-out is required")
	}
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required in create mode")
	}
	signer, err := evidence.LoadSignerFromEnv()
	if err != nil {
		return fmt.Errorf("load signing key from approved secret manager: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to evidence database: %w", err)
	}
	defer pool.Close()

	var head string
	var nextSequence int64
	var legacyAnchor bool
	if err := pool.QueryRow(ctx, `SELECT head_hash, next_sequence, legacy_anchor
		FROM evidence_chain_state WHERE chain_id = 'GLOBAL'`).Scan(&head, &nextSequence, &legacyAnchor); err != nil {
		return fmt.Errorf("read evidence chain state: %w", err)
	}
	var recordCount int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM evidence_ledger`).Scan(&recordCount); err != nil {
		return fmt.Errorf("count evidence records: %w", err)
	}
	sequence := nextSequence - 1
	if sequence < 0 || sequence != recordCount {
		return fmt.Errorf("evidence chain state mismatch: next_sequence=%d, records=%d", nextSequence, recordCount)
	}
	if sequence == 0 {
		if head != "GENESIS" {
			return fmt.Errorf("empty evidence ledger does not have the GENESIS head")
		}
	} else {
		var storedHead string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(record_hash, ''), content_hash)
			FROM evidence_ledger WHERE sequence = $1`, sequence).Scan(&storedHead); err != nil {
			return fmt.Errorf("read final evidence record: %w", err)
		}
		if storedHead != head {
			return fmt.Errorf("chain-state head does not match final evidence record")
		}
	}

	expectedPublic := base64.StdEncoding.EncodeToString(signer.PublicKey)
	var registeredPublic, status string
	if err := pool.QueryRow(ctx, `SELECT public_key, status FROM evidence_signing_keys WHERE key_id = $1`, signer.KeyID).Scan(&registeredPublic, &status); err != nil {
		return fmt.Errorf("read registered signing key: %w", err)
	}
	if registeredPublic != expectedPublic || status != "ACTIVE" {
		return fmt.Errorf("configured signing key is not the matching ACTIVE database registry key")
	}

	checkpoint, err := evidence.NewCheckpoint(sequence, recordCount, head, legacyAnchor, signer, time.Now().UTC())
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(checkpoint, "", "  ")
	if err != nil {
		return fmt.Errorf("encode checkpoint: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		return fmt.Errorf("write checkpoint file: %w", err)
	}
	fingerprint := sha256.Sum256(signer.PublicKey)
	fmt.Printf("checkpoint_written=%s\nsequence=%d\nhead_hash=%s\nkey_id=%s\npublic_key_sha256=%s\n",
		path, sequence, head, signer.KeyID, hex.EncodeToString(fingerprint[:]))
	fmt.Println("Copy the checkpoint and fingerprint to independently administered immutable storage.")
	return nil
}

func verifyCheckpoint(path, expectedFingerprint string) error {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(expectedFingerprint) == "" {
		return fmt.Errorf("-in and -expected-public-key-sha256 are required")
	}
	encoded, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read checkpoint: %w", err)
	}
	var checkpoint evidence.Checkpoint
	decoderErr := json.Unmarshal(encoded, &checkpoint)
	if decoderErr != nil {
		return fmt.Errorf("decode checkpoint: %w", decoderErr)
	}
	if err := evidence.VerifyCheckpoint(checkpoint); err != nil {
		return err
	}
	publicKey, err := evidence.DecodePublicKey(checkpoint.PublicKey)
	if err != nil {
		return err
	}
	fingerprint := sha256.Sum256(publicKey)
	actualFingerprint := hex.EncodeToString(fingerprint[:])
	if !strings.EqualFold(strings.TrimSpace(expectedFingerprint), actualFingerprint) {
		return fmt.Errorf("public-key fingerprint mismatch: checkpoint key is not the independently trusted key")
	}

	fmt.Printf("checkpoint_signature=VALID\nsequence=%d\nhead_hash=%s\nkey_id=%s\npublic_key_sha256=%s\n",
		checkpoint.Sequence, checkpoint.HeadHash, checkpoint.KeyID, actualFingerprint)

	// Optional online comparison: the current database must still contain the
	// same record at the checkpoint sequence. Later appended records are valid.
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		fmt.Println("database_anchor_check=NOT_REQUESTED")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to evidence database: %w", err)
	}
	defer pool.Close()
	if checkpoint.Sequence == 0 {
		var count int64
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM evidence_ledger`).Scan(&count); err != nil {
			return fmt.Errorf("count current evidence records: %w", err)
		}
		if count != 0 {
			return fmt.Errorf("database no longer matches the empty checkpoint")
		}
	} else {
		var storedHead string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(record_hash, ''), content_hash)
			FROM evidence_ledger WHERE sequence = $1`, checkpoint.Sequence).Scan(&storedHead); err != nil {
			return fmt.Errorf("checkpoint sequence is absent from the current database: %w", err)
		}
		if storedHead != checkpoint.HeadHash {
			return fmt.Errorf("database evidence at checkpoint sequence does not match the detached checkpoint")
		}
	}
	fmt.Println("database_anchor_check=MATCH")
	return nil
}
