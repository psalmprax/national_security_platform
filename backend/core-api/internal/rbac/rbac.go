// Package rbac holds the permission catalogue, the built-in roles and a
// short-lived cache of role → permission grants read from the database.
//
// Route guards ask rbac.Has(role, permission). Roles and their grants live in
// the rbac_roles / rbac_role_permissions tables, so roles created or edited in
// the dashboard take effect within CacheTTL without a deploy. If the database
// cannot be read, the built-in defaults below are used so the platform never
// locks everyone out.
package rbac

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Permission is one capability that can be granted to a role.
type Permission struct {
	Name        string `json:"name"`
	Group       string `json:"group"`
	Description string `json:"description"`
}

// Catalogue lists every permission core-api enforces.
var Catalogue = []Permission{
	{"view.strategic", "Workspaces", "Open the strategic overview"},
	{"view.intelligence", "Workspaces", "Open the intelligence workspace"},
	{"view.tactical", "Workspaces", "Open tactical operations"},
	{"view.agency", "Workspaces", "Open the agency portal"},
	{"view.access", "Workspaces", "Open access control"},
	{"view.system", "Workspaces", "Open system status"},

	{"alerts.read", "Alerts", "Read alerts, the live feed and incident context"},
	{"alerts.verify", "Alerts", "Record a verification on an alert"},
	{"alerts.classify", "Alerts", "Change an alert's classification level"},
	{"intelligence.read", "Intelligence", "Read aggregate intelligence indicators and early-warning candidates"},

	{"assets.read", "Fleet", "See all agencies' assets"},
	{"assets.agency", "Fleet", "See own agency's assets only"},
	{"assets.manage", "Fleet", "Register and update assets (own agency's only, unless assets.read is also held)"},
	{"agencies.manage", "Fleet", "Register, edit and remove agencies"},
	{"assets.dispatch", "Fleet", "Mark an asset as dispatched"},

	{"missions.read", "Missions", "See all active missions"},
	{"missions.manage", "Missions", "Create missions and update any mission"},
	{"missions.agency", "Missions", "See and progress own agency's missions"},

	{"tips.read", "Public input", "Read anonymous public tips"},
	{"tips.review", "Public input", "Mark tips credible or dismiss them"},
	{"public_alerts.broadcast", "Public input", "Send public safety alerts"},

	{"exchange.share", "Partners", "Share incidents with partner deployments and handle what partners share"},
	{"exchange.manage", AdministrativeGroup, "Add and remove the partner deployments incidents are shared with"},

	{"sensors.read", "Sensors", "See registered sensors, their state and recent detections"},
	{"sensors.manage", "Sensors", "Register sensors, change their settings and issue their secrets"},

	{"users.manage", "Administration", "Review access requests, change roles and clearances"},
	{"roles.manage", "Administration", "Create and edit roles"},
	{"audit.read", "Administration", "Read the audit log"},
	{"system.read", "Administration", "See service health, network, uplink and scans"},
}

// AdminRole is immutable and always holds every permission.
const AdminRole = "ADMIN"

