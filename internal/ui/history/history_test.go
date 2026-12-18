package history

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func styles(t *testing.T) theme.Styles {
	t.Helper()
	th, _, err := theme.Load("vanitas", nil)
	if err != nil {
		t.Fatal(err)
	}
	return theme.NewStyles(th, false)
}

var at = time.Date(2026, 12, 16, 14, 3, 0, 0, time.Local)

func entries() []Entry {
	return []Entry{
		{ID: 3, Text: "SELECT * FROM missing", StartedAt: at, Duration: 1500 * time.Millisecond},
		{ID: 2, Text: "SELECT name FROM teams", StartedAt: at, Duration: 12 * time.Millisecond, OK: true},
		{ID: 1, Text: "SELECT total FROM orders", StartedAt: at, Duration: 3 * time.Millisecond, OK: true},
	}
}

func newModel(t *testing.T, es []Entry, off bool) Model {
	t.Helper()
	return New(Config{Connection: "notes", Entries: es, RecordingOff: off, Styles: styles(t), Registry: keymap.Defaults()})
}

func press(m Model, s string) (Model, tea.Msg) {
	k := tea.KeyPressMsg{Code: rune(s[0]), Text: s}
	switch s {
	case "esc":
		k = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		k = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "backspace":
		k = tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "down":
		k = tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		k = tea.KeyPressMsg{Code: tea.KeyUp}
	case "ctrl+a":
		k = tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}
	}
	m, cmd := m.Update(k)
	if cmd == nil {
		return m, nil
	}
	return m, cmd()
}

func typeText(m Model, s string) Model {
	for _, r := range s {
		m, _ = press(m, string(r))
	}
	return m
}

func TestLineFormat(t *testing.T) {
	t.Parallel()
	m := newModel(t, entries(), false)
	want := []string{
		"2026-12-16 14:03  1.5 s  ✗  SELECT * FROM missing",
		"2026-12-16 14:03  12 ms  ✓  SELECT name FROM teams",
		"2026-12-16 14:03  3 ms  ✓  SELECT total FROM orders",
	}
	got := m.Lines()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("lines %q, want %q", got, want)
	}
}

func TestFailureMarkUsesTheErrorStyle(t *testing.T) {
	t.Parallel()
	m := newModel(t, entries(), false)
	view := m.View(120, 40)
	if !strings.Contains(view, styles(t).StatusError.Render("✗")) {
		t.Errorf("the ✗ is not in the error style:\n%q", view)
	}
	if !strings.Contains(ansi.Strip(view), "History — notes") {
		t.Errorf("no title:\n%s", ansi.Strip(view))
	}
}

func TestLongStatementIsCutWithinTheWidth(t *testing.T) {
	t.Parallel()
	long := "SELECT " + strings.Repeat("x", 300)
	m := newModel(t, []Entry{{ID: 1, Text: long, StartedAt: at, OK: true}}, false)
	view := ansi.Strip(m.View(120, 40))
	found := false
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(l, "SELECT xxx") {
			found = true
			if !strings.Contains(l, "…") {
				t.Errorf("not cut with an ellipsis: %q", l)
			}
		}
		if w := ansi.StringWidth(l); w > 120 {
			t.Errorf("line of width %d: %q", w, l)
		}
	}
	if !found {
		t.Errorf("statement not shown:\n%s", view)
	}
}

func TestControlCharactersAreEscapedAndOnOneLine(t *testing.T) {
	t.Parallel()
	text := "SELECT '\x1b]52;c;x\x07'\nFROM t"
	m := newModel(t, []Entry{{ID: 1, Text: text, StartedAt: at, OK: true}}, false)
	view := m.View(120, 40)
	if strings.Contains(view, "\x07") || strings.Contains(strings.ReplaceAll(view, "\x1b[", ""), "\x1b]") {
		t.Errorf("raw control characters in the view: %q", view)
	}
	lines := m.Lines()
	if len(lines) != 1 || !strings.Contains(lines[0], `\x1b]52;c;x\x07`) || strings.Contains(lines[0], "\n") {
		t.Errorf("lines %q", lines)
	}
	if !strings.Contains(lines[0], "FROM t") {
		t.Errorf("the statement lost its second line: %q", lines)
	}
}

func TestFilterKeepsMatchesNewestFirstAndEscClearsThenCloses(t *testing.T) {
	t.Parallel()
	m := newModel(t, entries(), false)
	m, _ = press(m, "/")
	m = typeText(m, "tem")
	if got := m.Lines(); len(got) != 1 || !strings.Contains(got[0], "teams") {
		t.Fatalf("lines %q for the filter tem", got)
	}
	m, _ = press(m, "backspace")
	m = typeText(m, "a")
	lines := m.Lines()
	if len(lines) != 1 || !strings.Contains(lines[0], "teams") {
		t.Fatalf("lines %q for the filter tea", lines)
	}
	if !strings.Contains(ansi.Strip(m.View(120, 40)), "Filter: tea") {
		t.Error("the filter line is missing")
	}
	m, _ = press(m, "esc")
	if len(m.Lines()) != 3 {
		t.Errorf("esc did not clear the filter: %q", m.Lines())
	}
	if _, msg := press(m, "esc"); msg != (ClosedMsg{}) {
		t.Errorf("second esc gave %v", msg)
	}
}

