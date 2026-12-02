package exchange

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"national_security_platform/backend/core-api/internal/db"
)

// Paths partners call.
const (
	IncidentsPath = "/api/v1/exchange/incidents"
	AcksPath      = "/api/v1/exchange/acks"
)

// Classification ranks, as in the rest of the platform.
var rank = map[string]int{"UNCLASSIFIED": 1, "RESTRICTED": 2, "CONFIDENTIAL": 3, "SECRET": 4, "TOP_SECRET": 5}

// Peer is a partner deployment.
type Peer struct {
	ID                uuid.UUID `json:"id"`
	Code              string    `json:"code"`
	Country           string    `json:"country"`
	Name              string    `json:"name"`
	URL               string    `json:"url"`
	PublicKey         string    `json:"public_key"`
	MaxClassification string    `json:"max_classification"`
	Active            bool      `json:"active"`
	CreatedAt         time.Time `json:"created_at"`
}

// Party names the sender of a message.
type Party struct {
	Code    string `json:"code"`
	Country string `json:"country"`
	Name    string `json:"name"`
}

// Incident is what is shared about an incident: never the reporter or
// their words.
type Incident struct {
	Ref            string    `json:"ref"` // the sender's reference
	Type           string    `json:"type"`
	Priority       string    `json:"priority"`
	Classification string    `json:"classification"`
	OccurredAt     time.Time `json:"occurred_at"`
	Latitude       *float64  `json:"latitude,omitempty"`
	Longitude      *float64  `json:"longitude,omitempty"`
	PrecisionM     int       `json:"precision_m"` // 0 exact; else the position is rounded to about this
	Place          string    `json:"place,omitempty"`
}

// IncidentMessage shares one incident.
type IncidentMessage struct {
	ID       uuid.UUID `json:"id"` // the sender's share ID; acknowledgements name it
	From     Party     `json:"from"`
	Incident Incident  `json:"incident"`
	Note     string    `json:"note,omitempty"`
	SharedAt time.Time `json:"shared_at"`
}

// AckMessage tells the sender what became of a shared incident.
type AckMessage struct {
	ShareID uuid.UUID `json:"share_id"`
	Status  string    `json:"status"` // ACKNOWLEDGED or CLOSED
	Note    string    `json:"note,omitempty"`
	At      time.Time `json:"at"`
}

