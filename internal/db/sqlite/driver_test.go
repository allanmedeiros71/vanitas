package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestDriverIdentity(t *testing.T) {
	t.Parallel()
	if got := (Driver{}).Name(); got != "sqlite" {
		t.Errorf("Name() = %q, want sqlite", got)
	}
	if got := (Driver{}).Dialect().Name(); got != "sqlite" {
		t.Errorf("Dialect().Name() = %q, want sqlite", got)
	}
	d, ok := db.Lookup("sqlite")
	if !ok {
		t.Fatal("driver sqlite is not registered")
	}
	if _, isDriver := d.(Driver); !isDriver {
		t.Errorf("registered driver is %T, want sqlite.Driver", d)
	}
}

func TestDSN(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path     string
		readOnly bool
		want     string
	}{
		{"/tmp/a.db", false, "file:/tmp/a.db?_pragma=foreign_keys%281%29&mode=rw"},
		{"/tmp/a.db", true, "file:/tmp/a.db?_pragma=foreign_keys%281%29&_pragma=query_only%281%29&mode=ro"},
		{"/tmp/my data?#.db", false, "file:/tmp/my%20data%3F%23.db?_pragma=foreign_keys%281%29&mode=rw"},
	} {
		if got := dsn(tc.path, tc.readOnly); got != tc.want {
			t.Errorf("dsn(%q, %v) = %q, want %q", tc.path, tc.readOnly, got, tc.want)
		}
	}
}

func TestOpenMissingFileIsNotCreated(t *testing.T) {
	t.Parallel()
	for _, ro := range []bool{false, true} {
		p := filepath.Join(t.TempDir(), "missing.db")
		_, err := db.Open(context.Background(), db.Config{Driver: "sqlite", Path: p, ReadOnly: ro})
		if err == nil || err.Error() != "sqlite: file not found: "+p {
			t.Errorf("read-only %v: error %v, want sqlite: file not found: %s", ro, err, p)
		}
		if _, statErr := os.Stat(p); !errors.Is(statErr, fs.ErrNotExist) {
			t.Errorf("read-only %v: %s exists after the failed open (stat: %v)", ro, p, statErr)
		}
	}
}

func TestOpenDirectoryIsNotAFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, err := Driver{}.Open(context.Background(), db.Config{Path: dir})
	if err == nil || err.Error() != "sqlite: not a file: "+dir {
		t.Errorf("error %v, want sqlite: not a file: %s", err, dir)
	}
}

func TestOpenNotADatabase(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "notes.db")
	if err := os.WriteFile(p, []byte(strings.Repeat("not a database at all ", 50)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Driver{}.Open(context.Background(), db.Config{Path: p})
	if err == nil || !strings.Contains(err.Error(), "not a database") {
		t.Errorf("error %v, want a 'not a database' error", err)
	}
}

func TestOpenCancelledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Driver{}.Open(ctx, db.Config{Path: seedPath(t, "seed.db")})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want context.Canceled", err)
	}
}

func TestOpenPathWithSpaces(t *testing.T) {
	t.Parallel()
	// The seed helper cannot create such a name itself: it passes the raw path to the engine.
	src := seedPath(t, "seed.db")
	p := filepath.Join(filepath.Dir(src), "my data#.db")
	if err := os.Rename(src, p); err != nil {
		t.Fatal(err)
	}
	c := openPath(t, p, true)
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count(teams) = %q, want 5", got)
	}
	if got := c.ServerInfo().Database; got != "my data#.db" {
		t.Errorf("Database = %q, want the file base name", got)
	}
}

func TestServerInfo(t *testing.T) {
	t.Parallel()
	for _, ro := range []bool{false, true} {
		info := openSeed(t, ro).ServerInfo()
		if info.Product != "SQLite" || info.Database != "seed.db" || info.User != "" || info.ReadOnly != ro {
			t.Errorf("ServerInfo() = %+v, want Product SQLite, Database seed.db, no user, ReadOnly %v", info, ro)
		}
		if !strings.HasPrefix(info.Version, "3.") || strings.Count(info.Version, ".") != 2 {
			t.Errorf("Version = %q, want 3.x.y", info.Version)
		}
	}
}

func TestReadOnlyRejectsWrites(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	ctx := context.Background()
	for _, stmt := range []string{
		"DELETE FROM teams",
		"INSERT INTO teams (id, name) VALUES (6, 'Team 6')",
	} {
		_, err := c.Exec(ctx, stmt)
		if err == nil || !strings.Contains(err.Error(), "readonly") {
			t.Errorf("%s: error %v, want one containing readonly", stmt, err)
		}
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count(teams) = %q after rejected writes, want 5", got)
	}
}

func TestReadOnlyTransactionStaysReadOnly(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	ctx := context.Background()
	tx, err := c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM users"); err == nil || !strings.Contains(err.Error(), "readonly") {
		t.Errorf("DELETE in a transaction: error %v, want readonly", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, c, "PRAGMA query_only"); got != "1" {
		t.Errorf("query_only = %q after a transaction, want 1", got)
	}
	if got := scalar(t, c, "SELECT count(*) FROM users"); got != "100" {
		t.Errorf("count(users) = %q, want 100", got)
	}
}

