//go:build integration

package dbtest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strconv"
	"testing"

	_ "github.com/go-sql-driver/mysql" // registers "mysql"
	_ "github.com/jackc/pgx/v5/stdlib" // registers "pgx"
)

func pgDSN(s Server) string {
	u := url.URL{
		Scheme: "postgres", User: url.UserPassword(s.User, s.Password),
		Host: s.Host + ":" + strconv.Itoa(s.Port), Path: s.Database, RawQuery: "sslmode=disable",
	}
	return u.String()
}

func myDSN(s Server) string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s", s.User, s.Password, s.Host, s.Port, s.Database)
}

func TestSeededServers(t *testing.T) {
	cases := []struct {
		name       string
		server     func(testing.TB) Server
		driver     string
		dsn        func(Server) string
		events     string
		reportsSQL string
	}{
		{
			"postgres", Postgres, "pgx", pgDSN, "audit.events",
			"SELECT COUNT(*) FROM pg_database WHERE datname = 'reports'",
		},
		{
			"mysql", MySQL, "mysql", myDSN, "events",
			"SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = 'reports'",
		},
		{
			"mariadb", MariaDB, "mysql", myDSN, "events",
			"SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = 'reports'",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := tc.server(t)
			db, err := sql.Open(tc.driver, tc.dsn(srv))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			ctx := context.Background()

			for table, want := range map[string]int{
				"teams": 5, "users": 100, "orders": 300, "order_items": 600, tc.events: 10000,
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

			var reports int
			if err := db.QueryRowContext(ctx, tc.reportsSQL).Scan(&reports); err != nil || reports != 1 {
				t.Errorf("database reports: n=%d err=%v", reports, err)
			}

			var balance string
			if err := db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id = 70").Scan(&balance); err != nil {
				t.Fatal(err)
			}
			if balance != "87.50" {
				t.Errorf("balance of user 70 = %q, want 87.50", balance)
			}

			var count int
			if err := db.QueryRowContext(ctx, "SELECT user_count()").Scan(&count); err != nil || count != 100 {
				t.Errorf("user_count() = %d, err=%v", count, err)
			}
		})
	}
}
