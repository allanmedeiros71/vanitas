package acceptance

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cucumber/godog"
	"github.com/zalando/go-keyring"

	"github.com/allanmedeiros71/vanitas/internal/app"
	"github.com/allanmedeiros71/vanitas/internal/cli"
	"github.com/allanmedeiros71/vanitas/internal/config"
	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
)

// connectTimeout bounds a command that opens or closes a connection.
const connectTimeout = 15 * time.Second

// sessionWorld drives app.Model started the way the CLI starts it (cli.Prepare, no TTY). It
// builds on the shell world for keys, screen and golden helpers.
type sessionWorld struct {
	shellWorld
	cli     cliWorld
	env     map[string]string
	pending tea.Cmd // the first command of the app (Init), run by "the connection finishes"
	loads   int     // the explorer's loads when "the connection finishes" returned
	// host and port stand for {host} and {port} in step texts; the integration steps set them.
	host string
	port int
	// keepPicker lets a start without arguments open the connection picker; the session
	// scenarios mean the plain shell by "vanitas starts".
	keepPicker bool
}

func (w *sessionWorld) getenv(name string) string { return w.env[name] }

func (w *sessionWorld) setVar(name, value string) { w.env[name] = value }

// fill replaces the {host} and {port} placeholders of the seed server.
func (w *sessionWorld) fill(s string) string {
	return strings.NewReplacer("{host}", w.host, "{port}", strconv.Itoa(w.port)).Replace(s)
}

func (w *sessionWorld) seedCopy(name string) {
	dbtest.SQLiteSeed(w.t, filepath.Join(w.dir, name))
}

func (w *sessionWorld) workingKeyring() { keyring.MockInit() }

func (w *sessionWorld) saveSQLite(name, file string, readOnly, production bool) error {
	s, _, err := conn.Load(filepath.Join(w.dir, "connections.toml"))
	if err != nil {
		return err
	}
	c := conn.Connection{
		Name: name, Driver: "sqlite", Path: filepath.Join(w.dir, file),
		ReadOnly: readOnly, Production: production,
	}
	if err := s.Add(c); err != nil {
		return err
	}
	return s.Save()
}

func (w *sessionWorld) newSavedSQLite(name, file string) error {
	return w.saveSQLite(name, file, false, false)
}

func (w *sessionWorld) newSavedSQLiteFlagged(name, file string) error {
	return w.saveSQLite(name, file, true, true)
}

// startWith starts the app with the arguments of a command line.
func (w *sessionWorld) startWith(line string) error {
	return w.startArgs(strings.Fields(w.fill(line)))
}

func (w *sessionWorld) startPath(file string) error {
	return w.startArgs([]string{filepath.Join(w.dir, file)})
}

func (w *sessionWorld) startPlain() error { return w.startArgs(nil) }

func (w *sessionWorld) startArgs(args []string) error {
	opts, closeLogs, err := cli.Prepare(config.PathsIn(w.dir), args, w.getenv)
	if err != nil {
		return err
	}
	if !w.keepPicker {
		opts.Start.Picker = false
	}
	w.opts, w.closeLogs = opts, closeLogs
	w.model = app.New(opts)
	w.closed = false
	w.started = true
	if err := w.send(tea.WindowSizeMsg{Width: w.width, Height: w.height}); err != nil {
		return err
	}
	w.pending = w.model.Init()
	return nil
}

// finish runs the pending command, which may take a while (a connection), and feeds its result
// back. Commands that follow a key press already ran inside the press.
func (w *sessionWorld) finish() error {
	cmd := w.pending
	w.pending = nil
	if cmd != nil {
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		select {
		case msg := <-done:
			if err := w.run(func() tea.Msg { return msg }); err != nil {
				return err
			}
		case <-time.After(connectTimeout):
			return errors.New("the command did not finish within 15s")
		}
	}
	if got := w.row(1); strings.Contains(got, "Connecting to") {
		return fmt.Errorf("still connecting: %q", got)
	}
	if cmd != nil {
		w.loads = w.model.ExplorerLoads()
	}
	return nil
}

func (w *sessionWorld) typeText(s string) error {
	for _, r := range s {
		if err := w.send(tea.KeyPressMsg{Code: r, Text: string(r)}); err != nil {
			return err
		}
	}
	return nil
}

func (w *sessionWorld) showsText(text string) error { return w.shows(w.fill(text)) }

// explorerShows looks only at the explorer column, the left 30 cells of the 120-cell screen.
func (w *sessionWorld) explorerShows(text string) error {
	for _, line := range strings.Split(w.screen(), "\n") {
		if r := []rune(line); len(r) > 30 {
			line = string(r[:30])
		}
		if strings.Contains(line, text) {
			return nil
		}
	}
	return fmt.Errorf("the explorer does not show %q:\n%s", text, w.screen())
}

var sqliteVersionRE = regexp.MustCompile(`SQLite 3\.\d+\.\d+ *`)

