package grid

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
)

// A tab in a value is drawn as spaces, never as a raw tab (S-03-03).
func TestQATabBecomesSpaces(t *testing.T) {
	t.Parallel()
	m := one(t, Options{}, db.Column{Name: "c"}, txt("a\tb"))
	if got := m.Snapshot().Rows[0][0].Text; got != "a    b" {
		t.Fatalf("got %q", got)
	}
}

// Find keeps the current row inside the shown rows, and G goes to the last shown row.
func TestQAFindMovesCurrentRow(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 40)
	m, _ = do(m, "G")
	m, _ = do(m, "ctrl+f")
	m = typeText(m, "user017@example")
	m, _ = do(m, "enter", "l")
	_, v, ok := m.Current()
	if !ok || v.Text != "user017@example.test" {
		t.Fatalf("current after find: %v %q", ok, v.Text)
	}
	m, _ = do(m, "enter", "G")
	if s := m.Snapshot(); s.Row != 0 || len(s.Rows) != 1 {
		t.Fatalf("G with one shown row: row %d rows %d", s.Row, len(s.Rows))
	}
}

// Copying a row while a find is active copies the row shown, not the first loaded row.
func TestQACopyRowUsesFilteredRow(t *testing.T) {
	t.Parallel()
	c, r := users(40)
	m := New(styles(t, false), keymap.Defaults(), Options{CopyRow: true}).SetData(c, r)
	m, _ = do(m, "ctrl+f")
	m = typeText(m, "user017@example")
	if _, msg := do(m, "enter", "y"); msg != (CopyMsg{Text: "17\tuser017@example.test", What: "row"}) {
		t.Fatalf("y: %v", msg)
	}
}

// The current column stays inside the visible area when the view is narrow.
func TestQACurrentColumnNameVisible(t *testing.T) {
	t.Parallel()
	names := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}
	m := New(styles(t, false), keymap.Defaults(), Options{MaxColumnWidth: 20})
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
	header := ansi.Strip(strings.Split(m.View(30, 5), "\n")[0])
	if !strings.Contains(header, "foxtrot") || lipgloss.Width(header) > 30 {
		t.Fatalf("header %q", header)
	}
}

// Scrolling the cell view with j reaches the end of a value taller than the modal.
func TestQACellViewScrollsToEnd(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 74) + strings.Repeat("b", 74) + strings.Repeat("c", 74) +
		strings.Repeat("d", 74) + "EEE"
	m := one(t, Options{}, db.Column{Name: "profile", DBType: "TEXT"}, txt(long))
	m, _ = do(m, "v")
	if plain := ansi.Strip(m.View(80, 8)); !strings.Contains(plain, "aaaa") || strings.Contains(plain, "EEE") {
		t.Fatalf("top of the value: %s", plain)
	}
	for range 10 {
		m, _ = do(m, "j")
	}
	lines := strings.Split(m.View(80, 8), "\n")
	plain := ansi.Strip(strings.Join(lines, "\n"))
	if len(lines) != 8 || !strings.Contains(plain, "EEE") || strings.Contains(plain, "aaaa") {
		t.Fatalf("end of the value: %s", plain)
	}
}

// Esc only belongs to the grid while a find text is set.
func TestQAEscCapturedOnlyWithFindText(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 5)
	if m.Captures(press("esc")) {
		t.Fatal("esc without a find text is not the grid's")
	}
	m, _ = do(m, "ctrl+f")
	m = typeText(m, "x")
	m, _ = do(m, "enter")
	if !m.Captures(press("esc")) {
		t.Fatal("esc clears a find text")
	}
}
