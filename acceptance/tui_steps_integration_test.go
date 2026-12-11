//go:build integration

package acceptance

import (
	"net/url"
	"strconv"
	"testing"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
)

func init() {
	tuiSteps = append(tuiSteps, func(sc *godog.ScenarioContext, w *tuiWorld) {
		sc.Step(`^I connect the TUI to the (PostgreSQL|MySQL 8|MariaDB 11) server as "([^"]*)" with database "([^"]*)"$`,
			func(server, user, database string) error {
				return w.connectTUI(server, user, database)
			})
	})
}

// seedServer starts the seeded server of the named kind and returns its URL scheme.
func seedServer(t testing.TB, server string) (dbtest.Server, string, string) {
	switch server {
	case "PostgreSQL":
		return dbtest.Postgres(t), "postgres", "?sslmode=disable"
	case "MySQL 8":
		return dbtest.MySQL(t), "mysql", ""
	}
	return dbtest.MariaDB(t), "mariadb", ""
}

// connectTUI starts vanitas with a URL to the seeded server and finishes the connection.
func (w *tuiWorld) connectTUI(server, user, database string) error {
	srv, scheme, query := seedServer(w.t, server)
	u := url.URL{
		Scheme: scheme, User: url.UserPassword(user, srv.Password),
		Host: srv.Host + ":" + strconv.Itoa(srv.Port), Path: "/" + database,
	}
	if err := w.startArgs([]string{u.String() + query}); err != nil {
		return err
	}
	return w.finish()
}
