//go:build integration

package acceptance

import (
	"path/filepath"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
)

func init() {
	sessionSteps = append(sessionSteps, func(sc *godog.ScenarioContext, w *sessionWorld) {
		var srv dbtest.Server
		sc.Step(`^the PostgreSQL 16 seed server$`, func() {
			srv = dbtest.Postgres(w.t)
			w.host, w.port = srv.Host, srv.Port
		})
		sc.Step(`^I start vanitas with the PostgreSQL URL "([^"]*)"$`, func(url string) error {
			return w.startArgs([]string{w.fill(url)})
		})
		sc.Step(`^a saved connection "([^"]*)" to the PostgreSQL server as "([^"]*)" without password$`,
			func(name, user string) error {
				s, _, err := conn.Load(filepath.Join(w.dir, "connections.toml"))
				if err != nil {
					return err
				}
				c := conn.Connection{
					Name: name, Driver: "postgres", Host: srv.Host, Port: srv.Port, User: user, Database: srv.Database,
				}
				if err := s.Add(c); err != nil {
					return err
				}
				return s.Save()
			})
	})
}
