// Package tenancy runs several countries or organisations on one shared
// installation. Each tenant gets its own database in the shared CockroachDB
// cluster, with its own SQL user that can reach nothing else, and its own
// core-api, message broker and namespace (infra/k8s/shared). Shared are the
// cluster, the database cluster, the ingress and monitoring.
//
// Separating tenants by database rather than by a tenant column means a
// query can never return another tenant's rows, whatever it forgets to
// filter; each tenant can be backed up, exported, restored or deleted on
// its own; and, on a multi-region cluster, each tenant's data can be kept
// in its own region (data residency).
package tenancy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Tenant is one country or organisation on the shared installation.
type Tenant struct {
	Code      string    `json:"code"`    // e.g. gh, tg, ngo-medics
	Country   string    `json:"country"` // ISO 3166-1 alpha-2 its map and areas follow
	Name      string    `json:"name"`
	Host      string    `json:"host"`             // public host name, e.g. gh.nsp.example.org
	Region    string    `json:"region,omitempty"` // database region, when pinned
	Database  string    `json:"database"`
	User      string    `json:"user"`
	CreatedAt time.Time `json:"created_at"`
}

var codeRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,15}$`)

// ValidCode reports whether code can name a tenant (it also becomes the
// NSP_TENANT of the tenant's deployment and its MQTT topic prefix).
func ValidCode(code string) bool { return codeRe.MatchString(code) && !strings.HasSuffix(code, "-") }

// DatabaseName is the tenant's database and SQL user name.
func DatabaseName(code string) string { return "nsp_" + strings.ReplaceAll(code, "-", "_") }

// PlatformDatabase holds the list of tenants.
const PlatformDatabase = "nsp_platform"

// ErrExists is returned when the tenant code is taken.
var ErrExists = errors.New("a tenant with that code exists")

// ErrNotFound is returned for an unknown tenant.
var ErrNotFound = errors.New("no tenant with that code")

// TenantURL is the connection string for a tenant: the administrator's
// URL with the tenant's database and user. Client certificates in the
// administrator's URL belong to the administrator and are dropped; the
// tenant signs in with its password over the same verified TLS.
func TenantURL(adminURL, database, user, password string) (string, error) {
	u, err := url.Parse(adminURL)
	if err != nil {
		return "", err
	}
	if password != "" {
		u.User = url.UserPassword(user, password)
	} else {
		u.User = url.User(user)
	}
	u.Path = "/" + database
	q := u.Query()
	q.Del("sslcert")
	q.Del("sslkey")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Registry creates and lists tenants, connected as a database administrator.
type Registry struct {
	Pool     *pgxpool.Pool
	AdminURL string
}

// Ensure creates the platform database and its tenant list.
func (r *Registry) Ensure(ctx context.Context) error {
	if _, err := r.Pool.Exec(ctx, `CREATE DATABASE IF NOT EXISTS `+PlatformDatabase); err != nil {
		return fmt.Errorf("platform database: %w", err)
	}
	_, err := r.Pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS `+PlatformDatabase+`.public.tenants (
		code STRING PRIMARY KEY,
		country STRING NOT NULL,
		name STRING NOT NULL,
		host STRING NOT NULL DEFAULT '',
		region STRING NOT NULL DEFAULT '',
		database_name STRING NOT NULL UNIQUE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`)
	return err
}

func ident(s string) string { return pgx.Identifier{s}.Sanitize() }

// CreateOptions are the choices made when creating a tenant.
type CreateOptions struct {
	// Region pins the tenant's data to one region of a multi-region
	// cluster (ALTER DATABASE … SET PRIMARY REGION).
	Region string
}

// Created is a new tenant and how its deployment reaches its database.
type Created struct {
	Tenant      Tenant
	DatabaseURL string
	// Insecure is set when the cluster runs without TLS (development):
	// the tenant's user then has no password.
	Insecure bool
}

