package grid

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func styles(t *testing.T, noColor bool) theme.Styles {
	t.Helper()
	th, _, err := theme.Load("vanitas", nil)
	if err != nil {
		t.Fatal(err)
	}
	return theme.NewStyles(th, noColor)
}

func press(s string) tea.KeyPressMsg {
	named := map[string]rune{
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "backspace": tea.KeyBackspace,
		"down": tea.KeyDown, "up": tea.KeyUp, "left": tea.KeyLeft, "right": tea.KeyRight,
	}
	if code, ok := named[s]; ok {
		return tea.KeyPressMsg{Code: code}
	}
	if rest, ok := strings.CutPrefix(s, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: []rune(rest)[0], Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

func do(m Model, keys ...string) (Model, tea.Msg) {
	var msg tea.Msg
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = m.Update(press(k))
		msg = nil
		if cmd != nil {
			msg = cmd()
		}
	}
	return m, msg
}

func typeText(m Model, s string) Model {
	for _, r := range s {
		m, _ = m.Update(press(string(r)))
	}
	return m
}

func cols(names ...string) []db.Column {
	out := make([]db.Column, len(names))
	for i, n := range names {
		out[i] = db.Column{Name: n, DBType: "TEXT"}
	}
	return out
}

func txt(s string) db.Value { return db.Value{Text: s} }

func users(n int) ([]db.Column, [][]db.Value) {
	rows := make([][]db.Value, n)
	for i := range rows {
		rows[i] = []db.Value{txt(fmt.Sprint(i + 1)), txt(fmt.Sprintf("user%03d@example.test", i+1))}
	}
	return cols("id", "email"), rows
}

func newGrid(t *testing.T, opts Options, n int) Model {
	t.Helper()
	m := New(styles(t, false), keymap.Defaults(), opts)
	c, r := users(n)
	m = m.SetData(c, r)
	m.View(80, 20)
	return m
}

func TestNavigation(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 40)
	m, _ = do(m, "l", "j")
	if s := m.Snapshot(); s.Row != 1 || s.Col != 1 {
		t.Fatalf("got %d,%d", s.Row, s.Col)
	}
	m, _ = do(m, "0")
	if m.Snapshot().Col != 0 {
		t.Fatal("0")
	}
	m, _ = do(m, "$")
	if m.Snapshot().Col != 1 {
		t.Fatal("$")
	}
	m, _ = do(m, "0", "w", "w")
	if m.Snapshot().Col != 1 {
		t.Fatal("w w clamps")
	}
	m, _ = do(m, "b")
	if m.Snapshot().Col != 0 {
		t.Fatal("b")
	}
	m, _ = do(m, "G")
	if m.Snapshot().Row != 39 {
		t.Fatal("G")
	}
	m, _ = do(m, "g", "g")
	if m.Snapshot().Row != 0 {
		t.Fatal("gg")
	}
	m, _ = do(m, "ctrl+d")
	s := m.Snapshot()
	if s.VisibleRows != 19 || s.Row != 9 {
		t.Fatalf("ctrl+d: row %d visible %d", s.Row, s.VisibleRows)
	}
	m, _ = do(m, "ctrl+u", "k", "left", "up", "right", "down")
	if s := m.Snapshot(); s.Row != 1 || s.Col != 1 {
		t.Fatalf("got %d,%d", s.Row, s.Col)
	}
}

func TestPendingPrefixCaptured(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 5)
	m, _ = do(m, "G")
	if !m.Captures(press("g")) {
		t.Fatal("g starts a sequence")
	}
	m, _ = do(m, "g")
	if !m.Captures(press("x")) {
		t.Fatal("pending prefix captures")
	}
	m, _ = do(m, "x")
	if m.Snapshot().Row != 4 {
		t.Fatal("g x does nothing")
	}
	if m.Captures(press("x")) {
		t.Fatal("x is not a grid key")
	}
}

