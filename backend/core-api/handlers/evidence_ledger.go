package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"national_security_platform/backend/core-api/internal/evidence"
	"national_security_platform/backend/core-api/internal/middleware"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// EvidenceLedgerEntry exposes signed provenance metadata, never the source
// evidence content or any private signing material.
type EvidenceLedgerEntry struct {
	ID              uuid.UUID       `json:"id"`
	Sequence        int64           `json:"sequence"`
	EntityType      string          `json:"entity_type"`
	EntityID        uuid.UUID       `json:"entity_id"`
	ContentHash     string          `json:"content_hash"`
	PreviousHash    string          `json:"previous_hash"`
	RecordHash      string          `json:"record_hash,omitempty"`
	Signature       string          `json:"signature,omitempty"`
	KeyID           string          `json:"key_id,omitempty"`
	IntegrityVersion int            `json:"integrity_version"`
	RecordedBy      *uuid.UUID      `json:"recorded_by,omitempty"`
	Metadata        json.RawMessage `json:"metadata,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
}

type RecordEvidenceRequest struct {
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	Content    string          `json:"content"`
	Metadata   json.RawMessage `json:"metadata,omitempty"`
}

func RegisterEvidenceLedgerRoutes(r chi.Router, pool *pgxpool.Pool) {
	r.With(middleware.RequirePermission("alerts.read")).Get("/api/v1/evidence/ledger", handleGetLedger(pool))
	r.With(middleware.RequirePermission("alerts.verify")).Post("/api/v1/evidence/record", handleRecordEvidence(pool))
	r.With(middleware.RequirePermission("alerts.read")).Get("/api/v1/evidence/verify/{hash}", handleVerifyEvidence(pool))
}

// InitEvidenceSigningKey registers the active public key. Existing keys are
// immutable by key ID, so a rotation must use a new key ID and old public keys
// remain available to verify historical records.
func InitEvidenceSigningKey(ctx context.Context, pool *pgxpool.Pool) error {
	signer, err := evidence.LoadSignerFromEnv()
	if err != nil { return err }
	publicKey := base64.StdEncoding.EncodeToString(signer.PublicKey)
	if _, err := pool.Exec(ctx, `INSERT INTO evidence_signing_keys (key_id, public_key, status)
		VALUES ($1, $2, 'ACTIVE') ON CONFLICT (key_id) DO NOTHING`, signer.KeyID, publicKey); err != nil {
		return fmt.Errorf("register evidence public key: %w", err)
	}
	var registeredKey, status string
	if err := pool.QueryRow(ctx, `SELECT public_key, status FROM evidence_signing_keys WHERE key_id = $1`, signer.KeyID).Scan(&registeredKey, &status); err != nil {
		return fmt.Errorf("read registered evidence public key: %w", err)
	}
	if registeredKey != publicKey || status != "ACTIVE" {
		return fmt.Errorf("configured evidence signing key does not match an active registry key")
	}
	return nil
}

const evidenceLedgerColumns = `id, sequence, entity_type, entity_id, content_hash,
	previous_hash, record_hash, signature, key_id, integrity_version,
	recorded_by, metadata, created_at`

func scanEvidenceEntry(row interface{ Scan(...any) error }) (EvidenceLedgerEntry, error) {
	var entry EvidenceLedgerEntry
	err := row.Scan(
		&entry.ID, &entry.Sequence, &entry.EntityType, &entry.EntityID,
		&entry.ContentHash, &entry.PreviousHash, &entry.RecordHash,
		&entry.Signature, &entry.KeyID, &entry.IntegrityVersion,
		&entry.RecordedBy, &entry.Metadata, &entry.CreatedAt,
	)
	return entry, err
}

func handleGetLedger(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		entityType := strings.TrimSpace(r.URL.Query().Get("entity_type"))
		entityID := strings.TrimSpace(r.URL.Query().Get("entity_id"))
		query := `SELECT ` + evidenceLedgerColumns + ` FROM evidence_ledger ORDER BY sequence DESC LIMIT 100`
		args := []any{}
		if entityType != "" && entityID != "" {
			parsedID, err := uuid.Parse(entityID)
			if err != nil {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid entity_id format"})
				return
			}
			query = `SELECT ` + evidenceLedgerColumns + ` FROM evidence_ledger
				WHERE entity_type = $1 AND entity_id = $2 ORDER BY sequence DESC LIMIT 100`
			args = append(args, entityType, parsedID)
		}
		rows, err := pool.Query(r.Context(), query, args...)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to query evidence ledger"})
			return
		}
		defer rows.Close()
		entries := make([]EvidenceLedgerEntry, 0, 100)
		for rows.Next() {
			entry, scanErr := scanEvidenceEntry(rows)
			if scanErr != nil {
				respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to read evidence ledger"})
				return
			}
			entries = append(entries, entry)
		}
		if err := rows.Err(); err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed while reading evidence ledger"})
			return
		}
		respondJSON(w, http.StatusOK, map[string]any{"entries": entries, "count": len(entries)})
	}
}

func handleRecordEvidence(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var req RecordEvidenceRequest
		if err := decoder.Decode(&req); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
			return
		}
		var extra any
		if err := decoder.Decode(&extra); err != io.EOF {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "Request must contain one JSON object"})
			return
		}
		req.EntityType = strings.TrimSpace(req.EntityType)
		req.EntityID = strings.TrimSpace(req.EntityID)
		if req.EntityType == "" || len(req.EntityType) > 50 || req.EntityID == "" || req.Content == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "entity_type, entity_id and content are required"})
			return
		}
		entityID, err := uuid.Parse(req.EntityID)
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid entity_id format"})
			return
		}
		signer, err := evidence.LoadSignerFromEnv()
		if err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Evidence signing is not configured"})
			return
		}
		metadata := req.Metadata
		if len(bytes.TrimSpace(metadata)) == 0 { metadata = json.RawMessage(`{}`) }
		metadata, err = evidence.CanonicalMetadata(metadata)
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "Evidence metadata must be valid JSON"})
			return
		}
		contentDigest := sha256.Sum256([]byte(req.Content))
		contentHash := hex.EncodeToString(contentDigest[:])
		now := time.Now().UTC().Truncate(time.Microsecond)

		var recordedBy *uuid.UUID
		var actorID string
		if userID, ok := r.Context().Value(middleware.UserIDKey).(string); ok {
			if parsedUserID, parseErr := uuid.Parse(userID); parseErr == nil {
				recordedBy = &parsedUserID
				actorID = parsedUserID.String()
			}
		}

		// Serialize all writers through the single state row. CockroachDB may
		// abort a contending serializable transaction; in that case we fail
		// closed and ask the caller to retry rather than fork the chain.
		tx, err := pool.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.Serializable})
		if err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Evidence store is unavailable"})
			return
		}
		defer tx.Rollback(r.Context())
		var head string
		var sequence int64
		if err := tx.QueryRow(r.Context(), `SELECT head_hash, next_sequence FROM evidence_chain_state WHERE chain_id = 'GLOBAL' FOR UPDATE`).Scan(&head, &sequence); err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Evidence chain state is unavailable"})
			return
		}
		publicKey := base64.StdEncoding.EncodeToString(signer.PublicKey)
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO evidence_signing_keys (key_id, public_key, status)
			VALUES ($1, $2, 'ACTIVE') ON CONFLICT (key_id) DO NOTHING`, signer.KeyID, publicKey); err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Evidence signing key registry is unavailable"})
			return
		}
		var registeredKey, keyStatus string
		if err := tx.QueryRow(r.Context(), `SELECT public_key, status FROM evidence_signing_keys WHERE key_id = $1`, signer.KeyID).Scan(&registeredKey, &keyStatus); err != nil ||
			registeredKey != publicKey || keyStatus != "ACTIVE" {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Evidence signing key is not active or does not match its registry entry"})
			return
		}
		recordID := uuid.New()
		record := evidence.Record{
			Sequence: sequence, ID: recordID.String(), EntityType: req.EntityType,
			EntityID: entityID.String(), ContentHash: contentHash, PreviousHash: head,
			RecordedBy: actorID, Metadata: metadata, CreatedAt: now,
		}
		signed, err := signer.Sign(record)
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "Evidence metadata or signing configuration is invalid"})
			return
		}
		if err := evidence.Verify(signed, head, signer.PublicKey); err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Evidence signature self-check failed"})
			return
		}
		var id uuid.UUID
		err = tx.QueryRow(r.Context(), `
			INSERT INTO evidence_ledger
			(id, sequence, entity_type, entity_id, content_hash, previous_hash, record_hash,
			 signature, key_id, integrity_version, recorded_by, metadata, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,1,$10,$11,$12)
			RETURNING id`,
			recordID, sequence, req.EntityType, entityID, contentHash, head, signed.RecordHash,
			signed.Signature, signed.KeyID, recordedBy, metadata, now,
		).Scan(&id)
		if err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Could not append evidence; retry the request"})
			return
		}
		if _, err := tx.Exec(r.Context(), `
			UPDATE evidence_chain_state SET head_hash = $1, next_sequence = $2, updated_at = now()
			WHERE chain_id = 'GLOBAL'`, signed.RecordHash, sequence+1); err != nil {
			respondJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Could not advance evidence chain; retry the request"})
			return
		}
		if err := tx.Commit(r.Context()); err != nil {
			respondJSON(w, http.StatusConflict, map[string]string{"error": "Concurrent evidence append; retry the request"})
			return
		}
		respondJSON(w, http.StatusCreated, map[string]any{
			"id": id, "sequence": sequence, "content_hash": contentHash,
			"previous_hash": head, "record_hash": signed.RecordHash,
			"signature": signed.Signature, "key_id": signed.KeyID,
			"integrity_version": 1, "chain_valid": true, "created_at": now,
		})
	}
}

