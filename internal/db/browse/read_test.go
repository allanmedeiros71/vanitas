package browse_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/browse"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	_ "github.com/allanmedeiros71/vanitas/internal/db/sqlite" // registers the driver
)

var users = db.ObjectRef{Schema: "main", Name: "users"}

func openSeed(t *testing.T) (db.Conn, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "seed.db")
	dbtest.SQLiteSeed(t, path)
	c, err := db.Open(context.Background(), db.Config{Driver: "sqlite", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, path
}

func count(t *testing.T, c db.Conn, where string) int64 {
	t.Helper()
	n, err := browse.Count(context.Background(), c, dialect.SQLite(), browse.Query{Object: users, Where: where})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func canWrite(t *testing.T, c db.Conn) {
	t.Helper()
	if _, err := c.Exec(context.Background(), `INSERT INTO teams(name) VALUES ('writable-after')`); err != nil {
		t.Errorf("connection is still query_only: %v", err)
	}
}

func TestReadPage(t *testing.T) {
	c, _ := openSeed(t)
	ctx := context.Background()
	d := dialect.SQLite()
	cols, rows, err := browse.ReadPage(ctx, c, d, browse.Query{Object: users, Limit: 40})
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 9 || len(rows) != 40 || rows[0][0].Text != "1" {
		t.Errorf("cols=%d rows=%d first=%v", len(cols), len(rows), rows[0][0])
	}
	_, rows, err = browse.ReadPage(ctx, c, d, browse.Query{Object: users, Limit: 40, Offset: 80})
	if err != nil || len(rows) != 20 {
		t.Errorf("offset 80: rows=%d err=%v", len(rows), err)
	}
	_, rows, err = browse.ReadPage(ctx, c, d, browse.Query{Object: users, Limit: 1, Order: []browse.Order{{Column: "id", Desc: true}}})
	if err != nil || len(rows) != 1 || rows[0][0].Text != "100" {
		t.Errorf("order desc: %v err=%v", rows, err)
	}
	canWrite(t, c)
}

func TestCount(t *testing.T) {
	c, _ := openSeed(t)
	if n := count(t, c, ""); n != 100 {
		t.Errorf("Count = %d, want 100", n)
	}
	if n := count(t, c, "team_id = 2"); n != 17 {
		t.Errorf("Count team_id = 2: %d, want 17", n)
	}
	if n := count(t, c, "id = 1 -- trailing comment"); n != 1 {
		t.Errorf("Count with comment = %d, want 1", n)
	}
}

func TestWriteInWhereFails(t *testing.T) {
	c, path := openSeed(t)
	ctx := context.Background()
	q := browse.Query{Object: users, Where: "1=1; DELETE FROM users", Limit: 10}
	if _, _, err := browse.ReadPage(ctx, c, dialect.SQLite(), q); err == nil {
		t.Error("ReadPage with a second statement succeeded")
	}
	if _, err := browse.Count(ctx, c, dialect.SQLite(), q); err == nil {
		t.Error("Count with a second statement succeeded")
	}
	fresh, err := db.Open(ctx, db.Config{Driver: "sqlite", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fresh.Close() }()
	if n := count(t, fresh, ""); n != 100 {
		t.Errorf("rows after attack = %d, want 100", n)
	}
	canWrite(t, c)
}

// breakout closes the WHERE parenthesis itself and chains statements that would turn the
// read-only guard off, write and commit (S-03-01).
const breakout = "1=1); PRAGMA query_only = 0; DELETE FROM order_items; DELETE FROM users; COMMIT; SELECT (1"

func TestBalancedBreakoutFails(t *testing.T) {
	c, path := openSeed(t)
	ctx := context.Background()
	d := dialect.SQLite()
	items := db.ObjectRef{Schema: "main", Name: "order_items"}
	before, err := browse.Count(ctx, c, d, browse.Query{Object: items})
	if err != nil || before == 0 {
		t.Fatalf("order_items before = %d, err %v", before, err)
	}
	q := browse.Query{Object: users, Where: breakout, Limit: 10}
	if _, _, err := browse.ReadPage(ctx, c, d, q); err == nil {
		t.Error("ReadPage with a balanced breakout succeeded")
	}
	if _, err := browse.Count(ctx, c, d, q); err == nil {
		t.Error("Count with a balanced breakout succeeded")
	}
	fresh, err := db.Open(ctx, db.Config{Driver: "sqlite", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fresh.Close() }()
	if n := count(t, fresh, ""); n != 100 {
		t.Errorf("users after breakout = %d, want 100", n)
	}
	if n, err := browse.Count(ctx, fresh, d, browse.Query{Object: items}); err != nil || n != before {
		t.Errorf("order_items after breakout = %d (err %v), want %d", n, err, before)
	}
	canWrite(t, c)
}

// TestAttachBreakoutFails closes the read-only transaction, turns query_only off and ATTACHes
// the open file (or a mode=rw URI of it) to delete through the alias (review of attempt 2).
func TestAttachBreakoutFails(t *testing.T) {
	for _, uri := range []bool{false, true} {
		c, path := openSeed(t)
		ctx := context.Background()
		d := dialect.SQLite()
		target := path
		if uri {
			target = "file:" + filepath.ToSlash(path) + "?mode=rw"
		}
		where := "1=1); COMMIT; PRAGMA query_only = 0; ATTACH '" + strings.ReplaceAll(target, "'", "''") +
			"' AS w; DELETE FROM w.order_items; SELECT (1"
		items := db.ObjectRef{Schema: "main", Name: "order_items"}
		before, err := browse.Count(ctx, c, d, browse.Query{Object: items})
		if err != nil || before == 0 {
			t.Fatalf("order_items before = %d, err %v", before, err)
		}
		q := browse.Query{Object: users, Where: where, Limit: 10}
		if _, _, err := browse.ReadPage(ctx, c, d, q); err == nil {
			t.Errorf("uri %v: ReadPage with an ATTACH breakout succeeded", uri)
		}
		if _, err := browse.Count(ctx, c, d, q); err == nil {
			t.Errorf("uri %v: Count with an ATTACH breakout succeeded", uri)
		}
		if n, err := browse.Count(ctx, c, d, browse.Query{Object: items}); err != nil || n != before {
			t.Errorf("uri %v: order_items after breakout = %d (err %v), want %d", uri, n, err, before)
		}
		// The next read on the pooled read-only connection sees no attached database and
		// still refuses writes.
		attached := browse.Query{Object: users, Where: "EXISTS (SELECT 1 FROM pragma_database_list WHERE name = 'w')"}
		if n, err := browse.Count(ctx, c, d, attached); err != nil || n != 0 {
			t.Errorf("uri %v: rows seeing an attached w = %d (err %v), want 0", uri, n, err)
		}
		if _, err := browse.Count(ctx, c, d, browse.Query{Object: users, Where: "1=1); DELETE FROM order_items; SELECT (1"}); err == nil {
			t.Errorf("uri %v: a write after the breakout succeeded", uri)
		}
		canWrite(t, c)
	}
}

func TestUnknownColumnKeepsDatabaseError(t *testing.T) {
	c, _ := openSeed(t)
	_, err := browse.Count(context.Background(), c, dialect.SQLite(), browse.Query{Object: users, Where: "nosuchcol = 1"})
	if err == nil || !strings.Contains(err.Error(), "no such column: nosuchcol") {
		t.Errorf("err = %v", err)
	}
	canWrite(t, c)
}

func TestCancelledContext(t *testing.T) {
	c, _ := openSeed(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := browse.Count(ctx, c, dialect.SQLite(), browse.Query{Object: users}); !errors.Is(err, context.Canceled) {
		t.Errorf("Count err = %v, want context.Canceled", err)
	}
	if _, _, err := browse.ReadPage(ctx, c, dialect.SQLite(), browse.Query{Object: users, Limit: 5}); !errors.Is(err, context.Canceled) {
		t.Errorf("ReadPage err = %v, want context.Canceled", err)
	}
	canWrite(t, c)
}

func TestLogHasNoSQLOrValues(t *testing.T) {
	c, _ := openSeed(t)
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	q := browse.Query{Object: users, Where: "email = 'user017@example.test'", Limit: 10}
	_, rows, err := browse.ReadPage(context.Background(), c, dialect.SQLite(), q)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	if _, err := browse.Count(context.Background(), c, dialect.SQLite(), q); err != nil {
		t.Fatal(err)
	}
	log := buf.String()
	if !strings.Contains(log, "browse read") {
		t.Errorf("no debug line: %q", log)
	}
	if strings.Contains(log, "user017") || strings.Contains(log, "email =") {
		t.Errorf("log leaks the filter: %q", log)
	}
}
