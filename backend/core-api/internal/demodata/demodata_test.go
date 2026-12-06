package demodata

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var uuidRE = regexp.MustCompile(`'([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})'`)

// idsIn collects the IDs a seed migration writes into one table.
func idsIn(t *testing.T, file, table string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "db", "migrations", file))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, stmt := range strings.Split(string(raw), ";") {
		if !strings.Contains(stmt, "INSERT INTO "+table+" ") && !strings.Contains(stmt, "INSERT INTO "+table+"\n") && !strings.Contains(stmt, "INSERT INTO "+table+"(") {
			continue
		}
		for _, m := range uuidRE.FindAllStringSubmatch(stmt, -1) {
			seen[m[1]] = true
		}
	}
	var out []string
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func covers(t *testing.T, what string, list []string, want []string) {
	t.Helper()
	have := map[string]bool{}
	for _, id := range list {
		have[id] = true
	}
	for _, id := range want {
		if !have[id] {
			t.Errorf("%s: seeded %s is not in the removal list", what, id)
		}
	}
}

// The lists must keep up with the seed migrations.
func TestListsMatchTheSeedMigrations(t *testing.T) {
	var users []string
	for _, f := range []string{"000008_rbac_roles.up.sql", "000009_test_data.up.sql", "000027_dynamic_access_control.up.sql"} {
		users = append(users, idsIn(t, f, "users")...)
	}
	if len(users) < 10 {
		t.Fatalf("found only %d seeded users", len(users))
	}
	covers(t, "users", Users, users)
	var alerts []string
	for _, f := range []string{"000013_simulation_data.up.sql", "000017_classified_alerts.up.sql"} {
		alerts = append(alerts, idsIn(t, f, "alerts")...)
	}
	covers(t, "alerts", Alerts, alerts)
	covers(t, "test agencies", TestAgencies, idsIn(t, "000010_test_agencies.up.sql", "agencies"))
	covers(t, "Nigerian agencies", NigerianAgencies, idsIn(t, "000031_agency_rbac.up.sql", "agencies"))
}

func TestReport(t *testing.T) {
	if (Report{}).String() != "nothing to remove" {
		t.Fatal("empty report")
	}
	if got := (Report{"users closed": 2, "alerts": 13, "devices": 0}).String(); got != "alerts 13, users closed 2" {
		t.Fatalf("report %q", got)
	}
}
