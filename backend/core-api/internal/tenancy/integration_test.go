package tenancy

// Against a real CockroachDB (CI starts one):
//
//	NSP_TEST_DATABASE_URL=postgresql://root@localhost:26257/defaultdb?sslmode=disable

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"national_security_platform/backend/core-api/internal/db"
)

func TestTenantRegistryKeepsTenantsApart(t *testing.T) {
	adminURL := os.Getenv("NSP_TEST_DATABASE_URL")
	if adminURL == "" {
		t.Skip("NSP_TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	reg := &Registry{Pool: admin, AdminURL: adminURL}
	code := fmt.Sprintf("it%d", time.Now().UnixNano()%1e6)

	created, err := reg.Create(ctx, Tenant{Code: code, Country: "tg", Name: "Togo (test)"}, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Create(ctx, Tenant{Code: code, Country: "TG"}, CreateOptions{}); !errors.Is(err, ErrExists) {
		t.Fatalf("second tenant with the same code: %v", err)
	}
	if created.Tenant.Country != "TG" || !strings.Contains(created.DatabaseURL, "/"+DatabaseName(code)) {
		t.Fatalf("created %+v", created)
	}

	// The tenant's own user builds its schema in its own database...
	os.Setenv("DATABASE_URL", created.DatabaseURL)
	defer os.Setenv("DATABASE_URL", adminURL)
	if err := db.RunMigrations(); err != nil {
		t.Fatalf("migrations as the tenant: %v", err)
	}
	tenant, err := pgxpool.New(ctx, created.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer tenant.Close()
	var n int
	if err := tenant.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		t.Fatalf("the tenant cannot read its own tables: %v", err)
	}
	if _, err := tenant.Exec(ctx, `INSERT INTO users (id, phone_number, role) VALUES (gen_random_uuid(), '+228900000001', 'CITIZEN')`); err != nil {
		t.Fatalf("the tenant cannot write its own tables: %v", err)
	}
	// ...and can reach nothing else: not the administrator's database, not
	// the tenant list.
	for _, q := range []string{`SELECT count(*) FROM defaultdb.public.users`, `SELECT count(*) FROM ` + PlatformDatabase + `.public.tenants`} {
		if err := tenant.QueryRow(ctx, q).Scan(&n); err == nil {
			t.Fatalf("the tenant could run %q", q)
		}
	}

	list, err := reg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range list {
		found = found || x.Code == code
	}
	if !found {
		t.Fatalf("tenant %s not listed: %+v", code, list)
	}
	tenant.Close()
	if err := reg.Remove(ctx, code, "wrong"); err == nil {
		t.Fatal("removed without confirming")
	}
	if err := reg.Remove(ctx, code, code); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Get(ctx, code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed tenant still listed: %v", err)
	}
	var dbs int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM [SHOW DATABASES] WHERE database_name = $1`, DatabaseName(code)).Scan(&dbs); err != nil || dbs != 0 {
		t.Fatalf("the tenant's database is still there (%d, %v)", dbs, err)
	}
}