// Defaults are the built-in roles and the grants they start with. They mirror
// the route guards that existed before permissions were database-driven.
var Defaults = map[string]struct {
	Description string
	Permissions []string
}{
	"SYSTEM_ADMIN": {"Runs the platform: health, scans and infrastructure", []string{
		"view.system", "view.intelligence", "intelligence.read", "alerts.read", "alerts.verify", "assets.read", "assets.manage", "assets.dispatch",
		"missions.read", "missions.manage", "tips.read", "tips.review", "public_alerts.broadcast", "system.read", "agencies.manage",
		"sensors.read", "sensors.manage", "exchange.share", "exchange.manage",
	}},
	"SECURITY_OFFICER": {"Controls who can see what", []string{
		"view.access", "intelligence.read", "alerts.read", "alerts.verify", "alerts.classify", "assets.read", "assets.manage", "assets.dispatch",
		"missions.read", "missions.manage", "tips.read", "public_alerts.broadcast", "users.manage", "roles.manage", "audit.read",
		"agencies.manage", "exchange.share", "exchange.manage",
	}},
	"CYBER_ANALYST": {"Triages and corroborates incoming reports", []string{
		"view.intelligence", "intelligence.read", "alerts.read", "tips.read", "tips.review", "public_alerts.broadcast", "exchange.share",
	}},
	"STRATEGIC_PLANNER": {"National picture, trends and reporting", []string{
		"view.strategic", "intelligence.read", "alerts.read", "tips.read", "public_alerts.broadcast",
	}},
	"TACTICAL_COMMAND": {"Coordinates assets and missions", []string{
		"view.tactical", "alerts.read", "alerts.verify", "assets.read", "assets.manage", "assets.dispatch",
		"missions.read", "missions.manage", "tips.read", "tips.review", "public_alerts.broadcast", "sensors.read", "exchange.share",
	}},
	"AGENCY_OFFICER": {"Runs one agency's fleet and missions", []string{
		"view.agency", "alerts.read", "alerts.verify", "assets.agency", "assets.manage", "assets.dispatch", "missions.agency", "tips.read",
	}},
	"TRADITIONAL_RULER": {"Reports incidents from the mobile app", nil},
	"GOVT_OFFICIAL":     {"Reports incidents from the mobile app", nil},
	"CITIZEN":           {"Reports incidents from the mobile app", nil},
}

// CacheTTL bounds how long a role change takes to reach every request.
const CacheTTL = 30 * time.Second

var (
	ErrInvalidName         = errors.New("role names use 3–40 upper-case letters, digits or underscores and start with a letter")
	ErrUnknownPerm         = errors.New("unknown permission")
	ErrImmutable           = errors.New("the ADMIN role cannot be changed")
	ErrSystemRole          = errors.New("built-in roles cannot be deleted")
	ErrExists              = errors.New("a role with that name already exists")
	ErrNotFound            = errors.New("role not found")
	ErrInUse               = errors.New("role is assigned to users; reassign them first")
	ErrPrivilegeEscalation = errors.New("you cannot grant administrative permissions you do not hold yourself")
)

var nameRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,39}$`)

var catalogueSet = func() map[string]bool {
	m := make(map[string]bool, len(Catalogue))
	for _, p := range Catalogue {
		m[p.Name] = true
	}
	return m
}()

// ValidName reports whether s is an acceptable role name.
func ValidName(s string) bool { return nameRe.MatchString(s) }

// ValidatePermissions checks every permission exists and returns them sorted and de-duplicated.
func ValidatePermissions(perms []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		if !catalogueSet[p] {
			return nil, fmt.Errorf("%w: %s", ErrUnknownPerm, p)
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, nil
}

// HasAnyWorkspace reports whether role can open at least one dashboard
// workspace (any view.* permission). ADMIN always can.
func HasAnyWorkspace(ctx context.Context, role string) bool {
	if role == AdminRole {
		return true
	}
	for p := range PermissionSet(ctx, role) {
		if strings.HasPrefix(p, "view.") {
			return true
		}
	}
	return false
}

// AdministrativeGroup is the catalogue group whose permissions control access
// itself. They can only be passed on by someone who already holds them.
const AdministrativeGroup = "Administration"

// IsAdministrative reports whether perm belongs to the administrative group.
func IsAdministrative(perm string) bool {
	for _, p := range Catalogue {
		if p.Name == perm {
			return p.Group == AdministrativeGroup
		}
	}
	return false
}

// Grantable reports whether someone holding `have` may hand out `want`.
//
// Operational permissions (workspaces, alerts, fleet, missions, public input)
// may be granted by anyone the route already allows to manage users or roles,
// so an access officer can staff every operational role without holding
// those powers personally. Administrative permissions can only be passed on
// by a holder, which keeps the admin tier from spreading. Self-service changes
// are refused separately, so this cannot be used to raise one's own access.
func Grantable(want []string, have map[string]bool) bool {
	for _, p := range want {
		if IsAdministrative(p) && !have[p] {
			return false
		}
	}
	return true
}

// Subset reports whether every permission in want is held in have.
func Subset(want []string, have map[string]bool) bool {
	for _, p := range want {
		if !have[p] {
			return false
		}
	}
	return true
}

// ---------------- cache ----------------

type cache struct {
	mu       sync.RWMutex
	grants   map[string]map[string]bool
	loadedAt time.Time
	pool     *pgxpool.Pool
}

var c = &cache{}

// Init wires the cache to the database pool.
func Init(pool *pgxpool.Pool) { c.mu.Lock(); c.pool = pool; c.loadedAt = time.Time{}; c.mu.Unlock() }

// Invalidate forces the next lookup to reload from the database.
func Invalidate() { c.mu.Lock(); c.loadedAt = time.Time{}; c.mu.Unlock() }

func defaultGrants() map[string]map[string]bool {
	g := map[string]map[string]bool{}
	for role, d := range Defaults {
		g[role] = map[string]bool{}
		for _, p := range d.Permissions {
			g[role][p] = true
		}
	}
	return g
}

func (c *cache) get(ctx context.Context) map[string]map[string]bool {
	c.mu.RLock()
	fresh := c.grants != nil && time.Since(c.loadedAt) < CacheTTL
	grants := c.grants
	c.mu.RUnlock()
	if fresh {
		return grants
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.grants != nil && time.Since(c.loadedAt) < CacheTTL {
		return c.grants
	}
	loaded, err := load(ctx, c.pool)
	if err != nil {
		if c.grants == nil {
			log.Printf("rbac: using built-in role defaults (%v)", err)
			c.grants = defaultGrants()
		}
		// Keep serving the last good copy; retry after a short back-off.
		c.loadedAt = time.Now().Add(-CacheTTL + 5*time.Second)
		return c.grants
	}
	c.grants = loaded
	c.loadedAt = time.Now()
	return c.grants
}

func load(ctx context.Context, pool *pgxpool.Pool) (map[string]map[string]bool, error) {
	if pool == nil {
		return nil, errors.New("database not initialised")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := pool.Query(ctx, `SELECT r.name, rp.permission FROM rbac_roles r LEFT JOIN rbac_role_permissions rp ON rp.role_name = r.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	g := map[string]map[string]bool{}
	for rows.Next() {
		var role string
		var perm *string
		if err := rows.Scan(&role, &perm); err != nil {
			return nil, err
		}
		if g[role] == nil {
			g[role] = map[string]bool{}
		}
		if perm != nil {
			g[role][*perm] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(g) == 0 {
		return nil, errors.New("no roles defined")
	}
	return g, nil
}

// Has reports whether role holds permission. ADMIN holds everything.
func Has(ctx context.Context, role, permission string) bool {
	if role == AdminRole {
		return true
	}
	return c.get(ctx)[role][permission]
}

// PermissionsOf returns the permissions a role holds, sorted.
func PermissionsOf(ctx context.Context, role string) []string {
	if role == AdminRole {
		all := make([]string, 0, len(Catalogue))
		for _, p := range Catalogue {
			all = append(all, p.Name)
		}
		return all
	}
	grants := c.get(ctx)[role]
	out := make([]string, 0, len(grants))
	for p := range grants {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// PermissionSet is PermissionsOf as a lookup map.
func PermissionSet(ctx context.Context, role string) map[string]bool {
	set := map[string]bool{}
	for _, p := range PermissionsOf(ctx, role) {
		set[p] = true
	}
	return set
}

// RoleExists reports whether a role is defined (built-in or custom).
func RoleExists(ctx context.Context, role string) bool {
	if role == AdminRole {
		return true
	}
	_, ok := c.get(ctx)[role]
	return ok
}

// ---------------- persistence ----------------

// Role is a role definition with its grants and how many users hold it.
type Role struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsSystem    bool      `json:"is_system"`
	Immutable   bool      `json:"immutable"`
	Permissions []string  `json:"permissions"`
	UserCount   int       `json:"user_count"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// EnsureSystemRoles creates any missing built-in role with its default grants.
// Existing roles are left untouched so administrators' edits survive restarts.
func EnsureSystemRoles(ctx context.Context, pool *pgxpool.Pool) error {
	if pool == nil {
		return errors.New("database not initialised")
	}
	roles := map[string]struct {
		Description string
		Permissions []string
	}{AdminRole: {"Full control of the platform", nil}}
	for k, v := range Defaults {
		roles[k] = v
	}
	for name, d := range roles {
		tag, err := pool.Exec(ctx, `INSERT INTO rbac_roles (name, description, is_system) VALUES ($1, $2, true) ON CONFLICT (name) DO NOTHING`, name, d.Description)
		if err != nil {
			return fmt.Errorf("seed role %s: %w", name, err)
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		for _, p := range d.Permissions {
			if _, err := pool.Exec(ctx, `INSERT INTO rbac_role_permissions (role_name, permission) VALUES ($1, $2) ON CONFLICT DO NOTHING`, name, p); err != nil {
				return fmt.Errorf("seed grant %s/%s: %w", name, p, err)
			}
		}
	}
	Invalidate()
	return nil
}

// ListRoles returns every role with its grants and user count.
func ListRoles(ctx context.Context, pool *pgxpool.Pool) ([]Role, error) {
	rows, err := pool.Query(ctx, `
		SELECT r.name, r.description, r.is_system, r.updated_at,
		       COALESCE(array_agg(rp.permission ORDER BY rp.permission) FILTER (WHERE rp.permission IS NOT NULL), ARRAY[]::STRING[]),
		       (SELECT count(*) FROM users u WHERE u.role = r.name)
		FROM rbac_roles r
		LEFT JOIN rbac_role_permissions rp ON rp.role_name = r.name
		GROUP BY r.name, r.description, r.is_system, r.updated_at
		ORDER BY r.is_system DESC, r.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Role
	for rows.Next() {
		var r Role
		if err := rows.Scan(&r.Name, &r.Description, &r.IsSystem, &r.UpdatedAt, &r.Permissions, &r.UserCount); err != nil {
			return nil, err
		}
		if r.Name == AdminRole {
			r.Immutable = true
			r.Permissions = PermissionsOf(ctx, AdminRole)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecordFunc writes an audit entry inside the transaction that changes a role,
// so the change and its record commit together.
type RecordFunc func(ctx context.Context, tx pgx.Tx) error

// SaveRole creates (create=true) or replaces the description and grants of a
// role. record, if set, runs inside the same transaction before commit.
func SaveRole(ctx context.Context, pool *pgxpool.Pool, name, description string, perms []string, create bool, actor *string, record RecordFunc) error {
	if name == AdminRole {
		return ErrImmutable
	}
	if !ValidName(name) {
		return ErrInvalidName
	}
	perms, err := ValidatePermissions(perms)
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if create {
		tag, err := tx.Exec(ctx, `INSERT INTO rbac_roles (name, description, is_system, created_by) VALUES ($1, $2, false, $3) ON CONFLICT (name) DO NOTHING`, name, description, actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrExists
		}
	} else {
		tag, err := tx.Exec(ctx, `UPDATE rbac_roles SET description = $2, updated_at = now() WHERE name = $1`, name, description)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rbac_role_permissions WHERE role_name = $1`, name); err != nil {
			return err
		}
	}
	for _, p := range perms {
		if _, err := tx.Exec(ctx, `INSERT INTO rbac_role_permissions (role_name, permission) VALUES ($1, $2)`, name, p); err != nil {
			return err
		}
	}
	if record != nil {
		if err := record(ctx, tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	Invalidate()
	return nil
}

// DeleteRole removes a custom role that no user holds.
// The checks and the delete run in one (serializable) transaction, so a user
// cannot be given the role between the in-use check and the delete.
func DeleteRole(ctx context.Context, pool *pgxpool.Pool, name string, record RecordFunc) error {
	if name == AdminRole {
		return ErrImmutable
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var isSystem bool
	if err := tx.QueryRow(ctx, `SELECT is_system FROM rbac_roles WHERE name = $1`, name).Scan(&isSystem); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if isSystem {
		return ErrSystemRole
	}
	var users int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = $1`, name).Scan(&users); err != nil {
		return err
	}
	if users > 0 {
		return ErrInUse
	}
	if _, err := tx.Exec(ctx, `DELETE FROM rbac_roles WHERE name = $1`, name); err != nil {
		return err
	}
	if record != nil {
		if err := record(ctx, tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	Invalidate()
	return nil
}