func TestFilterOrderIsNewestFirst(t *testing.T) {
	t.Parallel()
	m := newModel(t, entries(), false)
	m, _ = press(m, "/")
	m = typeText(m, "t")
	lines := m.Lines()
	if len(lines) != 3 || !strings.Contains(lines[0], "missing") || !strings.Contains(lines[2], "orders") {
		t.Errorf("lines %q", lines)
	}
	m, _ = press(m, "enter")
	if m, msg := press(m, "enter"); msg != (InsertMsg{Text: "SELECT * FROM missing"}) || len(m.Lines()) != 3 {
		t.Errorf("enter after the filter gave %v", msg)
	}
}

func TestPasteEditsTheFilterOnlyWhileTyping(t *testing.T) {
	t.Parallel()
	m := newModel(t, entries(), false)
	m, _ = m.Update(tea.PasteMsg{Content: "orders"})
	if len(m.Lines()) != 3 {
		t.Error("a paste outside the filter must be ignored")
	}
	m, _ = press(m, "/")
	m, _ = m.Update(tea.PasteMsg{Content: "orders\n"})
	if lines := m.Lines(); len(lines) != 1 || !strings.Contains(lines[0], "orders") {
		t.Errorf("lines %q", lines)
	}
	m, _ = press(m, "ctrl+a")
	if len(m.Lines()) != 1 {
		t.Error("ctrl keys must not edit the filter")
	}
}

func TestDeleteRemovesTheLineAndEmitsItsID(t *testing.T) {
	t.Parallel()
	m := newModel(t, entries(), false)
	m, _ = press(m, "down")
	m, msg := press(m, "d")
	if msg != (DeleteMsg{ID: 2}) || len(m.Lines()) != 2 || strings.Contains(strings.Join(m.Lines(), "\n"), "teams") {
		t.Errorf("msg %v lines %q", msg, m.Lines())
	}
	if m, msg := press(m, "d"); msg != (DeleteMsg{ID: 1}) || len(m.Lines()) != 1 {
		t.Errorf("the cursor did not stay on a line: %v %q", msg, m.Lines())
	}
}

func TestCopyInsertAndDeleteAll(t *testing.T) {
	t.Parallel()
	m := newModel(t, entries(), false)
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	m, _ = press(m, "down") // past the end stays on the last line
	if _, msg := press(m, "y"); msg != (CopyMsg{Text: "SELECT total FROM orders"}) {
		t.Errorf("copy gave %v", msg)
	}
	m, _ = press(m, "up")
	if _, msg := press(m, "enter"); msg != (InsertMsg{Text: "SELECT name FROM teams"}) {
		t.Errorf("insert gave %v", msg)
	}
	if _, msg := press(m, "D"); msg != (DeleteAllMsg{}) {
		t.Errorf("D gave %v", msg)
	}
	if _, msg := press(m, "esc"); msg != (ClosedMsg{}) {
		t.Errorf("esc gave %v", msg)
	}
	if _, msg := press(m, "x"); msg != nil {
		t.Errorf("an unbound key gave %v", msg)
	}
}

func TestEmptyStates(t *testing.T) {
	t.Parallel()
	empty := newModel(t, nil, false)
	if got := empty.Notices(); len(got) != 1 || got[0] != "No history yet" {
		t.Errorf("empty %q", got)
	}
	if v := ansi.Strip(empty.View(120, 40)); !strings.Contains(v, "No history yet") || strings.Contains(v, "recording is off") {
		t.Errorf("empty view:\n%s", v)
	}
	if _, msg := press(empty, "d"); msg != nil {
		t.Errorf("d on an empty list gave %v", msg)
	}
	if _, msg := press(empty, "y"); msg != nil {
		t.Errorf("y on an empty list gave %v", msg)
	}
	off := newModel(t, nil, true)
	v := ansi.Strip(off.View(120, 40))
	if !strings.Contains(v, "No history yet") || !strings.Contains(v, "History recording is off (settings: history)") {
		t.Errorf("off view:\n%s", v)
	}
	m := newModel(t, entries(), false)
	m, _ = press(m, "/")
	m = typeText(m, "zzz")
	if got := m.Notices(); len(got) != 1 || got[0] != "No matching queries" {
		t.Errorf("no match %q", got)
	}
	if !strings.Contains(ansi.Strip(m.View(120, 40)), "No matching queries") {
		t.Error("the no match text is not shown")
	}
	if got := m.Clear().Notices(); got[0] != "No history yet" {
		t.Errorf("after clear %q", got)
	}
}

func TestTheWindowScrollsToTheCursor(t *testing.T) {
	t.Parallel()
	var es []Entry
	for i := range 30 {
		es = append(es, Entry{ID: int64(30 - i), Text: "SELECT " + string(rune('a'+i%26)) + string(rune('A'+i/26)), StartedAt: at, OK: true})
	}
	m := newModel(t, es, false)
	for range 25 {
		m, _ = press(m, "down")
	}
	view := ansi.Strip(m.View(100, 12))
	if !strings.Contains(view, es[25].Text) || strings.Contains(view, es[0].Text) {
		t.Errorf("the cursor line is not visible:\n%s", view)
	}
	if n := len(strings.Split(view, "\n")); n != 12 {
		t.Errorf("the view has %d lines", n)
	}
	for range 25 {
		m, _ = press(m, "up")
	}
	if view := ansi.Strip(m.View(100, 12)); !strings.Contains(view, es[0].Text) {
		t.Errorf("did not scroll back:\n%s", view)
	}
	if got := New(Config{Styles: styles(t)}).View(5, 3); got != "" {
		t.Errorf("tiny view %q", got)
	}
}

func TestRemoveByID(t *testing.T) {
	t.Parallel()
	m := newModel(t, entries(), false).Remove(2)
	if len(m.Lines()) != 2 || strings.Contains(strings.Join(m.Lines(), ""), "teams") {
		t.Errorf("lines %q", m.Lines())
	}
}
