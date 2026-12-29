package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

type sqlFilesWorld struct {
	tuiWorld
	oldWD string // the working directory to restore, "" when it did not change
}

func TestSQLFilesFeature(t *testing.T) {
	runFeatureTasks(t, "sql_files", []string{"@T-05-08"}, func(sc *godog.ScenarioContext) {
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
		sc.Step(`^a working directory folder "([^"]*)"$`, func(name string) error { return os.Mkdir(name, 0o700) })
		// the file is read by a command: wait for the ones still in flight
		sc.Step(`^the file operation finishes$`, w.settle)
	})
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
