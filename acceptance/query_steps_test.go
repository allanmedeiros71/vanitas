package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cucumber/godog"

	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

// The steps of the query tab features share the TUI world, so they join its steps here.
func init() { tuiSteps = append(tuiSteps, registerQuerySteps) }

func registerQuerySteps(sc *godog.ScenarioContext, w *tuiWorld) {
	text := `"((?:[^"\\]|\\.)*)"`
	sc.Step(`^I type in the editor:$`, func(doc *godog.DocString) error { return w.pasteInEditor(doc.Content) })
	sc.Step(`^I move the editor cursor to line (\d+), column (\d+)$`, w.moveEditorCursor)
	sc.Step(`^the editor shows `+text+`$`, w.editorShows)
	sc.Step(`^the editor does not show `+text+`$`, w.editorLacks)
	sc.Step(`^the results show `+text+`$`, w.resultsShow)
	sc.Step(`^the focused panel is `+text+`$`, w.focused)
	sc.Step(`^the footer contains `+text+`$`, w.footerContains)
	sc.Step(`^the editor holds a generated buffer of (\d+) lines$`, w.generatedBuffer)
	sc.Step(`^the tab bar shows `+text+` then `+text+`$`, w.tabsInOrder)
	sc.Step(`^the tab bar does not show `+text+`$`, w.tabBarLacks)
	sc.Step(`^the editor cursor is at line (\d+), column (\d+)$`, w.editorCursorIs)
	sc.Step(`^the quick search lists `+text+` first$`, w.quickSearchFirst)
	sc.Step(`^the quick search lists `+text+`$`, func(t string) error { return w.quickSearchHas(t, true) })
	sc.Step(`^the quick search shows `+text+`$`, func(t string) error { return w.quickSearchHas(t, true) })
	sc.Step(`^the explorer did not load any node$`, w.explorerLoadedNothing)
	sc.Step(`^the file `+text+` in the configuration directory has mode (0\d+)$`, w.configFileMode)
	sc.Step(`^the file `+text+` in the configuration directory contains `+text+`$`, w.configFileContains)
	sc.Step(`^a query tab in NORMAL mode holding:$`, func(doc *godog.DocString) error { return w.normalTabHolding(doc.Content) })
	sc.Step(`^I press the keys "([^"]*)"$`, w.pressKeys)
	sc.Step(`^I press the keys "([^"]*)" measuring each keystroke$`, w.pressKeysMeasured)
	sc.Step(`(?s)^the editor text is "(.*)"$`, func(t string) error {
		return w.editorTextIs(strings.ReplaceAll(unescape(t), `\n`, "\n"))
	})
	sc.Step(`^the editor text is:$`, func(doc *godog.DocString) error { return w.editorTextIs(doc.Content) })
	sc.Step(`^the help lists "([^"]*)" with "([^"]*)"$`, w.openHelpLists)
}

// normalTabHolding opens a query tab holding doc, in NORMAL mode, connecting first when needed.
func (w *tuiWorld) normalTabHolding(doc string) error {
	if !w.started {
		if err := w.startPath("seed.db"); err != nil {
			return err
		}
		if err := w.finish(); err != nil {
			return err
		}
	}
	if err := w.press("ctrl+t"); err != nil {
		return err
	}
	if err := w.pasteInEditor(doc); err != nil {
		return err
	}
	return w.press("esc")
}

func (w *tuiWorld) pressKeys(keys string) error {
	for _, k := range strings.Fields(keys) {
		if err := w.press(k); err != nil {
			return err
		}
	}
	return nil
}

func (w *tuiWorld) pressKeysMeasured(keys string) error {
	for _, s := range strings.Fields(keys) {
		k, err := parseKey(s)
		if err != nil {
			return err
		}
		if err := w.measureKey(k); err != nil {
			return err
		}
	}
	return nil
}

func (w *tuiWorld) editorTextIs(want string) error {
	got, ok := w.model.EditorText()
	if !ok || got != want {
		return fmt.Errorf("the editor text is %q (query tab: %v), want %q:\n%s", got, ok, want, w.screen())
	}
	return nil
}

func (w *tuiWorld) openHelpLists(k, desc string) error {
	if lines := w.model.HelpLines(); !slices.Contains(lines, k+"  "+desc) {
		return fmt.Errorf("the help rows %q lack %q:\n%s", lines, k+"  "+desc, w.screen())
	}
	return nil
}