func TestHorizontalScrollMovesWholeColumns(t *testing.T) {
	t.Parallel()
	m := New(styles(t, false), keymap.Defaults(), Options{MaxColumnWidth: 20})
	names := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}
	row := make([]db.Value, len(names))
	for i := range row {
		row[i] = txt(strings.Repeat("x", 10))
	}
	m = m.SetData(cols(names...), [][]db.Value{row})
	m.View(30, 5)
	for range 5 {
		m, _ = do(m, "l")
		m.View(30, 5)
	}
	s := m.Snapshot()
	if s.Col != 5 || s.FirstCol != 4 {
		t.Fatalf("col %d first %d", s.Col, s.FirstCol)
	}
	m, _ = do(m, "0")
	m.View(30, 5)
	if m.Snapshot().FirstCol != 0 {
		t.Fatal("scrolls back")
	}
}

func TestMessages(t *testing.T) {
	t.Parallel()
	c := []db.Column{{Name: "name", DBType: "TEXT"}, {Name: "blob", DBType: "BLOB"}, {Name: "n", DBType: "TEXT"}}
	rows := [][]db.Value{{txt("ana"), {Bytes: []byte{0xab, 0x01, 0xff}}, {Null: true}}}
	m := New(styles(t, false), keymap.Defaults(), Options{}).SetData(c, rows)
	_, msg := do(m, "K")
	if msg != (SortMsg{Column: "name"}) {
		t.Fatalf("K: %v", msg)
	}
	_, msg = do(m, "J")
	if msg != (SortMsg{Column: "name", Desc: true}) {
		t.Fatalf("J: %v", msg)
	}
	_, msg = do(m, "y")
	if msg != (CopyMsg{Text: "ana", What: "cell"}) {
		t.Fatalf("y: %v", msg)
	}
	_, msg = do(m, "l", "y")
	if msg != (CopyMsg{Text: "0xab01ff", What: "cell"}) {
		t.Fatalf("y bytes: %v", msg)
	}
	_, msg = do(m, "$", "y")
	if msg != (CopyMsg{Text: "NULL", What: "cell"}) {
		t.Fatalf("y null: %v", msg)
	}
	ns := New(styles(t, false), keymap.Defaults(), Options{NoSort: true, CopyRow: true}).SetData(c, rows)
	if _, msg = do(ns, "K"); msg != nil {
		t.Fatalf("NoSort: %v", msg)
	}
	if _, msg = do(ns, "J"); msg != nil {
		t.Fatalf("NoSort: %v", msg)
	}
	_, msg = do(ns, "y")
	if msg != (CopyMsg{Text: "ana\t<bytes 3 B>\tNULL", What: "row"}) {
		t.Fatalf("row: %q", msg)
	}
}

func TestEmptyGridIgnoresKeys(t *testing.T) {
	t.Parallel()
	m := New(styles(t, false), keymap.Defaults(), Options{})
	if _, _, ok := m.Current(); ok {
		t.Fatal("no current cell")
	}
	m, msg := do(m, "j", "y", "K", "v", "+")
	if msg != nil || m.CellViewOpen() {
		t.Fatal("no effect")
	}
	if got := m.View(20, 3); strings.Count(got, "\n") != 2 {
		t.Fatalf("height: %q", got)
	}
}

func TestWiderAndNarrower(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{MaxColumnWidth: 12}, 3)
	m, _ = do(m, "l")
	if got := m.Snapshot().Rows[0][1].Text; got != "user001@exa…" {
		t.Fatal(got)
	}
	m, _ = do(m, "+", "+")
	if got := m.Snapshot().Rows[0][1].Text; got != "user001@example…" {
		t.Fatal(got)
	}
	m, _ = do(m, "-")
	if got := m.Snapshot().Rows[0][1].Text; got != "user001@examp…" {
		t.Fatal(got)
	}
	m, _ = do(m, "0", "-", "-", "-")
	if m.widths[0] != 2 {
		t.Fatalf("narrower below 4 changes nothing: %d", m.widths[0])
	}
	wide := m
	wide.widths = []int{499, 5}
	wide, _ = do(wide, "+", "+")
	if wide.widths[0] != 500 {
		t.Fatalf("capped at 500: %d", wide.widths[0])
	}
}

