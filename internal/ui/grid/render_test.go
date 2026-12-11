package grid

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
)

func one(t *testing.T, opts Options, c db.Column, v db.Value) Model {
	t.Helper()
	m := New(styles(t, false), keymap.Defaults(), opts)
	return m.SetData([]db.Column{c}, [][]db.Value{{v}})
}

func TestTruncation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		v    db.Value
		max  int
		want string
	}{
		{"email", txt("user001@example.test"), 12, "user001@exa…"},
		{"wide runes", txt("日本語のテキスト"), 12, "日本語のテ…"},
		{"escape", txt("\x1b]0;pwned\x07"), 12, `\x1b]0;pwne…`},
		{"newline", txt("line one\nline two"), 12, "line one↵li…"},
		{"binary kept whole", db.Value{Bytes: make([]byte, 1234)}, 12, "<bytes 1.2 KB>"},
		{"null", db.Value{Null: true}, 12, "NULL"},
		{"empty", txt(""), 12, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := one(t, Options{MaxColumnWidth: tt.max}, db.Column{Name: "c"}, tt.v)
			if got := m.Snapshot().Rows[0][0].Text; got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
			if raw := m.View(40, 3); strings.Contains(raw, "\x1b]0;") {
				t.Fatalf("raw escape in view: %q", raw)
			}
		})
	}
}

func TestHeaderTruncatedLikeCells(t *testing.T) {
	t.Parallel()
	m := one(t, Options{MaxColumnWidth: 6}, db.Column{Name: "very_long_header"}, txt("a"))
	if got := strings.Split(ansi.Strip(m.View(40, 3)), "\n")[0]; strings.TrimSpace(got) != "very_…" {
		t.Fatalf("%q", got)
	}
}

func TestNullStyleAndBlankCells(t *testing.T) {
	t.Parallel()
	c := cols("a", "b")
	m := New(styles(t, false), keymap.Defaults(), Options{}).SetData(c, [][]db.Value{{{Null: true}, txt("")}})
	m, _ = do(m, "l")
	line := strings.Split(m.View(40, 3), "\n")[1]
	want := m.st.Null.Render(pad("NULL", 4))
	if !strings.Contains(line, want) {
		t.Fatalf("NULL not in the Null style: %q", line)
	}
}

func TestZebra(t *testing.T) {
	t.Parallel()
	for _, zebra := range []bool{true, false} {
		m := newGrid(t, Options{Zebra: zebra}, 4)
		m, _ = do(m, "G")
		lines := strings.Split(m.View(60, 6), "\n")
		bg := m.st.Zebra.Render(" ")
		seq := bg[:strings.Index(bg, " ")]
		if seq == "" {
			t.Fatal("zebra style has no sequence")
		}
		got1, got2 := strings.Contains(lines[1], seq), strings.Contains(lines[2], seq)
		if got1 || got2 != zebra {
			t.Fatalf("zebra=%v row1=%v row2=%v", zebra, got1, got2)
		}
		if zebra && lipgloss.Width(lines[2]) != 60 {
			t.Fatalf("zebra fills the line: %d", lipgloss.Width(lines[2]))
		}
	}
}

func TestZebraNullKeepsBackground(t *testing.T) {
	t.Parallel()
	m := New(styles(t, false), keymap.Defaults(), Options{Zebra: true}).
		SetData(cols("a"), [][]db.Value{{txt("x")}, {{Null: true}}})
	line := strings.Split(m.View(20, 4), "\n")[2]
	want := m.st.Null.Inherit(m.st.Zebra).Render("NULL")
	if !strings.Contains(line, want) {
		t.Fatalf("%q", line)
	}
}

func TestSelectedCellNoColor(t *testing.T) {
	t.Parallel()
	m := New(styles(t, true), keymap.Defaults(), Options{}).SetData(cols("a", "b"), [][]db.Value{{txt("x"), txt("y")}})
	line := strings.Split(m.View(20, 3), "\n")[1]
	if !strings.Contains(line, "\x1b[7mx") {
		t.Fatalf("reverse video expected: %q", line)
	}
}

func TestNoRowsShowsHeaderOnly(t *testing.T) {
	t.Parallel()
	m := New(styles(t, false), keymap.Defaults(), Options{}).SetData(cols("id", "email"), nil)
	lines := strings.Split(ansi.Strip(m.View(30, 4)), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "id │ email") || strings.TrimSpace(lines[1]) != "" {
		t.Fatalf("%q", lines)
	}
}

func TestRowWindowFollowsCurrentRow(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 50)
	m, _ = do(m, "G")
	view := ansi.Strip(m.View(40, 6))
	if !strings.Contains(view, "user050@example.test") || strings.Contains(view, "user001@") {
		t.Fatalf("%s", view)
	}
	m, _ = do(m, "g", "g")
	if view = ansi.Strip(m.View(40, 6)); !strings.Contains(view, "user001@") {
		t.Fatalf("%s", view)
	}
}

