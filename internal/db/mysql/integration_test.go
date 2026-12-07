//go:build integration

package mysql_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
	_ "github.com/allanmedeiros71/vanitas/internal/db/mysql" // registers the mysql driver
)

type server struct {
	name    string
	start   func(testing.TB) dbtest.Server
	product string
	major   string
	jsonCol string
}

var servers = []server{
	{"MySQL 8", dbtest.MySQL, "MySQL", "8.", "json"},
	{"MariaDB 11", dbtest.MariaDB, "MariaDB", "11.", "longtext"},
}

// eachServer runs fn on both seeded servers.
func eachServer(t *testing.T, fn func(t *testing.T, s server)) {
	t.Helper()
	for _, s := range servers {
		t.Run(s.name, func(t *testing.T) { fn(t, s) })
	}
}

func open(t *testing.T, s server, mod func(*db.Config)) db.Conn {
	t.Helper()
	srv := s.start(t)
	cfg := db.Config{Driver: "mysql", Host: srv.Host, Port: srv.Port, User: srv.User, Password: srv.Password, Database: srv.Database}
	if mod != nil {
		mod(&cfg)
	}
	c, err := db.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func readAll(t *testing.T, r db.Rows, n int) [][]db.Value {
	t.Helper()
	var out [][]db.Value
	for {
		b, err := r.Next(context.Background(), n)
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b...)
	}
}

// scalar runs a query that returns one text cell.
func scalar(t *testing.T, c db.Conn, stmt string, args ...any) string {
	t.Helper()
	r, err := c.Query(context.Background(), stmt, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	rows := readAll(t, r, 10)
	if len(rows) != 1 || len(rows[0]) != 1 {
		t.Fatalf("%s returned %v", stmt, rows)
	}
	return rows[0][0].Text
}

func TestServerInfo(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		c := open(t, s, nil)
		info := c.ServerInfo()
		if info.Product != s.product || !strings.HasPrefix(info.Version, s.major) || info.Database != "app" || info.User != "app" || info.ReadOnly {
			t.Errorf("info = %+v", info)
		}
		c2 := open(t, s, func(c *db.Config) { c.Database = ""; c.ReadOnly = true })
		if i := c2.ServerInfo(); i.Database != "" || !i.ReadOnly {
			t.Errorf("info = %+v", i)
		}
	})
}

func TestReadOnlyOnEveryPooledConnection(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		ro := open(t, s, func(c *db.Config) { c.ReadOnly = true })
		// Hold several connections at once so the pool grows past its first one.
		var held []db.Rows
		for i := 0; i < 4; i++ {
			r, err := ro.Query(ctx, "SELECT SLEEP(0.05)")
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, r)
		}
		var wg sync.WaitGroup
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := ro.Exec(ctx, "DELETE FROM teams"); err == nil || !strings.Contains(err.Error(), "1792") {
					t.Errorf("read-only DELETE error = %v", err)
				}
			}()
		}
		wg.Wait()
		for _, r := range held {
			_ = r.Close()
		}
		for i := 0; i < 4; i++ {
			if _, err := ro.Exec(ctx, "DELETE FROM teams"); err == nil || !strings.Contains(err.Error(), "1792") {
				t.Errorf("read-only DELETE error = %v", err)
			}
		}
		rw := open(t, s, nil)
		if n := scalar(t, rw, "SELECT count(*) FROM teams"); n != "5" {
			t.Errorf("teams count = %s", n)
		}
	})
}

func TestReadOnlyTx(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		rw := open(t, s, nil)
		tx, err := rw.BeginTx(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "DELETE FROM teams"); err == nil || !strings.Contains(err.Error(), "1792") {
			t.Errorf("read-only tx DELETE error = %v", err)
		}
		_ = tx.Rollback()
		if n := scalar(t, rw, "SELECT count(*) FROM teams"); n != "5" {
			t.Errorf("teams count = %s", n)
		}
	})
}

func TestWritableTx(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		c := open(t, s, nil)
		if _, err := c.Exec(ctx, "CREATE TABLE tx_probe (id int)"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = c.Exec(ctx, "DROP TABLE tx_probe") })
		tx, err := c.BeginTx(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		res, err := tx.Exec(ctx, "INSERT INTO tx_probe VALUES (?), (?)", 1, 2)
		if err != nil || res.RowsAffected != 2 {
			t.Fatalf("insert: %+v %v", res, err)
		}
		rows, err := tx.Query(ctx, "SELECT id FROM tx_probe ORDER BY id")
		if err != nil {
			t.Fatal(err)
		}
		if got := readAll(t, rows, 1); len(got) != 2 {
			t.Errorf("rows in tx = %v", got)
		}
		_ = rows.Close()
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		if n := scalar(t, c, "SELECT count(*) FROM tx_probe"); n != "0" {
			t.Errorf("rollback kept %s rows", n)
		}
		tx, err = c.BeginTx(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO tx_probe VALUES (7)"); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if n := scalar(t, c, "SELECT count(*) FROM tx_probe"); n != "1" {
			t.Errorf("commit kept %s rows", n)
		}
	})
}