func TestFind(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 40)
	m, _ = do(m, "j", "j")
	m, _ = do(m, "ctrl+f")
	if !m.Captures(press("x")) || m.Captures(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl}) {
		t.Fatal("typing captures plain keys only")
	}
	m = typeText(m, "user017@example")
	if got := len(m.Snapshot().Rows); got != 1 {
		t.Fatalf("rows %d", got)
	}
	if st, on := m.FindStatus(); !on || st != "1 of 40 rows match" {
		t.Fatalf("%q %v", st, on)
	}
	if got := m.Snapshot().Rows[0][0].Full; got != "17" {
		t.Fatal(got)
	}
	if v := m.View(80, 6); !strings.HasPrefix(ansi.Strip(v), "Find: user017@example") {
		t.Fatalf("find line: %q", v)
	}
	m, _ = do(m, "enter")
	if m.Captures(press("x")) || !m.Captures(press("j")) {
		t.Fatal("back to navigation")
	}
	if !m.Captures(press("esc")) {
		t.Fatal("esc clears the find")
	}
	m, _ = do(m, "esc")
	if _, on := m.FindStatus(); on || len(m.Snapshot().Rows) != 40 {
		t.Fatal("cleared")
	}
}

func TestAppendRowsKeepsTheCellAndTheWidths(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 5)
	m, _ = do(m, "l", "j", "j")
	before := m.Snapshot()
	more := [][]db.Value{{txt("6"), txt("a-much-longer-email-than-before@example.test")}}
	next := m.AppendRows(more)
	snap := next.Snapshot()
	if len(snap.Rows) != 6 || snap.Row != before.Row || snap.Col != before.Col {
		t.Fatalf("rows %d cell %d,%d want 6 rows at %d,%d", len(snap.Rows), snap.Row, snap.Col, before.Row, before.Col)
	}
	if got := snap.Rows[5][1].Text; got == snap.Rows[5][1].Full {
		t.Errorf("the width must stay the one of the first rows, cell %q", got)
	}
	if len(m.Snapshot().Rows) != 5 {
		t.Error("AppendRows changed the receiver")
	}
}

func TestAppendRowsAppliesTheFind(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 3)
	m, _ = do(m, "ctrl+f")
	m = typeText(m, "zzz")
	m = m.AppendRows([][]db.Value{{txt("4"), txt("zzz@example.test")}, {txt("5"), txt("other")}})
	if rows := m.Snapshot().Rows; len(rows) != 1 || rows[0][0].Full != "4" {
		t.Errorf("rows %+v", rows)
	}
	if st, _ := m.FindStatus(); st != "1 of 5 rows match" {
		t.Errorf("status %q", st)
	}
}

func TestAtLastRow(t *testing.T) {
	t.Parallel()
	if New(styles(t, false), keymap.Defaults(), Options{}).AtLastRow() {
		t.Error("an empty grid has no last row")
	}
	m := newGrid(t, Options{}, 3)
	for i, want := range []bool{false, false, true} {
		if got := m.AtLastRow(); got != want {
			t.Errorf("row %d: %v", i, got)
		}
		m, _ = do(m, "j")
	}
}

func TestFindEditing(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 40)
	m, _ = do(m, "ctrl+f")
	m = typeText(m, "USER039")
	if got := len(m.Snapshot().Rows); got != 1 {
		t.Fatalf("case-insensitive subsequence: %d", got)
	}
	m, _ = do(m, "backspace", "backspace", "backspace", "backspace", "backspace", "backspace", "backspace")
	if _, on := m.FindStatus(); on {
		t.Fatal("empty text is inactive")
	}
	m = typeText(m, "zzz")
	if st, _ := m.FindStatus(); st != "0 of 40 rows match" {
		t.Fatal(st)
	}
	if _, _, ok := m.Current(); ok {
		t.Fatal("no current row")
	}
	m, _ = do(m, "esc")
	if len(m.Snapshot().Rows) != 40 || m.find.typing {
		t.Fatal("esc closes")
	}
}

func TestSetDataKeepsColumnByName(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 5)
	m, _ = do(m, "l", "j", "ctrl+f")
	m = typeText(m, "user")
	c, r := users(3)
	m = m.SetData(c, r)
	if s := m.Snapshot(); s.Col != 1 || s.Row != 0 || len(s.Rows) != 3 {
		t.Fatalf("%+v", s)
	}
	if _, on := m.FindStatus(); on {
		t.Fatal("find cleared")
	}
	m = m.SetData(cols("other"), [][]db.Value{{txt("a")}})
	if m.Snapshot().Col != 0 {
		t.Fatal("col reset")
	}
}
