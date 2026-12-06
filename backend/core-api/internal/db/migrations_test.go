package db

import (
  "strings"
  "testing"
)

func TestLegacyFixtureQuarantineIsScoped(t *testing.T) {
  b, err := migrationFiles.ReadFile("migrations/000049_quarantine_legacy_demo_fixtures.up.sql")
  if err != nil { t.Fatalf("read fixture quarantine migration: %v", err) }
  sql := strings.ToLower(string(b))
  required := []string{
    "where phone_number in",
    "set status = 'rejected', password_hash = null",
    "where user_id in",
    "where hwid in",
    "where alert_id in",
    "where storage_path =",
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
    if !strings.HasPrefix(name, "000049_") || !strings.HasSuffix(name, ".sql") { continue }
    b, err := migrationFiles.ReadFile("migrations/" + name)
    if err != nil { t.Fatal(err) }
    sql := strings.ToLower(string(b))
    for _, fragment := range []string{"delete from assets;", "delete from users;", "truncate "} {
      if strings.Contains(sql, fragment) { t.Errorf("%s contains unbounded destructive statement %q", name, fragment) }
    }
  }
}