func TestQueryValuesAndColumns(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		c := open(t, s, nil)
		r, err := c.Query(ctx, `SELECT balance, external_id, created_at, avatar, team_id, id, '' AS blank,
			CAST('' AS BINARY) AS nobytes FROM users WHERE id = 70`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Close() }()
		cols := r.Columns()
		wantTypes := []string{"decimal", "char", "datetime", "blob", "int", "int", "varchar", "binary"}
		wantKinds := []db.Kind{db.KindDecimal, db.KindText, db.KindTimestamp, db.KindBinary, db.KindInteger, db.KindInteger, db.KindText, db.KindBinary}
		for i, col := range cols {
			if i < 6 && (col.DBType != wantTypes[i] || col.Kind != wantKinds[i]) {
				t.Errorf("column %s = %+v, want %s/%v", col.Name, col, wantTypes[i], wantKinds[i])
			}
		}
		if !cols[4].Nullable || cols[5].Nullable {
			t.Errorf("nullable: team_id=%v id=%v", cols[4].Nullable, cols[5].Nullable)
		}
		rows := readAll(t, r, 10)
		if len(rows) != 1 {
			t.Fatalf("rows = %v", rows)
		}
		row := rows[0]
		if row[0].Text != "87.50" || row[1].Text != "00000000-0000-4000-8000-000000000070" || row[2].Text != "2026-01-01 01:10:00" {
			t.Errorf("text cells = %+v", row[:3])
		}
		if len(row[3].Bytes) != 1234 || !row[4].Null || row[5].Text != "70" {
			t.Errorf("cells = blob %d null %v id %q", len(row[3].Bytes), row[4].Null, row[5].Text)
		}
		if row[6].Null || row[6].Text != "" || row[6].Bytes != nil {
			t.Errorf("empty string = %+v", row[6])
		}
		if row[7].Null || row[7].Bytes == nil || len(row[7].Bytes) != 0 {
			t.Errorf("empty binary = %+v", row[7])
		}
	})
}

func TestQueryWithArgsAndBatches(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		ctx := context.Background()
		c := open(t, s, nil)
		r, err := c.Query(ctx, "SELECT id, balance, created_at, avatar FROM users WHERE id >= ? ORDER BY id LIMIT ?", 70, 25)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Close() }()
		var sizes []int
		var all [][]db.Value
		for {
			b, err := r.Next(ctx, 10)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			sizes = append(sizes, len(b))
			all = append(all, b...)
		}
		if len(sizes) != 3 || sizes[0] != 10 || sizes[2] != 5 {
			t.Errorf("batch sizes = %v", sizes)
		}
		if all[0][0].Text != "70" || all[0][1].Text != "87.50" || all[0][2].Text != "2026-01-01 01:10:00" || len(all[0][3].Bytes) != 1234 {
			t.Errorf("first row = %+v", all[0])
		}
		if _, err := r.Next(ctx, 0); err == nil {
			t.Error("Next(0) did not fail")
		}
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := r.Next(cctx, 1); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled Next = %v", err)
		}
	})
}

func TestQueryError(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		c := open(t, s, nil)
		_, err := c.Query(context.Background(), "SELECT * FROM no_such_table")
		if err == nil || !strings.Contains(err.Error(), "1146") || errors.Is(err, db.ErrAuth) {
			t.Errorf("error = %v", err)
		}
	})
}

func TestAuthError(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		srv := s.start(t)
		const bad = "wrong-Pw-123"
		_, err := db.Open(context.Background(), db.Config{Driver: "mysql", Host: srv.Host, Port: srv.Port, User: srv.User, Password: bad, Database: "app"})
		if !errors.Is(err, db.ErrAuth) || !strings.Contains(err.Error(), "1045") || strings.Contains(err.Error(), bad) {
			t.Errorf("error = %v", err)
		}
	})
}

func TestTLSOffered(t *testing.T) {
	eachServer(t, func(t *testing.T, s server) {
		c := open(t, s, nil)
		if cipher := scalarSecond(t, c, "SHOW SESSION STATUS LIKE 'Ssl_cipher'"); cipher == "" {
			t.Error("default connection is not encrypted")
		}
		plain := open(t, s, func(c *db.Config) { c.Params = map[string]string{"tls": "false"} })
		if cipher := scalarSecond(t, plain, "SHOW SESSION STATUS LIKE 'Ssl_cipher'"); cipher != "" {
			t.Errorf("tls=false still encrypted with %q", cipher)
		}
	})
}

// scalarSecond returns the second cell of the only row of a SHOW result.
func scalarSecond(t *testing.T, c db.Conn, stmt string) string {
	t.Helper()
	r, err := c.Query(context.Background(), stmt)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	rows := readAll(t, r, 10)
	if len(rows) != 1 || len(rows[0]) != 2 {
		t.Fatalf("%s returned %v", stmt, rows)
	}
	return rows[0][1].Text
}