// Share is a message in the outbox.
type Share struct {
	ID        uuid.UUID  `json:"id"`
	PeerCode  string     `json:"peer"`
	PeerName  string     `json:"peer_name"`
	Kind      string     `json:"kind"`
	AlertID   *uuid.UUID `json:"alert_id,omitempty"`
	Status    string     `json:"status"`
	Attempts  int        `json:"attempts"`
	LastError string     `json:"last_error,omitempty"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
	AckStatus string     `json:"ack_status,omitempty"`
	AckNote   string     `json:"ack_note,omitempty"`
	AckedAt   *time.Time `json:"acked_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// Received is an incident a partner shared with this deployment.
type Received struct {
	ID             uuid.UUID  `json:"id"`
	PeerCode       string     `json:"peer"`
	PeerName       string     `json:"peer_name"`
	PeerCountry    string     `json:"peer_country"`
	RemoteID       uuid.UUID  `json:"remote_id"`
	Ref            string     `json:"ref"`
	Type           string     `json:"alert_type"`
	Priority       string     `json:"priority"`
	Classification string     `json:"classification"`
	OccurredAt     time.Time  `json:"occurred_at"`
	Latitude       *float64   `json:"latitude,omitempty"`
	Longitude      *float64   `json:"longitude,omitempty"`
	PrecisionM     int        `json:"precision_m"`
	Place          string     `json:"place,omitempty"`
	Note           string     `json:"note,omitempty"`
	Status         string     `json:"status"`
	ReceivedAt     time.Time  `json:"received_at"`
	AckedAt        *time.Time `json:"acked_at,omitempty"`
}

// InvalidError is a problem with what was asked.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

func invalid(format string, a ...any) error { return &InvalidError{fmt.Sprintf(format, a...)} }

// Errors.
var (
	ErrUnknownPeer  = errors.New("unknown partner")
	ErrNotFound     = errors.New("not found")
	ErrTooSensitive = errors.New("the incident is classified above what this partner may receive")
)

// Service runs the exchange for one deployment.
type Service struct {
	Pool   *pgxpool.Pool
	Self   Party
	Key    ed25519.PrivateKey
	Client *http.Client
	Now    func() time.Time
	// Received is called when a partner shares an incident (live feed).
	Received func(r *Received)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

var peerCodeRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,15}$`)

// AddPeer records a partner; actor is who did it.
func (s *Service) AddPeer(ctx context.Context, p Peer, actor uuid.UUID) (*Peer, error) {
	p.Code, p.Country, p.Name = strings.TrimSpace(p.Code), strings.ToUpper(strings.TrimSpace(p.Country)), strings.TrimSpace(p.Name)
	if p.MaxClassification == "" {
		p.MaxClassification = "CONFIDENTIAL"
	}
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(p.URL), "/"))
	switch {
	case !peerCodeRe.MatchString(p.Code):
		return nil, invalid("code must be the partner's tenant code, e.g. tg")
	case p.Code == s.Self.Code:
		return nil, invalid("a deployment cannot be its own partner")
	case len(p.Country) != 2:
		return nil, invalid("country must be an ISO 3166-1 alpha-2 code")
	case err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "":
		return nil, invalid("url must be the partner's API address, e.g. https://api.tg.example.org")
	case rank[p.MaxClassification] == 0 || p.MaxClassification == "TOP_SECRET":
		return nil, invalid("max classification must be UNCLASSIFIED, RESTRICTED, CONFIDENTIAL or SECRET")
	}
	if _, err := ParsePublicKey(p.PublicKey); err != nil {
		return nil, invalid("%v", err)
	}
	if p.Name == "" {
		p.Name = p.Code
	}
	p.URL = u.String()
	err = db.Audited(ctx, db.AuditRecord{ActorID: actor, EntityID: uuid.NewSHA1(uuid.NameSpaceURL, []byte("peer:"+p.Code)), Action: "ADD_PARTNER",
		Changes: map[string]any{"code": p.Code, "country": p.Country, "url": p.URL, "max_classification": p.MaxClassification}, Classification: "RESTRICTED"},
		func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				UPSERT INTO exchange_peers (id, code, country, name, url, public_key, max_classification, active, created_by)
				VALUES (COALESCE((SELECT id FROM exchange_peers WHERE code = $1), gen_random_uuid()), $1, $2, $3, $4, $5, $6, true, $7)
				RETURNING id, created_at`, p.Code, p.Country, p.Name, p.URL, strings.TrimSpace(p.PublicKey), p.MaxClassification, nullUUID(actor)).
				Scan(&p.ID, &p.CreatedAt)
		})
	if err != nil {
		return nil, err
	}
	p.Active = true
	return &p, nil
}

