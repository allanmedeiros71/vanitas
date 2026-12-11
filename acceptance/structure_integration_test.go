//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
)

// scratchSchema is the schema the PostgreSQL DDL is replayed in; the server is shared by every test.
const scratchSchema = "scratch"

func init() {
	structureSteps = append(structureSteps, func(sc *godog.ScenarioContext, w *structureWorld) {
		var pgConn db.Conn
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			if pgConn != nil {
				_, _ = pgConn.Exec(ctx, "DROP SCHEMA IF EXISTS "+scratchSchema+" CASCADE")
				_ = pgConn.Close()
				pgConn = nil
			}
			return ctx, nil
		})
		ask := func(driver string, srv dbtest.Server, qualified string) error {
			schema, name, ok := strings.Cut(qualified, ".")
			if !ok {
				return fmt.Errorf("%q is not schema.name", qualified)
			}
			ctx := context.Background()
			c, err := db.Open(ctx, db.Config{
				Driver: driver, Host: srv.Host, Port: srv.Port, User: srv.User, Password: srv.Password, Database: srv.Database,
			})
			if err != nil {
				return err
			}
			if driver == "postgres" {
				// Kept open for the replay step; the After hook closes it.
				pgConn = c
				ddl, err := c.Introspector().DDL(ctx, db.ObjectRef{Database: srv.Database, Schema: schema, Name: name})
				w.ddl = ddl
				return err
			}
			return w.askDDL(ctx, c, db.ObjectRef{Database: srv.Database, Schema: schema, Name: name})
		}
		sc.Step(`^I ask the PostgreSQL introspector for the DDL of "([^"]*)"$`, func(q string) error {
			return ask("postgres", dbtest.Postgres(w.t), q)
		})
		sc.Step(`^I ask the MySQL 8 introspector for the DDL of "([^"]*)"$`, func(q string) error {
			return ask("mysql", dbtest.MySQL(w.t), q)
		})
		sc.Step(`^I ask the MariaDB 11 introspector for the DDL of "([^"]*)"$`, func(q string) error {
			return ask("mysql", dbtest.MariaDB(w.t), q)
		})
		sc.Step(`^the PostgreSQL statement "((?:[^"\\]|\\.)*)" was run$`, func(sql string) error {
			ctx := context.Background()
			c, err := serverConn(ctx, "postgres", dbtest.Postgres(w.t))
			if err != nil {
				return err
			}
			defer func() { _ = c.Close() }()
			_, err = c.Exec(ctx, unescape(sql))
			return err
		})
		sc.Step(`^running the DDL with "public" replaced by a new schema "scratch" succeeds$`, func() error {
			ctx := context.Background()
			if _, err := pgConn.Exec(ctx, "DROP SCHEMA IF EXISTS "+scratchSchema+" CASCADE"); err != nil {
				return err
			}
			if _, err := pgConn.Exec(ctx, "CREATE SCHEMA "+scratchSchema); err != nil {
				return err
			}
			ddl := strings.NewReplacer(`"public".`, `"`+scratchSchema+`".`, "public.", scratchSchema+".").Replace(w.ddl)
			for _, stmt := range strings.Split(ddl, "\n\n") {
				if _, err := pgConn.Exec(ctx, stmt); err != nil {
					return fmt.Errorf("running %q: %w", stmt, err)
				}
			}
			return nil
		})
	})
}
