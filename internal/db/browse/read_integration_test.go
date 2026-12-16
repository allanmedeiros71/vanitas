//go:build integration

package browse_test

import (
	"context"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/browse"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	_ "github.com/allanmedeiros71/vanitas/internal/db/mysql"    // registers the driver
	_ "github.com/allanmedeiros71/vanitas/internal/db/postgres" // registers the driver
)

func openServer(t *testing.T, driver string, s dbtest.Server) db.Conn {
	t.Helper()
	c, err := db.Open(context.Background(), db.Config{
		Driver: driver, Host: s.Host, Port: s.Port,
		User: s.User, Password: s.Password, Database: s.Database,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// noBreakout runs the balanced breakout (read_test.go) through ReadPage and Count and checks
// that both fail and that a fresh connection still sees 100 users and every order_items row.
func noBreakout(t *testing.T, c db.Conn, d dialect.Dialect, driver string, s dbtest.Server, users db.ObjectRef) {
	t.Helper()
	ctx := context.Background()
	items := users
	items.Name = "order_items"
	before, err := browse.Count(ctx, c, d, browse.Query{Object: items})
	if err != nil || before == 0 {
		t.Fatalf("order_items before = %d, %v", before, err)
	}
	q := browse.Query{Object: users, Where: breakout, Limit: 5}
	if _, _, err := browse.ReadPage(ctx, c, d, q); err == nil {
		t.Error("ReadPage with a balanced breakout succeeded")
	}
	if _, err := browse.Count(ctx, c, d, q); err == nil {
		t.Error("Count with a balanced breakout succeeded")
	}
	fresh := openServer(t, driver, s)
	if n, err := browse.Count(ctx, fresh, d, browse.Query{Object: users}); err != nil || n != 100 {
		t.Errorf("users count after breakout = %d, %v", n, err)
	}
	if n, err := browse.Count(ctx, fresh, d, browse.Query{Object: items}); err != nil || n != before {
		t.Errorf("order_items count after breakout = %d, %v, want %d", n, err, before)
	}
}

func cell(t *testing.T, c db.Conn, sql string) []string {
	t.Helper()
	rs, err := c.Query(context.Background(), sql)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rs.Close() }()
	rows, err := rs.Next(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, v := range rows[0] {
		out = append(out, v.Text)
	}
	return out
}

func TestPostgresReadOnlyAndOtherDatabase(t *testing.T) {
	ctx := context.Background()
	srv := dbtest.Postgres(t)
	c := openServer(t, "postgres", srv)
	d := dialect.Postgres()
	before := cell(t, c, "SELECT last_value, is_called FROM invoice_seq")
	q := browse.Query{Object: db.ObjectRef{Schema: "public", Name: "users"}, Where: "nextval('invoice_seq') > 0", Limit: 5}
	if _, _, err := browse.ReadPage(ctx, c, d, q); err == nil || !strings.Contains(err.Error(), "read-only transaction") {
		t.Errorf("ReadPage err = %v", err)
	}
	if _, err := browse.Count(ctx, c, d, q); err == nil || !strings.Contains(err.Error(), "read-only transaction") {
		t.Errorf("Count err = %v", err)
	}
	if after := cell(t, c, "SELECT last_value, is_called FROM invoice_seq"); strings.Join(after, ",") != strings.Join(before, ",") {
		t.Errorf("sequence moved: %v -> %v", before, after)
	}
	noBreakout(t, c, d, "postgres", srv, q.Object)

	// The table lives in another database, reached through its own pool.
	mdb, ok := c.(db.MultiDatabaseConn)
	if !ok {
		t.Fatal("postgres Conn is not a MultiDatabaseConn")
	}
	tx, err := mdb.BeginTxIn(ctx, "reports", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS browse_t (id int)"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO browse_t SELECT generate_series(1, 3)"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if tx, err := mdb.BeginTxIn(ctx, "reports", false); err == nil {
			_, _ = tx.Exec(ctx, "DROP TABLE IF EXISTS browse_t")
			_ = tx.Commit()
		}
	})
	ref := db.ObjectRef{Database: "reports", Schema: "public", Name: "browse_t"}
	_, rows, err := browse.ReadPage(ctx, c, d, browse.Query{Object: ref, Limit: 10})
	if err != nil || len(rows) != 3 {
		t.Errorf("reports page: rows=%d err=%v", len(rows), err)
	}
	if n, err := browse.Count(ctx, c, d, browse.Query{Object: ref}); err != nil || n != 3 {
		t.Errorf("reports count = %d, %v", n, err)
	}
}

func TestMySQLReadOnly(t *testing.T) {
	for _, s := range []struct {
		name  string
		start func(testing.TB) dbtest.Server
	}{{"MySQL 8", dbtest.MySQL}, {"MariaDB 11", dbtest.MariaDB}} {
		t.Run(s.name, func(t *testing.T) {
			ctx := context.Background()
			srv := s.start(t)
			c := openServer(t, "mysql", srv)
			d := dialect.MySQL()
			users := db.ObjectRef{Database: srv.Database, Name: "users"}
			if _, _, err := browse.ReadPage(ctx, c, d, browse.Query{Object: users, Where: "1=1; DELETE FROM users", Limit: 5}); err == nil {
				t.Error("ReadPage with a second statement succeeded")
			}
			if n, err := browse.Count(ctx, c, d, browse.Query{Object: users}); err != nil || n != 100 {
				t.Errorf("users count = %d, %v", n, err)
			}
			noBreakout(t, c, d, "mysql", srv, users)
			orders := db.ObjectRef{Database: srv.Database, Name: "orders"}
			if n, err := browse.Count(ctx, c, d, browse.Query{Object: orders}); err != nil || n != 300 {
				t.Errorf("orders count = %d, %v", n, err)
			}
			_, rows, err := browse.ReadPage(ctx, c, d, browse.Query{Object: orders, Limit: 5, Order: []browse.Order{{Column: "id", Desc: true}}})
			if err != nil || len(rows) != 5 || rows[0][0].Text != "300" {
				t.Errorf("orders page: %v, %v", rows, err)
			}
		})
	}
}
