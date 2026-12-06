package demodata

// Runs against CockroachDB when NSP_TEST_DATABASE_URL is set (CI). The
// removal happens inside a transaction that is rolled back afterwards, so
// later checks on the same database still find the seed data.

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
)

func TestDemoDataRemoval(t *testing.T) {
	url := os.Getenv("NSP_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NSP_TEST_DATABASE_URL not set")
	}
	os.Setenv("DATABASE_URL", url)
	if err := db.RunMigrations(); err != nil {
		t.Fatalf("migrations: %s", strings.Join(strings.Fields(err.Error()), " "))
	}
	if db.Pool == nil {
		if err := db.InitDB(); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// A dry run counts and changes nothing.
	rep, err := Remove(ctx, db.Pool, Options{DryRun: true})
	if err != nil || rep["alerts"] == 0 || rep["users closed"] == 0 {
		t.Fatalf("dry run: %v %v", rep, err)
	}
	var demoActive int
	db.Pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE id::STRING = ANY($1) AND status = 'ACTIVE'`, Users).Scan(&demoActive)
	if demoActive == 0 {
		t.Fatal("the dry run changed the accounts")
	}

	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())

	// Real data around the demo data: a real user and incident, and a
	// public warning that was linked to a demo incident.
	realUser, realAlert, warning := uuid.New(), uuid.New(), uuid.New()
	if _, err := tx.Exec(ctx, `INSERT INTO users (id, phone_number, full_name, role, clearance_level, status) VALUES ($1, $2, 'Real officer', 'CITIZEN', 'UNCLASSIFIED', 'ACTIVE')`,
		realUser, "+99955"+realUser.String()[:6]); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO alerts (id, user_id, status, priority_class, alert_type, location) VALUES ($1, $2, 'PENDING', 'ROUTINE', 'THEFT', ST_SetSRID(ST_MakePoint(3.4, 6.5), 4326))`,
		realAlert, realUser); err != nil {
		t.Fatal(err)
	}
	// Migration 000049 removes the legacy seeded alert before this test runs.
	// Recreate that exact demo ID inside this rollback-only transaction so the
	// test can prove RemoveTx detaches dependent public warnings safely.
	if _, err := tx.Exec(ctx, `INSERT INTO alerts (id, user_id, status, priority_class, alert_type, location) VALUES ($1, $2, 'PENDING', 'ROUTINE', 'THEFT', ST_SetSRID(ST_MakePoint(3.5, 6.6), 4326))`,
		Alerts[0], realUser); err != nil {
		t.Fatalf("demo incident fixture: %v", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public_alerts (id, title, message, alert_level, related_alert_id) VALUES ($1, 'Road closed', 'Avoid the area', 'warning', $2)`,
		warning, Alerts[0]); err != nil {
		t.Fatalf("public warning: %v", err)
	}

	rep, err = RemoveTx(ctx, tx, Options{})
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	t.Logf("removed: %s", rep)

	var n int
	tx.QueryRow(ctx, `SELECT count(*) FROM alerts WHERE user_id::STRING = ANY($1) OR id::STRING = ANY($2)`, Users, Alerts).Scan(&n)
	if n != 0 {
		t.Fatalf("%d demo incidents left", n)
	}
	tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE id::STRING = ANY($1) AND (status <> 'REMOVED' OR password_hash IS NOT NULL OR phone_number LIKE '+%')`, Users).Scan(&n)
	if n != 0 {
		t.Fatalf("%d demo accounts still open", n)
	}
	tx.QueryRow(ctx, `SELECT count(*) FROM agencies WHERE id::STRING = ANY($1)`, TestAgencies).Scan(&n)
	if n != 0 {
		t.Fatalf("%d test agencies left", n)
	}
	tx.QueryRow(ctx, `SELECT count(*) FROM agencies WHERE id::STRING = ANY($1)`, NigerianAgencies).Scan(&n)
	if n == 0 {
		t.Fatal("Nigeria's agencies removed without being asked")
	}
	tx.QueryRow(ctx, `SELECT count(*) FROM alerts WHERE id = $1`, realAlert).Scan(&n)
	if n != 1 {
		t.Fatal("a real incident was removed")
	}
	var related *string
	if err := tx.QueryRow(ctx, `SELECT related_alert_id::STRING FROM public_alerts WHERE id = $1`, warning).Scan(&related); err != nil || related != nil {
		t.Fatalf("the public warning should stay, unlinked: %v %v", related, err)
	}

	// Asked to, Nigeria's agencies go too; running again finds nothing new.
	if _, err := RemoveTx(ctx, tx, Options{NigerianAgencies: true}); err != nil {
		t.Fatal(err)
	}
	tx.QueryRow(ctx, `SELECT count(*) FROM agencies WHERE id::STRING = ANY($1)`, NigerianAgencies).Scan(&n)
	if n != 0 {
		t.Fatalf("%d Nigerian agencies left", n)
	}
	again, err := RemoveTx(ctx, tx, Options{})
	if err != nil || again.String() != "nothing to remove" {
		t.Fatalf("second run: %v %v", again, err)
	}
}
