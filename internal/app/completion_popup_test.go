package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

var (
	backKey = tea.KeyPressMsg{Code: tea.KeyBackspace}
	leftKey = tea.KeyPressMsg{Code: tea.KeyLeft}
	tabKey  = namedKeys["tab"]
)

// compConnected is a connection whose explorer is the one of a PostgreSQL server (default schema
// "public"), without the saving of buffers (its timer would slow the tests down).
func compConnected(t *testing.T, name string, in *compIntro) Model {
	t.Helper()
	target := compTarget(name, in)
	m := started(t, target)
	target.Conn.Driver = "postgres"
	m, cmd := m.startExplorer(compConn{intro: in}, db.ServerInfo{Database: "app"}, target)
	m = runCmd(m, cmd)
	m.stateKey = ""
	return m
}

// compQuery is a connected query tab.
func compQuery(t *testing.T, name string, in *compIntro, vim bool) Model {
	t.Helper()
	m := compConnected(t, name, in)
	m.opts.Settings.VimMode = vim
	return send(m, ctrlKey('t'))
}

func typing(m Model, s string) Model {
	for _, r := range s {
		if r == ' ' {
			m = presses(m, "space")
			continue
		}
		m = presses(m, string(r))
	}
	return m
}

// shownNames are the names in the popup, nil when none is shown.
func shownNames(m Model) []string {
	items, _, _ := m.Completion()
	var out []string
	for _, it := range items {
		out = append(out, it.Name)
	}
	return out
}

func shown(m Model) bool {
	_, _, ok := m.Completion()
	return ok
}

func TestCompletionOpens(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		act  func(Model) Model
		want bool
	}{
		"two characters": {func(m Model) Model { return typing(m, "SELECT * FROM us") }, true},
		"after a dot": {func(m Model) Model {
			return typing(send(m, tea.PasteMsg{Content: "SELECT * FROM users u WHERE "}), "u.")
		}, true},
		"one character": {func(m Model) Model { return typing(m, "SELECT * FROM u") }, false},
		"paste":         {func(m Model) Model { return send(m, tea.PasteMsg{Content: "SELECT * FROM us"}) }, false},
		"undo":          {func(m Model) Model { return send(typing(m, "SELECT * FROM us "), ctrlKey('z')) }, false},
		"normal": {func(m Model) Model {
			return presses(send(m, tea.PasteMsg{Content: "SELECT * FROM us"}, escKey), "r", "s")
		}, false},
	} {
		m := tc.act(compQuery(t, "cp-open-"+name, &compIntro{}, true))
		if got := shown(m); got != tc.want {
			t.Errorf("%s: shown %v, want %v (%v)", name, got, tc.want, shownNames(m))
		}
	}
}

func TestCompletionFollowsAndCloses(t *testing.T) {
	t.Parallel()
	// a new model for each case: the editor updates its buffer in place
	following := func(name string) Model {
		m := typing(compQuery(t, "cp-follow-"+name, &compIntro{}, true), "SELECT * FROM use")
		return send(m, backKey)
	}
	if got := shownNames(following("back")); !slices.Contains(got, "users") {
		t.Fatalf("use + backspace: %v", got)
	}
	if m := send(following("short"), backKey); !shown(m) {
		t.Error("a shorter prefix closed the popup")
	}
	if m := send(following("inside"), leftKey); !shown(m) {
		t.Error("moving inside the word closed the popup")
	}
	for name, tc := range map[string]struct {
		keys []tea.Msg
		done func(Model) bool
	}{
		"space":  {[]tea.Msg{press("space")}, func(m Model) bool { return textOf(m) == "SELECT * FROM us " }},
		";":      {[]tea.Msg{press(";")}, func(m Model) bool { return textOf(m) == "SELECT * FROM us;" }},
		"enter":  {[]tea.Msg{enterKey}, func(m Model) bool { return textOf(m) == "SELECT * FROM us\n" }},
		"left":   {[]tea.Msg{leftKey, leftKey}, func(m Model) bool { _, col, _ := m.EditorCursor(); return col == 15 }},
		"ctrl+r": {[]tea.Msg{ctrlKey('r')}, func(m Model) bool { return textOf(m) == "SELECT * FROM us" }},
		"alt+3":  {[]tea.Msg{press("alt+3")}, func(m Model) bool { return m.Focused() == "Results" }},
		"ctrl+t": {[]tea.Msg{ctrlKey('t')}, func(m Model) bool { return len(tabTitlesOf(m)) == 2 }},
		"paste":  {[]tea.Msg{tea.PasteMsg{Content: "er"}}, func(m Model) bool { return textOf(m) == "SELECT * FROM user" }},
	} {
		m := send(following(name), tc.keys...)
		if shown(m) || m.completion.active || !tc.done(m) {
			t.Errorf("%s: shown %v active %v text %q", name, shown(m), m.completion.active, textOf(m))
		}
	}
}

