// Package dbtest provides seeded databases for tests: a SQLite file in every build and
// containerised servers under the integration build tag. No production package imports it.
package dbtest

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// SeedFile returns the absolute path of testdata/seed/<name>, found relative to this source
// file so it works from any package's working directory.
func SeedFile(name string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "seed", name)
}

// SQLiteSeed creates a SQLite database file at path from testdata/seed/sqlite.sql.
func SQLiteSeed(t testing.TB, path string) {
	t.Helper()
	script, err := os.ReadFile(SeedFile("sqlite.sql"))
	if err != nil {
		t.Fatalf("read sqlite seed: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(context.Background(), string(script)); err != nil {
		t.Fatalf("run sqlite seed: %v", err)
	}
}
