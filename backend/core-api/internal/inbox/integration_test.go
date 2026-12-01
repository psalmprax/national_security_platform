package inbox

// Runs against CockroachDB when NSP_TEST_DATABASE_URL is set (CI does).

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
)

func requireDB(t *testing.T) {
	t.Helper()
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
}

func mustExec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := db.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", strings.Fields(sql)[0]+" "+strings.Fields(sql)[2], err)
	}
}

func newUser(t *testing.T, role string) uuid.UUID {
	id := uuid.New()
	mustExec(t, `INSERT INTO users (id, phone_number, role) VALUES ($1, $2, $3)`, id, fmt.Sprintf("+999%d", time.Now().UnixNano()%1e10), role)
	return id
}

func TestInboxMessagesForMissionsAndReports(t *testing.T) {
	requireDB(t)
	ctx := context.Background()

	reporter, officer, commander := newUser(t, "CITIZEN"), newUser(t, "AGENCY_OFFICER"), newUser(t, "TACTICAL_COMMAND")
	var agency uuid.UUID
	if err := db.Pool.QueryRow(ctx, `SELECT id FROM agencies ORDER BY id LIMIT 1`).Scan(&agency); err != nil {
		t.Fatalf("no agency to test with: %v", err)
	}
	mustExec(t, `INSERT INTO agency_personnel (user_id, agency_id, is_active) VALUES ($1, $2, true)`, officer, agency)
	mustExec(t, `INSERT INTO agency_personnel (user_id, agency_id, is_active) VALUES ($1, $2, true)`, commander, agency)
	asset := uuid.New()
	mustExec(t, `INSERT INTO assets (id, agency_id, name, type) VALUES ($1, $2, 'Test patrol', 'PATROL_VEHICLE')`, asset, agency)

	alert := func(typ string) uuid.UUID {
		id := uuid.New()
		mustExec(t, `INSERT INTO alerts (id, user_id, status, priority_class, location, alert_type)
			VALUES ($1, $2, 'PENDING', 'URGENT', ST_SetSRID(ST_MakePoint(3.35, 6.6), 4326), $3)`, id, reporter, typ)
		return id
	}
	mission := func(alertID uuid.UUID) uuid.UUID {
		id := uuid.New()
		mustExec(t, `INSERT INTO missions (id, alert_id, asset_id, commander_id, status, eta_minutes) VALUES ($1, $2, $3, $4, 'ASSIGNED', 12)`,
			id, alertID, asset, commander)
		return id
	}

	var mu sync.Mutex
	pushed := map[string]int{}
	n := &Notifier{Pool: db.Pool, Tenant: "ng", Publish: func(subject string, data []byte) error {
		mu.Lock()
		pushed[subject]++
		mu.Unlock()
		return nil
	}}

	robbery := alert("ROBBERY")
	m1 := mission(robbery)
	n.MissionCreated(ctx, m1, commander)
	n.MissionStatus(ctx, m1, officer, "EN_ROUTE")
	n.MissionStatus(ctx, m1, officer, "ON_SITE")
	n.AlertVerified(ctx, robbery)

	duress := alert("DURESS")
	n.MissionCreated(ctx, mission(duress), commander)
	n.AlertVerified(ctx, duress)

	officerMsgs, err := n.List(ctx, officer, 50, false)
	if err != nil {
		t.Fatal(err)
	}
	// New assignment for the robbery and for the duress report; the
	// officer's own status changes are not echoed back.
	if len(officerMsgs) != 2 || officerMsgs[0].Kind != KindAssignment || !strings.Contains(officerMsgs[0].Body, "Estimated 12 min") {
		t.Fatalf("officer inbox = %+v", officerMsgs)
	}
	commanderMsgs, _ := n.List(ctx, commander, 50, false)
	if len(commanderMsgs) != 2 || commanderMsgs[0].Kind != KindAssignmentUpdate {
		t.Fatalf("commander inbox = %+v (the creator is not told about their own mission, but sees updates)", commanderMsgs)
	}
	reporterMsgs, _ := n.List(ctx, reporter, 50, false)
	var statuses []string
	for _, m := range reporterMsgs {
		statuses = append(statuses, m.Status)
		if *m.AlertID == duress {
			t.Fatal("a duress reporter was sent a message")
		}
		if strings.Contains(m.Body, "PENDING") || m.Kind != KindReportStatus {
			t.Fatalf("reporter message = %+v", m)
		}
	}
	if strings.Join(statuses, ",") != "VERIFIED,RESPONDERS_ON_SITE,HELP_DISPATCHED" {
		t.Fatalf("reporter statuses = %v", statuses)
	}
	if pushed[Subject("ng", reporter)] != 3 || pushed[Subject("ng", officer)] != 2 {
		t.Fatalf("pushes = %v", pushed)
	}

	if err := n.MarkRead(ctx, reporter, reporterMsgs[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := n.MarkRead(ctx, officer, reporterMsgs[1].ID); err != ErrNotFound {
		t.Fatalf("marking another user's message: %v", err)
	}
	unread, _ := n.List(ctx, reporter, 50, true)
	if len(unread) != 2 {
		t.Fatalf("unread = %d, want 2", len(unread))
	}
}
