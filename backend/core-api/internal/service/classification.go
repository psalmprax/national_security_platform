package service

import "strings"

// ClassifyAlert decides the classification a new alert is stored with, so
// clearance-based release applies from the moment a report arrives instead of
// only after someone classifies it by hand.
//
// Policy (matches migration 000027, which classified the existing backlog):
//   - Personal-distress reports (DURESS, KIDNAPPING, SOS) are SECRET: they
//     carry a victim's live location and identity.
//   - CRITICAL priority → SECRET
//   - URGENT priority   → CONFIDENTIAL
//   - everything else   → UNCLASSIFIED
//
// Security officers can still raise or lower any alert afterwards.
func ClassifyAlert(priorityClass, alertType string) string {
	switch NormalizeAlertType(alertType) {
	case "DURESS", "KIDNAPPING", "SOS":
		return "SECRET"
	}
	switch strings.ToUpper(strings.TrimSpace(priorityClass)) {
	case "CRITICAL":
		return "SECRET"
	case "URGENT":
		return "CONFIDENTIAL"
	default:
		return "UNCLASSIFIED"
	}
}

// NormalizeAlertType canonicalises a client-supplied alert type ("duress",
// "Armed robbery", "armed-robbery" → "DURESS", "ARMED_ROBBERY") so that
// priority and classification rules cannot be sidestepped by spelling.
func NormalizeAlertType(t string) string {
	t = strings.ToUpper(strings.TrimSpace(t))
	return strings.Join(strings.FieldsFunc(t, func(r rune) bool { return r == ' ' || r == '-' || r == '_' }), "_")
}