func TestReadWriteSession(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx := context.Background()
	if got := scalar(t, c, "PRAGMA foreign_keys"); got != "1" {
		t.Errorf("foreign_keys = %q, want 1", got)
	}
	if got := scalar(t, c, "PRAGMA query_only"); got != "0" {
		t.Errorf("query_only = %q, want 0", got)
	}
	res, err := c.Exec(ctx, "DELETE FROM events WHERE kind = ?", "login")
	if err != nil {
		t.Fatal(err)
	}
	if res.RowsAffected != 2500 {
		t.Errorf("RowsAffected = %d, want 2500", res.RowsAffected)
	}
	if _, err := c.Exec(ctx, "INSERT INTO orders (user_id, total, status, created_at) VALUES (999, 1, 'new', '2026-01-01')"); err == nil {
		t.Error("an order for a missing user was accepted: foreign keys are off")
	}
	if _, err := c.Exec(ctx, "NOT SQL"); err == nil || !strings.HasPrefix(err.Error(), "sqlite: ") {
		t.Errorf("syntax error: %v, want an error prefixed with sqlite:", err)
	}
}

func TestTransactions(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx := context.Background()

	tx, err := c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	res, err := tx.Exec(ctx, "INSERT INTO teams (id, name) VALUES (6, 'Team 6'), (7, 'Team 7')")
	if err != nil || res.RowsAffected != 2 {
		t.Fatalf("insert in tx: %+v, %v", res, err)
	}
	if got := scalar(t, tx, "SELECT count(*) FROM teams"); got != "7" {
		t.Errorf("count inside tx = %q, want 7", got)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count after rollback = %q, want 5", got)
	}

	tx, err = c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO teams (id, name) VALUES (6, 'Team 6')"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "BROKEN"); err == nil {
		t.Error("syntax error in tx accepted")
	}
	if _, err := tx.Query(ctx, "BROKEN"); err == nil {
		t.Error("syntax error in tx query accepted")
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "6" {
		t.Errorf("count after commit = %q, want 6", got)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.BeginTx(cctx, false); !errors.Is(err, context.Canceled) {
		t.Errorf("BeginTx with a cancelled context: %v, want context.Canceled", err)
	}
}

func TestReadOnlyTransactionRefusesChainedWrites(t *testing.T) {
	t.Parallel()
	const breakout = "SELECT * FROM users WHERE (1=1); PRAGMA query_only = 0; DELETE FROM order_items; DELETE FROM users; COMMIT; SELECT (1\n) LIMIT 10"
	for _, ro := range []bool{false, true} {
		p := seedPath(t, "seed.db")
		c := openPath(t, p, ro)
		ctx := context.Background()
		items := scalar(t, c, "SELECT count(*) FROM order_items")
		tx, err := c.BeginTx(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if r, err := tx.Query(ctx, breakout); err == nil {
			_ = r.Close()
			t.Errorf("readOnly conn %v: chained writes in a read-only transaction succeeded", ro)
		}
		_ = tx.Rollback()
		fresh := openPath(t, p, false)
		if got := scalar(t, fresh, "SELECT count(*) FROM users"); got != "100" {
			t.Errorf("readOnly conn %v: count(users) = %q after the breakout, want 100", ro, got)
		}
		if got := scalar(t, fresh, "SELECT count(*) FROM order_items"); got != items {
			t.Errorf("readOnly conn %v: count(order_items) = %q after the breakout, want %s", ro, got, items)
		}
		if !ro {
			if _, err := c.Exec(ctx, "INSERT INTO teams (id, name) VALUES (6, 'Team 6')"); err != nil {
				t.Errorf("INSERT after the refused breakout: %v", err)
			}
		}
	}
}

func TestReadWriteTransactionUsesWritableHandle(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx := context.Background()
	tx, err := c.BeginTx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM events WHERE kind = 'view'"); err != nil {
		t.Errorf("DELETE in a read-write transaction: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	tx, err = c.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if got := scalar(t, tx, "SELECT count(*) FROM events WHERE kind = 'view'"); got != "0" {
		t.Errorf("read-only transaction sees %s view events after the commit, want 0", got)
	}
}

func TestReadOnlyTransactionOnReadWriteConn(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx := context.Background()
	tx, err := c.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM teams"); err == nil {
		t.Error("DELETE in a read-only transaction succeeded")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); !errors.Is(err, sql.ErrTxDone) {
		t.Errorf("second Rollback: %v, want sql.ErrTxDone", err)
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("count(teams) = %q, want 5", got)
	}
	if got := scalar(t, c, "PRAGMA query_only"); got != "0" {
		t.Errorf("query_only = %q after the read-only transaction, want 0", got)
	}
	tx, err = c.BeginTx(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, "DELETE FROM events WHERE kind = 'view'"); err != nil {
		t.Errorf("write after a committed read-only transaction: %v", err)
	}
}
