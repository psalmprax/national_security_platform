// Package demodata removes the demonstration data that early migrations
// seed into every database: Nigerian test accounts (with a public default
// password), their incidents and devices, test agencies and their assets,
// and simulation points. A deployment runs it once before go-live.
//
// Accounts are not deleted but closed: they stay referenced by the audit
// log and the evidence ledger, whose hash chains must not be broken.
// Everything else is deleted together with the rows that depend on it.
package demodata

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Users are the seeded demo accounts (migrations 000008, 000009, 000027).
var Users = []string{
	"00000000-0000-0000-0000-000000000001",
	"00000000-0000-0000-0000-000000000002",
	"00000000-0000-0000-0000-000000000003",
	"00000000-0000-0000-0000-000000000004",
	"00000000-0000-0000-0000-000000000005",
	"00000000-0000-0000-0000-000000000105",
	"00000000-0000-0000-0000-000000000106",
	"550e8400-e29b-41d4-a716-446655440000",
	"660e8400-e29b-41d4-a716-446655440001",
	"770e8400-e29b-41d4-a716-446655440002",
	"880e8400-e29b-41d4-a716-446655440003",
}

// Alerts are the seeded demo incidents (migrations 000013, 000017); any
// other incident filed by a demo account goes too.
var Alerts = []string{
	"4b23dadc-da14-4eb4-9944-55b2a1c31d3f",
	"5c34ebe1-eb25-5fc5-0055-66c3b2d42e40",
	"6d45fcf2-fc36-6fd6-1166-77d4c3e53f51",
	"a1b2c3d4-1111-4222-8333-444455556666",
	"a7b8c9d0-7777-4888-8999-000011112222",
	"b2c3d4e5-2222-4333-8444-555566667777",
	"b8c9d0e1-8888-4999-9000-111122223333",
	"c3d4e5f6-3333-4444-8555-666677778888",
	"c9d0e1f2-9999-4000-9111-222233334444",
	"d0e1f2a3-0000-4111-9222-333344445555",
	"d4e5f6a7-4444-4555-8666-777788889999",
	"e5f6a7b8-5555-4666-8777-888899990000",
	"f6a7b8c9-6666-4777-8888-999900001111",
}

// TestAgencies are the made-up agencies of migration 000010 (with their
// demo assets).
var TestAgencies = []string{
	"a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11",
	"b1eebc99-9c0b-4ef8-bb6d-6bb9bd380a12",
	"c2eebc99-9c0b-4ef8-bb6d-6bb9bd380a13",
	"d3eebc99-9c0b-4ef8-bb6d-6bb9bd380a14",
}

// NigerianAgencies are Nigeria's national agencies seeded by migration
// 000031 for incident routing: real for a Nigerian deployment, wrong for
// any other, so they are only removed when asked.
var NigerianAgencies = []string{
	"11111111-1111-1111-1111-111111111111",
	"22222222-2222-2222-2222-222222222222",
	"33333333-3333-3333-3333-333333333333",
	"44444444-4444-4444-4444-444444444444",
	"55555555-5555-5555-5555-555555555555",
}

// Options choose what to remove.
type Options struct {
	NigerianAgencies bool // also remove Nigeria's seeded national agencies
	DryRun           bool // count only, change nothing
}

// Report counts what was (or would be) removed, by table.
type Report map[string]int64

func (r Report) String() string {
	var parts []string
	for _, t := range sortedKeys(r) {
		if r[t] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", t, r[t]))
		}
	}
	if len(parts) == 0 {
		return "nothing to remove"
	}
	return strings.Join(parts, ", ")
}

// Remove takes the demo data out in one transaction.
func Remove(ctx context.Context, pool *pgxpool.Pool, opt Options) (Report, error) {
	var rep Report
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var err error
		if rep, err = RemoveTx(ctx, tx, opt); err != nil {
			return err
		}
		if opt.DryRun {
			return errDryRun // roll back: count only
		}
		return nil
	})
	if err == errDryRun {
		err = nil
	}
	return rep, err
}

