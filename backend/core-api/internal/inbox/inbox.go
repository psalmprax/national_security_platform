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
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"national_security_platform/backend/core-api/internal/service"
)

// Message kinds.
const (
	KindAssignment       = "assignment"        // your agency has a new mission
	KindAssignmentUpdate = "assignment_update" // a mission of your agency changed state
	KindReportStatus     = "report_status"     // what is happening with your report
	KindIncident         = "incident"          // a new serious incident for your agency
	KindSensor           = "sensor"            // a sensor needs attention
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

var messagesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "nsp_inbox_messages_total",
	Help: "Inbox messages sent to app users, by kind.",
}, []string{"kind"})

// ErrNotFound is returned when a message is not the caller's.
var ErrNotFound = errors.New("message not found")

// Notifier stores and pushes messages.
type Notifier struct {
	Pool    *pgxpool.Pool
	Tenant  string
	Publish func(subject string, data []byte) error // live link (MQTT); nil = store only
	// Push wakes the user's phones when the app is closed; nil = no push.
	Push func(ctx context.Context, user uuid.UUID, title, body string)
}

// Draft is a message before it is put into each recipient's language.
type Draft struct {
	Kind      string
	TitleKey  string
	TitleArgs []any
	BodyKey   string
	BodyArgs  []any
	BodyExtra string // a further catalogue key appended to the body
	ExtraArgs []any
	AlertID   *uuid.UUID
	MissionID *uuid.UUID
	Status    string
}

func (d Draft) render(lang string) Message {
	body := T(lang, d.BodyKey, d.BodyArgs...)
	if d.BodyExtra != "" {
		body += T(lang, d.BodyExtra, d.ExtraArgs...)
	}
	return Message{Kind: d.Kind, Title: T(lang, d.TitleKey, d.TitleArgs...), Body: body,
		AlertID: d.AlertID, MissionID: d.MissionID, Status: d.Status}
}

// languages returns each user's chosen language.
func (n *Notifier) languages(ctx context.Context, users []uuid.UUID) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	rows, err := n.Pool.Query(ctx, `SELECT id, COALESCE(preferred_language, '') FROM users WHERE id = ANY($1)`, users)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var lang string
		if rows.Scan(&id, &lang) == nil && SupportedLanguage(lang) {
			out[id] = normalizeLang(lang)
		}
	}
	return out
}

