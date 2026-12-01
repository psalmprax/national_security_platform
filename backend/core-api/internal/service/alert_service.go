package service

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"national_security_platform/backend/core-api/internal/audit"
	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/mq"
	"national_security_platform/backend/core-api/internal/security"

	"github.com/google/uuid"
)

// AlertService handles alert-related business logic
type AlertService struct {
	sms SMSService
	// responderPhones receive SMS failover notifications for CRITICAL alerts.
	responderPhones []string
}

// NewAlertService creates the alert service. Responder phone numbers for
// critical-alert SMS failover are read from CRITICAL_ALERT_SMS_RECIPIENTS
// (comma-separated).
func NewAlertService(sms SMSService) *AlertService {
	return &AlertService{
		sms:             sms,
		responderPhones: parsePhoneList(os.Getenv("CRITICAL_ALERT_SMS_RECIPIENTS")),
	}
}

func parsePhoneList(raw string) []string {
	var phones []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			phones = append(phones, p)
		}
	}
	return phones
}

// criticalAlertSMSRecipients returns the numbers to notify for a critical
// alert. The reporter's own phone is never included: for distress alerts
// (KIDNAPPING, DURESS) the device may be in an attacker's hands, and an
// incoming "CRITICAL SECURITY ALERT" SMS would expose the victim.
func criticalAlertSMSRecipients(responders []string, reporterPhone string) []string {
	var out []string
	for _, p := range responders {
		if p != reporterPhone {
			out = append(out, p)
		}
	}
	return out
}

// SubmitAlert processes and stores a new alert located by the device's GPS.
func (s *AlertService) SubmitAlert(ctx context.Context, userID uuid.UUID, alertType string, lat, lon float64, content string) (*models.Alert, error) {
	return s.SubmitAlertFrom(ctx, userID, alertType, lat, lon, "GPS", content)
}

// LocationSource normalises how a report's position was obtained: GPS (a
// current fix), LAST_KNOWN (the device's most recent fix), AREA (a point
// inside the area the reporter named, for SMS and USSD reports) or UNKNOWN
// (no fix at all; the incident is stored without a location rather than at
// a made-up place).
func LocationSource(source string, lat, lon float64) string {
	switch source {
	case "UNKNOWN":
		return "UNKNOWN"
	case "LAST_KNOWN", "AREA":
	default:
		source = "GPS"
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return "UNKNOWN"
	}
	return source
}

