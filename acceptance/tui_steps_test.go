package acceptance

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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

// lineInfo parses an explorer line: its label and whether it is a collapsed or expanded container.
func lineInfo(line string) (label string, collapsed bool) {
	s := strings.TrimSpace(strings.TrimPrefix(line, "›"))
	switch {
	case strings.HasPrefix(s, "▸ "):
		collapsed = true
		s = strings.TrimPrefix(s, "▸ ")
	case strings.HasPrefix(s, "▾ "):
		s = strings.TrimPrefix(s, "▾ ")
	}
	label, _, _ = strings.Cut(s, "  ")
	return label, collapsed
}

var groupLabelRE = regexp.MustCompile(`^(tables|views|functions|procedures|sequences|triggers) \(`)

// lineIndex finds the first explorer line from index from whose label satisfies match, stopping
// at the next group when stopAtGroup is set (a group line at from itself does not stop it).
func (w *tuiWorld) lineIndex(from int, stopAtGroup bool, match func(string) bool) (int, bool) {
	lines := w.explorerLines()
	for i := from; i < len(lines); i++ {
		label, _ := lineInfo(lines[i])
		if match(label) {
			return i, true
		}
		if stopAtGroup && i > from && groupLabelRE.MatchString(label) {
			return 0, false
		}
	}
	return 0, false
}

// cursorToIndex moves the explorer cursor to the i-th visible line.
func (w *tuiWorld) cursorToIndex(i int) error {
	for _, k := range []string{"g", "g"} {
		if err := w.press(k); err != nil {
			return err
		}
	}
	for range i {
		if err := w.press("j"); err != nil {
			return err
		}
	}
	return nil
}

// expandAt moves to the container at line i and expands it when it is collapsed.
func (w *tuiWorld) expandAt(i int) error {
	if err := w.cursorToIndex(i); err != nil {
		return err
	}
	if _, collapsed := lineInfo(w.explorerLines()[i]); collapsed {
		if err := w.press("l"); err != nil {
			return err
		}
	}
	return w.explorerFinishes()
}

// openFromGroup reloads the group that starts with prefix (searching from line from), expands
// it and opens name when it is there. found is false when the group or the name is absent.
func (w *tuiWorld) openFromGroup(from int, prefix, name string) (found bool, err error) {
	g, ok := w.lineIndex(from, false, func(l string) bool { return strings.HasPrefix(l, prefix) })
	if !ok {
		return false, nil
	}
	if err := w.cursorToIndex(g); err != nil {
		return false, err
	}
	if err := w.press("R"); err != nil {
		return false, err
	}
	if err := w.explorerFinishes(); err != nil {
		return false, err
	}
	if err := w.expandAt(g); err != nil {
		return false, err
	}
	n, ok := w.lineIndex(g+1, true, func(l string) bool { return l == name })
	if !ok {
		return false, nil
	}
	if err := w.cursorToIndex(n); err != nil {
		return false, err
	}
	return true, w.press("enter")
}

// openTable opens "[schema.]name" from the explorer: tables first, then views.
func (w *tuiWorld) openTable(ref string) error {
	schema, name, hasSchema := strings.Cut(ref, ".")
	if !hasSchema {
		schema, name = "", ref
	}
	if err := w.press("alt+1"); err != nil {
		return err
	}
	from := 0
	if schema != "" {
		i, ok := w.lineIndex(0, false, func(l string) bool { return l == schema })
		if !ok {
			return fmt.Errorf("the explorer has no schema %q:\n%s", schema, w.screen())
		}
		if err := w.expandAt(i); err != nil {
			return err
		}
		from = i + 1
	}
	for _, prefix := range []string{"tables (", "views ("} {
		found, err := w.openFromGroup(from, prefix, name)
		if err != nil || found {
			return err
		}
	}
	return fmt.Errorf("the explorer has no table or view %q:\n%s", ref, w.screen())
}

// mainAreaLoading reports whether the main area (right of the explorer) shows a loading line.
func (w *tuiWorld) mainAreaLoading() bool {
	for _, line := range strings.Split(w.screen(), "\n") {
		if r := []rune(line); len(r) > explorerW && strings.Contains(string(r[explorerW:]), "Loading ") {
			return true
		}
	}
	return false
}

