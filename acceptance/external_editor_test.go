package acceptance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/extedit"
)

type externalEditorWorld struct {
	tuiWorld
	setting  string // the external_editor setting of the resolution outline
	resolved string
}

func TestExternalEditorFeature(t *testing.T) {
	runFeature(t, "external_editor", func(sc *godog.ScenarioContext) {
		w := &externalEditorWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			queryWorld(t, &w.tuiWorld)
			w.setting, w.resolved = "", ""
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			return ctx, nil
		})
		registerTUISteps(sc, &w.tuiWorld)
		registerQueryRunSteps(sc, &w.tuiWorld)
		sc.Step(`^an external editor that replaces "1" with "2"$`, func() error { return w.editor(replaceOne) })
		sc.Step(`^an external editor that replaces "1" with "2" and exits with status 1$`, func() error {
			return w.editor(replaceOne + "\nexit 1")
		})
		sc.Step(`^an external editor that writes bytes that are not UTF-8$`, func() error {
			return w.editor(`printf '\377\376a' > "$1"`)
		})
		sc.Step(`^an external editor that records the mode of the file and of its directory$`, func() error {
			// the Linux form of stat, then the macOS one
			return w.editor(`for p in "$1" "$(dirname "$1")"; do stat -c %a "$p" 2>/dev/null || stat -f %Lp "$p"; done > "$here/modes"`)
		})
		sc.Step(`^the external editor exits$`, w.editorExits)
		sc.Step(`^the temporary file of the external editor is gone$`, w.temporaryGone)
		sc.Step(`^the recorded modes are "([^"]*)" and "([^"]*)"$`, w.recordedModes)
		sc.Step(`^the environment variable "([^"]*)" is "([^"]*)"$`, w.setVar)
		sc.Step(`^the setting external_editor is "([^"]*)"$`, func(s string) { w.setting = s })
		sc.Step(`^the external editor command is resolved on "([^"]*)"$`, func(goos string) {
			w.resolved = extedit.Resolve(w.getenv, w.setting, goos)
		})
		sc.Step(`^the external editor command is "([^"]*)"$`, w.commandIs)
	})
}

const replaceOne = `sed 's/1/2/' "$1" > "$1.new" && mv "$1.new" "$1"`

// editor sets VANITAS_EDITOR to a script in the scenario's directory that records the directory
// of the temporary file, then runs body.
func (w *externalEditorWorld) editor(body string) error {
	script := filepath.Join(w.dir, "editor.sh")
	text := "#!/bin/sh\nhere='" + w.dir + "'\ndirname \"$1\" > \"$here/tempdir\"\n" + body + "\n"
	if err := os.WriteFile(script, []byte(text), 0o700); err != nil { // #nosec G306 -- a test script must be executable
		return err
	}
	w.setVar("VANITAS_EDITOR", "'"+script+"'")
	return nil
}

func (w *externalEditorWorld) editorExits() error {
	if err := w.drain(func() bool { return w.editorRuns > 0 }, 10*time.Second); err != nil {
		return err
	}
	return w.settle()
}

// recorded is what the script wrote to the file name of the scenario's directory.
func (w *externalEditorWorld) recorded(name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(w.dir, name))
	return strings.TrimSpace(string(data)), err
}

func (w *externalEditorWorld) temporaryGone() error {
	dir, err := w.recorded("tempdir")
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the temporary directory %q is there: %w", dir, err)
	}
	return nil
}

func (w *externalEditorWorld) recordedModes(file, dir string) error {
	got, err := w.recorded("modes")
	if err != nil {
		return err
	}
	want := strings.TrimPrefix(file, "0") + "\n" + strings.TrimPrefix(dir, "0")
	if got != want {
		return fmt.Errorf("modes %q, want %q", got, want)
	}
	return nil
}

func (w *externalEditorWorld) commandIs(want string) error {
	if w.resolved != want {
		return fmt.Errorf("command %q, want %q", w.resolved, want)
	}
	return nil
}
