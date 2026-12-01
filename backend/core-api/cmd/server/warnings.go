package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/geo"
	"national_security_platform/backend/core-api/internal/mq"
	"national_security_platform/backend/core-api/internal/push"
	"national_security_platform/backend/core-api/internal/warnings"
)

// Public warnings (internal/warnings):
//
//	GET  /api/v1/warnings                     recent warnings (signed in)
//	POST /api/v1/warnings                     issue one (public_alerts.broadcast)
//	POST /api/v1/warnings/{id}/cancel         withdraw it
//	GET  /api/v1/warnings/active?lat=&lon=    warnings in force, no sign-in
//	GET  /api/v1/cap/alerts                   this deployment's warnings as an Atom feed of CAP 1.2
//	GET  /api/v1/cap/alerts/{id}[/cancel]     one warning (or its withdrawal) in CAP 1.2
//	POST /api/v1/cap/ingest                   receive a CAP 1.2 message (public_alerts.broadcast)
//
// Other agencies' CAP feeds listed in NSP_CAP_FEEDS are read every
// NSP_CAP_POLL (default 2m) and their warnings for the country passed on.

var (
	warningStore *warnings.Store
	warningOut   *warnings.Deliverer
)

func startWarnings(ctx context.Context) {
	warningStore = &warnings.Store{
		Pool: db.Pool, Tenant: tenant(), Country: deploymentCountry.ISO2,
		Sender:  capSender(),
		Outline: countryOutline,
	}
	warningOut = &warnings.Deliverer{Pool: db.Pool, Tenant: tenant(), Publish: func(subject string, data []byte) error {
		if mq.NC == nil {
			return errors.New("NATS unavailable")
		}
		return mq.NC.Publish(subject, data)
	}}
	if n, err := strconv.Atoi(os.Getenv("NSP_WARNING_PUSH_MAX")); err == nil {
		warningOut.MaxPush = n
	}
	if sender, err := push.FromEnv(); err == nil && sender != nil {
		warningOut.Push = sender
	}
	feeds := warnings.ParseFeeds(os.Getenv("NSP_CAP_FEEDS"))
	if len(feeds) > 0 {
		interval, _ := time.ParseDuration(os.Getenv("NSP_CAP_POLL"))
		p := &warnings.Poller{Feeds: feeds, Interval: interval, Import: func(ctx context.Context, doc []byte, source string) error {
			_, err := importCAP(ctx, doc, source)
			return err
		}}
		go p.Run(ctx)
		log.Printf("📣 [Warnings] reading %d CAP feed(s)", len(feeds))
	}
}

// capSender is the CAP sender of this deployment's warnings: NSP_CAP_SENDER,
// else derived from the public address.
func capSender() string {
	if s := strings.TrimSpace(os.Getenv("NSP_CAP_SENDER")); s != "" {
		return s
	}
	if u := strings.TrimRight(os.Getenv("NSP_PUBLIC_URL"), "/"); u != "" {
		host := strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
		if i := strings.IndexAny(host, "/:"); i >= 0 {
			host = host[:i]
		}
		return "warnings@" + host
	}
	return "nsp-" + tenant()
}

// countryOutline is the official outline when imported, else the built-in
// one (accurate to about 1 km).
func countryOutline(ctx context.Context) json.RawMessage {
	if o, _, err := (geo.Store{Pool: db.Pool}).Outline(ctx, deploymentCountry.ISO2); err == nil && len(o) > 0 {
		return o
	}
	if len(deploymentCountry.Shape) > 0 {
		return deploymentCountry.Shape
	}
	return deploymentCountry.Outline
}

func warningError(w http.ResponseWriter, err error, action string) {
	var inv *warnings.InvalidError
	switch {
	case errors.As(err, &inv):
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: inv.Msg})
	case errors.Is(err, warnings.ErrNotFound):
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Warning not found"})
	case errors.Is(err, warnings.ErrNotForUs):
		respondJSON(w, http.StatusUnprocessableEntity, Response{Success: false, Message: err.Error()})
	default:
		log.Printf("warning %s failed: %v", action, err)
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to " + action})
	}
}

