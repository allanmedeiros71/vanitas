package dbtest

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSQLiteSeed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "seed.db")
	SQLiteSeed(t, path)

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	for table, want := range map[string]int{
		"teams": 5, "users": 100, "orders": 300, "order_items": 600, "events": 10000,
		"active_users": 86,
	} {
		var got int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&got); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if got != want {
			t.Errorf("count %s = %d, want %d", table, got, want)
		}
	}

	var balance float64
	if err := db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id = 70").Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if balance != 87.5 {
		t.Errorf("balance of user 70 = %v, want 87.5", balance)
	}

	for typ, name := range map[string]string{"view": "active_users", "trigger": "orders_audit"} {
		var n int
		err := db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM sqlite_schema WHERE type = ? AND name = ?", typ, name).Scan(&n)
		if err != nil || n != 1 {
			t.Errorf("sqlite_schema %s %s: n=%d err=%v", typ, name, n, err)
		}
	}

	var avatar, nulls int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*), SUM(length(avatar) = 1234) FROM users WHERE avatar IS NOT NULL").Scan(&nulls, &avatar); err != nil {
		t.Fatal(err)
	}
	if nulls != 10 || avatar != 10 {
		t.Errorf("avatars: %d not null, %d with 1234 bytes; want 10 and 10", nulls, avatar)
	}
}

func TestSQLiteSeedTriggerFires(t *testing.T) {
	path := filepath.Join(t.TempDir(), "seed.db")
	SQLiteSeed(t, path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if _, err := db.ExecContext(ctx,
		"INSERT INTO orders VALUES (301, 1, 1, 'new', '2026-03-01 00:00:00')"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM events").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 10001 {
		t.Errorf("events after insert = %d, want 10001", n)
	}
}

func TestSeedSQLiteErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.sql"), []byte("NOT SQL;"), 0o600); err != nil {
		t.Fatal(err)
	}
	seedDir := filepath.Dir(SeedFile("sqlite.sql"))
	for name, tc := range map[string]struct{ seedDir, script, db, want string }{
		"missing dir":    {filepath.Join(dir, "none"), "x.sql", filepath.Join(dir, "a.db"), "open seed dir"},
		"missing script": {dir, "none.sql", filepath.Join(dir, "a.db"), "read script"},
		"escaping name":  {dir, filepath.Join("..", "x.sql"), filepath.Join(dir, "a.db"), "read script"},
		"bad script":     {dir, "bad.sql", filepath.Join(dir, "b.db"), "run script"},
		"bad db path":    {seedDir, "sqlite.sql", filepath.Join(dir, "no", "such", "c.db"), "run script"},
	} {
		err := seedSQLite(tc.seedDir, tc.script, tc.db)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want containing %q", name, err, tc.want)
		}
	}
}

// recordingTB captures Fatalf instead of failing the real test.
type recordingTB struct {
	testing.TB
	msg string
}

func (r *recordingTB) Helper() {}

func (r *recordingTB) Fatalf(format string, args ...any) {
	r.msg = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func TestSQLiteSeedFatalOnError(t *testing.T) {
	rec := &recordingTB{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		SQLiteSeed(rec, filepath.Join(t.TempDir(), "no", "such", "x.db"))
	}()
	<-done
	if !strings.Contains(rec.msg, "seed sqlite") {
		t.Errorf("Fatalf message = %q, want it to mention seed sqlite", rec.msg)
	}
}