// SubmitAlertFrom stores a new alert with how its position was obtained.
func (s *AlertService) SubmitAlertFrom(ctx context.Context, userID uuid.UUID, alertType string, lat, lon float64, source, content string) (*models.Alert, error) {
	alertType = NormalizeAlertType(alertType)
	if alertType == "" {
		return nil, fmt.Errorf("alert type is required")
	}

	// Verify user exists and get their trust score
	user, err := db.GetUserByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}

	log.Printf("Alert submitted by: %s (Trust Score: %.2f, Hierarchy: %d)",
		user.Role, user.TrustScore, user.HierarchyWeight)

	// Encrypt sensitive content before storage
	encryptedContent, err := security.Encrypt(content)
	if err != nil {
		return nil, fmt.Errorf("failed to encrypt content: %w", err)
	}

	locationSource := LocationSource(source, lat, lon)
	finalLat, finalLon := lat, lon
	if locationSource == "UNKNOWN" {
		finalLat, finalLon = 0, 0
	}

	// Governance Override Logic:
	// If a Traditional Ruler reports a Community Threat (not personal distress),
	// snap the location to their Village/Domain center.
	// This accounts for "The Oba is in London but reports trouble at home".
	if user.Role == "TRADITIONAL_RULER" && alertType != "DURESS" && alertType != "KIDNAPPING" {
		if user.VillageID != nil {
			vLat, vLon, err := db.GetVillageLocation(ctx, *user.VillageID)
			if err == nil {
				finalLat = vLat
				finalLon = vLon
				locationSource = "GOVERNANCE_OVERRIDE"
				log.Printf("👑 Governance Override Applied: Snapped alert to Village ID %s", user.VillageID)
			} else {
				log.Printf("⚠️ Governance Override Failed: Could not get village location for user %s", userID)
			}
		}
	}

	priority := determinePriorityClass(user.HierarchyWeight, alertType)

	// Create alert object
	alert := &models.Alert{
		ID:                  uuid.New(),
		UserID:              userID,
		Status:              "PENDING",
		PriorityClass:       priority,
		ClassificationLevel: ClassifyAlert(priority, alertType),
		Latitude:            finalLat,
		Longitude:           finalLon,
		LocationSource:      locationSource,
		ImpactRadiusMeters:  100,
		AlertType:           alertType,
		ContentText:         &encryptedContent,
		VerificationCount:   0,
	}

	// Save to database
	if err := db.CreateAlert(ctx, alert); err != nil {
		return nil, fmt.Errorf("failed to save alert: %w", err)
	}

	// Generate evidence hash for accountability
	evidenceHash := audit.GenerateEvidenceHash(content)

	// Log the action to the immutable audit log
	err = audit.LogAction(ctx, userID, alert.ID, "SUBMIT_ALERT", map[string]string{
		"evidence_hash": evidenceHash,
		"priority":      alert.PriorityClass,
	}, "RESTRICTED")
	if err != nil {
		log.Printf("⚠️ Failed to log audit action: %v", err)
	}

	// Publish to NATS for async processing (using SafePublish for resilience)
	mq.SafePublish(ctx, "alerts.new", alert)

	// Trigger SMS for critical alerts (Resilient Communications Failover)
	// Notifies configured responders only, never the reporter's own phone.
	s.NotifyResponders(alert, user.PhoneNumber)

	return alert, nil
}

// NotifyResponders texts the configured responders about a CRITICAL alert
// (other priorities are left to the dashboard). reporterPhone, if set, is
// never texted: the reporter may be the person in danger.
func (s *AlertService) NotifyResponders(alert *models.Alert, reporterPhone string) {
	if alert.PriorityClass != "CRITICAL" || s == nil || s.sms == nil {
		return
	}
	recipients := criticalAlertSMSRecipients(s.responderPhones, reporterPhone)
	if len(recipients) == 0 {
		log.Printf("⚠️ CRITICAL alert %s: no SMS responders configured (CRITICAL_ALERT_SMS_RECIPIENTS)", alert.ID)
		return
	}
	smsMsg := fmt.Sprintf("CRITICAL ALERT [%s] ref %s at %.3f,%.3f. Check command dashboard.",
		alert.AlertType, alert.ID.String()[:8], alert.Latitude, alert.Longitude)
	go func() {
		for _, phone := range recipients {
			if err := s.sms.SendSMS(context.Background(), phone, smsMsg); err != nil {
				log.Printf("⚠️ Failed to send critical SMS to responder: %v", err)
			}
		}
	}()
}

// determinePriorityClass calculates priority based on user hierarchy and alert type
func determinePriorityClass(hierarchyWeight int, alertType string) string {
	// High-severity alert types
	isSevere := map[string]bool{
		"INSURGENCY":   true,
		"KIDNAPPING":   true,
		"ETHNIC_CLASH": true,
		"TERRORISM":    true,
		"ATTACK":       true,
	}[alertType]

	// 1st Class Monarch (Weight 80-100)
	// Their word is final and immediate. Always CRITICAL.
	if hierarchyWeight >= 80 {
		return "CRITICAL"
	}

	// 2nd Class Monarch (Weight 50-79)
	if hierarchyWeight >= 50 {
		if isSevere {
			return "CRITICAL" // Severe event from 2nd class is also critical
		}
		return "URGENT" // Standard event from 2nd class is higher than routine
	}

	// 3rd Class Monarch / Local Lead (Weight 20-49)
	if hierarchyWeight >= 20 {
		if isSevere {
			return "URGENT"
		}
		return "ROUTINE"
	}

	// General Citizen / Low Trust
	return "ROUTINE"
}
