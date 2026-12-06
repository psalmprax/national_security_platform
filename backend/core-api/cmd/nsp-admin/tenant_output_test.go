package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteTenantConnectionFilePrivateAndNoOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenant.env")
	const databaseURL = "postgresql://nsp_gh@localhost/nsp_gh?sslmode=verify-full"

	gotPath, err := writeTenantConnectionFile(path, "gh", "GH", databaseURL)
	if err != nil {
		t.Fatalf("write protected connection file: %v", err)
	}
	if gotPath != path {
		t.Fatalf("path = %q, want %q", gotPath, path)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat connection file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("permissions = %04o, want 0600", got)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read connection file: %v", err)
	}
	for _, want := range []string{
		"NSP_TENANT=gh\n",
		"NSP_COUNTRY=GH\n",
		"DATABASE_URL=" + databaseURL + "\n",
	} {
		if !strings.Contains(string(content), want) {
			t.Fatalf("connection file is missing expected setting %q", strings.SplitN(want, "=", 2)[0])
		}
	}

	if _, err := writeTenantConnectionFile(path, "gh", "GH", "postgresql://different@localhost/nsp_gh"); err == nil {
		t.Fatal("expected refusing to overwrite an existing connection file")
	}
	contentAfter, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read connection file after refused overwrite: %v", err)
	}
	if string(contentAfter) != string(content) {
		t.Fatal("existing connection file changed after refused overwrite")
	}
}

func TestWriteTenantConnectionFileDefaultsToPrivateTempFile(t *testing.T) {
	path, err := writeTenantConnectionFile("", "gh", "GH", "postgresql://nsp_gh@localhost/nsp_gh")
	if err != nil {
		t.Fatalf("write temporary connection file: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat temporary connection file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("temporary file permissions = %04o, want 0600", got)
	}
}
