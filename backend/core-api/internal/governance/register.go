package governance

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

const maxRegisterBytes = 2 << 20

type Envelope struct {
	Payload   Register `json:"payload"`
	Signature string   `json:"signature"`
}

type Register struct {
	SchemaVersion     int      `json:"schema_version"`
	RegisterID        string   `json:"register_id"`
	Status            string   `json:"status"`
	DataController    string   `json:"data_controller"`
	PrivacyLead       string   `json:"privacy_lead"`
	LegalApprover     string   `json:"legal_approver"`
	SecurityApprover  string   `json:"security_approver"`
	ApprovalReference string   `json:"approval_reference"`
	ApprovedAt        string   `json:"approved_at"`
	ReviewDueAt       string   `json:"review_due_at"`
	Sources           []Source `json:"sources"`
}

type Source struct {
	SourceID                    string    `json:"source_id"`
	SourceOwner                 string    `json:"source_owner"`
	Purpose                     string    `json:"purpose"`
	LegalBasis                  string    `json:"legal_basis"`
	Jurisdiction                string    `json:"jurisdiction"`
	Classification              string    `json:"classification"`
	DataCategories              []string  `json:"data_categories"`
	SourceApprovalReference     string    `json:"source_approval_reference"`
	PermittedRecipients         []string  `json:"permitted_recipients"`
	CrossBorderTransferApproved *bool     `json:"cross_border_transfer_approved"`
	CrossBorderAssessmentRef    string    `json:"cross_border_assessment_reference,omitempty"`
	Retention                   Retention `json:"retention"`
}

type Retention struct {
	ScheduleID       string `json:"schedule_id"`
	RetentionDays    int    `json:"retention_days"`
	Trigger          string `json:"trigger"`
	ApprovedBy       string `json:"approved_by"`
	LegalHoldProcess string `json:"legal_hold_process"`
	BackupTreatment  string `json:"backup_treatment"`
}

// LoadAndValidateSignedRegister checks the signed register and its approvals.
func LoadAndValidateSignedRegister(path, encodedPublicKey string, now time.Time) error {
	_, err := LoadSignedRegister(path, encodedPublicKey, now)
	return err
}