func (w *tuiWorld) quickSearchLines() ([]string, error) {
	lines, ok := w.model.QuickSearchLines()
	if !ok {
		return nil, fmt.Errorf("the quick search is not open:\n%s", w.screen())
	}
	return lines, nil
}

func (w *tuiWorld) quickSearchFirst(t string) error {
	lines, err := w.quickSearchLines()
	if err != nil {
		return err
	}
	if len(lines) == 0 || !strings.HasPrefix(lines[0], unescape(t)) {
		return fmt.Errorf("the quick search starts with %v, want %q", lines, unescape(t))
	}
	return nil
}

func (w *tuiWorld) quickSearchHas(t string, want bool) error {
	lines, err := w.quickSearchLines()
	if err != nil {
		return err
	}
	if got := strings.Contains(strings.Join(lines, "\n"), unescape(t)); got != want {
		return fmt.Errorf("the quick search shows %q: %v, want %v:\n%s", unescape(t), got, want, strings.Join(lines, "\n"))
	}
	return nil
}

func (w *tuiWorld) explorerLoadedNothing() error {
	if got := w.model.ExplorerLoads(); got != w.loads {
		return fmt.Errorf("the explorer started %d loads since the connection finished, want none (had %d)", got-w.loads, w.loads)
	}
	return nil
}

// tabsInOrder checks that the tabs a and b are open, a before b.
func (w *tuiWorld) tabsInOrder(a, b string) error {
	titles, _ := w.model.Tabs()
	ia, ib := slices.Index(titles, unescape(a)), slices.Index(titles, unescape(b))
	if ia < 0 || ib < 0 || ia >= ib {
		return fmt.Errorf("the tabs are %v, want %q then %q", titles, unescape(a), unescape(b))
	}
	return nil
}

func (w *tuiWorld) tabBarLacks(t string) error {
	if titles, _ := w.model.Tabs(); slices.Contains(titles, unescape(t)) {
		return fmt.Errorf("the tabs are %v, one is %q", titles, unescape(t))
	}
	lines := strings.Split(w.screen(), "\n")
	if len(lines) > 1 && strings.Contains(lines[1], unescape(t)) {
		return fmt.Errorf("the tab bar shows %q:\n%s", unescape(t), w.screen())
	}
	return nil
}

func (w *tuiWorld) editorCursorIs(line, col int) error {
	l, c, ok := w.model.EditorCursor()
	if !ok || l != line || c != col {
		return fmt.Errorf("the editor cursor is at line %d, column %d (query tab: %v), want %d, %d", l, c, ok, line, col)
	}
	return nil
}

func (w *tuiWorld) configFileMode(name, mode string) error {
	info, err := os.Stat(filepath.Join(w.dir, unescape(name)))
	if err != nil {
		return err
	}
	want, err := strconv.ParseUint(mode, 8, 32)
	if err != nil {
		return err
	}
	if got := info.Mode().Perm(); uint64(got) != want {
		return fmt.Errorf("%s has mode %04o, want %04o", name, got, want)
	}
	return nil
}

