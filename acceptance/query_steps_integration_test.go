//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"github.com/cucumber/godog"
	"github.com/zalando/go-keyring"

	"github.com/allanmedeiros71/vanitas/internal/conn"
)

// seedRows are the row counts of testdata/seed/README.md.
var seedRows = map[string]int{"teams": 5, "users": 100, "orders": 300, "order_items": 600, "events": 10000}

func init() {
	tuiSteps = append(tuiSteps, func(sc *godog.ScenarioContext, w *tuiWorld) {
		sc.Step(`^the (PostgreSQL|MySQL 8|MariaDB 11) seed server$`, func(server string) {
			srv, _, _ := seedServer(w.t, server)
			w.host, w.port = srv.Host, srv.Port
		})
		sc.Step(`^I connect the TUI( read-only)? to the (PostgreSQL|MySQL 8|MariaDB 11) server as "([^"]*)"$`, w.connectSaved)
		sc.Step(`^the server has no running "([^"]*)" query within 2 seconds$`, w.noRunningQuery)
		sc.Step(`^the (PostgreSQL|MySQL 8|MariaDB 11) table "([^"]*)" still has its seed rows$`, w.tableHasSeedRows)
	})
}

// driverOf is the driver of a seed server; MariaDB speaks the MySQL driver.
func driverOf(server string) string {
	if server == "PostgreSQL" {
		return "postgres"
	}
	return "mysql"
}

// connectSaved saves a connection to the seed server, keeps its password in the mocked keyring
// and starts the app with it.
func (w *tuiWorld) connectSaved(readOnly, server, name string) error {
	srv, _, _ := seedServer(w.t, server)
	keyring.MockInit()
	if err := keyring.Set("vanitas", name, srv.Password); err != nil {
		return err
	}
	c := conn.Connection{
		Name: name, Driver: driverOf(server), Host: srv.Host, Port: srv.Port, User: srv.User,
		Database: srv.Database, ReadOnly: readOnly != "",
	}
	if server == "PostgreSQL" {
		c.SSLMode = "disable"
	}
	s, _, err := conn.Load(filepath.Join(w.dir, "connections.toml"))
	if err != nil {
		return err
	}
	if err := s.Add(c); err != nil {
		return err
	}
	if err := s.Save(); err != nil {
		return err
	}
	if err := w.startArgs([]string{"-c", name}); err != nil {
		return err
	}
	return w.finish()
}

// noRunningQuery polls the server until no session runs sql, up to two seconds.
func (w *tuiWorld) noRunningQuery(sql string) error {
	srv, _, _ := seedServer(w.t, w.serverName())
	ctx := context.Background()
	c, err := serverConn(ctx, driverOf(w.serverName()), srv)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	query := "SELECT count(*) FROM information_schema.processlist WHERE info = ?"
	if w.serverName() == "PostgreSQL" {
		query = "SELECT count(*) FROM pg_stat_activity WHERE state = 'active' AND query = $1"
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		rows, err := c.Query(ctx, query, sql)
		if err != nil {
			return err
		}
		batch, err := rows.Next(ctx, 1)
		_ = rows.Close()
		if err != nil || len(batch) != 1 {
			return fmt.Errorf("no count: %v", err)
		}
		if batch[0][0].Text == "0" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the server still runs %q (%s sessions)", sql, batch[0][0].Text)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// serverName is the seed server of the scenario, from the port the seed step recorded.
func (w *tuiWorld) serverName() string {
	for _, s := range []string{"PostgreSQL", "MySQL 8", "MariaDB 11"} {
		if srv, _, _ := seedServer(w.t, s); srv.Port == w.port {
			return s
		}
	}
	return ""
}

func (w *tuiWorld) tableHasSeedRows(server, table string) error {
	want, ok := seedRows[table]
	if !ok {
		return fmt.Errorf("no seed row count for %q", table)
	}
	srv, _, _ := seedServer(w.t, server)
	ctx := context.Background()
	c, err := serverConn(ctx, driverOf(server), srv)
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