// stable makes the screen independent of the machine: the scenario directory becomes $DIR and the
// SQLite version a placeholder, padded so the column layout does not move.
func (w *sessionWorld) stable(screen string) string {
	// the random length of the directory name moves the padding of the line that holds it
	lines := strings.Split(screen, "\n")
	for i, line := range lines {
		if strings.Contains(line, w.dir) {
			masked := maskPath(line, w.dir, string(filepath.Separator))
			lines[i] = masked + strings.Repeat(" ", max(0, w.width-len([]rune(masked))))
		}
	}
	screen = strings.Join(lines, "\n")
	return sqliteVersionRE.ReplaceAllStringFunc(screen, func(m string) string {
		const repl = "SQLite <version>"
		return repl + strings.Repeat(" ", max(0, len(m)-len(repl)))
	})
}

func (w *sessionWorld) golden(name string) error {
	path := filepath.Join(goldenDir, name+".golden")
	got := w.stable(w.screen())
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		return os.WriteFile(path, []byte(got), 0o600)
	}
	want, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return err
	}
	if exp := strings.ReplaceAll(string(want), "\r\n", "\n"); exp != got {
		return fmt.Errorf("screen differs from %s:\n%s", path, got)
	}
	return nil
}

func (w *sessionWorld) popupLists(key, desc string) error { return w.shows(key + "  " + desc) }

func (w *sessionWorld) logLacks(text string) error {
	data, err := os.ReadFile(filepath.Join(w.dir, "vanitas.log"))
	if err != nil {
		return err
	}
	if strings.Contains(string(data), text) {
		return fmt.Errorf("the log file contains %q:\n%s", text, data)
	}
	return nil
}

func (w *sessionWorld) run1(line string) {
	w.cli.noBuildInfo()
	w.cli.run(line)
}

func (w *sessionWorld) keyringEmpty(name string) error {
	if _, err := (conn.Keyring{}).Get(name); !errors.Is(err, conn.ErrSecretNotFound) {
		return fmt.Errorf("keyring lookup gave %w, want not found", err)
	}
	return nil
}

func (w *sessionWorld) end() {
	w.closeModel()
	w.cleanup()
}

// sessionSteps lets the integration build add its steps (the seed server).
var sessionSteps []func(*godog.ScenarioContext, *sessionWorld)

func TestSessionFeature(t *testing.T) {
	runFeature(t, "session", func(sc *godog.ScenarioContext) {
		w := &sessionWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			*w = sessionWorld{shellWorld: shellWorld{t: t}, env: map[string]string{}}
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			return ctx, nil
		})
		text := `"((?:[^"\\]|\\.)*)"`
		sc.Step(`^an empty configuration directory$`, w.emptyDir)
		sc.Step(`^a working keyring$`, w.workingKeyring)
		sc.Step(`^a copy of the SQLite seed database named "([^"]*)"$`, w.seedCopy)
		sc.Step(`^a terminal of (\d+)x(\d+)$`, w.terminal)
		sc.Step(`^a new saved connection "([^"]*)" for the SQLite file "([^"]*)"$`, w.newSavedSQLite)
		sc.Step(`^a new saved connection "([^"]*)" for the SQLite file "([^"]*)" marked read-only and production$`, w.newSavedSQLiteFlagged)
		sc.Step(`^the environment variable "([^"]*)" is "([^"]*)"$`, w.setVar)
		sc.Step(`^I start vanitas with "([^"]*)"$`, w.startWith)
		sc.Step(`^I start vanitas with the path of the SQLite file "([^"]*)"$`, w.startPath)
		sc.Step(`^vanitas starts$`, w.startPlain)
		sc.Step(`^the (?:connection|disconnection) finishes$`, w.finish)
		sc.Step(`^I press `+text+`$`, w.press)
		sc.Step(`^I type `+text+`$`, w.typeText)
		sc.Step(`^the screen shows `+text+`$`, w.showsText)
		sc.Step(`^the screen does not contain `+text+`$`, w.notShows)
		sc.Step(`^the status bar contains `+text+`$`, w.statusShows)
		sc.Step(`^the explorer shows `+text+`$`, w.explorerShows)
		sc.Step(`^the screen matches the golden file `+text+`$`, w.golden)
		sc.Step(`^the popup lists "([^"]*)" with "([^"]*)"$`, w.popupLists)
		sc.Step(`^the log file does not contain `+text+`$`, w.logLacks)
		sc.Step(`^I run "([^"]*)"$`, w.run1)
		sc.Step(`^the exit code is (\d+)$`, func(want int) error { return w.cli.exitCode(want) })
		sc.Step(`^the error output contains `+text+`$`, func(s string) error { return w.cli.errorContains(unescape(s)) })
		sc.Step(`^the keyring holds nothing for "([^"]*)"$`, w.keyringEmpty)
		for _, add := range sessionSteps {
			add(sc, w)
		}
	})
}