func TestCompletionKeys(t *testing.T) {
	t.Parallel()
	open := func(name string) Model {
		return typing(compQuery(t, "cp-keys-"+name, &compIntro{objects: []db.Object{
			{Name: "users", Kind: db.ObjectTable}, {Name: "usage", Kind: db.ObjectTable},
		}}, true), "SELECT * FROM us")
	}
	closed := func(name string) Model { return send(open(name), escKey) }
	m := open("footer")
	if got := footerText(m); got != "tab accept  ctrl+n next  ctrl+p prev  esc close" {
		t.Errorf("footer %q", got)
	}
	selected := func(m Model) int { _, i, _ := m.Completion(); return i }
	if next := send(m, ctrlKey('n')); selected(next) != 1 {
		t.Errorf("ctrl+n selected %d", selected(next))
	}
	if prev := send(m, ctrlKey('p')); selected(prev) != 1 || prev.overlay != overlayNone {
		t.Errorf("ctrl+p selected %d overlay %d", selected(prev), prev.overlay)
	}
	if c := closed("esc"); shown(c) || modeOf(c).String() != "INSERT" || footerText(c) != insertFooter {
		t.Errorf("esc: mode %s footer %q", modeOf(c), footerText(c))
	}
	if got := textOf(send(open("accept"), tabKey)); got != "SELECT * FROM usage" {
		t.Errorf("tab accepted %q", got)
	}
	// without a popup the keys keep their meaning
	if got := textOf(send(closed("indent"), tabKey)); got != "SELECT * FROM us  " {
		t.Errorf("tab without popup: %q", got)
	}
	if q := send(closed("search"), ctrlKey('p')); q.overlay != overlayModal {
		t.Error("ctrl+p without popup did not open the quick search")
	}
}

func TestCompletionAcceptAndUndo(t *testing.T) {
	t.Parallel()
	vim := send(typing(compQuery(t, "cp-undo-vim", &compIntro{}, true), "FROM us"), tabKey)
	if textOf(vim) != "FROM users" || shown(vim) {
		t.Fatalf("accepted %q", textOf(vim))
	}
	if got := textOf(presses(send(vim, escKey), "u")); got != "" {
		t.Errorf("u left %q", got)
	}
	plain := send(typing(compQuery(t, "cp-undo-plain", &compIntro{}, false), "FROM us"), tabKey)
	if got := textOf(send(plain, ctrlKey('z'))); got != "FROM us" {
		t.Errorf("one ctrl+z left %q", got)
	}
}

// blockedAfter is how long an Update may take before the test calls it blocked: a load that
// waits for the metadata never returns, so any finite deadline tells it from a busy machine.
const blockedAfter = time.Second

// update is one Update that fails when Update blocks; the command is returned, not run.
func update(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	var (
		next tea.Model
		cmd  tea.Cmd
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		next, cmd = m.Update(msg)
	}()
	select {
	case <-done:
	case <-time.After(blockedAfter):
		t.Fatalf("Update did not return within %v: it waits for the metadata load", blockedAfter)
	}
	return next.(Model), cmd
}

