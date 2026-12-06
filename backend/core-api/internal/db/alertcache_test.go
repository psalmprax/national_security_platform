package db

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/security"
)

func TestRecentAlertsCache(t *testing.T) {
	secret, err := security.Encrypt("armed men at the market")
	if err != nil {
		t.Skipf("no encryption key in this environment: %v", err)
	}
	var queries atomic.Int32
	fetchRecentAlerts = func(ctx context.Context, limit int) ([]models.Alert, error) {
		queries.Add(1)
		time.Sleep(20 * time.Millisecond)
		c := secret
		return []models.Alert{{ID: uuid.New(), UserID: uuid.New(), ClassificationLevel: "SECRET", ContentText: &c}}, nil
	}
	RecentAlertsTTL = 200 * time.Millisecond
	defer func() { fetchRecentAlerts, RecentAlertsTTL = queryRecentAlerts, time.Second }()
	recentAlerts = &recentAlertsCache{entries: map[int]recentEntry{}}
	ctx := context.Background()

	// Many dashboards at once: one query.
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = GetRecentAlerts(ctx, 50, "UNCLASSIFIED") }()
	}
	wg.Wait()
	if n := queries.Load(); n != 1 {
		t.Fatalf("%d queries for 20 simultaneous reads, want 1", n)
	}

	// Each viewer gets their own release; the cached rows stay as stored.
	low, _ := GetRecentAlerts(ctx, 50, "UNCLASSIFIED")
	high, _ := GetRecentAlerts(ctx, 50, "TOP_SECRET")
	again, _ := GetRecentAlerts(ctx, 50, "UNCLASSIFIED")
	if *low[0].ContentText != RedactedText || low[0].UserID != uuid.Nil {
		t.Fatalf("below clearance got %q", *low[0].ContentText)
	}
	if *high[0].ContentText != "armed men at the market" || high[0].UserID == uuid.Nil {
		t.Fatalf("cleared viewer got %q", *high[0].ContentText)
	}
	if *again[0].ContentText != RedactedText {
		t.Fatal("a cleared viewer's copy leaked into the cache")
	}
	if n := queries.Load(); n != 1 {
		t.Fatalf("%d queries within the time limit, want 1", n)
	}

	// Another list size is its own entry; a change clears both; time does too.
	_, _ = GetRecentAlerts(ctx, 100, "UNCLASSIFIED")
	AlertsChanged()
	_, _ = GetRecentAlerts(ctx, 50, "UNCLASSIFIED")
	if n := queries.Load(); n != 3 {
		t.Fatalf("%d queries after a change, want 3", n)
	}
	time.Sleep(250 * time.Millisecond)
	_, _ = GetRecentAlerts(ctx, 50, "UNCLASSIFIED")
	if n := queries.Load(); n != 4 {
		t.Fatalf("%d queries after the time limit, want 4", n)
	}
}
