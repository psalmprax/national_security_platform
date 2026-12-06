package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"national_security_platform/backend/core-api/internal/audit"
	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/mq"
	"national_security_platform/backend/core-api/internal/security"
)

// SubmitFromPhone stores a report sent by SMS or USSD. A number that
// belongs to an active account reports as that person (their trust and
// role apply); any other number reports without an account, like a sensor,
// with the number kept only inside the encrypted report text so responders
// can call back. located says whether lat/lon is a point in the area the
// reporter named (AREA) or there is no position (UNKNOWN).
func (s *AlertService) SubmitFromPhone(ctx context.Context, phone, channel, alertType string, lat, lon float64, located bool, content string) (*models.Alert, error) {
	source := "UNKNOWN"
	if located {
		source = "AREA"
	}
	text := fmt.Sprintf("[%s from %s] %s", channel, phone, content)
	if u, err := db.GetUserByPhoneNumber(ctx, phone); err == nil && u != nil && u.Status == "ACTIVE" {
		return s.SubmitAlertFrom(ctx, u.ID, alertType, lat, lon, source, text)
	}

	alertType = NormalizeAlertType(alertType)
	if alertType == "" {
		alertType = "OTHER"
	}
	priority := determinePriorityClass(0, alertType)
	if alertType == "SOS" {
		priority = "CRITICAL"
	}
	enc, err := security.Encrypt(text)
	if err != nil {
		return nil, fmt.Errorf("failed to encrypt content: %w", err)
	}
	if source == "UNKNOWN" {
		lat, lon = 0, 0
	}
	a := &models.Alert{
		ID:                  uuid.New(),
		Status:              "PENDING",
		PriorityClass:       priority,
		ClassificationLevel: ClassifyAlert(priority, alertType),
		Latitude:            lat,
		Longitude:           lon,
		LocationSource:      source,
		ImpactRadiusMeters:  1000, // an area, not a fix
		AlertType:           alertType,
		ContentText:         &enc,
	}
	// No account reported this, so user_id is NULL (as for sensor
	// incidents); the audit entry is written in the same transaction.
	err = db.Audited(ctx, db.AuditRecord{
		EntityID: a.ID, Action: "SUBMIT_ALERT_" + channel,
		Changes:        map[string]string{"evidence_hash": audit.GenerateEvidenceHash(text), "priority": a.PriorityClass},
		Classification: "RESTRICTED",
	}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO alerts (id, user_id, status, priority_class, location, impact_radius_meters, alert_type,
				content_text, verification_count, location_source, classification_level)
			VALUES ($1, NULL, $2, $3, CASE WHEN $9 = 'UNKNOWN' THEN NULL ELSE ST_SetSRID(ST_MakePoint($4, $5), 4326) END,
				$6, $7, $8, 0, $9, $10)`,
			a.ID, a.Status, a.PriorityClass, a.Longitude, a.Latitude, a.ImpactRadiusMeters, a.AlertType,
			a.ContentText, a.LocationSource, a.ClassificationLevel)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("failed to save alert: %w", err)
	}
	mq.SafePublish(ctx, "alerts.new", a)
	s.NotifyResponders(a, phone)
	return a, nil
}
