package db

import (
	"context"
	"sync"
	"time"

	"national_security_platform/backend/core-api/internal/models"
)

// RecentAlertsTTL is how long the list of newest incidents is reused.
// Every operator's dashboard asks for the same list (every 30 s each), and
// working out its place names is most of the database's work under load:
// in CI's load test, nine tenths of the database's time. New incidents
// reach dashboards on the live feed meanwhile; changes to an incident
// (status, classification) clear the list at once (AlertsChanged).
var RecentAlertsTTL = time.Second

// fetchRecentAlerts reads the list from the database (a variable for tests).
var fetchRecentAlerts = queryRecentAlerts

type recentEntry struct {
	at   time.Time
	gen  uint64
	rows []models.Alert
}

type recentAlertsCache struct {
	mu      sync.Mutex // guards gen and entries
	refresh sync.Mutex // one refresh from the database at a time
	gen     uint64
	entries map[int]recentEntry
}

var recentAlerts = &recentAlertsCache{entries: map[int]recentEntry{}}

// AlertsChanged drops the cached list after an incident was changed, so the
// next dashboard read sees the change. (New incidents need not call it.)
func AlertsChanged() {
	recentAlerts.mu.Lock()
	recentAlerts.gen++
	recentAlerts.mu.Unlock()
}

func (c *recentAlertsCache) fresh(limit int) ([]models.Alert, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[limit]
	return e.rows, c.gen, ok && e.gen == c.gen && time.Since(e.at) < RecentAlertsTTL
}

// get returns the newest incidents as stored, from the cache when it is
// fresh. Callers asking while it is being refreshed wait for that refresh
// rather than all querying at once. The rows must not be modified.
func (c *recentAlertsCache) get(ctx context.Context, limit int) ([]models.Alert, error) {
	if rows, _, ok := c.fresh(limit); ok {
		return rows, nil
	}
	c.refresh.Lock()
	defer c.refresh.Unlock()
	rows, gen, ok := c.fresh(limit)
	if ok {
		return rows, nil
	}
	rows, err := fetchRecentAlerts(ctx, limit)
	if err != nil {
		return nil, err
	}
	// Stored with the generation read before the query: a change made
	// while it ran makes this result stale at once.
	c.mu.Lock()
	c.entries[limit] = recentEntry{at: time.Now(), gen: gen, rows: rows}
	c.mu.Unlock()
	return rows, nil
}