// configFileContains writes the file before vanitas started (Given) and compares the whole
// content after it (Then).
func (w *tuiWorld) configFileContains(name, content string) error {
	path := filepath.Join(w.dir, unescape(name))
	if !w.started {
		return os.WriteFile(path, []byte(unescape(content)), 0o600)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(got) != unescape(content) {
		return fmt.Errorf("%s holds %q, want %q", name, got, unescape(content))
	}
	return nil
}

// registerQueryRunSteps adds the steps that run statements; only the query tab features use them.
func registerQueryRunSteps(sc *godog.ScenarioContext, w *tuiWorld) {
	text := `"((?:[^"\\]|\\.)*)"`
	sc.Step(`^the results do not show `+text+`$`, w.resultsLack)
	sc.Step(`^the results finish loading$`, w.resultsFinishLoading)
	sc.Step(`^the query finishes$`, w.queryFinishes)
	sc.Step(`^the query finishes within 1 second$`, w.queryFinishesWithinSecond)
	sc.Step(`^I select the text `+text+` in the editor$`, w.selectInEditor)
	sc.Step(`^I replace the editor text with:$`, func(doc *godog.DocString) error { return w.replaceEditorText(doc.Content) })
	sc.Step(`^the grid header does not show "([^"]*)"$`, w.headerLacks)
	sc.Step(`^the tab's database session is closed$`, w.sessionClosed)
	sc.Step(`^I wait (\d+(?:\.\d+)?) seconds?$`, w.waitSeconds)
	sc.Step(`^I start vanitas with "([^"]*)"$`, w.startWith)
	sc.Step(`^a new saved connection "([^"]*)" for the SQLite file "([^"]*)" marked read-only$`,
		func(name, file string) error { return w.saveSQLite(name, file, true, false) })
}

// drainTimeout bounds the wait for a query.
const drainTimeout = 15 * time.Second

// queryFinishes waits until the tab is not running, then lets what is left in flight (a cancel's
// status) come back.
func (w *tuiWorld) queryFinishes() error {
	if err := w.drain(func() bool { return !w.model.QueryRunning() }, drainTimeout); err != nil {
		return err
	}
	return w.settle()
}

// settle feeds back the commands still in flight, up to two seconds.
func (w *tuiWorld) settle() error {
	return w.drain(func() bool { return len(w.background) == 0 }, 2*time.Second)
}

func (w *tuiWorld) queryFinishesWithinSecond() error {
	if err := w.drain(func() bool { return !w.model.QueryRunning() }, drainTimeout); err != nil {
		return err
	}
	if took := time.Since(w.pressStart); took > time.Second {
		return fmt.Errorf("the query was still running %v after the key press, limit 1s", took)
	}
	return w.settle()
}

// selectInEditor puts the cursor at the first occurrence of t and selects it with shift+right.
func (w *tuiWorld) selectInEditor(t string) error {
	t = unescape(t)
	got, ok := w.model.EditorText()
	if !ok {
		return fmt.Errorf("no query tab is active")
	}
	at := strings.Index(got, t)
	if at < 0 {
		return fmt.Errorf("the editor does not hold %q", t)
	}
	before := got[:at]
	line := strings.Count(before, "\n") + 1
	col := len([]rune(before[strings.LastIndex(before, "\n")+1:])) + 1
	if err := w.moveEditorCursor(line, col); err != nil {
		return err
	}
	for range []rune(t) {
		if err := w.send(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}); err != nil {
			return err
		}
	}
	return nil
}

// replaceEditorText selects the whole buffer with keys and pastes doc over it.
func (w *tuiWorld) replaceEditorText(doc string) error {
	got, ok := w.model.EditorText()
	if !ok {
		return fmt.Errorf("no query tab is active")
	}
	if err := w.moveEditorCursor(1, 1); err != nil {
		return err
	}
	lines := strings.Split(got, "\n")
	for range len(lines) - 1 {
		if err := w.send(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}); err != nil {
			return err
		}
	}
	for range []rune(lines[len(lines)-1]) {
		if err := w.send(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}); err != nil {
			return err
		}
	}
	return w.pasteInEditor(doc)
}

func (w *tuiWorld) headerLacks(col string) error {
	snap, ok := w.model.GridSnapshot()
	if !ok {
		return fmt.Errorf("no grid to look at:\n%s", w.screen())
	}
	if slices.Contains(snap.Columns, col) {
		return fmt.Errorf("the grid header shows %q (columns %v)", col, snap.Columns)
	}
	return nil
}