func (w *tuiWorld) tableTabFinishes() error {
	if err := w.finish(); err != nil {
		return err
	}
	if w.mainAreaLoading() {
		return fmt.Errorf("the table tab is still loading:\n%s", w.screen())
	}
	return nil
}

func (w *tuiWorld) gridCellShows(n int, want, quoted string) error {
	col := unescape(quoted[1 : len(quoted)-1])
	snap, ok := w.model.GridSnapshot()
	if !ok {
		return fmt.Errorf("no table tab is open:\n%s", w.screen())
	}
	c := slices.Index(snap.Columns, col)
	if c < 0 || n < 1 || n > len(snap.Rows) {
		return fmt.Errorf("no row %d or column %q in the grid (columns %v, %d rows)", n, col, snap.Columns, len(snap.Rows))
	}
	if got := snap.Rows[n-1][c].Text; got != unescape(want) {
		return fmt.Errorf("row %d column %q shows %q, want %q", n, col, got, unescape(want))
	}
	return nil
}

func (w *tuiWorld) tabCount(n int) error {
	if titles, _ := w.model.Tabs(); len(titles) != n {
		return fmt.Errorf("the tab bar has %d tabs %v, want %d", len(titles), titles, n)
	}
	return nil
}

func (w *tuiWorld) activeTab(name string) error {
	titles, active := w.model.Tabs()
	if active < 0 || active >= len(titles) || titles[active] != name {
		return fmt.Errorf("the active tab is %d of %v, want %q", active, titles, name)
	}
	return nil
}

func (w *tuiWorld) tabBarShows(text string) error {
	lines := strings.Split(w.screen(), "\n")
	if len(lines) < 2 || !strings.Contains(lines[1], unescape(text)) {
		return fmt.Errorf("the tab bar line does not contain %q:\n%s", unescape(text), w.screen())
	}
	return nil
}

func (w *tuiWorld) statusLacks(text string) error {
	if got := w.row(1); strings.Contains(got, unescape(text)) {
		return fmt.Errorf("status bar %q contains %q", got, unescape(text))
	}
	return nil
}

func (w *tuiWorld) statusIsError() error {
	if text, isErr := w.model.Status(); !isErr {
		return fmt.Errorf("the status bar is not an error: %q", text)
	}
	return nil
}

func (w *tuiWorld) rowCountFinishes() error {
	if err := w.finish(); err != nil {
		return err
	}
	if got := w.row(1); strings.Contains(got, "counting…") {
		return fmt.Errorf("the count is still running: %q", got)
	}
	return nil
}

// whereText is what the WHERE line holds, or false when the line is not on the screen.
func (w *tuiWorld) whereText() (string, bool) {
	for _, line := range strings.Split(w.screen(), "\n") {
		start := strings.Index(line, "WHERE ")
		end := strings.Index(line, "▏")
		if start >= 0 && end > start {
			return line[start+len("WHERE ") : end], true
		}
	}
	return "", false
}

func (w *tuiWorld) clearInput() error {
	for range 500 {
		text, ok := w.whereText()
		if !ok {
			return fmt.Errorf("the WHERE input is not open:\n%s", w.screen())
		}
		if text == "" {
			return nil
		}
		if err := w.press("backspace"); err != nil {
			return err
		}
	}
	return fmt.Errorf("the WHERE input is not empty after 500 presses")
}

func (w *tuiWorld) moveToColumn(quoted string) error {
	col := unescape(quoted[1 : len(quoted)-1])
	if err := w.press("0"); err != nil {
		return err
	}
	snap, ok := w.model.GridSnapshot()
	for ok && snap.Col < len(snap.Columns) {
		if snap.Columns[snap.Col] == col {
			return nil
		}
		if err := w.press("w"); err != nil {
			return err
		}
		next, _ := w.model.GridSnapshot()
		if next.Col == snap.Col {
			break
		}
		snap = next
	}
	return fmt.Errorf("the grid never reached the column %q (columns %v)", col, snap.Columns)
}

// quoteIdent quotes a SQLite identifier.
func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// openSQLite opens a file of the scenario's directory with its own handle, as another program would.
func (w *tuiWorld) openSQLite(file string) (*sql.DB, error) {
	return sql.Open("sqlite", filepath.Join(w.dir, file))
}

