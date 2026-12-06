package handlers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// This test runs against the migrated CockroachDB used by the integration
// workflow. Its append-only fixture row is isolated to that ephemeral CI DB.
func TestEvidenceLedgerAppendAndVerifyCockroach(t *testing.T) {
	databaseURL := os.Getenv("NSP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("NSP_TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatalf("connect to integration database: %v", err)
	}
	defer pool.Close()

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ephemeral evidence key: %v", err)
	}
	keyID := "ci-" + uuid.NewString()
	t.Setenv("EVIDENCE_SIGNING_PRIVATE_KEY", base64.StdEncoding.EncodeToString(privateKey))
	t.Setenv("EVIDENCE_SIGNING_PUBLIC_KEY", base64.StdEncoding.EncodeToString(publicKey))
	t.Setenv("EVIDENCE_SIGNING_KEY_ID", keyID)
	if err := InitEvidenceSigningKey(context.Background(), pool); err != nil {
		t.Fatalf("register ephemeral CI signing public key: %v", err)
	}

	entityID := uuid.New()
	requestBody, err := json.Marshal(RecordEvidenceRequest{
		EntityType: "CI_INTEGRATION_TEST",
		EntityID: entityID.String(),
		Content: "ephemeral CockroachDB signed evidence integration fixture",
		Metadata: json.RawMessage([]byte("{\"purpose\":\"ci_integration_test\",\"version\":1}")),
	})
	if err != nil {
		t.Fatalf("encode record request: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/evidence/record", bytes.NewReader(requestBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handleRecordEvidence(pool).ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("append evidence returned HTTP %d: %s", response.Code, response.Body.String())
	}
	var appended map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &appended); err != nil {
		t.Fatalf("decode append response: %v", err)
	}
	contentHash, _ := appended["content_hash"].(string)
	recordHash, _ := appended["record_hash"].(string)
	recordKeyID, _ := appended["key_id"].(string)
	integrityVersion, _ := appended["integrity_version"].(float64)
	if recordHash == "" || contentHash == "" || recordKeyID != keyID || int(integrityVersion) != 1 {
		t.Fatalf("append response is missing signed provenance: %#v", appended)
	}

	verifyRequest := httptest.NewRequest(http.MethodGet, "/api/v1/evidence/verify/"+contentHash, nil)
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("hash", contentHash)
	verifyRequest = verifyRequest.WithContext(context.WithValue(verifyRequest.Context(), chi.RouteCtxKey, routeContext))
	verifyResponse := httptest.NewRecorder()
	handleVerifyEvidence(pool).ServeHTTP(verifyResponse, verifyRequest)
	if verifyResponse.Code != http.StatusOK {
		t.Fatalf("verify evidence returned HTTP %d: %s", verifyResponse.Code, verifyResponse.Body.String())
	}
	var verified map[string]any
	if err := json.Unmarshal(verifyResponse.Body.Bytes(), &verified); err != nil {
		t.Fatalf("decode verification response: %v", err)
	}
	if verified["verified"] != true || verified["integrity_state"] != "SIGNED_CHAIN_VERIFIED" {
		t.Fatalf("signed evidence did not verify: %#v; body=%s", verified, verifyResponse.Body.String())
	}
}