func handleVerifyEvidence(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hashParam := strings.TrimSpace(chi.URLParam(r, "hash"))
		if hashParam == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "hash parameter required"})
			return
		}
		entry, err := scanEvidenceEntry(pool.QueryRow(r.Context(),
			`SELECT `+evidenceLedgerColumns+` FROM evidence_ledger WHERE content_hash = $1 ORDER BY sequence DESC LIMIT 1`, hashParam))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				respondJSON(w, http.StatusNotFound, map[string]any{"verified": false, "error": "Evidence hash not found"})
				return
			}
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "Evidence lookup failed"})
			return
		}
		if entry.IntegrityVersion != 1 || entry.RecordHash == "" || entry.Signature == "" || entry.KeyID == "" {
			respondJSON(w, http.StatusOK, map[string]any{
				"verified": false, "integrity_state": "LEGACY_UNSIGNED",
				"reason": "This historical row predates canonical hashes and cryptographic signing",
				"entry": entry,
			})
			return
		}

		verified, legacyAnchor, state, reason := verifySignedChain(r.Context(), pool, entry)
		respondJSON(w, http.StatusOK, map[string]any{
			"verified": verified,
			"chain_valid": verified,
			"integrity_state": state,
			"anchored_to_legacy_unsigned_record": legacyAnchor,
			"reason": reason,
			"entry": entry,
		})
}

