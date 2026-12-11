package acceptance

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"
)

// explorerW is the width of the explorer column at 120 columns.
const explorerW = 30

// spinnerFrames are the frames of the explorer spinner.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// tuiWorld is the session world with the steps shared by the phase 3 TUI features.
type tuiWorld struct {
	sessionWorld
}

// explorerLines are the explorer column of every screen line, without the panel border cells.
func (w *tuiWorld) explorerLines() []string {
	var out []string
	for _, line := range strings.Split(w.screen(), "\n") {
		if r := []rune(line); len(r) >= explorerW && r[0] == '│' {
			out = append(out, string(r[1:explorerW-1]))
		}
	}
	return out
}

// cursorLabel is the label on the cursor line: columns give the name before the two spaces.
func (w *tuiWorld) cursorLabel() (string, bool) {
	for _, line := range w.explorerLines() {
		if !strings.HasPrefix(line, "›") {
			continue
		}
		label := strings.TrimSpace(strings.TrimPrefix(line, "›"))
		label = strings.TrimPrefix(strings.TrimPrefix(label, "▸ "), "▾ ")
		label, _, _ = strings.Cut(label, "  ")
		return label, true
	}
	return "", false
}

func (w *tuiWorld) moveCursorTo(label string) error {
	lines := len(w.explorerLines())
	for _, k := range []string{"g", "g"} {
		if err := w.press(k); err != nil {
			return err
		}
	}
	for range lines {
		if got, ok := w.cursorLabel(); ok && got == label {
			return nil
		}
		if err := w.press("j"); err != nil {
			return err
		}
	}
	if got, ok := w.cursorLabel(); ok && got == label {
		return nil
	}
	return fmt.Errorf("the explorer cursor never reached %q:\n%s", label, w.screen())
}

func (w *tuiWorld) cursorIsOn(label string) error {
	if got, ok := w.cursorLabel(); !ok || got != label {
		return fmt.Errorf("the explorer cursor is on %q, want %q:\n%s", got, label, w.screen())
	}
	return nil
}

func (w *tuiWorld) explorerFinishes() error {
	if err := w.finish(); err != nil {
		return err
	}
	for _, line := range w.explorerLines() {
		if strings.Contains(line, "Loading") {
			return fmt.Errorf("the explorer is still loading:\n%s", w.screen())
		}
		for _, f := range spinnerFrames {
			if strings.Contains(line, f) {
				return fmt.Errorf("the explorer still shows a spinner:\n%s", w.screen())
			}
		}
	}
	return nil
}

func (w *tuiWorld) explorerLacks(text string) error {
	for _, line := range w.explorerLines() {
		if strings.Contains(line, text) {
			return fmt.Errorf("the explorer shows %q:\n%s", text, w.screen())
		}
	}
	return nil
}

// otherProgramCreates opens the database file with its own handle and creates the table, as
// another program would.
func (w *tuiWorld) otherProgramCreates(table, file string) error {
	sdb, err := sql.Open("sqlite", filepath.Join(w.dir, file))
	if err != nil {
		return err
	}
	defer func() { _ = sdb.Close() }()
	_, err = sdb.Exec("CREATE TABLE " + table + " (id INTEGER PRIMARY KEY)")
	return err
}

// registerTUISteps adds the steps every phase 3 TUI feature shares.
func registerTUISteps(sc *godog.ScenarioContext, w *tuiWorld) {
	text := `"((?:[^"\\]|\\.)*)"`
	sc.Step(`^an empty configuration directory$`, w.emptyDir)
	sc.Step(`^a copy of the SQLite seed database named "([^"]*)"$`, w.seedCopy)
	sc.Step(`^a terminal of (\d+)x(\d+)$`, w.terminal)
	sc.Step(`^a settings file containing:$`, func(doc *godog.DocString) error { return w.settingsContains(doc.Content) })
	sc.Step(`^I start vanitas with the path of the SQLite file "([^"]*)"$`, w.startPath)
	sc.Step(`^the connection finishes$`, w.finish)
	sc.Step(`^I press `+text+`$`, w.press)
	sc.Step(`^I type `+text+`$`, w.typeText)
	sc.Step(`^the screen shows `+text+`$`, w.showsText)
	sc.Step(`^the screen does not show `+text+`$`, w.notShows)
	sc.Step(`^the status bar contains `+text+`$`, w.statusShows)
	sc.Step(`^the explorer shows `+text+`$`, w.explorerShows)
	sc.Step(`^the explorer does not show `+text+`$`, w.explorerLacks)
	sc.Step(`^the screen matches the golden file `+text+`$`, w.golden)
	sc.Step(`^I move the explorer cursor to `+text+`$`, w.moveCursorTo)
	sc.Step(`^the explorer cursor is on `+text+`$`, w.cursorIsOn)
	sc.Step(`^the explorer finishes loading$`, w.explorerFinishes)
	sc.Step(`^another program creates the table `+text+` in `+text+`$`, w.otherProgramCreates)
	for _, add := range tuiSteps {
		add(sc, w)
	}
}

// tuiSteps lets the integration build add its steps (the seed servers).
var tuiSteps []func(*godog.ScenarioContext, *tuiWorld)