// RemovePeer stops trusting a partner (its messages are refused).
func (s *Service) RemovePeer(ctx context.Context, code string, actor uuid.UUID) error {
	return db.Audited(ctx, db.AuditRecord{ActorID: actor, EntityID: uuid.NewSHA1(uuid.NameSpaceURL, []byte("peer:"+code)), Action: "REMOVE_PARTNER",
		Changes: map[string]any{"code": code}, Classification: "RESTRICTED"},
		func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE exchange_peers SET active = false WHERE code = $1 AND active`, code)
			if err == nil && tag.RowsAffected() == 0 {
				return ErrUnknownPeer
			}
			return err
		})
}

const peerCols = `id, code, country, name, url, public_key, max_classification, active, created_at`

func scanPeer(row pgx.Row) (*Peer, error) {
	p := &Peer{}
	err := row.Scan(&p.ID, &p.Code, &p.Country, &p.Name, &p.URL, &p.PublicKey, &p.MaxClassification, &p.Active, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnknownPeer
	}
	return p, err
}

// Peers lists active partners.
func (s *Service) Peers(ctx context.Context) ([]Peer, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+peerCols+` FROM exchange_peers WHERE active ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Peer{}
	for rows.Next() {
		p, err := scanPeer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Service) peer(ctx context.Context, code string) (*Peer, error) {
	return scanPeer(s.Pool.QueryRow(ctx, `SELECT `+peerCols+` FROM exchange_peers WHERE code = $1 AND active`, code))
}

func nullUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

// ShareInput is what an operator chooses when sharing an incident.
type ShareInput struct {
	Peer string `json:"peer"`
	Note string `json:"note"`
	// Precision "area" rounds the position to about a kilometre.
	Precision string `json:"precision"`
}

// ShareIncident queues an incident for a partner. clearance is the
// operator's: nobody shares what they may not see.
func (s *Service) ShareIncident(ctx context.Context, alertID uuid.UUID, in ShareInput, actor uuid.UUID, clearance string) (*Share, error) {
	if len(in.Note) > 1000 {
		return nil, invalid("the note is limited to 1000 characters")
	}
	p, err := s.peer(ctx, in.Peer)
	if err != nil {
		return nil, err
	}
	var inc Incident
	var lat, lon *float64
	var place *string
	err = s.Pool.QueryRow(ctx, `
		SELECT a.alert_type, a.priority_class, COALESCE(a.classification_level, 'UNCLASSIFIED'), a.created_at,
		       CASE WHEN a.location IS NULL THEN NULL ELSE ST_Y(a.location::GEOMETRY) END,
		       CASE WHEN a.location IS NULL THEN NULL ELSE ST_X(a.location::GEOMETRY) END,
		       (SELECT l.name || COALESCE(', ' || st.name, '') FROM lgas l LEFT JOIN states st ON st.id = l.state_id
		         WHERE a.location IS NOT NULL AND l.area_geom IS NOT NULL AND NOT l.retired AND ST_Covers(l.area_geom, a.location::GEOMETRY) LIMIT 1)
		FROM alerts a WHERE a.id = $1`, alertID).
		Scan(&inc.Type, &inc.Priority, &inc.Classification, &inc.OccurredAt, &lat, &lon, &place)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if rank[inc.Classification] > rank[clearance] {
		return nil, ErrNotFound // as for any incident the operator may not see
	}
	if rank[inc.Classification] > rank[p.MaxClassification] {
		return nil, ErrTooSensitive
	}
	inc.Ref = strings.ToUpper(alertID.String()[:8])
	if place != nil {
		inc.Place = *place
	}
	if lat != nil && lon != nil {
		if in.Precision == "area" {
			r := func(v float64) *float64 { x := math.Round(v*100) / 100; return &x }
			inc.Latitude, inc.Longitude, inc.PrecisionM = r(*lat), r(*lon), 1000
		} else {
			inc.Latitude, inc.Longitude = lat, lon
		}
	}
	id := uuid.New()
	msg := IncidentMessage{ID: id, From: s.Self, Incident: inc, Note: strings.TrimSpace(in.Note), SharedAt: s.now().UTC()}
	payload, _ := json.Marshal(msg)
	sh := &Share{ID: id, PeerCode: p.Code, PeerName: p.Name, Kind: "INCIDENT", AlertID: &alertID, Status: "PENDING"}
	err = db.Audited(ctx, db.AuditRecord{ActorID: actor, EntityID: alertID, Action: "SHARE_INCIDENT",
		Changes: map[string]any{"partner": p.Code, "share_id": id, "precision": in.Precision, "classification": inc.Classification}, Classification: "RESTRICTED"},
		func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `INSERT INTO exchange_outbox (id, peer_id, kind, alert_id, payload, created_by)
				VALUES ($1, $2, 'INCIDENT', $3, $4, $5) RETURNING created_at`, id, p.ID, alertID, payload, nullUUID(actor)).Scan(&sh.CreatedAt)
		})
	if err != nil {
		return nil, err
	}
	return sh, nil
}

