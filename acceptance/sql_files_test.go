package acceptance

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	_ "modernc.org/sqlite" // the "sqlite" driver of the version 1 fixture
)

type sqlFilesWorld struct {
	tuiWorld
	oldWD string // the working directory to restore, "" when it did not change
}

func TestSQLFilesFeature(t *testing.T) {
	runFeature(t, "sql_files", func(sc *godog.ScenarioContext) {
		w := &sqlFilesWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			queryWorld(t, &w.tuiWorld)
			w.oldWD = ""
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			if w.oldWD == "" {
				return ctx, nil
			}
			dir, err := os.Getwd()
			if err != nil {
				return ctx, err
			}
			if err := os.Chdir(w.oldWD); err != nil {
				return ctx, err
			}
			return ctx, os.RemoveAll(dir)
		})
		registerTUISteps(sc, &w.tuiWorld)
		sc.Step(`^a working directory with the file "([^"]*)" containing "([^"]*)"$`, w.workingDirectory)
		sc.Step(`^a working file "([^"]*)" that is not UTF-8$`, func(name string) error {
			return os.WriteFile(name, []byte{0xff, 0xfe, 'a'}, 0o600)
		})
		sc.Step(`^a working file "([^"]*)" of (\d+) MB$`, func(name string, mb int) error {
			return os.WriteFile(name, []byte(strings.Repeat("a", mb<<20)), 0o600)
		})
		sc.Step(`^the working file "([^"]*)" contains "([^"]*)"$`, workingFileContains)
		sc.Step(`^the working file "([^"]*)" has mode 0640$`, w.workingFileMode)
		sc.Step(`^a working symlink "([^"]*)" to "([^"]*)"$`, func(link, target string) error { return os.Symlink(target, link) })
		sc.Step(`^the working file "([^"]*)" is still a symlink$`, func(name string) error {
			info, err := os.Lstat(name)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink == 0 {
				return fmt.Errorf("%s is no longer a symlink (%v)", name, info.Mode())
			}
			return nil
		})
		sc.Step(`^a working directory folder "([^"]*)"$`, func(name string) error { return os.Mkdir(name, 0o700) })
		sc.Step(`^the file operation finishes$`, w.fileOperationFinishes)
		sc.Step(`^a new saved connection "([^"]*)" for the SQLite file "([^"]*)"$`, w.newSavedSQLite)
		sc.Step(`^I start vanitas with "([^"]*)"$`, w.startWith)
		sc.Step(`^a version 1 state\.db with the buffer "((?:[^"\\]|\\.)*)" for "([^"]*)"$`, func(text, name string) error {
			return writeVersion1State(filepath.Join(w.dir, "state.db"), name, unescape(text))
		})
	})
}

// version1DDL is the schema of state.db before the path of a tab was kept, written out literally.
const version1DDL = `
CREATE TABLE buffers (conn TEXT NOT NULL, position INTEGER NOT NULL, title TEXT NOT NULL,
  content TEXT NOT NULL, cursor_line INTEGER NOT NULL, cursor_col INTEGER NOT NULL,
  active INTEGER NOT NULL, PRIMARY KEY (conn, position));
CREATE TABLE history (id INTEGER PRIMARY KEY AUTOINCREMENT, conn TEXT NOT NULL,
  text TEXT NOT NULL, started_at INTEGER NOT NULL, duration_ms INTEGER NOT NULL,
  ok INTEGER NOT NULL);
CREATE INDEX history_conn ON history (conn, id);
PRAGMA user_version = 1;`

// writeVersion1State creates a version 1 state.db holding one active buffer "query 1" of conn.
func writeVersion1State(path, conn, text string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(version1DDL); err != nil {
		return err
	}
	_, err = db.Exec("INSERT INTO buffers VALUES (?, 0, 'query 1', ?, 0, 0, 1)", conn, text)
	return err
}

// workingFileContains checks that the whole content of the file is text.
func workingFileContains(name, text string) error {
	got, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	if string(got) != text {
		return fmt.Errorf("%s holds %q, want %q", name, got, text)
	}
	return nil
}

// workingFileMode sets the mode before vanitas starts and checks it afterwards.
func (w *sqlFilesWorld) workingFileMode(name string) error {
	const want = os.FileMode(0o640)
	if !w.started {
		return os.Chmod(name, want)
	}
	info, err := os.Stat(name)
	if err != nil {
		return err
	}
	if got := info.Mode().Perm(); got != want {
		return fmt.Errorf("%s has mode %o, want %o", name, got, want)
	}
	return nil
}

// fileOperationFinishes waits for the file command, then lets what is left in flight come back.
func (w *sqlFilesWorld) fileOperationFinishes() error {
	if err := w.drain(func() bool { return !w.model.FileBusy() }, 10*time.Second); err != nil {
		return err
	}
	return w.settle()
}

// workingDirectory makes a temporary directory holding the file the working directory.
func (w *sqlFilesWorld) workingDirectory(name, content string) error {
	dir, err := os.MkdirTemp("", "vanitas-files-")
	if err != nil {
		return err
	}
	old, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	w.oldWD = old
	return os.WriteFile(filepath.Base(name), []byte(content), 0o600)
}
