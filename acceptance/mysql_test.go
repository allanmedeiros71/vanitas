//go:build integration

package acceptance

import (
	"context"
	"testing"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
	_ "github.com/allanmedeiros71/vanitas/internal/db/mysql" // registers the mysql driver
)

// myWorld adds the seed servers (MySQL 8 and MariaDB 11) to the shared database steps.
type myWorld struct {
	dbWorld
	t   *testing.T
	srv dbtest.Server
}

func (w *myWorld) seedServer(name string) error {
	if name == "MariaDB 11" {
		w.srv = dbtest.MariaDB(w.t)
	} else {
		w.srv = dbtest.MySQL(w.t)
	}
	return nil
}

func (w *myWorld) config(user, password, database string, readOnly bool) db.Config {
	return db.Config{
		Driver: "mysql", Host: w.srv.Host, Port: w.srv.Port, User: user, Password: password,
		Database: database, ReadOnly: readOnly,
	}
}

func (w *myWorld) connect(user, database string, readOnly bool) error {
	w.database = database
	w.conn, w.err = db.Open(context.Background(), w.config(user, w.srv.Password, database, readOnly))
	if w.err != nil || readOnly {
		return nil
	}
	// A fresh server may have no row estimates: ANALYZE fills them.
	_, err := w.conn.Exec(context.Background(), "ANALYZE TABLE app.events")
	return err
}

func (w *myWorld) connectAs(_, user, database string) error { return w.connect(user, database, false) }

func (w *myWorld) connectReadOnly(_, user, database string) error {
	return w.connect(user, database, true)
}

func (w *myWorld) connectWithPassword(_, user, password string) error {
	w.database = w.srv.Database
	w.conn, w.err = db.Open(context.Background(), w.config(user, password, w.srv.Database, false))
	return nil
}

func TestMySQLFeature(t *testing.T) {
	runFeature(t, "mysql", func(sc *godog.ScenarioContext) {
		w := &myWorld{t: t}
		registerDBSteps(sc, &w.dbWorld)
		sc.Step(`^the (MySQL 8|MariaDB 11) seed server$`, w.seedServer)
		sc.Step(`^I connect to the (MySQL 8|MariaDB 11) server as "([^"]*)" with database "([^"]*)"$`, w.connectAs)
		sc.Step(`^I connect read-only to the (MySQL 8|MariaDB 11) server as "([^"]*)" with database "([^"]*)"$`, w.connectReadOnly)
		sc.Step(`^I connect to the (MySQL 8|MariaDB 11) server as "([^"]*)" with password "([^"]*)"$`, w.connectWithPassword)
	})
}
