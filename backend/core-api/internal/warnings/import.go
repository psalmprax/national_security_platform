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

	"national_security_platform/backend/core-api/internal/db"
)

// ErrNotForUs means a CAP message is for somewhere outside the country, or
// is not meant for the public, so it is not kept.
var ErrNotForUs = errors.New("not a public warning for this country")

// ImportResult says what happened to a received CAP message.
type ImportResult struct {
	Warning *Warning
	// New is false when the message was already received.
	New bool
	// Cancelled lists warnings this message withdrew or replaced.
	Cancelled []*Warning
}

// pickInfo chooses the info block in the deployment's language, else the
// first.
func pickInfo(a *CAPAlert, lang string) *CAPInfo {
	for i := range a.Info {
		if strings.HasPrefix(strings.ToLower(a.Info[i].Language), lang) {
			return &a.Info[i]
		}
	}
	if len(a.Info) > 0 {
		return &a.Info[0]
	}
	return nil
}

// Import stores a CAP message received from another agency. Updates and
// cancellations withdraw the messages they refer to. Messages that are not
// public (scope other than Public) or whose area lies outside the country
// are refused with ErrNotForUs. lang picks among translations.
func (st *Store) Import(ctx context.Context, a *CAPAlert, raw []byte, sourceURL, lang string) (*ImportResult, error) {
	if err := a.Validate(); err != nil {
		return nil, err
	}
	if a.Scope != "Public" || a.MsgType == "Ack" || a.MsgType == "Error" {
		return nil, ErrNotForUs
	}
	sent, _ := ParseCAPTime(a.Sent)
	res := &ImportResult{}

	err := db.Audited(ctx, db.AuditRecord{
		EntityID: deterministicID(a.Sender, a.Identifier), Action: "RECEIVE_CAP",
		Changes:        map[string]any{"sender": a.Sender, "identifier": a.Identifier, "msg_type": a.MsgType, "source": sourceURL},
		Classification: "UNCLASSIFIED",
	}, func(tx pgx.Tx) error {
		// Updates and cancellations withdraw what they refer to.
		if a.MsgType == "Update" || a.MsgType == "Cancel" {
			for _, ref := range ParseReferences(a.References) {
				w, err := scan(tx.QueryRow(ctx, `UPDATE warnings SET cancelled_at = $4
					WHERE tenant = $1 AND sender = $2 AND identifier = $3 AND cancelled_at IS NULL RETURNING `+columns,
					st.Tenant, ref.Sender, ref.Identifier, sent))
				if errors.Is(err, pgx.ErrNoRows) {
					continue
				}
				if err != nil {
					return err
				}
				res.Cancelled = append(res.Cancelled, w)
			}
		}
		info := pickInfo(a, lang)
		if info == nil {
			if a.MsgType == "Cancel" && len(res.Cancelled) > 0 {
				return nil // a bare cancellation: done
			}
			return ErrNotForUs
		}
		expires := sent.Add(24 * time.Hour)
		if t, err := ParseCAPTime(info.Expires); err == nil {
			expires = t
		}
		var onset *time.Time
		if t, err := ParseCAPTime(info.Onset); err == nil {
			onset = &t
		}

		// The area: polygons, circles and geocodes naming the country's own
		// areas by their codes.
		area := &areaBuilder{base: 25}
		var descs []string
		for _, ar := range info.Area {
			descs = append(descs, ar.AreaDesc)
			for _, p := range ar.Polygon {
				ring, _ := ParseCAPPolygon(p)
				g, _ := json.Marshal(map[string]any{"type": "Polygon", "coordinates": [][][2]float64{ring}})
				area.geojson(string(g))
			}
			for _, c := range ar.Circle {
				ci, _ := ParseCAPCircle(c)
				area.frags = append(area.frags, `SELECT ST_Buffer(ST_SetSRID(ST_MakePoint(`+area.arg(ci.Lon)+`::FLOAT8, `+
					area.arg(ci.Lat)+`::FLOAT8), 4326)::GEOGRAPHY, `+area.arg(ci.RadiusKM*1000)+`::FLOAT8)::GEOMETRY`)
			}
			var codes []string
			for _, g := range ar.Geocode {
				if v := strings.TrimSpace(g.Value); v != "" {
					codes = append(codes, v)
				}
			}
			if len(codes) > 0 {
				c, country := area.arg(codes), area.arg(st.Country)
				area.frags = append(area.frags, `SELECT area_geom FROM states WHERE code = ANY(`+c+`::STRING[]) AND country = `+country+` AND area_geom IS NOT NULL
					UNION ALL SELECT area_geom FROM lgas WHERE code = ANY(`+c+`::STRING[]) AND country = `+country+` AND area_geom IS NOT NULL`)
			}
		}
		if len(area.frags) == 0 {
			return ErrNotForUs // no area: cannot tell whom it concerns
		}
		outline := st.outline(ctx)
		if len(outline) == 0 {
			return fmt.Errorf("the country's outline is not available")
		}
		outlineArg := area.arg(string(outline))
		desc := strings.Join(descs, "; ")
		if len(desc) > 500 {
			desc = desc[:497] + "…"
		}
		args := []any{st.Tenant, a.Identifier, a.Sender, sent, a.Status, a.MsgType, a.References, info.Category, info.Event,
			info.ResponseType, info.Urgency, info.Severity, info.Certainty, info.SenderName, info.Headline, info.Description,
			info.Instruction, info.Language, info.Web, info.Contact, onset, expires, desc, sourceURL, string(raw)}
		q := `WITH a AS (SELECT ` + area.sql() + ` AS g)
			INSERT INTO warnings (tenant, identifier, sender, sent, status, msg_type, refs, category, event, response_type,
				urgency, severity, certainty, sender_name, headline, description, instruction, language, web, contact,
				onset, expires, area_desc, area, source, source_url, cap_xml)
			SELECT $1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9, $10, $11, $12, $13, NULLIF($14, ''), NULLIF($15, ''),
				NULLIF($16, ''), NULLIF($17, ''), NULLIF($18, ''), NULLIF($19, ''), NULLIF($20, ''), $21, $22, $23, a.g,
				'CAP', NULLIF($24, ''), $25
			FROM a
			WHERE a.g IS NOT NULL AND ST_Intersects(a.g, ST_SetSRID(ST_GeomFromGeoJSON(` + outlineArg + `::STRING), 4326))
			ON CONFLICT (sender, identifier) DO NOTHING
			RETURNING ` + columns
		w, err := scan(tx.QueryRow(ctx, q, append(args, area.args...)...))
		if errors.Is(err, pgx.ErrNoRows) {
			// Already received, or outside the country.
			old, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM warnings WHERE sender = $1 AND identifier = $2`, a.Sender, a.Identifier))
			if errors.Is(err, pgx.ErrNoRows) {
				if len(res.Cancelled) > 0 {
					return nil
				}
				return ErrNotForUs
			}
			if err != nil {
				return err
			}
			res.Warning = old
			return nil
		}
		if err != nil {
			return err
		}
		res.Warning, res.New = w, true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

var capNamespace = uuid.MustParse("6f1c1b7e-0d2c-4f55-9a3b-3c7c1e0b2a10")

// deterministicID names a received CAP message in the audit log.
func deterministicID(sender, identifier string) uuid.UUID {
	return uuid.NewSHA1(capNamespace, []byte(sender+"\x00"+identifier))
}