// Shares lists what was sent about an incident, or everything recent.
func (s *Service) Shares(ctx context.Context, alertID *uuid.UUID) ([]Share, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT o.id, p.code, p.name, o.kind, o.alert_id, o.status, o.attempts, COALESCE(o.last_error, ''), o.sent_at,
		       COALESCE(o.ack_status, ''), COALESCE(o.ack_note, ''), o.acked_at, o.created_at
		FROM exchange_outbox o JOIN exchange_peers p ON p.id = o.peer_id
		WHERE o.kind = 'INCIDENT' AND ($1::UUID IS NULL OR o.alert_id = $1)
		ORDER BY o.created_at DESC LIMIT 200`, alertID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Share{}
	for rows.Next() {
		var x Share
		if err := rows.Scan(&x.ID, &x.PeerCode, &x.PeerName, &x.Kind, &x.AlertID, &x.Status, &x.Attempts, &x.LastError, &x.SentAt,
			&x.AckStatus, &x.AckNote, &x.AckedAt, &x.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// --- delivery ----------------------------------------------------------------

// backoff is how long to wait before attempt n+1.
func backoff(attempts int) time.Duration {
	d := 10 * time.Second * time.Duration(1<<min(attempts, 12))
	if d > 6*time.Hour {
		d = 6 * time.Hour
	}
	return d
}

// DeliverDue sends what is due and returns how many messages went out. A
// partner that answers 4xx refused the message for good (bad signature,
// unknown sender); anything else is retried with backoff for three days.
func (s *Service) DeliverDue(ctx context.Context) (int, error) {
	rows, err := s.Pool.Query(ctx, `
		UPDATE exchange_outbox SET next_attempt_at = now() + INTERVAL '2 minutes'
		WHERE id IN (SELECT id FROM exchange_outbox WHERE status = 'PENDING' AND next_attempt_at <= now() ORDER BY next_attempt_at LIMIT 20)
		RETURNING id, peer_id, kind, payload, attempts, created_at`)
	if err != nil {
		return 0, err
	}
	type item struct {
		id, peer uuid.UUID
		kind     string
		payload  []byte
		attempts int
		created  time.Time
	}
	var due []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.peer, &it.kind, &it.payload, &it.attempts, &it.created); err != nil {
			rows.Close()
			return 0, err
		}
		due = append(due, it)
	}
	rows.Close()
	sent := 0
	for _, it := range due {
		p, err := scanPeer(s.Pool.QueryRow(ctx, `SELECT `+peerCols+` FROM exchange_peers WHERE id = $1`, it.peer))
		if err != nil {
			continue
		}
		path := IncidentsPath
		if it.kind == "ACK" {
			path = AcksPath
		}
		code, err := s.post(ctx, p.URL+path, it.payload)
		switch {
		case err == nil && code/100 == 2:
			sent++
			_, err = s.Pool.Exec(ctx, `UPDATE exchange_outbox SET status = 'SENT', sent_at = now(), attempts = attempts + 1, last_error = NULL WHERE id = $1`, it.id)
		case err == nil && code/100 == 4 && code != http.StatusTooManyRequests:
			_, err = s.Pool.Exec(ctx, `UPDATE exchange_outbox SET status = 'FAILED', attempts = attempts + 1, last_error = $2 WHERE id = $1`,
				it.id, fmt.Sprintf("partner refused it (HTTP %d)", code))
		default:
			why := fmt.Sprintf("HTTP %d", code)
			if err != nil {
				why = err.Error()
			}
			status := "PENDING"
			if s.now().Sub(it.created) > 72*time.Hour {
				status = "FAILED"
			}
			_, err = s.Pool.Exec(ctx, `UPDATE exchange_outbox SET status = $2, attempts = attempts + 1, last_error = $3,
				next_attempt_at = now() + $4::FLOAT8 * INTERVAL '1 second' WHERE id = $1`,
				it.id, status, why, backoff(it.attempts).Seconds())
		}
		if err != nil {
			log.Printf("exchange outbox %s: %v", it.id, err)
		}
	}
	return sent, nil
}

func (s *Service) post(ctx context.Context, u string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	Sign(req, s.Self.Code, s.Key, body, s.now())
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, nil
}

// Run delivers the outbox until ctx ends; kick makes it look at once.
func (s *Service) Run(ctx context.Context, kick <-chan struct{}) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		if _, err := s.DeliverDue(ctx); err != nil && ctx.Err() == nil {
			log.Printf("exchange delivery: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-kick:
		}
	}
}

// --- receiving ---------------------------------------------------------------

// Authenticate reads a partner's signed request and returns the partner
// and the body.
func (s *Service) Authenticate(r *http.Request) (*Peer, []byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		return nil, nil, err
	}
	p, err := s.peer(r.Context(), r.Header.Get(HeaderPeer))
	if err != nil {
		return nil, nil, ErrBadSignature
	}
	pub, err := ParsePublicKey(p.PublicKey)
	if err != nil {
		return nil, nil, ErrBadSignature
	}
	if err := Verify(r, pub, body, s.now()); err != nil {
		return nil, nil, err
	}
	return p, body, nil
}

// Receive stores an incident a partner shared. Receiving the same message
// again changes nothing.
func (s *Service) Receive(ctx context.Context, p *Peer, body []byte) (*Received, bool, error) {
	var m IncidentMessage
	if err := json.Unmarshal(body, &m); err != nil || m.ID == uuid.Nil || m.Incident.Type == "" {
		return nil, false, invalid("not an incident message")
	}
	if m.From.Code != p.Code {
		return nil, false, ErrBadSignature // signed by one partner, claiming to be another
	}
	inc := m.Incident
	if rank[inc.Classification] == 0 {
		inc.Classification = "RESTRICTED"
	}
	if inc.Latitude != nil && (inc.Longitude == nil || *inc.Latitude < -90 || *inc.Latitude > 90 || *inc.Longitude < -180 || *inc.Longitude > 180) {
		inc.Latitude, inc.Longitude = nil, nil
	}
	note := m.Note
	if len(note) > 1000 {
		note = note[:1000]
	}
	var id uuid.UUID
	var created bool
	err := db.Audited(ctx, db.AuditRecord{EntityID: m.ID, Action: "RECEIVE_PARTNER_INCIDENT",
		Changes: map[string]any{"partner": p.Code, "ref": inc.Ref, "type": inc.Type, "classification": inc.Classification}, Classification: "RESTRICTED"},
		func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, `
				INSERT INTO exchange_received (peer_id, remote_id, ref, alert_type, priority, classification, occurred_at, location, precision_m, place, note)
				VALUES ($1, $2, $3, $4, $5, $6, $7,
					CASE WHEN $8::FLOAT8 IS NULL THEN NULL ELSE ST_SetSRID(ST_MakePoint($9::FLOAT8, $8::FLOAT8), 4326) END,
					$10, NULLIF($11, ''), NULLIF($12, ''))
				ON CONFLICT (peer_id, remote_id) DO NOTHING
				RETURNING id`, p.ID, m.ID, inc.Ref, inc.Type, inc.Priority, inc.Classification, inc.OccurredAt,
				inc.Latitude, inc.Longitude, inc.PrecisionM, inc.Place, note).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return tx.QueryRow(ctx, `SELECT id FROM exchange_received WHERE peer_id = $1 AND remote_id = $2`, p.ID, m.ID).Scan(&id)
			}
			created = err == nil
			return err
		})
	if err != nil {
		return nil, false, err
	}
	rec, err := s.ReceivedOne(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if created && s.Received != nil {
		s.Received(rec)
	}
	return rec, created, nil
}

const receivedCols = `r.id, p.code, p.name, p.country, r.remote_id, r.ref, r.alert_type, r.priority, r.classification, r.occurred_at,
	CASE WHEN r.location IS NULL THEN NULL ELSE ST_Y(r.location) END, CASE WHEN r.location IS NULL THEN NULL ELSE ST_X(r.location) END,
	r.precision_m, COALESCE(r.place, ''), COALESCE(r.note, ''), r.status, r.received_at, r.acked_at`

func scanReceived(row pgx.Row) (*Received, error) {
	x := &Received{}
	err := row.Scan(&x.ID, &x.PeerCode, &x.PeerName, &x.PeerCountry, &x.RemoteID, &x.Ref, &x.Type, &x.Priority, &x.Classification,
		&x.OccurredAt, &x.Latitude, &x.Longitude, &x.PrecisionM, &x.Place, &x.Note, &x.Status, &x.ReceivedAt, &x.AckedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return x, err
}

// ReceivedOne returns one received incident.
func (s *Service) ReceivedOne(ctx context.Context, id uuid.UUID) (*Received, error) {
	return scanReceived(s.Pool.QueryRow(ctx, `SELECT `+receivedCols+` FROM exchange_received r JOIN exchange_peers p ON p.id = r.peer_id WHERE r.id = $1`, id))
}

// ReceivedList lists what partners shared that the reader may see.
func (s *Service) ReceivedList(ctx context.Context, clearance string, openOnly bool) ([]Received, error) {
	var allowed []string
	for c, r := range rank {
		if r <= rank[clearance] {
			allowed = append(allowed, c)
		}
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+receivedCols+` FROM exchange_received r JOIN exchange_peers p ON p.id = r.peer_id
		WHERE r.classification = ANY($1) AND (NOT $2 OR r.status <> 'CLOSED')
		ORDER BY r.received_at DESC LIMIT 200`, allowed, openOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Received{}
	for rows.Next() {
		x, err := scanReceived(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *x)
	}
	return out, rows.Err()
}

// Acknowledge records that a received incident is being handled (or is
// closed) and tells the partner.
func (s *Service) Acknowledge(ctx context.Context, id uuid.UUID, status, note string, actor uuid.UUID, clearance string) (*Received, error) {
	if status != "ACKNOWLEDGED" && status != "CLOSED" {
		return nil, invalid("status must be ACKNOWLEDGED or CLOSED")
	}
	if len(note) > 1000 {
		return nil, invalid("the note is limited to 1000 characters")
	}
	rec, err := s.ReceivedOne(ctx, id)
	if err != nil {
		return nil, err
	}
	if rank[rec.Classification] > rank[clearance] {
		return nil, ErrNotFound
	}
	ack, _ := json.Marshal(AckMessage{ShareID: rec.RemoteID, Status: status, Note: strings.TrimSpace(note), At: s.now().UTC()})
	err = db.Audited(ctx, db.AuditRecord{ActorID: actor, EntityID: rec.RemoteID, Action: "ACK_PARTNER_INCIDENT",
		Changes: map[string]any{"partner": rec.PeerCode, "status": status}, Classification: "RESTRICTED"},
		func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE exchange_received SET status = $2, acked_at = now(), acked_by = $3 WHERE id = $1`, id, status, nullUUID(actor)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO exchange_outbox (peer_id, kind, payload, created_by)
				SELECT peer_id, 'ACK', $2, $3 FROM exchange_received WHERE id = $1`, id, ack, nullUUID(actor))
			return err
		})
	if err != nil {
		return nil, err
	}
	return s.ReceivedOne(ctx, id)
}

// ReceiveAck records a partner's acknowledgement of something this
// deployment shared with it.
func (s *Service) ReceiveAck(ctx context.Context, p *Peer, body []byte) error {
	var a AckMessage
	if err := json.Unmarshal(body, &a); err != nil || a.ShareID == uuid.Nil || (a.Status != "ACKNOWLEDGED" && a.Status != "CLOSED") {
		return invalid("not an acknowledgement")
	}
	note := a.Note
	if len(note) > 1000 {
		note = note[:1000]
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE exchange_outbox SET ack_status = $3, ack_note = NULLIF($4, ''), acked_at = $5
		WHERE id = $1 AND peer_id = $2 AND kind = 'INCIDENT'`, a.ShareID, p.ID, a.Status, note, a.At)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
