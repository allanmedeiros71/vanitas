// Package dbtest provides seeded databases for tests: a SQLite file in every build and
// containerised servers under the integration build tag. No production package imports it.
package dbtest

import (
	"context"
	"database/sql"
	"fmt"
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
	if err := seedSQLite(filepath.Dir(SeedFile("sqlite.sql")), "sqlite.sql", path); err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}
}

// seedSQLite runs the script seedDir/name in one Exec against the file at dbPath. The script
// is read through an os.Root so the name cannot escape seedDir.
func seedSQLite(seedDir, name, dbPath string) error {
	root, err := os.OpenRoot(seedDir)
	if err != nil {
		return fmt.Errorf("open seed dir: %w", err)
	}
	defer func() { _ = root.Close() }()
	script, err := root.ReadFile(name)
	if err != nil {
		return fmt.Errorf("read script: %w", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(context.Background(), string(script)); err != nil {
		return fmt.Errorf("run script: %w", err)
	}
	return nil
}
