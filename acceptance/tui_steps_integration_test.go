//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
)

// sequenceVar is the scenario variable that keeps invoice_seq as the connect step found it.
const sequenceVar = "invoice_seq state"

func init() {
	tuiSteps = append(tuiSteps, func(sc *godog.ScenarioContext, w *tuiWorld) {
		sc.Step(`^I connect the TUI to the (PostgreSQL|MySQL 8|MariaDB 11) server as "([^"]*)" with database "([^"]*)"$`,
			func(server, user, database string) error {
				return w.connectTUI(server, user, database)
			})
		sc.Step(`^the PostgreSQL sequence "([^"]*)" was not advanced$`, w.sequenceNotAdvanced)
		sc.Step(`^the (MySQL 8|MariaDB 11) table "([^"]*)" still has (\d+) rows$`, w.serverTableStillHas)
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
	if server == "PostgreSQL" {
		seq, err := sequenceState(srv)
		if err != nil {
			return err
		}
		w.setVar(sequenceVar, seq)
	}
	return w.finish()
}

// serverConn opens a connection of the test process to the seeded server, beside the TUI's own.
func serverConn(ctx context.Context, driver string, srv dbtest.Server) (db.Conn, error) {
	return db.Open(ctx, db.Config{
		Driver: driver, Host: srv.Host, Port: srv.Port, User: srv.User, Password: srv.Password, Database: srv.Database,
	})
}

// firstRow runs a query on c and returns the values of its first row joined with "|".
func firstRow(ctx context.Context, c db.Conn, sql string) (string, error) {
	rows, err := c.Query(ctx, sql)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	batch, err := rows.Next(ctx, 1)
	if err != nil || len(batch) != 1 {
		return "", fmt.Errorf("%q returned no row: %v", sql, err)
	}
	vals := make([]string, len(batch[0]))
	for i, v := range batch[0] {
		vals[i] = v.Text
	}
	return strings.Join(vals, "|"), nil
}

// sequenceState reads invoice_seq without advancing it.
func sequenceState(srv dbtest.Server) (string, error) {
	ctx := context.Background()
	c, err := serverConn(ctx, "postgres", srv)
	if err != nil {
		return "", err
	}
	defer func() { _ = c.Close() }()
	return firstRow(ctx, c, "SELECT last_value, is_called FROM invoice_seq")
}

func (w *tuiWorld) sequenceNotAdvanced(name string) error {
	if name != "invoice_seq" {
		return fmt.Errorf("only invoice_seq is watched, not %q", name)
	}
	srv, _, _ := seedServer(w.t, "PostgreSQL")
	got, err := sequenceState(srv)
	if err != nil {
		return err
	}
	if before := w.getenv(sequenceVar); got != before {
		return fmt.Errorf("invoice_seq moved from %s to %s", before, got)
	}
	return nil
}

func (w *tuiWorld) serverTableStillHas(server, table string, want int) error {
	srv, _, _ := seedServer(w.t, server)
	ctx := context.Background()
	c, err := serverConn(ctx, "mysql", srv) // MariaDB speaks the MySQL driver
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	got, err := firstRow(ctx, c, "SELECT COUNT(*) FROM "+table)
	if err != nil {
		return err
	}
	if got != strconv.Itoa(want) {
		return fmt.Errorf("%s has %s rows, want %d", table, got, want)
	}
	return nil
}
