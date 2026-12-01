package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/geo"
)

// deploymentCountry is the country this deployment serves (NSP_COUNTRY).
var deploymentCountry *geo.Country

// locator places points in neighbouring countries; rebuilt when an
// official outline is imported.
var (
	locator        atomic.Pointer[geo.Locator]
	locatorOutline []byte
)

func initCountry() {
	c, err := geo.DeploymentCountry()
	if err != nil {
		log.Fatalf("Country: %v", err)
	}
	deploymentCountry = c
	db.AreaCountry = c.ISO2
	store := geo.Store{Pool: db.Pool}
	outline, _, err := store.Outline(context.Background(), c.ISO2)
	if err != nil {
		log.Printf("🗺️  Country outline unreadable, using the built-in one: %v", err)
	}
	refreshLocator(outline)
	db.OutsideCountry = func(lon, lat float64) (string, string, bool) {
		return locator.Load().Outside(lon, lat)
	}
	sum, err := store.Summary(context.Background(), c.ISO2)
	switch {
	case err != nil:
		log.Printf("🗺️  Serving %s (areas unreadable: %v)", c.Name, err)
	case sum.Level1 == 0:
		log.Printf("🗺️  Serving %s: built-in outline only; load its areas with `geo-import -country %s -all`", c.Name, c.ISO2)
	default:
		log.Printf("🗺️  Serving %s: %d first-level and %d second-level areas", c.Name, sum.Level1, sum.Level2)
	}
}

// refreshLocator rebuilds the locator when the national outline changed.
func refreshLocator(outline json.RawMessage) {
	if locator.Load() != nil && bytes.Equal(outline, locatorOutline) {
		return
	}
	locator.Store(geo.NewLocator(deploymentCountry, outline))
	locatorOutline = append([]byte(nil), outline...)
}

var deploymentCache struct {
	sync.Mutex
	at   time.Time
	body geo.Deployment
}

// GET /api/v1/deployment — public: the login page and the app need the
// country, its map and the names of its areas before anyone signs in.
func handleDeployment(w http.ResponseWriter, r *http.Request) {
	deploymentCache.Lock()
	defer deploymentCache.Unlock()
	if time.Since(deploymentCache.at) > time.Minute {
		store := geo.Store{Pool: db.Pool}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		outline, src, err := store.Outline(ctx, deploymentCountry.ISO2)
		if err != nil {
			log.Printf("deployment outline: %v", err)
		} else {
			refreshLocator(outline)
		}
		sum, err := store.Summary(ctx, deploymentCountry.ISO2)
		if err != nil {
			log.Printf("deployment areas: %v", err)
		}
		deploymentCache.body = geo.Describe(deploymentCountry, outline, src, sum, locator.Load().Neighbours())
		deploymentCache.at = time.Now()
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	respondJSON(w, http.StatusOK, deploymentCache.body)
}

// GET /api/v1/geo/areas?level=1|2&geometry=1 — the deployment's areas.
func handleGeoAreas(w http.ResponseWriter, r *http.Request) {
	level, _ := strconv.Atoi(r.URL.Query().Get("level"))
	if level != 1 && level != 2 {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "level must be 1 or 2"})
		return
	}
	withGeometry := r.URL.Query().Get("geometry") == "1"
	// Simplify to about a thousandth of the country's size: enough for a
	// national map, small enough to send.
	b := deploymentCountry.Bounds
	tolerance := max(b[2]-b[0], b[3]-b[1]) / 1000
	if level == 2 {
		tolerance /= 2
	}
	areas, err := geo.Store{Pool: db.Pool}.Areas(r.Context(), deploymentCountry.ISO2, level, withGeometry, tolerance)
	if err != nil {
		log.Printf("geo areas: %v", err)
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Could not load areas"})
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	respondJSON(w, http.StatusOK, map[string]any{"country": deploymentCountry.ISO2, "level": level, "areas": areas})
}

// GET /api/v1/deployment/areas?level=1|2 — public: the names of the
// country's areas, for the registration form (no outlines).
func handleDeploymentAreas(w http.ResponseWriter, r *http.Request) {
	level, _ := strconv.Atoi(r.URL.Query().Get("level"))
	if level != 1 && level != 2 {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "level must be 1 or 2"})
		return
	}
	areas, err := geo.Store{Pool: db.Pool}.Areas(r.Context(), deploymentCountry.ISO2, level, false, 0)
	if err != nil {
		log.Printf("deployment areas: %v", err)
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Could not load areas"})
		return
	}
	type entry struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		ParentID string `json:"parent_id,omitempty"`
	}
	out := make([]entry, 0, len(areas))
	for _, a := range areas {
		out = append(out, entry{ID: a.ID, Name: a.Name, ParentID: a.ParentID})
	}
	w.Header().Set("Cache-Control", "public, max-age=600")
	respondJSON(w, http.StatusOK, map[string]any{"country": deploymentCountry.ISO2, "level": level, "areas": out})
}

// optional turns an empty form field into NULL.
func optional(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

// optionalUUID turns an empty or malformed ID into NULL.
func optionalUUID(s string) *uuid.UUID {
	id, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		return nil
	}
	return &id
}