// verifySignedChain verifies the entire signed suffix from the first v1
// record through the requested entry. Historical unsigned rows are not
// promoted to trusted; their final content hash is an explicit legacy anchor.
func verifySignedChain(ctx context.Context, pool *pgxpool.Pool, target EvidenceLedgerEntry) (bool, bool, string, string) {
	var firstSigned int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(MIN(sequence), 0) FROM evidence_ledger WHERE integrity_version = 1`).Scan(&firstSigned); err != nil || firstSigned == 0 {
		return false, false, "NO_SIGNED_CHAIN", "No signed evidence records are available"
	}
	previous := "GENESIS"
	legacyAnchor := false
	if firstSigned > 1 {
		var predecessorVersion int
		if err := pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(record_hash,''), content_hash), integrity_version
			FROM evidence_ledger WHERE sequence = $1`, firstSigned-1).Scan(&previous, &predecessorVersion); err != nil {
			return false, false, "BROKEN_LEGACY_ANCHOR", "The predecessor of the first signed record is missing"
		}
		legacyAnchor = predecessorVersion == 0
		if predecessorVersion != 0 {
			return false, false, "BROKEN_CHAIN", "Unexpected record version before first signed record"
		}
	}

	keys := make(map[string]struct{ publicKey []byte; status string })
	keyRows, err := pool.Query(ctx, `SELECT key_id, public_key, status FROM evidence_signing_keys`)
	if err != nil { return false, legacyAnchor, "KEY_REGISTRY_UNAVAILABLE", "Could not read the public key registry" }
	for keyRows.Next() {
		var id, encoded, status string
		if err := keyRows.Scan(&id, &encoded, &status); err != nil {
			keyRows.Close()
			return false, legacyAnchor, "KEY_REGISTRY_INVALID", "Could not decode the public key registry"
		}
		pub, err := evidence.DecodePublicKey(encoded)
		if err != nil {
			keyRows.Close()
			return false, legacyAnchor, "KEY_REGISTRY_INVALID", "A registered public key is malformed"
		}
		keys[id] = struct{ publicKey []byte; status string }{pub, status}
	}
	if err := keyRows.Err(); err != nil {
		keyRows.Close()
		return false, legacyAnchor, "KEY_REGISTRY_INVALID", "The public key registry stream failed"
	}
	keyRows.Close()

	const maxVerifiedRecords = 10000
	rows, err := pool.Query(ctx, `SELECT `+evidenceLedgerColumns+`
		FROM evidence_ledger WHERE sequence >= $1 AND sequence <= $2 ORDER BY sequence ASC LIMIT $3`,
		firstSigned, target.Sequence, maxVerifiedRecords+1)
	if err != nil { return false, legacyAnchor, "LEDGER_UNAVAILABLE", "Could not read the signed evidence chain" }
	defer rows.Close()
	var expectedSequence = firstSigned
	verifiedCount := 0
	foundTarget := false
	for rows.Next() {
		if verifiedCount >= maxVerifiedRecords {
			return false, legacyAnchor, "VERIFY_LIMIT", "Signed chain exceeds the online verification limit; use the offline verifier"
		}
		entry, scanErr := scanEvidenceEntry(rows)
		if scanErr != nil { return false, legacyAnchor, "LEDGER_INVALID", "Could not decode a chain record" }
		if entry.Sequence != expectedSequence || entry.IntegrityVersion != 1 {
			return false, legacyAnchor, "BROKEN_CHAIN", "The signed chain contains a sequence gap or unsigned record"
		}
		key, ok := keys[entry.KeyID]
		if !ok || key.status == "REVOKED" {
			return false, legacyAnchor, "SIGNING_KEY_UNAVAILABLE_OR_REVOKED", "A chain record references an unavailable or revoked key"
		}
		recordedBy := ""
		if entry.RecordedBy != nil { recordedBy = entry.RecordedBy.String() }
		record := evidence.Record{
			Sequence: entry.Sequence, ID: entry.ID.String(), EntityType: entry.EntityType,
			EntityID: entry.EntityID.String(), ContentHash: entry.ContentHash,
			PreviousHash: entry.PreviousHash, RecordedBy: recordedBy, Metadata: entry.Metadata,
			CreatedAt: entry.CreatedAt, RecordHash: entry.RecordHash,
			Signature: entry.Signature, KeyID: entry.KeyID,
		}
		if err := evidence.Verify(record, previous, key.publicKey); err != nil {
			return false, legacyAnchor, "VERIFICATION_FAILED", err.Error()
		}
		previous = entry.RecordHash
		expectedSequence++
		verifiedCount++
		if entry.Sequence == target.Sequence && entry.ID == target.ID {
			foundTarget = true
		}
	}
	if err := rows.Err(); err != nil { return false, legacyAnchor, "LEDGER_INVALID", "The signed chain stream failed" }
	if !foundTarget { return false, legacyAnchor, "TARGET_NOT_IN_SIGNED_CHAIN", "The target record was not found in the verified signed suffix" }

	var head string
	var nextSequence int64
	if err := pool.QueryRow(ctx, `SELECT head_hash, next_sequence FROM evidence_chain_state WHERE chain_id = 'GLOBAL'`).Scan(&head, &nextSequence); err != nil {
		return false, legacyAnchor, "CHAIN_STATE_UNAVAILABLE", "The chain head state could not be read"
	}
	if target.Sequence == nextSequence-1 && head != target.RecordHash {
		return false, legacyAnchor, "CHAIN_HEAD_MISMATCH", "The chain head does not match the final signed record"
	}
	return true, legacyAnchor, "SIGNED_CHAIN_VERIFIED", ""
}

var _ = fmt.Sprintf
