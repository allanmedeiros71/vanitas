//go:build integration

package acceptance

import (
	"context"
	"testing"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
	_ "github.com/allanmedeiros71/vanitas/internal/db/postgres" // registers the postgres driver
)

// pgWorld adds the seed server to the shared database steps.
type pgWorld struct {
	dbWorld
	t   *testing.T
	srv dbtest.Server
}

func (w *pgWorld) seedServer() error {
	w.srv = dbtest.Postgres(w.t)
	return nil
}

func (w *pgWorld) config(user, password, database string, readOnly bool) db.Config {
	return db.Config{
		Driver: "postgres", Host: w.srv.Host, Port: w.srv.Port, User: user, Password: password,
		Database: database, ReadOnly: readOnly,
	}
}

// analyze fills the planner statistics: a fresh container may report -1 row estimates.
func (w *pgWorld) analyze(c db.Conn) error {
	_, err := c.Exec(context.Background(), "ANALYZE")
	return err
}

func (w *pgWorld) connect(user, database string, readOnly bool) error {
	w.database = database
	w.conn, w.err = db.Open(context.Background(), w.config(user, w.srv.Password, database, readOnly))
	if w.err != nil {
		return nil
	}
	if !readOnly {
		return w.analyze(w.conn)
	}
	return nil
}

func (w *pgWorld) connectAs(user, database string) error { return w.connect(user, database, false) }

func (w *pgWorld) connectReadOnly(user, database string) error {
	return w.connect(user, database, true)
}

func (w *pgWorld) connectWithPassword(user, password string) error {
	w.database = w.srv.Database
	w.conn, w.err = db.Open(context.Background(), w.config(user, password, w.srv.Database, false))
	return nil
}

func TestPostgresFeature(t *testing.T) {
	runFeature(t, "postgres", func(sc *godog.ScenarioContext) {
		w := &pgWorld{t: t}
		registerDBSteps(sc, &w.dbWorld)
		sc.Step(`^the PostgreSQL 16 seed server$`, w.seedServer)
		sc.Step(`^I connect to the PostgreSQL server as "([^"]*)" with database "([^"]*)"$`, w.connectAs)
		sc.Step(`^I connect read-only to the PostgreSQL server as "([^"]*)" with database "([^"]*)"$`, w.connectReadOnly)
		sc.Step(`^I connect to the PostgreSQL server as "([^"]*)" with password "([^"]*)"$`, w.connectWithPassword)
	})
}
