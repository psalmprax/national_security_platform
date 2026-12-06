package warnings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"national_security_platform/backend/core-api/internal/db"
)

// Warning is a public warning for an area: the platform's own, or one
// received in CAP from another agency.
type Warning struct {
	ID           uuid.UUID       `json:"id"`
	Identifier   string          `json:"identifier"`
	Sender       string          `json:"sender"`
	Sent         time.Time       `json:"sent"`
	Status       string          `json:"status"`
	MsgType      string          `json:"msg_type"`
	References   string          `json:"references,omitempty"`
	Category     []string        `json:"category"`
	Event        string          `json:"event"`
	ResponseType []string        `json:"response_type,omitempty"`
	Urgency      string          `json:"urgency"`
	Severity     string          `json:"severity"`
	Certainty    string          `json:"certainty"`
	SenderName   string          `json:"sender_name,omitempty"`
	Headline     string          `json:"headline,omitempty"`
	Description  string          `json:"description,omitempty"`
	Instruction  string          `json:"instruction,omitempty"`
	Language     string          `json:"language,omitempty"`
	Web          string          `json:"web,omitempty"`
	Contact      string          `json:"contact,omitempty"`
	Onset        *time.Time      `json:"onset,omitempty"`
	Expires      time.Time       `json:"expires"`
	AreaDesc     string          `json:"area_desc"`
	Area         json.RawMessage `json:"area,omitempty"` // GeoJSON, simplified
	AreaIDs      []string        `json:"area_ids,omitempty"`
	Source       string          `json:"source"` // LOCAL or CAP
	SourceURL    string          `json:"source_url,omitempty"`
	CancelledAt  *time.Time      `json:"cancelled_at,omitempty"`
	Delivered    int             `json:"delivered_count"`
	DeliveredAt  *time.Time      `json:"delivered_at,omitempty"`
	RelatedAlert *uuid.UUID      `json:"related_alert_id,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	// Here is set when asked for a position: the position is in the area.
	Here *bool `json:"here,omitempty"`
}

// Active says the warning is in force: not cancelled and not expired.
func (w *Warning) Active(now time.Time) bool {
	return w.CancelledAt == nil && w.Expires.After(now)
}

// Input is a warning an operator writes in the dashboard. The area is any
// mix of the country's own areas, a circle and a GeoJSON polygon, or the
// whole country.
type Input struct {
	Event          string          `json:"event"`
	Category       string          `json:"category"`
	Severity       string          `json:"severity"`
	Urgency        string          `json:"urgency"`
	Certainty      string          `json:"certainty"`
	ResponseType   string          `json:"response_type"`
	Headline       string          `json:"headline"`
	Description    string          `json:"description"`
	Instruction    string          `json:"instruction"`
	ExpiresInHours int             `json:"expires_in_hours"`
	Areas          []string        `json:"areas"`
	WholeCountry   bool            `json:"whole_country"`
	Circle         *CircleInput    `json:"circle,omitempty"`
	Polygon        json.RawMessage `json:"polygon,omitempty"`
	AreaDesc       string          `json:"area_desc"`
	Status         string          `json:"status"` // Actual (default), Exercise or Test
	RelatedAlertID string          `json:"related_alert_id"`
}

// CircleInput is a round area in the dashboard form.
type CircleInput struct {
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	RadiusKM float64 `json:"radius_km"`
}

// InvalidError is a problem with what the operator wrote.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

func invalid(format string, a ...any) error { return &InvalidError{fmt.Sprintf(format, a...)} }

// ErrNotFound is returned for an unknown warning.
var ErrNotFound = errors.New("warning not found")

// Validate checks an operator's warning and fills defaults.
func (in *Input) Validate() error {
	in.Event, in.Headline = strings.TrimSpace(in.Event), strings.TrimSpace(in.Headline)
	in.Description, in.Instruction = strings.TrimSpace(in.Description), strings.TrimSpace(in.Instruction)
	if in.Category == "" {
		in.Category = "Safety"
	}
	if in.Urgency == "" {
		in.Urgency = "Immediate"
	}
	if in.Certainty == "" {
		in.Certainty = "Observed"
	}
	if in.Status == "" {
		in.Status = "Actual"
	}
	if in.ExpiresInHours == 0 {
		in.ExpiresInHours = 24
	}
	switch {
	case in.Event == "" || len(in.Event) > 100:
		return invalid("say what the warning is about (event), up to 100 characters")
	case in.Headline == "" || len(in.Headline) > 160:
		return invalid("a headline is required, up to 160 characters (it is what phones show first)")
	case len(in.Description) > 4000 || len(in.Instruction) > 2000:
		return invalid("description or instruction too long")
	case !Categories[in.Category]:
		return invalid("category %q is not a CAP category", in.Category)
	case !Severities[in.Severity] || in.Severity == "Unknown":
		return invalid("severity must be Extreme, Severe, Moderate or Minor")
	case !Urgencies[in.Urgency]:
		return invalid("urgency %q is not a CAP urgency", in.Urgency)
	case !Certainties[in.Certainty]:
		return invalid("certainty %q is not a CAP certainty", in.Certainty)
	case in.ResponseType != "" && !ResponseTypes[in.ResponseType]:
		return invalid("response %q is not a CAP response type", in.ResponseType)
	case in.Status != "Actual" && in.Status != "Exercise" && in.Status != "Test":
		return invalid("status must be Actual, Exercise or Test")
	case in.ExpiresInHours < 1 || in.ExpiresInHours > 168:
		return invalid("a warning lasts between 1 hour and 7 days")
	case !in.WholeCountry && len(in.Areas) == 0 && in.Circle == nil && len(in.Polygon) == 0:
		return invalid("choose where the warning applies: areas, a circle, a polygon or the whole country")
	}
	for _, a := range in.Areas {
		if _, err := uuid.Parse(a); err != nil {
			return invalid("unknown area %q", a)
		}
	}
	if c := in.Circle; c != nil && (c.Lat < -90 || c.Lat > 90 || c.Lon < -180 || c.Lon > 180 || c.RadiusKM <= 0 || c.RadiusKM > 1000) {
		return invalid("circle out of range (radius up to 1000 km)")
	}
	if len(in.Polygon) > 0 {
		var g struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(in.Polygon, &g) != nil || (g.Type != "Polygon" && g.Type != "MultiPolygon") {
			return invalid("polygon must be a GeoJSON Polygon or MultiPolygon")
		}
	}
	return nil
}

// Store keeps warnings in CockroachDB.
type Store struct {
	Pool    *pgxpool.Pool
	Tenant  string
	Country string // ISO 3166-1 alpha-2, for the country's own areas
	// Outline is the country's outline (GeoJSON), used for whole-country
	// warnings and to keep only CAP warnings that concern the country.
	Outline func(ctx context.Context) json.RawMessage
	Sender  string // CAP sender of this deployment's warnings
}

const columns = `id, identifier, sender, sent, status, msg_type, COALESCE(refs, ''), category, event, response_type,
	urgency, severity, certainty, COALESCE(sender_name, ''), COALESCE(headline, ''), COALESCE(description, ''),
	COALESCE(instruction, ''), COALESCE(language, ''), COALESCE(web, ''), COALESCE(contact, ''), onset, expires,
	area_desc, CASE WHEN area IS NULL THEN NULL ELSE ST_AsGeoJSON(ST_SimplifyPreserveTopology(area, 0.005), 4) END,
	area_ids, source, COALESCE(source_url, ''), cancelled_at, delivered_count, delivered_at, related_alert_id, created_at`

type scanner interface{ Scan(dest ...any) error }

func scan(row scanner, extra ...any) (*Warning, error) {
	w := &Warning{}
	var area *string
	dest := []any{&w.ID, &w.Identifier, &w.Sender, &w.Sent, &w.Status, &w.MsgType, &w.References, &w.Category, &w.Event,
		&w.ResponseType, &w.Urgency, &w.Severity, &w.Certainty, &w.SenderName, &w.Headline, &w.Description,
		&w.Instruction, &w.Language, &w.Web, &w.Contact, &w.Onset, &w.Expires, &w.AreaDesc, &area, &w.AreaIDs,
		&w.Source, &w.SourceURL, &w.CancelledAt, &w.Delivered, &w.DeliveredAt, &w.RelatedAlert, &w.CreatedAt}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	if area != nil {
		w.Area = json.RawMessage(*area)
	}
	return w, nil
}

// areaBuilder collects the parts of a warning's area (areas, circles,
// polygons, the country) as SQL with numbered placeholders after base, and
// merges them into one multipolygon.
type areaBuilder struct {
	base  int
	frags []string
	args  []any
}

func (b *areaBuilder) arg(v any) string {
	b.args = append(b.args, v)
	return fmt.Sprintf("$%d", b.base+len(b.args))
}

func (b *areaBuilder) geojson(g string) {
	b.frags = append(b.frags, `SELECT CASE WHEN ST_IsValid(x) THEN x ELSE ST_CollectionExtract(ST_MakeValid(x), 3) END
		FROM (SELECT ST_SetSRID(ST_GeomFromGeoJSON(`+b.arg(g)+`::STRING), 4326) AS x)`)
}

func (b *areaBuilder) sql() string {
	return "(SELECT ST_CollectionExtract(ST_Collect(g), 3) FROM (" + strings.Join(b.frags, " UNION ALL ") + ") AS parts (g))"
}

// Create stores an operator's warning and returns it.
func (st *Store) Create(ctx context.Context, in Input, actor uuid.UUID) (*Warning, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	var names []string
	if len(in.Areas) > 0 {
		rows, err := st.Pool.Query(ctx, `
			SELECT name FROM states WHERE id = ANY($1::STRING[]::UUID[]) AND country = $2
			UNION ALL SELECT name FROM lgas WHERE id = ANY($1::STRING[]::UUID[]) AND country = $2`, in.Areas, st.Country)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil {
				names = append(names, n)
			}
		}
		rows.Close()
		if len(names) != len(in.Areas) {
			return nil, invalid("choose areas from this country's list")
		}
	}
	desc := strings.TrimSpace(in.AreaDesc)
	switch {
	case desc != "":
	case in.WholeCountry:
		desc = "Whole country"
	case len(names) > 0:
		desc = strings.Join(names, ", ")
	case in.Circle != nil:
		desc = fmt.Sprintf("Within %g km of %.4f, %.4f", in.Circle.RadiusKM, in.Circle.Lat, in.Circle.Lon)
	default:
		desc = "Area drawn on the map"
	}
	if len(desc) > 500 {
		desc = desc[:497] + "…"
	}
	var related *uuid.UUID
	if id, err := uuid.Parse(in.RelatedAlertID); err == nil {
		related = &id
	}
	id := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)
	var rt []string
	if in.ResponseType != "" {
		rt = []string{in.ResponseType}
	}
	args := []any{id, st.Tenant, st.identifier(id), st.sender(), now, in.Status, []string{in.Category}, in.Event, rt,
		in.Urgency, in.Severity, in.Certainty, in.Headline, in.Description, in.Instruction,
		now.Add(time.Duration(in.ExpiresInHours) * time.Hour), desc, in.Areas, nullUUID(actor), related}
	area := &areaBuilder{base: len(args)}
	if in.WholeCountry {
		outline := st.outline(ctx)
		if len(outline) == 0 {
			return nil, invalid("the country's outline is not available")
		}
		area.geojson(string(outline))
	}
	if len(in.Areas) > 0 {
		ids, country := area.arg(in.Areas), area.arg(st.Country)
		area.frags = append(area.frags, `SELECT area_geom FROM states WHERE id = ANY(`+ids+`::STRING[]::UUID[]) AND country = `+country+` AND area_geom IS NOT NULL
			UNION ALL SELECT area_geom FROM lgas WHERE id = ANY(`+ids+`::STRING[]::UUID[]) AND country = `+country+` AND area_geom IS NOT NULL`)
	}
	if c := in.Circle; c != nil {
		area.frags = append(area.frags, `SELECT ST_Buffer(ST_SetSRID(ST_MakePoint(`+area.arg(c.Lon)+`::FLOAT8, `+area.arg(c.Lat)+
			`::FLOAT8), 4326)::GEOGRAPHY, `+area.arg(c.RadiusKM*1000)+`::FLOAT8)::GEOMETRY`)
	}
	if len(in.Polygon) > 0 {
		area.geojson(string(in.Polygon))
	}
	q := `INSERT INTO warnings (id, tenant, identifier, sender, sent, status, msg_type, scope, category, event, response_type,
			urgency, severity, certainty, headline, description, instruction, expires, area_desc, area, area_ids,
			created_by, related_alert_id, source)
		VALUES ($1, $2, $3, $4, $5, $6, 'Alert', 'Public', $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, ` +
		area.sql() + `, $18, $19, $20, 'LOCAL')
		RETURNING ` + columns
	var w *Warning
	err := db.Audited(ctx, db.AuditRecord{
		ActorID: actor, EntityID: id, Action: "ISSUE_WARNING",
		Changes:        map[string]any{"event": in.Event, "severity": in.Severity, "area": desc, "status": in.Status},
		Classification: "UNCLASSIFIED",
	}, func(tx pgx.Tx) error {
		var err error
		w, err = scan(tx.QueryRow(ctx, q, append(args, area.args...)...))
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(w.Area) == 0 || string(w.Area) == "null" {
		return nil, invalid("the chosen area has no shape")
	}
	return w, nil
}

func nullUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

func (st *Store) sender() string {
	if st.Sender != "" {
		return st.Sender
	}
	return "nsp-" + st.Tenant
}

func (st *Store) identifier(id uuid.UUID) string {
	return strings.ToUpper("NSP-" + st.Tenant + "-" + id.String())
}

func (st *Store) outline(ctx context.Context) json.RawMessage {
	if st.Outline == nil {
		return nil
	}
	return st.Outline(ctx)
}

// Get returns one warning.
func (st *Store) Get(ctx context.Context, id uuid.UUID) (*Warning, error) {
	w, err := scan(st.Pool.QueryRow(ctx, `SELECT `+columns+` FROM warnings WHERE id = $1 AND tenant = $2`, id, st.Tenant))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return w, err
}

// List returns recent warnings, newest first; activeOnly keeps those in
// force. With a position, each says whether the position is in its area,
// and publicOnly keeps real (Actual, Public) warnings.
func (st *Store) List(ctx context.Context, activeOnly, publicOnly bool, lat, lon *float64, limit int) ([]Warning, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	here := "NULL::BOOL"
	args := []any{st.Tenant, activeOnly, publicOnly, limit}
	if lat != nil && lon != nil {
		here = "CASE WHEN area IS NULL THEN NULL ELSE ST_Intersects(area, ST_SetSRID(ST_MakePoint($5::FLOAT8, $6::FLOAT8), 4326)) END"
		args = append(args, *lon, *lat)
	}
	rows, err := st.Pool.Query(ctx, `SELECT `+columns+`, `+here+` FROM warnings
		WHERE tenant = $1 AND msg_type <> 'Cancel'
		  AND (NOT $2 OR (cancelled_at IS NULL AND expires > now()))
		  AND (NOT $3 OR (status = 'Actual' AND scope = 'Public'))
		ORDER BY sent DESC LIMIT $4`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Warning{}
	for rows.Next() {
		var h *bool
		w, err := scan(rows, &h)
		if err != nil {
			return nil, err
		}
		w.Here = h
		out = append(out, *w)
	}
	return out, rows.Err()
}

// Cancel withdraws a warning; phones remove it.
func (st *Store) Cancel(ctx context.Context, id uuid.UUID, actor uuid.UUID) (*Warning, error) {
	var w *Warning
	err := db.Audited(ctx, db.AuditRecord{ActorID: actor, EntityID: id, Action: "CANCEL_WARNING", Classification: "UNCLASSIFIED"},
		func(tx pgx.Tx) error {
			var err error
			w, err = scan(tx.QueryRow(ctx, `UPDATE warnings SET cancelled_at = now()
				WHERE id = $1 AND tenant = $2 AND cancelled_at IS NULL AND source = 'LOCAL' RETURNING `+columns, id, st.Tenant))
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		})
	return w, err
}

// MarkDelivered records how many phones were told.
func (st *Store) MarkDelivered(ctx context.Context, id uuid.UUID, count int) error {
	_, err := st.Pool.Exec(ctx, `UPDATE warnings SET delivered_count = delivered_count + $2, delivered_at = now() WHERE id = $1`, id, count)
	return err
}
