package acceptance

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cucumber/godog"
)

// explorerW is the width of the explorer column at 120 columns.
const explorerW = 30

// spinnerFrames are the frames of the explorer spinner.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// tuiWorld is the session world with the steps shared by the phase 3 TUI features.
type tuiWorld struct {
	sessionWorld
	lastPress time.Duration   // wall time of the last "I press" (the harness runs commands inside it)
	keystroke []time.Duration // wall time of each keystroke of "measuring each keystroke"
}

// press records how long the key took, commands included.
func (w *tuiWorld) press(s string) error {
	start := time.Now()
	err := w.sessionWorld.press(s)
	w.lastPress = time.Since(start)
	return err
}

func (w *tuiWorld) explorerFinishesWithin(seconds int) error {
	start := time.Now()
	if err := w.explorerFinishes(); err != nil {
		return err
	}
	if took, limit := w.lastPress+time.Since(start), time.Duration(seconds)*time.Second; took > limit {
		return fmt.Errorf("the explorer took %v to load, limit %v", took, limit)
	}
	return nil
}

// bigDatabase creates a SQLite file with count tables named like first, zero-padded to its width.
func (w *tuiWorld) bigDatabase(file string, count int, first, _ string) error {
	sdb, err := sql.Open("sqlite", filepath.Join(w.dir, file))
	if err != nil {
		return err
	}
	defer func() { _ = sdb.Close() }()
	tx, err := sdb.Begin()
	if err != nil {
		return err
	}
	digits := len(strings.TrimLeft(first, "t"))
	for i := 1; i <= count; i++ {
		if _, err := tx.Exec(fmt.Sprintf("CREATE TABLE t%0*d (id INTEGER PRIMARY KEY)", digits, i)); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (w *tuiWorld) typeMeasured(s string) error {
	w.keystroke = nil
	for _, r := range s {
		start := time.Now()
		if err := w.send(tea.KeyPressMsg{Code: r, Text: string(r)}); err != nil {
			return err
		}
		_ = w.screen()
		w.keystroke = append(w.keystroke, time.Since(start))
	}
	return nil
}

func (w *tuiWorld) keystrokesWithin(ms int) error {
	if len(w.keystroke) == 0 {
		return fmt.Errorf("no keystroke was measured")
	}
	limit := time.Duration(ms) * time.Millisecond
	for i, d := range w.keystroke {
		if d > limit {
			return fmt.Errorf("keystroke %d took %v, limit %v (all: %v)", i+1, d, limit, w.keystroke)
		}
	}
	return nil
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
	sc.Step(`^the explorer finishes loading within (\d+) seconds?$`, w.explorerFinishesWithin)
	sc.Step(`^a SQLite database "([^"]*)" with (\d+) tables named "([^"]*)" to "([^"]*)"$`, w.bigDatabase)
	sc.Step(`^I type `+text+` measuring each keystroke$`, w.typeMeasured)
	sc.Step(`^every keystroke was rendered within (\d+) milliseconds$`, w.keystrokesWithin)
	sc.Step(`^another program creates the table `+text+` in `+text+`$`, w.otherProgramCreates)
	for _, add := range tuiSteps {
		add(sc, w)
	}
}

// tuiSteps lets the integration build add its steps (the seed servers).
var tuiSteps []func(*godog.ScenarioContext, *tuiWorld)