func TestViewSizeAndSpeed(t *testing.T) {
	t.Parallel()
	c := make([]db.Column, 100)
	for i := range c {
		c[i] = db.Column{Name: fmt.Sprintf("column_%d", i)}
	}
	rows := make([][]db.Value, 10000)
	for r := range rows {
		rows[r] = make([]db.Value, 100)
		for i := range rows[r] {
			rows[r][i] = txt(fmt.Sprintf("value %d/%d", r, i))
		}
	}
	m := New(styles(t, false), keymap.Defaults(), Options{Zebra: true}).SetData(c, rows)
	m.View(90, 30)
	m, _ = do(m, "G", "$")
	start := time.Now()
	out := m.View(90, 30)
	if d := time.Since(start); d > 20*time.Millisecond {
		t.Fatalf("View took %v", d)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 30 {
		t.Fatalf("%d lines", len(lines))
	}
	for i, l := range lines {
		if lipgloss.Width(l) > 90 {
			t.Fatalf("line %d is %d cells", i, lipgloss.Width(l))
		}
	}
}

func TestTinyAreas(t *testing.T) {
	t.Parallel()
	m := newGrid(t, Options{}, 3)
	if m.View(0, 5) != "" || m.View(5, 0) != "" {
		t.Fatal("empty area")
	}
	m, _ = do(m, "v")
	for _, size := range [][2]int{{3, 3}, {10, 4}, {6, 8}} {
		lines := strings.Split(m.View(size[0], size[1]), "\n")
		if len(lines) != size[1] {
			t.Fatalf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if lipgloss.Width(l) > size[0] {
				t.Fatalf("%v: wide line %q", size, l)
			}
		}
	}
}

func TestCellView(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("0123456789", 30)
	c := []db.Column{{Name: "profile", DBType: "TEXT"}, {Name: "n", DBType: "TEXT"}, {Name: "e", DBType: "TEXT"}, {Name: "b", DBType: "BLOB"}}
	rows := [][]db.Value{{txt(long), {Null: true}, txt("a\x1bb"), {Bytes: make([]byte, 1234)}}}
	m := New(styles(t, false), keymap.Defaults(), Options{}).SetData(c, rows)
	m.View(80, 20)
	for _, open := range []string{"v", "enter"} {
		o, _ := do(m, open)
		if !o.CellViewOpen() {
			t.Fatalf("%s opens", open)
		}
	}
	o, _ := do(m, "v")
	if !o.Captures(press("z")) {
		t.Fatal("captures every key")
	}
	lines := strings.Split(o.View(80, 20), "\n")
	if len(lines) != 20 {
		t.Fatalf("%d lines", len(lines))
	}
	plain := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(plain, "profile (TEXT)") {
		t.Fatalf("title missing:\n%s", plain)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > 80 {
			t.Fatalf("wide line %q", l)
		}
	}
	// 300 characters in an inner width of 74 wrap to 5 lines; the modal is 5+3 high
	if n := strings.Count(plain, "\n") + 1; n != 20 || !strings.Contains(plain, "╭") {
		t.Fatalf("modal missing:\n%s", plain)
	}
	if got := strings.Count(plain, "0123456789"); got < 7 {
		t.Fatalf("value not wrapped over the modal: %d", got)
	}
	o2, _ := do(o, "j")
	if o2.vw.cvOff == 0 {
		t.Fatal("j scrolls")
	}
	o2.View(80, 20)
	if o2, _ = do(o2, "k"); o2.vw.cvOff > 1 {
		t.Fatal("k scrolls back")
	}
	if _, msg := do(o, "y"); msg != (CopyMsg{Text: long, What: "cell"}) {
		t.Fatalf("y: %v", msg)
	}
	o, _ = do(o, "z")
	if !o.CellViewOpen() {
		t.Fatal("other keys do nothing")
	}
	o, _ = do(o, "esc")
	if o.CellViewOpen() {
		t.Fatal("esc closes")
	}
}

func TestCellViewValues(t *testing.T) {
	t.Parallel()
	c := []db.Column{{Name: "n", DBType: "TEXT"}, {Name: "e", DBType: "TEXT"}, {Name: "b", DBType: "BLOB"}}
	rows := [][]db.Value{{{Null: true}, txt("a\x1bb\nsecond"), {Bytes: make([]byte, 1234)}}}
	m := New(styles(t, false), keymap.Defaults(), Options{}).SetData(c, rows)
	o, _ := do(m, "v")
	if v := o.View(60, 12); !strings.Contains(v, o.st.Null.Render("NULL")) {
		t.Fatalf("NULL style: %q", v)
	}
	o, _ = do(m, "l", "v")
	if v := ansi.Strip(o.View(60, 12)); !strings.Contains(v, `a\x1bb`) || !strings.Contains(v, "second") {
		t.Fatalf("visible escape and newline: %s", v)
	}
	o, _ = do(m, "$", "v")
	if v := ansi.Strip(o.View(60, 12)); !strings.Contains(v, "<bytes 1.2 KB>") || !strings.Contains(v, "b (BLOB)") {
		t.Fatalf("binary: %s", v)
	}
}
