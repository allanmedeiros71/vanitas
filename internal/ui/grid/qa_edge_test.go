package grid

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
)

// A column wider than the area must still fit: View promises each line is at most width cells.
func TestQANarrowAreaCellsFit(t *testing.T) {
	t.Parallel()
	m := New(styles(t, false), keymap.Defaults(), Options{MaxColumnWidth: 40}).
		SetData(cols("name", "other"), [][]db.Value{{txt(strings.Repeat("x", 40)), txt("y")}})
	for _, size := range [][2]int{{10, 3}, {20, 3}} {
		lines := strings.Split(m.View(size[0], size[1]), "\n")
		for i, l := range lines {
			if lipgloss.Width(l) > size[0] {
				t.Fatalf("area %v line %d is %d cells: %q", size, i, lipgloss.Width(l), l)
			}
		}
	}
}

// Terminal controls typed into the find line must not reach the terminal raw (S-03-03).
func TestQAFindLineNoRawEscape(t *testing.T) {
	t.Parallel()
	m := New(styles(t, false), keymap.Defaults(), Options{}).SetData(cols("a"), [][]db.Value{{txt("x")}})
	m, _ = do(m, "ctrl+f")
	m, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "\x1b]0;pwned\x07"})
	if v := m.View(40, 4); strings.Contains(v, "\x1b]0;") {
		t.Fatalf("raw escape in find line: %q", v)
	}
}

// The zebra background of a wide row must not push the line past the area either.
func TestQAZebraNarrowAreaCellsFit(t *testing.T) {
	t.Parallel()
	m := New(styles(t, false), keymap.Defaults(), Options{MaxColumnWidth: 40, Zebra: true}).
		SetData(cols("name"), [][]db.Value{{txt("a")}, {txt(strings.Repeat("y", 40))}})
	m, _ = do(m, "j")
	for i, l := range strings.Split(m.View(12, 3), "\n") {
		if lipgloss.Width(l) > 12 {
			t.Fatalf("line %d is %d cells: %q", i, lipgloss.Width(l), l)
		}
	}
}
