package db

import (
	"strings"

	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/security"

	"github.com/google/uuid"
)

// RedactedText replaces report content the viewer is not cleared to read.
const RedactedText = "[REDACTED - INSUFFICIENT CLEARANCE]"

var clearanceRank = map[string]int{
	"UNCLASSIFIED": 1,
	"RESTRICTED":   2,
	"CONFIDENTIAL": 3,
	"SECRET":       4,
	"TOP_SECRET":   5,
}

// Rank returns the numeric rank of a clearance or classification (unknown = lowest).
func Rank(level string) int {
	if r := clearanceRank[strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(level), " ", "_"))]; r > 0 {
		return r
	}
	return 1
}

// Cleared reports whether a viewer with clearance may read material at classification.
func Cleared(clearance, classification string) bool {
	return Rank(clearance) >= Rank(classification)
}

// ReleaseContent returns what a viewer may see of stored report text: the
// decrypted text if cleared, or RedactedText if not. Content stored before
// encryption was introduced (or that fails authentication) is returned as-is
// only to cleared viewers.
func ReleaseContent(stored *string, classification, clearance string) (content *string, redacted bool) {
	if stored == nil {
		return nil, false
	}
	if !Cleared(clearance, classification) {
		r := RedactedText
		return &r, true
	}
	if plain, err := security.Decrypt(*stored); err == nil {
		return &plain, false
	}
	return stored, false
}

// ReleaseAlert applies clearance-based release to an alert read from the
// database. Below the alert's classification, everything derived from the
// report is withheld: the text, the reporter's identity, attached media and
// the extracted keywords (which can name people, places and weapons). At or
// above it, the text is decrypted. Type, priority, location and time stay
// visible so responders can still act on the alert.
func ReleaseAlert(a *models.Alert, clearance string) {
	if !Cleared(clearance, a.ClassificationLevel) {
		r := RedactedText
		a.ContentText = &r
		a.UserID = uuid.Nil
		a.ContentMediaURL = nil
		a.RiskKeywords = nil
		return
	}
	a.ContentText, _ = ReleaseContent(a.ContentText, a.ClassificationLevel, clearance)
}