// Create makes the tenant's database and SQL user and records the tenant.
// The user owns its database and nothing else.
func (r *Registry) Create(ctx context.Context, t Tenant, opt CreateOptions) (*Created, error) {
	if !ValidCode(t.Code) {
		return nil, fmt.Errorf("tenant code must be 2–16 lower-case letters, digits or '-', starting with a letter")
	}
	if len(t.Country) != 2 {
		return nil, fmt.Errorf("country must be an ISO 3166-1 alpha-2 code such as GH")
	}
	t.Country = strings.ToUpper(t.Country)
	if strings.TrimSpace(t.Name) == "" {
		t.Name = t.Code
	}
	if err := r.Ensure(ctx); err != nil {
		return nil, err
	}
	t.Database, t.User = DatabaseName(t.Code), DatabaseName(t.Code)
	var n int
	if err := r.Pool.QueryRow(ctx, `SELECT count(*) FROM `+PlatformDatabase+`.public.tenants WHERE code = $1`, t.Code).Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, ErrExists
	}
	pw := make([]byte, 24)
	if _, err := rand.Read(pw); err != nil {
		return nil, err
	}
	// The password is ours (hex), so it can be written into the statement.
	password := hex.EncodeToString(pw)
	out := &Created{}
	if _, err := r.Pool.Exec(ctx, `CREATE USER IF NOT EXISTS `+ident(t.User)); err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}
	if _, err := r.Pool.Exec(ctx, `ALTER USER `+ident(t.User)+` WITH PASSWORD '`+password+`'`); err != nil {
		if !strings.Contains(err.Error(), "insecure mode") {
			return nil, fmt.Errorf("set password: %w", err)
		}
		password, out.Insecure = "", true // development cluster without TLS
	}
	stmts := []string{
		`CREATE DATABASE ` + ident(t.Database),
		`ALTER DATABASE ` + ident(t.Database) + ` OWNER TO ` + ident(t.User),
		`GRANT ALL ON DATABASE ` + ident(t.Database) + ` TO ` + ident(t.User),
		`GRANT ALL ON SCHEMA ` + ident(t.Database) + `.public TO ` + ident(t.User),
	}
	if opt.Region != "" {
		stmts = append(stmts, `ALTER DATABASE `+ident(t.Database)+` SET PRIMARY REGION `+ident(opt.Region))
		t.Region = opt.Region
	}
	for _, s := range stmts {
		if _, err := r.Pool.Exec(ctx, s); err != nil {
			return nil, fmt.Errorf("%s: %w", strings.Join(strings.Fields(s)[:2], " "), err)
		}
	}
	if err := r.Pool.QueryRow(ctx, `INSERT INTO `+PlatformDatabase+`.public.tenants (code, country, name, host, region, database_name)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at`, t.Code, t.Country, t.Name, t.Host, t.Region, t.Database).Scan(&t.CreatedAt); err != nil {
		return nil, err
	}
	u, err := TenantURL(r.AdminURL, t.Database, t.User, password)
	if err != nil {
		return nil, err
	}
	out.Tenant, out.DatabaseURL = t, u
	return out, nil
}

// List returns every tenant.
func (r *Registry) List(ctx context.Context) ([]Tenant, error) {
	if err := r.Ensure(ctx); err != nil {
		return nil, err
	}
	rows, err := r.Pool.Query(ctx, `SELECT code, country, name, host, region, database_name, created_at FROM `+PlatformDatabase+`.public.tenants ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tenant
	for rows.Next() {
		var t Tenant
		if err := rows.Scan(&t.Code, &t.Country, &t.Name, &t.Host, &t.Region, &t.Database, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.User = t.Database
		out = append(out, t)
	}
	return out, rows.Err()
}

// Get returns one tenant.
func (r *Registry) Get(ctx context.Context, code string) (*Tenant, error) {
	list, err := r.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range list {
		if t.Code == code {
			return &t, nil
		}
	}
	return nil, ErrNotFound
}

// Remove deletes a tenant: its database, everything in it, and its user.
// confirm must repeat the code.
func (r *Registry) Remove(ctx context.Context, code, confirm string) error {
	if code != confirm {
		return fmt.Errorf("to remove tenant %q and all its data, confirm with its code", code)
	}
	t, err := r.Get(ctx, code)
	if err != nil {
		return err
	}
	for _, s := range []string{
		`DROP DATABASE IF EXISTS ` + ident(t.Database) + ` CASCADE`,
		`DROP USER IF EXISTS ` + ident(t.User),
	} {
		if _, err := r.Pool.Exec(ctx, s); err != nil {
			return err
		}
	}
	_, err = r.Pool.Exec(ctx, `DELETE FROM `+PlatformDatabase+`.public.tenants WHERE code = $1`, code)
	return err
}
