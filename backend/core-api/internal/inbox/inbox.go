// Package inbox keeps short messages for app users (assignments, the status
// of their reports) and pushes each one live over MQTT on the user's own
// topic. The database is the record; the push is the fast path, so an app
// that was offline catches up through GET /api/v1/inbox.
//
// Messages carry identifiers and statuses, never report text, and people who
// reported a distress situation (duress, kidnapping, SOS) are not sent
// anything: their phone may be in someone else's hands.
package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"national_security_platform/backend/core-api/internal/service"
)

// Message kinds.
const (
	KindAssignment       = "assignment"        // your agency has a new mission
	KindAssignmentUpdate = "assignment_update" // a mission of your agency changed state
	KindReportStatus     = "report_status"     // what is happening with your report
)

// Message is one inbox entry.
type Message struct {
	ID        uuid.UUID  `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	AlertID   *uuid.UUID `json:"alert_id,omitempty"`
	MissionID *uuid.UUID `json:"mission_id,omitempty"`
	Status    string     `json:"status,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at,omitempty"`
}

// Subject is the NATS subject of a user's inbox (MQTT topic
// nsp/v1/{tenant}/users/{id}/inbox).
func Subject(tenant string, userID uuid.UUID) string {
	return fmt.Sprintf("nsp.v1.%s.users.%s.inbox", tenant, userID)
}

// Topic is the same, as the app subscribes to it over MQTT.
func Topic(tenant string, userID uuid.UUID) string {
	return fmt.Sprintf("nsp/v1/%s/users/%s/inbox", tenant, userID)
}

// distress reports never produce messages to the reporter.
func distress(alertType string) bool {
	switch service.NormalizeAlertType(alertType) {
	case "DURESS", "KIDNAPPING", "SOS", "PANIC":
		return true
	}
	return false
}

// ErrNotFound is returned when a message is not the caller's.
var ErrNotFound = errors.New("message not found")

// Notifier stores and pushes messages.
type Notifier struct {
	Pool    *pgxpool.Pool
	Tenant  string
	Publish func(subject string, data []byte) error // live push; nil = store only
}

// Send stores m for each user and pushes it. Failures are logged: a message
// is a convenience on top of the dashboard, never the only record.
func (n *Notifier) Send(ctx context.Context, users []uuid.UUID, m Message) {
	seen := map[uuid.UUID]bool{}
	for _, u := range users {
		if u == uuid.Nil || seen[u] {
			continue
		}
		seen[u] = true
		msg := m
		msg.ID = uuid.New()
		msg.CreatedAt = time.Now().UTC()
		if _, err := n.Pool.Exec(ctx, `
			INSERT INTO inbox_messages (id, user_id, kind, title, body, alert_id, mission_id, status, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), $9)`,
			msg.ID, u, msg.Kind, msg.Title, msg.Body, msg.AlertID, msg.MissionID, msg.Status, msg.CreatedAt); err != nil {
			log.Printf("⚠️ Inbox message for %s not stored: %v", u, err)
			continue
		}
		if n.Publish != nil {
			b, _ := json.Marshal(msg)
			if err := n.Publish(Subject(n.Tenant, u), b); err != nil {
				log.Printf("⚠️ Inbox push to %s failed (stored; the app will catch up): %v", u, err)
			}
		}
	}
}

// List returns a user's messages, newest first.
func (n *Notifier) List(ctx context.Context, userID uuid.UUID, limit int, unreadOnly bool) ([]Message, error) {
	rows, err := n.Pool.Query(ctx, `
		SELECT id, kind, title, body, alert_id, mission_id, COALESCE(status, ''), created_at, read_at
		FROM inbox_messages
		WHERE user_id = $1 AND (NOT $2 OR read_at IS NULL)
		ORDER BY created_at DESC LIMIT $3`, userID, unreadOnly, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Kind, &m.Title, &m.Body, &m.AlertID, &m.MissionID, &m.Status, &m.CreatedAt, &m.ReadAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkRead marks one of the user's messages read.
func (n *Notifier) MarkRead(ctx context.Context, userID, id uuid.UUID) error {
	tag, err := n.Pool.Exec(ctx, `UPDATE inbox_messages SET read_at = COALESCE(read_at, now()) WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// agencyMembers are the active personnel of an agency.