// sessionClosed waits for the query sessions to go back to the count the scenario started with.
func (w *tuiWorld) sessionClosed() error {
	deadline := time.Now().Add(2 * time.Second)
	for querytab.OpenSessions() != w.baseSessions {
		if time.Now().After(deadline) {
			return fmt.Errorf("%d query sessions are open, want %d", querytab.OpenSessions(), w.baseSessions)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

func (w *tuiWorld) waitSeconds(seconds float64) error {
	return w.drain(nil, time.Duration(seconds*float64(time.Second)))
}

// pasteInEditor pastes doc into the focused editor.
func (w *tuiWorld) pasteInEditor(doc string) error {
	if w.model.Focused() != "Editor" {
		return fmt.Errorf("the editor is not focused (%s is)", w.model.Focused())
	}
	return w.send(tea.PasteMsg{Content: doc})
}

// editorHas reports whether t is in the editor: in its text, or on the screen when the buffer is
// empty (the placeholder).
func (w *tuiWorld) editorHas(t string) (bool, error) {
	got, ok := w.model.EditorText()
	if !ok {
		return false, fmt.Errorf("no query tab is active:\n%s", w.screen())
	}
	t = unescape(t)
	if strings.Contains(got, t) {
		return true, nil
	}
	return got == "" && strings.Contains(w.screen(), t), nil
}

func (w *tuiWorld) editorShows(t string) error {
	if ok, err := w.editorHas(t); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("the editor does not show %q:\n%s", unescape(t), w.screen())
		}
		return err
	}
	return nil
}

func (w *tuiWorld) editorLacks(t string) error {
	ok, err := w.editorHas(t)
	if err != nil {
		return err
	}
	if ok {
		return fmt.Errorf("the editor shows %q:\n%s", unescape(t), w.screen())
	}
	return nil
}

// resultsShow looks at the Results panel: from its top border to the status bar, right of the
// explorer.
func (w *tuiWorld) resultsShow(t string) error {
	lines := strings.Split(w.screen(), "\n")
	start := -1
	for i := 0; i < len(lines)-2; i++ {
		if r := []rune(lines[i]); len(r) > explorerW && strings.Contains(string(r[explorerW:]), "Results") {
			start = i
			break
		}
	}
	if start < 0 {
		return fmt.Errorf("no Results panel on the screen:\n%s", w.screen())
	}
	for _, line := range lines[start : len(lines)-2] {
		if r := []rune(line); len(r) > explorerW && strings.Contains(string(r[explorerW:]), unescape(t)) {
			return nil
		}
	}
	return fmt.Errorf("the results do not show %q:\n%s", unescape(t), w.screen())
}

// resultsLack is the opposite of resultsShow.
func (w *tuiWorld) resultsLack(t string) error {
	if w.resultsShow(t) == nil {
		return fmt.Errorf("the results show %q:\n%s", unescape(t), w.screen())
	}
	return nil
}

// resultsFinishLoading waits until no batch of rows is being read.
func (w *tuiWorld) resultsFinishLoading() error {
	return w.drain(func() bool { return !w.model.QueryLoading() }, drainTimeout)
}

// pressKey sends a key that parseKey does not know.
func (w *tuiWorld) pressKey(code rune) error { return w.send(tea.KeyPressMsg{Code: code}) }

// moveEditorCursor reaches line, column with key presses only.
func (w *tuiWorld) moveEditorCursor(line, col int) error {
	cursor := func() (int, error) {
		l, _, ok := w.model.EditorCursor()
		if !ok {
			return 0, fmt.Errorf("no query tab is active")
		}
		return l, nil
	}
	_ = w.screen() // the editor learns its page size when it is drawn
	cur, err := cursor()
	if err != nil {
		return err
	}
	for cur > 1 {
		if err := w.pressKey(tea.KeyPgUp); err != nil {
			return err
		}
		next, _ := cursor()
		if next >= cur {
			break
		}
		cur = next
	}
	if err := w.pressKey(tea.KeyHome); err != nil {
		return err
	}
	if err := w.pageTo(line); err != nil {
		return err
	}
	if err := w.pressKey(tea.KeyHome); err != nil {
		return err
	}
	for range col - 1 {
		if err := w.pressKey(tea.KeyRight); err != nil {
			return err
		}
	}
	return nil
}

// pageTo moves down to line with page downs while a whole page still fits, then line downs.
func (w *tuiWorld) pageTo(line int) error {
	cur, _ := w.editorLine()
	// a page is never taller than the terminal, so a page down cannot pass the line
	for line-cur >= w.height {
		if err := w.pressKey(tea.KeyPgDown); err != nil {
			return err
		}
		next, _ := w.editorLine()
		if next == cur {
			break
		}
		cur = next
	}
	for cur < line {
		if err := w.pressKey(tea.KeyDown); err != nil {
			return err
		}
		next, _ := w.editorLine()
		if next == cur {
			return fmt.Errorf("the editor cursor stays on line %d, want %d", cur, line)
		}
		cur = next
	}
	return nil
}

func (w *tuiWorld) editorLine() (int, bool) {
	l, _, ok := w.model.EditorCursor()
	return l, ok
}

// generatedBuffer pastes n numbered statements.
func (w *tuiWorld) generatedBuffer(n int) error {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if i > 1 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "SELECT %d, 'text %d' FROM t WHERE id = %d;", i, i, i)
	}
	return w.pasteInEditor(b.String())
}
