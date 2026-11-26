//go:build integration

package dbtest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mariadb"
	"github.com/testcontainers/testcontainers-go/modules/mysql"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

// Credentials of the seeded servers (synthetic test data, not secrets).
const (
	user     = "app"
	password = "app-Pw-123"
	database = "app"
)

// Server is a running seeded database server reachable from the test process.
type Server struct {
	Host     string
	Port     int
	User     string
	Password string
	Database string
}

// once holds the lazily started container of one engine; the container lives until the test
// binary exits (testcontainers' reaper removes it), so every test shares it.
type once struct {
	sync.Once
	srv Server
	err error
}

var pg, my, maria once

// start runs boot once and returns its server, failing t when the first boot failed.
func (o *once) start(t testing.TB, port string, boot func(ctx context.Context) (testcontainers.Container, error)) Server {
	t.Helper()
	o.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		var c testcontainers.Container
		if c, o.err = boot(ctx); o.err != nil {
			return
		}
		if o.srv.Host, o.err = c.Host(ctx); o.err != nil {
			return
		}
		o.srv.User, o.srv.Password, o.srv.Database = user, password, database
		p, err := c.MappedPort(ctx, port)
		if o.err = err; err == nil {
			o.srv.Port = int(p.Num())
		}
	})
	if o.err != nil {
		t.Fatalf("start seeded server: %v", o.err)
	}
	return o.srv
}

// Postgres returns the seeded PostgreSQL 16 server.
func Postgres(t testing.TB) Server {
	t.Helper()
	return pg.start(t, "5432/tcp", func(ctx context.Context) (testcontainers.Container, error) {
		return postgres.Run(ctx, "postgres:16-alpine",
			postgres.WithDatabase(database), postgres.WithUsername(user), postgres.WithPassword(password),
			postgres.WithInitScripts(SeedFile("postgres.sql")),
			postgres.BasicWaitStrategies())
	})
}

// MySQL returns the seeded MySQL 8.4 server.
func MySQL(t testing.TB) Server {
	t.Helper()
	return my.start(t, "3306/tcp", func(ctx context.Context) (testcontainers.Container, error) {
		return mysql.Run(ctx, "mysql:8.4",
			mysql.WithDatabase(database), mysql.WithUsername(user), mysql.WithPassword(password),
			mysql.WithScripts(SeedFile("mysql.sql")))
	})
}

// MariaDB returns the seeded MariaDB 11.4 server.
func MariaDB(t testing.TB) Server {
	t.Helper()
	return maria.start(t, "3306/tcp", func(ctx context.Context) (testcontainers.Container, error) {
		return mariadb.Run(ctx, "mariadb:11.4",
			mariadb.WithDatabase(database), mariadb.WithUsername(user), mariadb.WithPassword(password),
			mariadb.WithScripts(SeedFile("mysql.sql")))
	})
}