// deliverAsync tells phones without holding up the operator.
func deliverAsync(w *warnings.Warning, cancel bool) {
	go func() {
		ctx, done := context.WithTimeout(context.Background(), 5*time.Minute)
		defer done()
		n := warningOut.Deliver(ctx, w, cancel)
		if !cancel {
			if err := warningStore.MarkDelivered(ctx, w.ID, n); err != nil {
				log.Printf("warning %s delivery count: %v", w.ID, err)
			}
		}
	}()
}

// POST /api/v1/warnings
func handleIssueWarning(w http.ResponseWriter, r *http.Request) {
	var in warnings.Input
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	wn, err := warningStore.Create(r.Context(), in, callerID(r))
	if err != nil {
		warningError(w, err, "issue warning")
		return
	}
	deliverAsync(wn, false)
	respondJSON(w, http.StatusCreated, wn)
}

// POST /api/v1/warnings/{id}/cancel
func handleCancelWarning(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		warningError(w, warnings.ErrNotFound, "cancel warning")
		return
	}
	wn, err := warningStore.Cancel(r.Context(), id, callerID(r))
	if err != nil {
		warningError(w, err, "cancel warning")
		return
	}
	deliverAsync(wn, true)
	respondJSON(w, http.StatusOK, wn)
}

func floatParam(r *http.Request, name string) *float64 {
	v, err := strconv.ParseFloat(r.URL.Query().Get(name), 64)
	if err != nil {
		return nil
	}
	return &v
}

// GET /api/v1/warnings?active=1
func handleListWarnings(w http.ResponseWriter, r *http.Request) {
	list, err := warningStore.List(r.Context(), r.URL.Query().Get("active") == "1", false, nil, nil, queryLimit(r, 100, 500))
	if err != nil {
		warningError(w, err, "load warnings")
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"warnings": list})
}

// GET /api/v1/warnings/active?lat=&lon= — public: warnings in force, each
// saying whether the position given is in its area.
func handleActiveWarnings(w http.ResponseWriter, r *http.Request) {
	lat, lon := floatParam(r, "lat"), floatParam(r, "lon")
	if lat != nil && (*lat < -90 || *lat > 90) || lon != nil && (*lon < -180 || *lon > 180) {
		lat, lon = nil, nil
	}
	list, err := warningStore.List(r.Context(), true, true, lat, lon, 200)
	if err != nil {
		warningError(w, err, "load warnings")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=15")
	respondJSON(w, http.StatusOK, map[string]any{"warnings": list, "topic": warnings.Topic(tenant())})
}

// baseURL is this API's public address.
func baseURL(r *http.Request) string {
	full := publicURL(r)
	return strings.TrimSuffix(full, r.URL.RequestURI())
}

// GET /api/v1/cap/alerts — Atom feed of this deployment's own warnings in
// force or withdrawn in the last day.
func handleCAPFeed(w http.ResponseWriter, r *http.Request) {
	list, err := warningStore.List(r.Context(), false, true, nil, nil, 200)
	if err != nil {
		warningError(w, err, "load warnings")
		return
	}
	now := time.Now()
	var own []warnings.Warning
	for _, wn := range list {
		if wn.Source != "LOCAL" {
			continue // others' warnings are theirs to publish
		}
		if wn.Active(now) || (wn.CancelledAt != nil && now.Sub(*wn.CancelledAt) < 24*time.Hour) {
			own = append(own, wn)
		}
	}
	base := baseURL(r) + "/api/v1/cap/alerts"
	body, err := warnings.Feed(deploymentCountry.Name+" public warnings", base, base, capSender(), own, now)
	if err != nil {
		warningError(w, err, "write feed")
		return
	}
	w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=30")
	w.Write(body)
}

// GET /api/v1/cap/alerts/{id} and /api/v1/cap/alerts/{id}/cancel
func handleCAPDocument(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	wn, err := warningStore.Get(r.Context(), id)
	cancel := strings.HasSuffix(r.URL.Path, "/cancel")
	if err != nil || wn.Source != "LOCAL" || wn.Status != "Actual" || (cancel && wn.CancelledAt == nil) {
		http.NotFound(w, r)
		return
	}
	doc, err := wn.ToCAP(cancel).Marshal()
	if err != nil {
		warningError(w, err, "write CAP")
		return
	}
	w.Header().Set("Content-Type", warnings.CAPContentType+"; charset=utf-8")
	w.Write(doc)
}

// importCAP stores a CAP message from another agency and tells phones.
func importCAP(ctx context.Context, doc []byte, source string) (*warnings.ImportResult, error) {
	a, err := warnings.ParseCAP(doc)
	if err != nil {
		return nil, &warnings.InvalidError{Msg: err.Error()}
	}
	res, err := warningStore.Import(ctx, a, doc, source, warnings.Language(os.Getenv("NSP_DEFAULT_LANGUAGE")))
	if err != nil {
		return nil, err
	}
	redistribute := !strings.EqualFold(os.Getenv("NSP_CAP_REDISTRIBUTE"), "off")
	for _, c := range res.Cancelled {
		deliverAsync(c, true)
	}
	if res.New && redistribute && res.Warning.MsgType != "Cancel" && res.Warning.Active(time.Now()) {
		deliverAsync(res.Warning, false)
	}
	return res, nil
}

// POST /api/v1/cap/ingest — a CAP 1.2 document in the body.
func handleCAPIngest(w http.ResponseWriter, r *http.Request) {
	doc, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Body too large"})
		return
	}
	res, err := importCAP(r.Context(), doc, "")
	if err != nil {
		warningError(w, err, "receive CAP")
		return
	}
	status := http.StatusOK
	if res.New {
		status = http.StatusCreated
	}
	respondJSON(w, status, map[string]any{"warning": res.Warning, "new": res.New, "withdrawn": len(res.Cancelled)})
}

