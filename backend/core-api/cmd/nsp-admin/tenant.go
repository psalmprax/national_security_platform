package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/geo"
	"national_security_platform/backend/core-api/internal/tenancy"
)

func runTenant(args []string) {
	if len(args) < 1 {
		usage()
	}
	sub, args := args[0], args[1:]
	fs := flag.NewFlagSet("tenant "+sub, flag.ExitOnError)
	code := fs.String("code", "", "tenant code, e.g. gh")
	country := fs.String("country", "", "ISO 3166-1 alpha-2 country, e.g. GH")
	name := fs.String("name", "", "display name")
	host := fs.String("host", "", "public host name, e.g. gh.nsp.example.org")
	region := fs.String("region", "", "database region to keep the tenant's data in (multi-region clusters)")
	adminPhone := fs.String("admin-phone", "", "create the tenant's first administrator with this phone number")
	adminName := fs.String("admin-name", "", "the first administrator's full name")
	clearance := fs.String("admin-clearance", "SECRET", "the first administrator's clearance")
	domain := fs.String("domain", "", "render: host names are <code>.<domain>")
	dbHost := fs.String("db-host", "cockroachdb-public.nsp-platform.svc.cluster.local:26257", "render: the shared database service")
	out := fs.String("out", "", "render: directory to write (default infra/shared/tenants/<code>)")
	confirm := fs.String("confirm", "", "remove: repeat the tenant code")
	connectionFile := fs.String("connection-file", "", "write tenant settings to this protected file (default: create a protected temporary file)")
	_ = fs.Parse(args)

	if sub == "render" {
		renderTenant(*code, *country, *name, *host, *domain, *dbHost, *out)
		return
	}

	adminURL := os.Getenv("NSP_PLATFORM_DATABASE_URL")
	if adminURL == "" {
		adminURL = os.Getenv("DATABASE_URL")
	}
	if adminURL == "" {
		log.Fatal("set NSP_PLATFORM_DATABASE_URL (or DATABASE_URL) to a database administrator's connection")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()
	reg := &tenancy.Registry{Pool: pool, AdminURL: adminURL}

	switch sub {
	case "create":
		if c, ok := geo.Lookup(*country); ok && *name == "" {
			*name = c.Name
		}
		created, err := reg.Create(ctx, tenancy.Tenant{Code: *code, Country: *country, Name: *name, Host: *host}, tenancy.CreateOptions{Region: *region})
		if errors.Is(err, tenancy.ErrExists) {
			log.Fatalf("tenant %s exists", *code)
		}
		if err != nil {
			log.Fatalf("creating tenant %s: %v", *code, err)
		}
		t := created.Tenant
		fmt.Printf("tenant %s (%s, %s) created: database %s, user %s\n", t.Code, t.Name, t.Country, t.Database, t.User)
		if created.Insecure {
			fmt.Println("note: the database cluster runs without TLS, so the tenant's user has no password (development only)")
		}
		// The tenant's schema, made as the tenant's own user.
		os.Setenv("DATABASE_URL", created.DatabaseURL)
		if err := db.InitDB(); err != nil {
			log.Fatalf("connecting as the tenant: %v", err)
		}
		if err := db.RunMigrations(); err != nil {
			log.Fatalf("migrations for %s: %v", t.Code, err)
		}
		fmt.Println("schema created")
		if *adminPhone != "" {
			id := createAdmin(ctx, *adminPhone, *adminName, "SYSTEM_ADMIN", *clearance)
			fmt.Printf("first administrator %s created, id %s\n", *adminPhone, id)
		}
		connectionPath, err := writeTenantConnectionFile(*connectionFile, t.Code, t.Country, created.DatabaseURL)
		if err != nil {
			log.Fatalf("writing tenant connection file: %v", err)
		}
		fmt.Printf("Tenant connection settings written to protected file: %s (mode 0600)\n", connectionPath)
		fmt.Println("Transfer it only through the approved secret-management channel and remove local copies after provisioning.")
	case "list":
		list, err := reg.List(ctx)
		if err != nil {
			log.Fatal(err)
		}
		if len(list) == 0 {
			fmt.Println("no tenants")
		}
		for _, t := range list {
			fmt.Printf("%-12s %-3s %-24s %-28s %-14s %s\n", t.Code, t.Country, t.Name, t.Host, t.Database, t.CreatedAt.Format(time.RFC3339))
		}
	case "remove":
		if err := reg.Remove(ctx, *code, *confirm); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("tenant %s removed with all its data\n", *code)
	default:
		usage()
	}
}

func renderTenant(code, country, name, host, domain, dbHost, out string) {
	if c, ok := geo.Lookup(country); ok && name == "" {
		name = c.Name
	}
	if out == "" {
		out = filepath.Join("infra", "shared", "tenants", code)
	}
	files, err := tenancy.Overlay{Tenant: tenancy.Tenant{Code: code, Country: country, Name: name, Host: host},
		BaseDir: "../../../k8s", DBHost: dbHost, Domain: domain}.Files()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		log.Fatal(err)
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(out, n), files[n], 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Println("wrote", filepath.Join(out, n))
	}
	fmt.Printf("next: copy %s to secret.env, fill it in, then kubectl apply -k %s\n", filepath.Join(out, "secret.example.env"), out)
}


// writeTenantConnectionFile writes the generated tenant connection settings
// without including the credential-bearing URL in terminal output.
func writeTenantConnectionFile(path, tenantCode, country, databaseURL string) (string, error) {
	if strings.ContainsAny(databaseURL, "\r\n") {
		return "", errors.New("database URL contains line breaks")
	}

	var file *os.File
	var err error
	if path == "" {
		file, err = os.CreateTemp("", "nsp-tenant-connection-*.env")
	} else {
		file, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	}
	if err != nil {
		return "", fmt.Errorf("create protected connection file: %w", err)
	}

	filePath := file.Name()
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(filePath)
	}
	if err := file.Chmod(0o600); err != nil {
		cleanup()
		return "", errors.New("could not secure connection file permissions")
	}
	if _, err := fmt.Fprintf(file, "NSP_TENANT=%s\nNSP_COUNTRY=%s\nDATABASE_URL=%s\n", tenantCode, country, databaseURL); err != nil {
		cleanup()
		return "", errors.New("could not write connection file")
	}
	if err := file.Sync(); err != nil {
		cleanup()
		return "", errors.New("could not flush connection file")
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(filePath)
		return "", errors.New("could not close connection file")
	}
	return filePath, nil
}
