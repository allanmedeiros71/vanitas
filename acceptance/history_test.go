package acceptance

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/cucumber/godog"
	"github.com/zalando/go-keyring"

	"github.com/allanmedeiros71/vanitas/internal/app"
	"github.com/allanmedeiros71/vanitas/internal/cli"
	"github.com/allanmedeiros71/vanitas/internal/clipboard"
	"github.com/allanmedeiros71/vanitas/internal/config"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
)

// startRecordingError starts the app like "I start vanitas with"; a startup error is recorded
// as the exit code 1 and the error output, like the command line reports it.
func (w *tuiWorld) startRecordingError(line string) error {
	if err := w.startWithClipboard(strings.Fields(w.fill(line))); err != nil {
		w.cli.code = 1
		w.cli.stderr.WriteString(err.Error())
	}
	return nil
}

// startWithClipboard starts the app like startArgs, with the world's fake clipboard installed
// after cli.Prepare.
func (w *tuiWorld) startWithClipboard(args []string) error {
	opts, closeLogs, err := cli.Prepare(config.PathsIn(w.dir), args, w.getenv)
	if err != nil {
		return err
	}
	opts.Start.Picker = false
	if w.clip != nil {
		opts.Clipboard = clipboard.Copier{System: w.clip}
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

// runInQueryTab replaces the text of the active query tab (a new tab when there is none), presses
// key (ctrl+r runs the statement, alt+enter the whole buffer) and waits for the end of the run.
func (w *tuiWorld) runInQueryTab(sql, key string) error {
	if _, ok := w.model.EditorText(); !ok {
		if err := w.press("ctrl+t"); err != nil {
			return err
		}
	}
	if w.model.Focused() != "Editor" {
		if err := w.press("alt+2"); err != nil {
			return err
		}
	}
	if err := w.replaceEditorText(unescape(sql)); err != nil {
		return err
	}
	if err := w.press(key); err != nil {
		return err
	}
	return w.queryFinishes()
}

// historyEntry matches the lines of the modal that are entries, not its empty-state texts.
var historyEntry = regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d  `)

func (w *tuiWorld) historyLines() ([]string, error) {
	lines, ok := w.model.HistoryLines()
	if !ok {
		return nil, fmt.Errorf("the history modal is not open:\n%s", w.screen())
	}
	return lines, nil
}

func (w *tuiWorld) historyLineShows(n int, a, b string) error {
	lines, err := w.historyLines()
	if err != nil {
		return err
	}
	if n < 1 || n > len(lines) {
		return fmt.Errorf("the history has %d lines, want line %d:\n%s", len(lines), n, strings.Join(lines, "\n"))
	}
	if line := lines[n-1]; !strings.Contains(line, unescape(a)) || !strings.Contains(line, unescape(b)) {
		return fmt.Errorf("history line %d is %q, want %q and %q", n, line, unescape(a), unescape(b))
	}
	return nil
}

func (w *tuiWorld) historyCount(want int) error {
	lines, err := w.historyLines()
	if err != nil {
		return err
	}
	n := 0
	for _, l := range lines {
		if historyEntry.MatchString(l) {
			n++
		}
	}
	if n != want {
		return fmt.Errorf("the history shows %d entries, want %d:\n%s", n, want, strings.Join(lines, "\n"))
	}
	return nil
}

func (w *tuiWorld) historyContains(t string, want bool) error {
	lines, err := w.historyLines()
	if err != nil {
		return err
	}
	if got := strings.Contains(strings.Join(lines, "\n"), unescape(t)); got != want {
		return fmt.Errorf("the history shows %q: %v, want %v:\n%s", unescape(t), got, want, strings.Join(lines, "\n"))
	}
	return nil
}

func (w *tuiWorld) modalClosed() error {
	if _, ok := w.model.HistoryLines(); ok {
		return fmt.Errorf("the history modal is still open:\n%s", w.screen())
	}
	return nil
}

// confirmYes presses the first key of the confirm dialog's yes action.
func (w *tuiWorld) confirmYes() error {
	reg := w.opts.Registry
	if reg == nil {
		reg = keymap.Defaults()
	}
	for _, a := range reg.Actions(keymap.ScopeConfirm) {
		if a.ID == "yes" && len(a.Keys) > 0 {
			return w.press(a.Keys[0])
		}
	}
	return fmt.Errorf("the confirm scope has no yes key")
}

// runCLI runs the command line (without the program name) in process, against the scenario's
// configuration directory and a mock keyring.
func (w *tuiWorld) runCLI(line string) error {
	keyring.MockInit()
	w.t.Setenv("VANITAS_CONFIG_DIR", w.dir)
	cmd := cli.NewRootCommand(w.cli.info)
	cmd.SetOut(&w.cli.stdout)
	cmd.SetErr(&w.cli.stderr)
	cmd.SetArgs(strings.Fields(line))
	w.cli.code = 0
	if err := cmd.Execute(); err != nil {
		w.cli.code = 1
		return fmt.Errorf("%q failed: %w (%s)", line, err, w.cli.stderr.String())
	}
	return nil
}

func TestHistoryFeature(t *testing.T) {
	runFeature(t, "history", func(sc *godog.ScenarioContext) {
		w := &tuiWorld{}
		sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
			queryWorld(t, w)
			w.asyncAfter = asyncAfter
			return ctx, nil
		})
		sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
			w.end()
			return ctx, nil
		})
		registerTUISteps(sc, w)
		text := `"((?:[^"\\]|\\.)*)"`
		sc.Step(`^a new saved connection "([^"]*)" for the SQLite file "([^"]*)"$`, w.newSavedSQLite)
		sc.Step(`^I start vanitas with "([^"]*)"$`, w.startRecordingError)
		sc.Step(`^I replace the editor text with:$`, func(doc *godog.DocString) error { return w.replaceEditorText(doc.Content) })
		sc.Step(`^I run in a query tab `+text+`$`, func(sql string) error { return w.runInQueryTab(sql, "ctrl+r") })
		sc.Step(`^I run the whole buffer in a query tab `+text+`$`, func(sql string) error { return w.runInQueryTab(sql, "alt+enter") })
		sc.Step(`^I run `+text+`$`, func(line string) error { return w.runCLI(unescape(line)) })
		sc.Step(`^the modal title is `+text+`$`, w.shows)
		sc.Step(`^history line (\d+) shows `+text+` and `+text+`$`, w.historyLineShows)
		sc.Step(`^the history shows (\d+) entr(?:y|ies)$`, w.historyCount)
		sc.Step(`^the history shows `+text+`$`, func(s string) error { return w.historyContains(s, true) })
		sc.Step(`^the history does not show `+text+`$`, func(s string) error { return w.historyContains(s, false) })
		sc.Step(`^the modal is closed$`, w.modalClosed)
		sc.Step(`^the confirm dialog asks `+text+`$`, w.shows)
		sc.Step(`^I confirm$`, w.confirmYes)
		sc.Step(`^the exit code is (\d+)$`, func(want int) error { return w.cli.exitCode(want) })
		sc.Step(`^the error output contains `+text+`$`, func(s string) error {
			return w.cli.errorContains(unescape(s))
		})
	})
}