// Send stores the message for each user, in their language, and pushes it
// live and to their phones. Failures are logged: a message is a convenience
// on top of the dashboard, never the only record.
func (n *Notifier) Send(ctx context.Context, users []uuid.UUID, d Draft) {
	var unique []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, u := range users {
		if u != uuid.Nil && !seen[u] {
			seen[u] = true
			unique = append(unique, u)
		}
	}
	if len(unique) == 0 {
		return
	}
	langs := n.languages(ctx, unique)
	for _, u := range unique {
		lang := langs[u]
		if lang == "" {
			lang = defaultLanguage()
		}
		msg := d.render(lang)
		msg.ID = uuid.New()
		msg.CreatedAt = time.Now().UTC()
		if _, err := n.Pool.Exec(ctx, `
			INSERT INTO inbox_messages (id, user_id, kind, title, body, alert_id, mission_id, status, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), $9)`,
			msg.ID, u, msg.Kind, msg.Title, msg.Body, msg.AlertID, msg.MissionID, msg.Status, msg.CreatedAt); err != nil {
			log.Printf("⚠️ Inbox message for %s not stored: %v", u, err)
			continue
		}
		messagesTotal.WithLabelValues(msg.Kind).Inc()
		if n.Publish != nil {
			b, _ := json.Marshal(msg)
			if err := n.Publish(Subject(n.Tenant, u), b); err != nil {
				log.Printf("⚠️ Inbox push to %s failed (stored; the app will catch up): %v", u, err)
			}
		}
		if n.Push != nil {
			n.Push(ctx, u, T(lang, "push.title"), T(lang, "push.body"))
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
var reporterStatus = map[string]string{
	"ASSIGNED":  "HELP_DISPATCHED",
	"ON_SITE":   "RESPONDERS_ON_SITE",
	"COMPLETED": "RESOLVED",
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
		d := Draft{Kind: KindAssignment, TitleKey: "assignment.title",
			BodyKey: "assignment.body", BodyArgs: []any{ref(missionID), ref(f.alertID), service.NormalizeAlertType(f.alertType)},
			AlertID: &f.alertID, MissionID: &missionID, Status: "ASSIGNED"}
		if f.eta != nil {
			d.BodyExtra, d.ExtraArgs = "assignment.eta", []any{*f.eta}
		}
		n.Send(ctx, without(members, actor), d)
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
		n.Send(ctx, without(members, actor), Draft{Kind: KindAssignmentUpdate,
			TitleKey: "assignment_update.title", TitleArgs: []any{ref(missionID), status},
			BodyKey: "assignment_update.body", BodyArgs: []any{ref(missionID), ref(f.alertID), status},
			AlertID: &f.alertID, MissionID: &missionID, Status: status})
	}
	n.tellReporter(ctx, f, status)
}

func (n *Notifier) tellReporter(ctx context.Context, f *missionFacts, missionStatus string) {
	st, ok := reporterStatus[missionStatus]
	if !ok || f.reporter == nil || distress(f.alertType) {
		return
	}
	n.Send(ctx, []uuid.UUID{*f.reporter}, Draft{Kind: KindReportStatus, TitleKey: "report.title", TitleArgs: []any{ref(f.alertID)},
		BodyKey: "report." + st, AlertID: &f.alertID, Status: st})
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
	n.Send(ctx, []uuid.UUID{*reporter}, Draft{Kind: KindReportStatus, TitleKey: "report.title", TitleArgs: []any{ref(alertID)},
		BodyKey: "report.VERIFIED", AlertID: &alertID, Status: "VERIFIED"})
}

// NewIncident tells the members of every agency that responds to this type
// of incident, for CRITICAL and URGENT incidents. They get the type, the
// priority and a reference, which the dashboard releases at any clearance.
func (n *Notifier) NewIncident(ctx context.Context, alertID uuid.UUID) {
	var alertType, priority string
	var reporter *uuid.UUID
	err := n.Pool.QueryRow(ctx, `SELECT alert_type, COALESCE(priority_class, ''), user_id FROM alerts WHERE id = $1`, alertID).Scan(&alertType, &priority, &reporter)
	if err != nil {
		log.Printf("⚠️ Inbox: alert %s: %v", alertID, err)
		return
	}
	if priority != "CRITICAL" && priority != "URGENT" {
		return
	}
	t := service.NormalizeAlertType(alertType)
	rows, err := n.Pool.Query(ctx, `
		SELECT p.user_id FROM agency_alert_types a
		JOIN agency_personnel p ON p.agency_id = a.agency_id AND p.is_active = TRUE
		WHERE upper(a.alert_type) = $1
		UNION
		SELECT u.user_id FROM agency_alert_types a
		JOIN user_agency_assignments u ON u.agency_id = a.agency_id
		WHERE upper(a.alert_type) = $1`, t)
	if err != nil {
		log.Printf("⚠️ Inbox: agencies for %s: %v", t, err)
		return
	}
	var users []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil && (reporter == nil || id != *reporter) {
			users = append(users, id)
		}
	}
	rows.Close()
	n.Send(ctx, users, Draft{Kind: KindIncident, TitleKey: "incident.title", TitleArgs: []any{t},
		BodyKey: "incident.body", BodyArgs: []any{ref(alertID), t, priority}, AlertID: &alertID, Status: priority})
}

// SensorProblem is a sensor that needs looking at.
type SensorProblem struct {
	SensorID string
	Name     string
	Reason   string // offline, silent, battery
	Battery  int
}

// SensorProblems tells everyone who manages sensors.
func (n *Notifier) SensorProblems(ctx context.Context, problems []SensorProblem) {
	if len(problems) == 0 {
		return
	}
	rows, err := n.Pool.Query(ctx, `
		SELECT DISTINCT u.id FROM users u
		LEFT JOIN rbac_role_permissions rp ON rp.role_name = u.role AND rp.permission = 'sensors.manage'
		WHERE u.status = 'ACTIVE' AND (rp.role_name IS NOT NULL OR u.role = 'ADMIN')`)
	if err != nil {
		log.Printf("⚠️ Inbox: sensor managers: %v", err)
		return
	}
	var users []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			users = append(users, id)
		}
	}
	rows.Close()
	for _, p := range problems {
		label := fmt.Sprintf("%s (%s)", p.Name, p.SensorID)
		d := Draft{Kind: KindSensor, TitleKey: "sensor." + p.Reason + ".title", TitleArgs: []any{p.Name},
			BodyKey: "sensor." + p.Reason + ".body", BodyArgs: []any{label}, Status: strings.ToUpper(p.Reason)}
		if p.Reason == "battery" {
			d.BodyArgs = append(d.BodyArgs, p.Battery)
		}
		n.Send(ctx, users, d)
	}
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
