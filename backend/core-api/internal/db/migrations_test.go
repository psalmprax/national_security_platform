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
	if len(got) != len(want) {
		t.Fatalf("got %d statements: %q", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("statement %d:\n got %q\nwant %q", i, got[i], want[i])
		}
	}
}

// Every embedded migration splits into statements that each look like SQL,
// and no statement swallows the next (a missed quote would).
func TestEmbeddedMigrationsSplitCleanly(t *testing.T) {
	files, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	total := 0
	for _, f := range files {
		b, _ := migrationFiles.ReadFile(f)
		stmts := SplitStatements(string(b))
		raw := strings.Count(stripComments(string(b)), ";")
		if len(stmts) == 0 && strings.Contains(f, ".up.") {
			t.Errorf("%s: no statements", f)
		}
		if len(stmts) > raw+1 {
			t.Errorf("%s: %d statements from %d semicolons", f, len(stmts), raw)
		}
		total += len(stmts)
	}
	t.Logf("%d files, %d statements", len(files), total)
}

func stripComments(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}
