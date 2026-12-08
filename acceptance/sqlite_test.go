package acceptance

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
	_ "github.com/allanmedeiros71/vanitas/internal/db/sqlite" // registers the sqlite driver
)

// sqliteWorld adds the scenario's temp directory to the shared database steps.
type sqliteWorld struct {
	dbWorld
	t   *testing.T
	dir string
}

func (w *sqliteWorld) path(name string) string { return filepath.Join(w.dir, name) }

func (w *sqliteWorld) seedCopy(name string) error {
	w.dir = w.t.TempDir()
	dbtest.SQLiteSeed(w.t, w.path(name))
	return nil
}

func (w *sqliteWorld) open(name string, readOnly bool) {
	w.database = "main"
	w.conn, w.err = db.Open(context.Background(), db.Config{Driver: "sqlite", Path: w.path(name), ReadOnly: readOnly})
}

func (w *sqliteWorld) openFile(name string) { w.open(name, false) }

func (w *sqliteWorld) openFileReadOnly(name string) { w.open(name, true) }

func (w *sqliteWorld) fileMissing(name string) error {
	if _, err := os.Stat(w.path(name)); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("file %s exists (stat: %w)", name, err)
	}
	return nil
}

func TestSQLiteFeature(t *testing.T) {
	runFeature(t, "sqlite", func(sc *godog.ScenarioContext) {
		w := &sqliteWorld{t: t}
		registerDBSteps(sc, &w.dbWorld)
		sc.Step(`^a copy of the SQLite seed database named "([^"]*)"$`, w.seedCopy)
		sc.Step(`^I open the SQLite file "([^"]*)"$`, w.openFile)
		sc.Step(`^I open the SQLite file "([^"]*)" read-only$`, w.openFileReadOnly)
		sc.Step(`^the file "([^"]*)" does not exist$`, w.fileMissing)
	})
}
