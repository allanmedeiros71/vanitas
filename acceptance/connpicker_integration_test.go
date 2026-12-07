//go:build integration

package acceptance

import (
	"errors"
	"path/filepath"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
)

func init() {
	pickerSteps = append(pickerSteps, func(sc *godog.ScenarioContext, w *pickerWorld) {
		var srv dbtest.Server
		driver := ""
		servers := map[string]func() (dbtest.Server, string){
			"PostgreSQL 16": func() (dbtest.Server, string) { return dbtest.Postgres(w.t), "postgres" },
			"MySQL 8":       func() (dbtest.Server, string) { return dbtest.MySQL(w.t), "mysql" },
			"MariaDB 11":    func() (dbtest.Server, string) { return dbtest.MariaDB(w.t), "mysql" },
		}
		sc.Step(`^the (PostgreSQL 16|MySQL 8|MariaDB 11) seed server$`, func(name string) {
			srv, driver = servers[name]()
			w.host, w.port = srv.Host, srv.Port
		})
		// save writes the connection to the file and, when given, the password to the keyring
		save := func(name, user, password string) error {
			if driver == "" {
				return errors.New("no seed server was started")
			}
			s, _, err := conn.Load(filepath.Join(w.dir, "connections.toml"))
			if err != nil {
				return err
			}
			c := conn.Connection{
				Name: name, Driver: driver, Host: srv.Host, Port: srv.Port, User: user, Database: srv.Database,
			}
			// the background may already have saved a connection of this name: this one replaces it
			if _, ok := s.Get(name); ok {
				if err := s.Remove(name); err != nil {
					return err
				}
			}
			if err := s.Add(c); err != nil {
				return err
			}
			kr := conn.Keyring{}
			if password == "" {
				if err := kr.Delete(name); err != nil && !errors.Is(err, conn.ErrSecretNotFound) {
					return err
				}
			} else if err := kr.Set(name, password); err != nil {
				return err
			}
			return s.Save()
		}
		const server = `(?:PostgreSQL|MySQL|MariaDB)(?: \d+)? server`
		sc.Step(`^a saved connection "([^"]*)" to the `+server+` as "([^"]*)" without password$`,
			func(name, user string) error { return save(name, user, "") })
		sc.Step(`^a saved connection "([^"]*)" to the `+server+` as "([^"]*)" with password "([^"]*)"$`, save)
	})
}