func TestCompletionNeverBlocksAndRefreshes(t *testing.T) {
	t.Parallel()
	for name, moved := range map[string]bool{"cp-stay": false, "cp-moved": true} {
		release := make(chan struct{})
		m := compQuery(t, name, &compIntro{release: release}, true)
		var cmds []tea.Cmd
		for _, r := range "SELECT em FROM users" { // 20 characters
			k := press(string(r))
			if r == ' ' {
				k = press("space")
			}
			var cmd tea.Cmd
			if m, cmd = update(t, m, k); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		for range len("FROM users") + 1 {
			var cmd tea.Cmd
			if m, cmd = update(t, m, leftKey); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		// back at the end of "em": type it again so a popup waits for the columns
		m, _ = update(t, m, backKey)
		var cmd tea.Cmd
		m, cmd = update(t, m, press("m"))
		cmds = append(cmds, cmd)
		if !m.CompletionLoading() || !m.completion.active || slices.Contains(shownNames(m), "email") {
			t.Fatalf("%s: loading %v active %v items %v", name, m.CompletionLoading(), m.completion.active, shownNames(m))
		}
		if moved {
			m = send(m, press("space"))
		}
		close(release)
		for _, c := range cmds {
			m = runCmd(m, c)
		}
		if got := slices.Contains(shownNames(m), "email"); got == moved {
			t.Errorf("%s: email shown %v, items %v, text %q", name, got, shownNames(m), textOf(m))
		}
	}
}

func TestCompletionWaitingKeepsTheEditorKeys(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	defer close(release)
	waiting := func(name string) Model {
		m := compQuery(t, "cp-wait-"+name, &compIntro{release: release}, true)
		m = send(m, tea.PasteMsg{Content: "SELECT  FROM users u"})
		for range len(" FROM users u") {
			m = send(m, leftKey)
		}
		m, _ = update(t, m, press("u"))
		m, _ = update(t, m, press("."))
		if !m.completion.active || shown(m) || footerText(m) != insertFooter {
			t.Fatalf("active %v shown %v footer %q", m.completion.active, shown(m), footerText(m))
		}
		return m
	}
	indented, _ := update(t, waiting("tab"), tabKey)
	if textOf(indented) != "SELECT u.   FROM users u" || indented.completion.active {
		t.Errorf("tab while waiting: %q", textOf(indented))
	}
	search, _ := update(t, waiting("search"), ctrlKey('p'))
	if search.overlay != overlayModal || search.completion.active {
		t.Errorf("ctrl+p while waiting: overlay %d", search.overlay)
	}
	normal, _ := update(t, waiting("esc"), escKey)
	if modeOf(normal).String() != "NORMAL" || normal.completion.active {
		t.Errorf("esc while waiting: mode %s", modeOf(normal))
	}
}

func TestCompletionOfAnotherDatabase(t *testing.T) {
	t.Parallel()
	base := compConnected(t, "cp-other", &compIntro{})
	other := base.openQueryTab("other", "")
	for text, want := range map[string]string{
		"SELECT * FROM us":       "",
		"SELECT cou":             "count",
		"SELECT * FROM users wh": "where",
		"WITH recent AS (SELECT 1) SELECT * FROM re":       "recent",
		"SELECT * FROM users u WHERE u.":                   "",
		"SELECT * FROM public.us":                          "",
		"SELECT * FROM users WHERE cou":                    "count",
		"WITH recent AS (SELECT 1) SELECT * FROM users, r": "",
	} {
		m := typing(other, text)
		if got := shownNames(m); (want == "" && got != nil) || (want != "" && !slices.Contains(got, want)) {
			t.Errorf("%q lists %v, want %q", text, got, want)
		}
		if m.completion.src.Loads() != 0 {
			t.Errorf("%q started %d loads", text, m.completion.src.Loads())
		}
	}
	for i, database := range []string{"app", ""} {
		m := typing(base.openQueryTab(database, ""), "SELECT * FROM us")
		if !slices.Contains(shownNames(m), "users") {
			t.Errorf("tab %d on %q lists %v", i, database, shownNames(m))
		}
	}
}

// boxAt is the screen cell of the top left corner of the popup: the only box whose next row
// holds item.
func boxAt(t *testing.T, m Model, item string) (x, y int) {
	t.Helper()
	lines := strings.Split(screen(m), "\n")
	for i := 1; i < len(lines); i++ {
		before, _, ok := strings.Cut(lines[i], item)
		if !ok {
			continue
		}
		// the left border of the box is right before the item's name
		if col := ansi.StringWidth(before) - 1; col >= 0 && strings.HasSuffix(before, "│") && strings.Contains(lines[i-1], "╭") {
			return col, i - 1
		}
	}
	t.Fatalf("no popup holding %q:\n%s", item, screen(m))
	return 0, 0
}

// lineOf is the screen line holding text and the column it starts at.
func lineOf(t *testing.T, m Model, text string) (x, y int) {
	t.Helper()
	for i, l := range strings.Split(screen(m), "\n") {
		if before, _, ok := strings.Cut(l, text); ok {
			return ansi.StringWidth(before), i
		}
	}
	t.Fatalf("%q is not on the screen:\n%s", text, screen(m))
	return 0, 0
}

func assertWidths(t *testing.T, m Model, w int) {
	t.Helper()
	for i, l := range strings.Split(screen(m), "\n") {
		if got := ansi.StringWidth(l); got != w {
			t.Errorf("line %d is %d cells wide, want %d: %q", i, got, w, l)
		}
	}
}

func TestCompletionPosition(t *testing.T) {
	t.Parallel()
	in := &compIntro{objects: []db.Object{{Name: "zeta_table", Kind: db.ObjectTable}}}
	base := func(name string) Model { return compQuery(t, "cp-pos-"+name, in, true) }

	m := typing(base("below"), "SELECT * FROM ze")
	wordX, wordY := lineOf(t, m, "ze ")
	if x, y := boxAt(t, m, "zeta_table"); x != wordX || y != wordY+1 {
		t.Errorf("box at %d,%d, prefix at %d,%d:\n%s", x, y, wordX, wordY, screen(m))
	}
	assertWidths(t, m, 120)

	hidden := base("hidden")
	hidden.explorerHidden = true
	m = typing(hidden, "SELECT * FROM ze")
	wordX, _ = lineOf(t, m, "ze ")
	if x, _ := boxAt(t, m, "zeta_table"); x != wordX {
		t.Errorf("explorer hidden: box at column %d, prefix at %d", x, wordX)
	}

	// near the right edge the box moves left
	m = typing(send(base("right"), tea.PasteMsg{Content: strings.Repeat(" ", 80)}), "FROM ze")
	wordX, _ = lineOf(t, m, "ze ")
	if x, _ := boxAt(t, m, "zeta_table"); x >= wordX || x < 30 {
		t.Errorf("box at column %d, prefix at %d:\n%s", x, wordX, screen(m))
	}
	assertWidths(t, m, 120)

	// on the last editor lines of a maximized editor the box goes above the cursor line
	low := sized(base("above"), 80, 24)
	low = low.maximizePanel()
	m = typing(send(low, tea.PasteMsg{Content: strings.Repeat("\n", 30)}), "FROM ze")
	_, wordY = lineOf(t, m, "FROM ze")
	_, y := boxAt(t, m, "zeta_table")
	if height := len(shownNames(m)) + 2; y+height != wordY {
		t.Errorf("box from line %d, %d high, cursor on line %d:\n%s", y, height, wordY, screen(m))
	}
	assertWidths(t, m, 80)
}

func TestCompletionNotDrawnWithResultsMaximizedOrAfterDisconnect(t *testing.T) {
	t.Parallel()
	open := typing(compQuery(t, "cp-hide", &compIntro{}, true), "SELECT * FROM us")
	over := open
	over.overlay = overlayLeader
	if shown(over) {
		t.Error("shown under an overlay")
	}
	gone, _ := open.disconnect()
	if shown(gone) || gone.CompletionLoading() || gone.completion.active {
		t.Error("the popup survived the disconnect")
	}
}

func TestCompletionEscapesAndQuotesNames(t *testing.T) {
	t.Parallel()
	name := "ev\x1b]52;c;x\x07il"
	m := typing(compQuery(t, "cp-esc", &compIntro{objects: []db.Object{{Name: name, Kind: db.ObjectTable}}}, true), "FROM ev")
	if strings.Contains(m.View().Content, "\x1b]52;") {
		t.Fatal("an escape sequence reaches the screen")
	}
	if got := textOf(send(m, tabKey)); got != `FROM "`+name+`"` {
		t.Errorf("accepted %q", got)
	}
}

func TestCompletionHelpSection(t *testing.T) {
	t.Parallel()
	for vim, want := range map[bool][]string{true: {"Normal", "Insert", "Completion", "Query"}, false: {"Editor", "Completion", "Query"}} {
		m := compQuery(t, "cp-help", &compIntro{}, vim)
		var titles []string
		for _, s := range m.queryHelp(m.registry()) {
			titles = append(titles, s.Title)
		}
		if !slices.Equal(titles[:len(want)], want) {
			t.Errorf("vim %v: sections %v", vim, titles)
		}
	}
}