func registerPublicWarningRoutes(r chi.Router) {
	r.Get("/api/v1/warnings/active", handleActiveWarnings)
	r.Get("/api/v1/cap/alerts", handleCAPFeed)
	r.Get("/api/v1/cap/alerts/{id}", handleCAPDocument)
	r.Get("/api/v1/cap/alerts/{id}/cancel", handleCAPDocument)
}

// The older public-alert API, kept for clients that still send it: a
// circle around a point with a level, turned into a warning.
type legacyPublicAlert struct {
	Title          string  `json:"title"`
	Message        string  `json:"message"`
	AlertLevel     string  `json:"alert_level"`
	AlertType      string  `json:"alert_type"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
	RadiusMeters   int     `json:"radius_meters"`
	RelatedAlertID *string `json:"related_alert_id"`
	ExpiresInHours int     `json:"expires_in_hours"`
}

var legacySeverity = map[string]string{"info": "Minor", "warning": "Moderate", "critical": "Severe", "emergency": "Extreme"}

// POST /api/v1/public-alerts
func handleLegacyPublicAlert(w http.ResponseWriter, r *http.Request) {
	var req legacyPublicAlert
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	radius := req.RadiusMeters
	if radius == 0 {
		radius = 5000
	}
	event := strings.TrimSpace(strings.ReplaceAll(req.AlertType, "_", " "))
	if event == "" {
		event = "Public safety alert"
	}
	in := warnings.Input{
		Event: event, Severity: legacySeverity[req.AlertLevel], Headline: req.Title, Description: req.Message,
		ExpiresInHours: req.ExpiresInHours, Circle: &warnings.CircleInput{Lat: req.Latitude, Lon: req.Longitude, RadiusKM: float64(radius) / 1000},
	}
	if req.RelatedAlertID != nil {
		in.RelatedAlertID = *req.RelatedAlertID
	}
	wn, err := warningStore.Create(r.Context(), in, callerID(r))
	if err != nil {
		warningError(w, err, "send public alert")
		return
	}
	deliverAsync(wn, false)
	respondJSON(w, http.StatusCreated, wn)
}
