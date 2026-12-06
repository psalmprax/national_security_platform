package db

import (
  "io/fs"
  "strings"
  "testing"
)

func TestSplitStatements(t *testing.T) {
  in := `-- header; with a semicolon in a comment
CREATE TABLE a (x STRING DEFAULT 'semi;colon', "odd;name" INT);
/* block; comment */
INSERT INTO a (x) VALUES ('it''s; fine');
CREATE FUNCTION f() RETURNS INT AS $$ SELECT 1; $$ LANGUAGE SQL;
CREATE FUNCTION g() RETURNS INT AS $body$ SELECT 2; $body$ LANGUAGE SQL;
SELECT $1::INT;
-- trailing comment only;
`
  got := SplitStatements(in)
  want := []string{
    "-- header; with a semicolon in a comment\nCREATE TABLE a (x STRING DEFAULT 'semi;colon', \"odd;name\" INT)",
    "/* block; comment */\nINSERT INTO a (x) VALUES ('it''s; fine')",
    "CREATE FUNCTION f() RETURNS INT AS $$ SELECT 1; $$ LANGUAGE SQL",
    "CREATE FUNCTION g() RETURNS INT AS $body$ SELECT 2; $body$ LANGUAGE SQL",
    "SELECT $1::INT",
  }
  if len(got) != len(want) { t.Fatalf("got %d statements: %q", len(got), got) }
  for i := range want {
    if got[i] != want[i] { t.Errorf("statement %d:\n got %q\nwant %q", i, got[i], want[i]) }
  }
}

func TestEmbeddedMigrationsSplitCleanly(t *testing.T) {
  files, err := fs.Glob(migrationFiles, "migrations/*.sql")
  if err != nil || len(files) == 0 { t.Fatalf("no migrations: %v", err) }
  total := 0
  for _, f := range files {
    b, _ := migrationFiles.ReadFile(f)
    stmts := SplitStatements(string(b))
    raw := strings.Count(stripComments(string(b)), ";")
    if len(stmts) == 0 && strings.Contains(f, ".up.") { t.Errorf("%s: no statements", f) }
    if len(stmts) > raw+1 { t.Errorf("%s: %d statements from %d semicolons", f, len(stmts), raw) }
    total += len(stmts)
  }
  t.Logf("%d files, %d statements", len(files), total)
}

func stripComments(s string) string {
  var b strings.Builder
  for _, line := range strings.Split(s, "\n") {
    if i := strings.Index(line, "--"); i >= 0 { line = line[:i] }
    b.WriteString(line + "\n")
  }
  return b.String()
}

func TestLegacyFixtureQuarantineIsScoped(t *testing.T) {
  b, err := migrationFiles.ReadFile("migrations/000049_quarantine_legacy_demo_fixtures.up.sql")
  if err != nil { t.Fatalf("read fixture quarantine migration: %v", err) }
  sql := strings.ToLower(stripComments(string(b)))
  required := []string{
    "where phone_number in",
    "set status = 'rejected', password_hash = null",
    "where user_id in",
    "where hwid in",
    "where alert_id in",
    "delete from media_attachments",
    "delete from missions",
    "where (agency_id, name) in",
  }
  for _, fragment := range required {
    if !strings.Contains(sql, fragment) { t.Errorf("missing scoped predicate %q", fragment) }
  }
  forbidden := []string{"delete from assets;", "delete from users;", "truncate ", "drop table"}
  for _, fragment := range forbidden {
    if strings.Contains(sql, fragment) { t.Errorf("unsafe unscoped operation %q", fragment) }
  }
}

func TestAllNewMigrationsAvoidUnboundedDestructiveStatements(t *testing.T) {
  files, err := migrationFiles.ReadDir("migrations")
  if err != nil { t.Fatal(err) }
  for _, entry := range files {
    name := entry.Name()
    if (!strings.HasPrefix(name, "000049_") && !strings.HasPrefix(name, "000050_") && !strings.HasPrefix(name, "000051_")) || !strings.HasSuffix(name, ".sql") { continue }
    b, err := migrationFiles.ReadFile("migrations/" + name)
    if err != nil { t.Fatal(err) }
    sql := strings.ToLower(stripComments(string(b)))
    for _, fragment := range []string{"delete from assets;", "delete from users;", "truncate "} {
      if strings.Contains(sql, fragment) { t.Errorf("%s contains unbounded destructive statement %q", name, fragment) }
    }
  }
}

func TestSignedEvidenceMigrationKeepsLegacyRowsExplicitlyUnsigned(t *testing.T) {
  b, err := migrationFiles.ReadFile("migrations/000050_signed_evidence_chain.up.sql")
  if err != nil { t.Fatalf("read signed evidence migration: %v", err) }
  sql := strings.ToLower(stripComments(string(b)))
  required := []string{
    "add column if not exists sequence int8",
    "add column if not exists record_hash string",
    "add column if not exists signature string",
    "add column if not exists key_id string",
    "integrity_version int not null default 0",
    "row_number() over (order by created_at asc, id asc)",
    "create table if not exists evidence_chain_state",
    "create table if not exists evidence_signing_keys",
    "legacy_anchor",
    "on conflict (chain_id) do nothing",
  }
  for _, fragment := range required {
    if !strings.Contains(sql, fragment) { t.Errorf("signed evidence migration missing %q", fragment) }
  }
  if strings.Contains(sql, "delete from evidence_ledger") || strings.Contains(sql, "truncate evidence_ledger") {
    t.Fatal("signed evidence migration must preserve historical ledger rows")
  }
}