func (n *Notifier) agencyMembers(ctx context.Context, agencyID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := n.Pool.Query(ctx, `
		SELECT user_id FROM agency_personnel WHERE agency_id = $1 AND is_active = TRUE
		UNION
		SELECT user_id FROM user_agency_assignments WHERE agency_id = $1`, agencyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

type missionFacts struct {
	alertID   uuid.UUID
	alertType string
	reporter  *uuid.UUID
	agencyID  *uuid.UUID
	eta       *int
}

func (n *Notifier) mission(ctx context.Context, missionID uuid.UUID) (*missionFacts, error) {
	f := &missionFacts{}
	err := n.Pool.QueryRow(ctx, `
		SELECT m.alert_id, al.alert_type, al.user_id, a.agency_id, m.eta_minutes
		FROM missions m
		JOIN alerts al ON al.id = m.alert_id
		LEFT JOIN assets a ON a.id = m.asset_id
		WHERE m.id = $1`, missionID).Scan(&f.alertID, &f.alertType, &f.reporter, &f.agencyID, &f.eta)
	return f, err
}

func ref(id uuid.UUID) string { return id.String()[:8] }

// reporterStatus is what a reporter is told at each mission step.
var reporterStatus = map[string][2]string{
	"ASSIGNED":  {"HELP_DISPATCHED", "Help has been dispatched to your report."},
	"ON_SITE":   {"RESPONDERS_ON_SITE", "Responders have reached the location of your report."},
	"COMPLETED": {"RESOLVED", "Responders have closed the incident you reported."},
}

// MissionCreated tells the asset's agency and the reporter.
func (n *Notifier) MissionCreated(ctx context.Context, missionID, actor uuid.UUID) {
	f, err := n.mission(ctx, missionID)
	if err != nil {
		log.Printf("⚠️ Inbox: mission %s: %v", missionID, err)
		return
	}
	if f.agencyID != nil {
		members, err := n.agencyMembers(ctx, *f.agencyID)
		if err != nil {
			log.Printf("⚠️ Inbox: agency members: %v", err)
		}
		body := fmt.Sprintf("Mission %s to incident %s (%s).", ref(missionID), ref(f.alertID), service.NormalizeAlertType(f.alertType))
		if f.eta != nil {
			body += fmt.Sprintf(" Estimated %d min.", *f.eta)
		}
		n.Send(ctx, without(members, actor), Message{Kind: KindAssignment, Title: "New assignment", Body: body,
			AlertID: &f.alertID, MissionID: &missionID, Status: "ASSIGNED"})
	}
	n.tellReporter(ctx, f, "ASSIGNED")
}

// MissionStatus tells the agency about a state change, and the reporter
// when help arrives or the incident closes.
func (n *Notifier) MissionStatus(ctx context.Context, missionID, actor uuid.UUID, status string) {
	f, err := n.mission(ctx, missionID)
	if err != nil {
		log.Printf("⚠️ Inbox: mission %s: %v", missionID, err)
		return
	}
	if f.agencyID != nil {
		members, _ := n.agencyMembers(ctx, *f.agencyID)
		n.Send(ctx, without(members, actor), Message{Kind: KindAssignmentUpdate, Title: "Mission " + ref(missionID) + ": " + status,
			Body:    fmt.Sprintf("Mission %s to incident %s is now %s.", ref(missionID), ref(f.alertID), status),
			AlertID: &f.alertID, MissionID: &missionID, Status: status})
	}
	n.tellReporter(ctx, f, status)
}

func (n *Notifier) tellReporter(ctx context.Context, f *missionFacts, missionStatus string) {
	s, ok := reporterStatus[missionStatus]
	if !ok || f.reporter == nil || distress(f.alertType) {
		return
	}
	n.Send(ctx, []uuid.UUID{*f.reporter}, Message{Kind: KindReportStatus, Title: "Update on your report " + ref(f.alertID),
		Body: s[1], AlertID: &f.alertID, Status: s[0]})
}

// AlertVerified tells the reporter their report was confirmed.
func (n *Notifier) AlertVerified(ctx context.Context, alertID uuid.UUID) {
	var reporter *uuid.UUID
	var alertType string
	err := n.Pool.QueryRow(ctx, `SELECT user_id, alert_type FROM alerts WHERE id = $1`, alertID).Scan(&reporter, &alertType)
	if errors.Is(err, pgx.ErrNoRows) || reporter == nil || distress(alertType) {
		return
	}
	if err != nil {
		log.Printf("⚠️ Inbox: alert %s: %v", alertID, err)
		return
	}
	n.Send(ctx, []uuid.UUID{*reporter}, Message{Kind: KindReportStatus, Title: "Update on your report " + ref(alertID),
		Body: "Your report has been confirmed by an officer.", AlertID: &alertID, Status: "VERIFIED"})
}

func without(ids []uuid.UUID, drop uuid.UUID) []uuid.UUID {
	out := ids[:0:0]
	for _, id := range ids {
		if id != drop {
			out = append(out, id)
		}
	}
	return out
}