func (w *tuiWorld) statisticsSay(file, table string, rows int) error {
	sdb, err := w.openSQLite(file)
	if err != nil {
		return err
	}
	defer func() { _ = sdb.Close() }()
	if _, err := sdb.Exec("ANALYZE"); err != nil {
		return err
	}
	res, err := sdb.Exec("UPDATE sqlite_stat1 SET stat = ? WHERE tbl = ? AND idx IS NULL", strconv.Itoa(rows), table)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = sdb.Exec("INSERT INTO sqlite_stat1 (tbl, idx, stat) VALUES (?, NULL, ?)", table, strconv.Itoa(rows))
	return err
}

func (w *tuiWorld) sqliteStillHas(file string, want int, table string) error {
	sdb, err := w.openSQLite(file)
	if err != nil {
		return err
	}
	defer func() { _ = sdb.Close() }()
	var got int
	if err := sdb.QueryRow("SELECT COUNT(*) FROM " + quoteIdent(table)).Scan(&got); err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("%s has %d rows, want %d", table, got, want)
	}
	return nil
}

func (w *tuiWorld) sqliteTableHolding(file, table, column, values string) error {
	sdb, err := w.openSQLite(file)
	if err != nil {
		return err
	}
	defer func() { _ = sdb.Close() }()
	if _, err := sdb.Exec("CREATE TABLE " + quoteIdent(table) + " (" + quoteIdent(column) + " INTEGER)"); err != nil {
		return err
	}
	for _, v := range strings.Split(values, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return err
		}
		if _, err := sdb.Exec("INSERT INTO "+quoteIdent(table)+" VALUES (?)", n); err != nil {
			return err
		}
	}
	return nil
}

// registerTUISteps adds the steps every phase 3 TUI feature shares.
func registerTUISteps(sc *godog.ScenarioContext, w *tuiWorld) {
	text := `"((?:[^"\\]|\\.)*)"`
	sc.Step(`^an empty configuration directory$`, w.emptyDir)
	sc.Step(`^a copy of the SQLite seed database named "([^"]*)"$`, w.seedCopy)
	sc.Step(`^a terminal of (\d+)x(\d+)$`, w.terminal)
	sc.Step(`^a settings file containing:$`, func(doc *godog.DocString) error { return w.settingsContains(doc.Content) })
	sc.Step(`^I start vanitas with the path of the SQLite file "([^"]*)"$`, w.startPath)
	sc.Step(`^the (?:connection|disconnection) finishes$`, w.finish)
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
	sc.Step(`^I open the table `+text+` from the explorer$`, w.openTable)
	sc.Step(`^the table tab finishes loading$`, w.tableTabFinishes)
	sc.Step(`^row (\d+) of the grid shows `+text+` in column ("(?:[^"\\]|\\.)*"|'[^']*')$`, w.gridCellShows)
	sc.Step(`^I focus the main area$`, func() error { return w.press("alt+3") })
	sc.Step(`^the tab bar shows (\d+) tabs$`, w.tabCount)
	sc.Step(`^the active tab is `+text+`$`, w.activeTab)
	sc.Step(`^the tab bar shows `+text+`$`, w.tabBarShows)
	sc.Step(`^the status bar does not contain `+text+`$`, w.statusLacks)
	sc.Step(`^the status bar shows an error$`, w.statusIsError)
	sc.Step(`^the row count finishes$`, w.rowCountFinishes)
	sc.Step(`^I clear the input$`, w.clearInput)
	sc.Step(`^I move to the column ("(?:[^"\\]|\\.)*"|'[^']*')$`, w.moveToColumn)
	sc.Step(`^the SQLite statistics of "([^"]*)" say "([^"]*)" has (\d+) rows$`, w.statisticsSay)
	sc.Step(`^the SQLite file "([^"]*)" still has (\d+) rows in "([^"]*)"$`, w.sqliteStillHas)
	sc.Step(`^the SQLite file "([^"]*)" has a table "([^"]*)" with the column '([^']*)' holding ([\d, ]+)$`, w.sqliteTableHolding)
	for _, add := range tuiSteps {
		add(sc, w)
	}
}

// tuiSteps lets the integration build add its steps (the seed servers).
var tuiSteps []func(*godog.ScenarioContext, *tuiWorld)