// LoadSignedRegister checks the signed register and its approvals, and
// returns it when both hold.
func LoadSignedRegister(path, encodedPublicKey string, now time.Time) (Register, error) {
	if strings.TrimSpace(path) == "" {
		return Register{}, errors.New("governance register path is required")
	}
	if strings.TrimSpace(encodedPublicKey) == "" {
		return Register{}, errors.New("governance signing public key is required")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Register{}, fmt.Errorf("governance register cannot be inspected: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return Register{}, errors.New("governance register must be a regular, non-symlink file")
	}
	if info.Size() <= 0 || info.Size() > maxRegisterBytes {
		return Register{}, errors.New("governance register size is invalid")
	}
	file, err := os.Open(path)
	if err != nil {
		return Register{}, fmt.Errorf("governance register cannot be opened: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxRegisterBytes+1))
	if err != nil {
		return Register{}, fmt.Errorf("governance register cannot be read: %w", err)
	}
	if len(data) > maxRegisterBytes {
		return Register{}, errors.New("governance register exceeds size limit")
	}
	var envelope Envelope
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return Register{}, fmt.Errorf("governance register envelope is invalid: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return Register{}, errors.New("governance register must contain exactly one JSON object")
	}
	publicKey, err := base64.StdEncoding.DecodeString(encodedPublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return Register{}, errors.New("governance signing public key is invalid")
	}
	signature, err := base64.StdEncoding.DecodeString(envelope.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return Register{}, errors.New("governance register signature is invalid")
	}
	payload, err := json.Marshal(envelope.Payload)
	if err != nil {
		return Register{}, fmt.Errorf("governance register payload cannot be canonicalised: %w", err)
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey), payload, signature) {
		return Register{}, errors.New("governance register signature verification failed")
	}
	if err := Validate(envelope.Payload, now); err != nil {
		return Register{}, err
	}
	return envelope.Payload, nil
}

// Summary is what the platform may show about the register: no names of
// approvers, no source owners, no legal references.
type Summary struct {
	RegisterID      string
	Status          string
	ReviewDueAt     string
	ApprovedSources int
	CheckedAt       time.Time
}

var startupCheck atomic.Pointer[Summary]

// RecordStartupCheck keeps the summary of a register that passed the check.
func RecordStartupCheck(register Register, at time.Time) {
	startupCheck.Store(&Summary{
		RegisterID: register.RegisterID, Status: strings.ToUpper(strings.TrimSpace(register.Status)),
		ReviewDueAt: register.ReviewDueAt, ApprovedSources: len(register.Sources), CheckedAt: at.UTC(),
	})
}

// StartupCheck returns the summary recorded at startup, if any.
func StartupCheck() (Summary, bool) {
	if s := startupCheck.Load(); s != nil {
		return *s, true
	}
	return Summary{}, false
}

func Validate(register Register, now time.Time) error {
	if register.SchemaVersion != 1 {
		return errors.New("unsupported governance register schema version")
	}
	if strings.TrimSpace(register.RegisterID) == "" || !strings.EqualFold(strings.TrimSpace(register.Status), "APPROVED") {
		return errors.New("governance register must have an ID and APPROVED status")
	}
	for name, value := range map[string]string{
		"data_controller":    register.DataController,
		"privacy_lead":       register.PrivacyLead,
		"legal_approver":     register.LegalApprover,
		"security_approver":  register.SecurityApprover,
		"approval_reference": register.ApprovalReference,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("governance approval field %s is required", name)
		}
	}
	approvedAt, err := time.Parse(time.RFC3339, register.ApprovedAt)
	if err != nil || approvedAt.After(now) {
		return errors.New("governance approval date must be a valid past or present RFC3339 timestamp")
	}
	reviewDueAt, err := time.Parse(time.RFC3339, register.ReviewDueAt)
	if err != nil || !reviewDueAt.After(now) || !reviewDueAt.After(approvedAt) {
		return errors.New("governance review date must be a valid future RFC3339 timestamp")
	}
	if len(register.Sources) == 0 {
		return errors.New("at least one approved data source is required")
	}
	seen := make(map[string]struct{}, len(register.Sources))
	for i, source := range register.Sources {
		prefix := fmt.Sprintf("sources[%d]", i)
		for name, value := range map[string]string{
			"source_id":                 source.SourceID,
			"source_owner":              source.SourceOwner,
			"purpose":                   source.Purpose,
			"legal_basis":               source.LegalBasis,
			"jurisdiction":              source.Jurisdiction,
			"source_approval_reference": source.SourceApprovalReference,
		} {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("%s.%s is required", prefix, name)
			}
		}
		sourceID := strings.TrimSpace(source.SourceID)
		if _, duplicate := seen[sourceID]; duplicate {
			return fmt.Errorf("%s.source_id is duplicated", prefix)
		}
		seen[sourceID] = struct{}{}
		switch strings.ToUpper(strings.TrimSpace(source.Classification)) {
		case "UNCLASSIFIED", "RESTRICTED", "CONFIDENTIAL", "SECRET", "TOP_SECRET":
		default:
			return fmt.Errorf("%s.classification is not a recognised classification", prefix)
		}
		if len(source.DataCategories) == 0 {
			return fmt.Errorf("%s.data_categories must not be empty", prefix)
		}
		if source.CrossBorderTransferApproved == nil {
			return fmt.Errorf("%s.cross_border_transfer_approved must be an explicit decision", prefix)
		}
		if len(source.PermittedRecipients) > 0 && !*source.CrossBorderTransferApproved {
			return fmt.Errorf("%s has recipients but cross-border transfer is not approved", prefix)
		}
		if *source.CrossBorderTransferApproved && strings.TrimSpace(source.CrossBorderAssessmentRef) == "" {
			return fmt.Errorf("%s.cross_border_assessment_reference is required for approved cross-border transfer", prefix)
		}
		if strings.TrimSpace(source.Retention.ScheduleID) == "" ||
			source.Retention.RetentionDays <= 0 ||
			strings.TrimSpace(source.Retention.Trigger) == "" ||
			strings.TrimSpace(source.Retention.ApprovedBy) == "" ||
			strings.TrimSpace(source.Retention.LegalHoldProcess) == "" ||
			strings.TrimSpace(source.Retention.BackupTreatment) == "" {
			return fmt.Errorf("%s.retention requires an approved schedule, period, trigger, owner, legal-hold and backup treatment", prefix)
		}
	}
	return nil
}