// RemoveTx does the work of Remove inside the caller's transaction.
func RemoveTx(ctx context.Context, tx pgx.Tx, opt Options) (Report, error) {
	rep := Report{}
	refs, err := foreignKeys(ctx, tx)
	if err != nil {
		return rep, err
	}
	del := func(table, where string, args ...any) error {
		return deleteCascading(ctx, tx, refs, rep, table, where, args, 0)
	}
	users := Users
	// Incidents by demo accounts, and the seeded ones.
	if err := del("alerts", "user_id::STRING = ANY($1) OR id::STRING = ANY($2)", users, Alerts); err != nil {
		return rep, err
	}
	if err := del("devices", "user_id::STRING = ANY($1)", users); err != nil {
		return rep, err
	}
	if exists, _ := tableExists(ctx, tx, "mock_data_points"); exists {
		if err := del("mock_data_points", "true"); err != nil {
			return rep, err
		}
	}
	agencies := TestAgencies
	if opt.NigerianAgencies {
		agencies = append(append([]string{}, TestAgencies...), NigerianAgencies...)
	}
	if err := del("assets", "agency_id::STRING = ANY($1)", agencies); err != nil {
		return rep, err
	}
	if err := del("agencies", "id::STRING = ANY($1)", agencies); err != nil {
		return rep, err
	}
	// Close the demo accounts: no password, no sign-in, no identity.
	tag, err := tx.Exec(ctx, `
		UPDATE users SET status = 'REMOVED', password_hash = NULL, nin = NULL, email = NULL,
		       full_name = 'Removed demo account', phone_number = 'removed:' || id::STRING,
		       clearance_level = 'UNCLASSIFIED'
		 WHERE id::STRING = ANY($1) AND status <> 'REMOVED'`, users)
	if err != nil {
		return rep, fmt.Errorf("closing demo accounts: %w", err)
	}
	rep["users closed"] += tag.RowsAffected()
	return rep, nil
}

var errDryRun = fmt.Errorf("dry run")

type fk struct {
	child, childCol, parentCol string
	setNull                    bool // ON DELETE SET NULL: the referring row stays
}

// foreignKeys maps each table to the foreign keys that point at it.
func foreignKeys(ctx context.Context, tx pgx.Tx) (map[string][]fk, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT kcu.table_name, kcu.column_name, ccu.table_name, ccu.column_name, COALESCE(rc.delete_rule, '')
		  FROM information_schema.table_constraints tc
		  JOIN information_schema.key_column_usage kcu
		    ON kcu.constraint_name = tc.constraint_name AND kcu.table_name = tc.table_name AND kcu.table_schema = tc.table_schema
		  JOIN information_schema.constraint_column_usage ccu
		    ON ccu.constraint_name = tc.constraint_name AND ccu.table_schema = tc.table_schema
		  LEFT JOIN information_schema.referential_constraints rc
		    ON rc.constraint_name = tc.constraint_name AND rc.constraint_schema = tc.table_schema
		 WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_schema = 'public'`)
	if err != nil {
		return nil, fmt.Errorf("reading foreign keys: %w", err)
	}
	defer rows.Close()
	out := map[string][]fk{}
	for rows.Next() {
		var child, childCol, parent, parentCol, rule string
		if err := rows.Scan(&child, &childCol, &parent, &parentCol, &rule); err != nil {
			return nil, err
		}
		out[parent] = append(out[parent], fk{child, childCol, parentCol, strings.EqualFold(rule, "SET NULL")})
	}
	return out, rows.Err()
}

// deleteCascading deletes rows and, first, every row that refers to them
// (through foreign keys), however deep. A reference declared ON DELETE SET
// NULL, from users (kept, see above) or from a table to itself is cleared
// instead, so the referring row stays.
func deleteCascading(ctx context.Context, tx pgx.Tx, refs map[string][]fk, rep Report, table, where string, args []any, depth int) error {
	if depth > 8 {
		return fmt.Errorf("references nest too deep at %s", table)
	}
	for _, r := range refs[table] {
		sub := fmt.Sprintf("%s IN (SELECT %s FROM %s WHERE %s)", quote(r.childCol), quote(r.parentCol), quote(table), where)
		if r.setNull || r.child == table || r.child == "users" {
			if _, err := tx.Exec(ctx, fmt.Sprintf("UPDATE %s SET %s = NULL WHERE %s", quote(r.child), quote(r.childCol), sub), args...); err != nil {
				return fmt.Errorf("clearing %s.%s: %w", r.child, r.childCol, err)
			}
			continue
		}
		if err := deleteCascading(ctx, tx, refs, rep, r.child, sub, args, depth+1); err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE %s", quote(table), where), args...)
	if err != nil {
		return fmt.Errorf("removing from %s: %w", table, err)
	}
	rep[table] += tag.RowsAffected()
	return nil
}

func tableExists(ctx context.Context, tx pgx.Tx, table string) (bool, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1`, table).Scan(&n)
	return n > 0, err
}

func quote(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func sortedKeys(r Report) []string {
	keys := make([]string, 0, len(r))
	for k := range r {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
