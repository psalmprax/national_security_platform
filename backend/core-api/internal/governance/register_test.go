package governance

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func validRegister(now time.Time) Register {
	crossBorder := false
	return Register{
		SchemaVersion: 1,
		RegisterID: "test-register",
		Status: "APPROVED",
		DataController: "Test controller",
		PrivacyLead: "Test privacy lead",
		LegalApprover: "Test legal approver",
		SecurityApprover: "Test security approver",
		ApprovalReference: "TEST-APPROVAL-001",
		ApprovedAt: now.Add(-24*time.Hour).Format(time.RFC3339),
		ReviewDueAt: now.Add(30*24*time.Hour).Format(time.RFC3339),
		Sources: []Source{{
			SourceID: "local-alerts",
			SourceOwner: "Test source owner",
			Purpose: "Approved safety incident response",
			LegalBasis: "Test-only legal basis approval",
			Jurisdiction: "DE",
			Classification: "RESTRICTED",
			DataCategories: []string{"incident-metadata"},
			SourceApprovalReference: "TEST-SOURCE-APPROVAL",
			CrossBorderTransferApproved: &crossBorder,
			PermittedRecipients: []string{},
			Retention: Retention{
				ScheduleID: "TEST-RETENTION-01",
				RetentionDays: 30,
				Trigger: "case-closure",
				ApprovedBy: "Test records owner",
				LegalHoldProcess: "Test legal hold process",
				BackupTreatment: "Expire on approved backup schedule",
			},
		}},
	}
}

func writeSignedRegister(t *testing.T, payload Register) (string, string, ed25519.PublicKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	canonical, err := json.Marshal(payload)
	if err != nil { t.Fatal(err) }
	signature := ed25519.Sign(privateKey, canonical)
	envelope, err := json.Marshal(Envelope{
		Payload: payload,
		Signature: base64.StdEncoding.EncodeToString(signature),
	})
	if err != nil { t.Fatal(err) }
	path := filepath.Join(t.TempDir(), "register.json")
	if err := os.WriteFile(path, envelope, 0600); err != nil { t.Fatal(err) }
	return path, base64.StdEncoding.EncodeToString(publicKey), publicKey
}

func TestSignedApprovedRegisterPasses(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	payload := validRegister(now)
	path, publicKey, _ := writeSignedRegister(t, payload)
	if err := LoadAndValidateSignedRegister(path, publicKey, now); err != nil {
		t.Fatalf("valid signed register rejected: %v", err)
	}
}

func TestRegisterTamperingFailsSignature(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	payload := validRegister(now)
	path, publicKey, _ := writeSignedRegister(t, payload)
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	data = []byte(strings.Replace(string(data), "APPROVED", "PENDING", 1))
	if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
	if err := LoadAndValidateSignedRegister(path, publicKey, now); err == nil {
		t.Fatal("tampered governance register unexpectedly passed")
	}
}

func TestGovernanceRegisterRejectsExpiredReview(t *testing.T) {
	now := time.Now().UTC()
	payload := validRegister(now)
	payload.ReviewDueAt = now.Add(-time.Hour).Format(time.RFC3339)
	if err := Validate(payload, now); err == nil {
		t.Fatal("expired governance approval unexpectedly passed")
	}
}

func TestGovernanceRegisterRequiresExplicitRetentionAndSharingDecisions(t *testing.T) {
	now := time.Now().UTC()
	payload := validRegister(now)
	payload.Sources[0].Retention.RetentionDays = 0
	if err := Validate(payload, now); err == nil {
		t.Fatal("register without approved retention period unexpectedly passed")
	}
	payload = validRegister(now)
	payload.Sources[0].CrossBorderTransferApproved = nil
	if err := Validate(payload, now); err == nil {
		t.Fatal("register without explicit sharing decision unexpectedly passed")
	}
}

func TestGovernanceRegisterBlocksUnapprovedRecipients(t *testing.T) {
	now := time.Now().UTC()
	payload := validRegister(now)
	payload.Sources[0].PermittedRecipients = []string{"unapproved-partner"}
	if err := Validate(payload, now); err == nil {
		t.Fatal("unapproved cross-border recipient unexpectedly passed")
	}
	payload.Sources[0].CrossBorderTransferApproved = new(bool)
	*payload.Sources[0].CrossBorderTransferApproved = true
	if err := Validate(payload, now); err == nil {
		t.Fatal("cross-border approval without assessment reference unexpectedly passed")
	}
}

func TestGovernanceRegisterRejectsDuplicateSourceID(t *testing.T) {
	now := time.Now().UTC()
	payload := validRegister(now)
	payload.Sources = append(payload.Sources, payload.Sources[0])
	if err := Validate(payload, now); err == nil {
		t.Fatal("duplicate source ID unexpectedly passed")
	}
}
