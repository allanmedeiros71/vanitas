package editor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/perftest"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func plain(s string) []string { return strings.Split(ansi.Strip(s), "\n") }

func TestViewGutter(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "a\nb\nc")
	got := plain(m.View(40, 4, true))
	if len(got) != 4 {
		t.Fatalf("lines = %d, want 4", len(got))
	}
	for i, prefix := range []string{"  1 a", "  2 b", "  3 c", "    "} {
		if !strings.HasPrefix(got[i], prefix) {
			t.Errorf("line %d = %q, want prefix %q", i, got[i], prefix)
		}
	}
	for i, l := range got {
		if w := ansi.StringWidth(l); w != 40 {
			t.Errorf("line %d is %d cells wide, want 40", i, w)
		}
	}
	big := newEditor(t, strings.Repeat("x\n", 999)+"x")
	if first := plain(big.View(40, 3, false))[0]; !strings.HasPrefix(first, "   1 x") {
		t.Errorf("first = %q, want a 4-digit gutter", first)
	}
}

func TestViewPlaceholder(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "")
	for _, focused := range []bool{true, false} {
		first := plain(m.View(50, 3, focused))[0]
		if !strings.Contains(first, "  1 -- write SQL, ctrl+enter to run") {
			t.Errorf("focused=%v first = %q", focused, first)
		}
	}
	if m.Text() != "" {
		t.Fatal("placeholder became part of the buffer")
	}
	empty := New(Config{Styles: m.cfg.Styles})
	if first := plain(empty.View(10, 2, true))[0]; !strings.HasPrefix(first, "  1 ") {
		t.Errorf("first = %q", first)
	}
	if first := plain(empty.View(10, 2, false))[0]; !strings.HasPrefix(first, "  1 ") {
		t.Errorf("first = %q", first)
	}
}

func TestViewHorizontalScroll(t *testing.T) {
	t.Parallel()
	m := newEditor(t, strings.Repeat("0123456789", 10)).SetCursor(Pos{0, 95})
	first := plain(m.View(24, 2, true))[0]
	if !strings.HasPrefix(first, "  1 67890123456789012345") {
		t.Fatalf("line = %q, cursor column not visible", first)
	}
	m = m.SetCursor(Pos{0, 0})
	first = plain(m.View(24, 2, true))[0]
	if !strings.Contains(first, "0123") {
		t.Fatalf("line = %q, scroll did not return", first)
	}
}

func TestViewVerticalScroll(t *testing.T) {
	t.Parallel()
	m := newEditor(t, strings.Repeat("x\n", 49)+"x").SetCursor(Pos{40, 0})
	got := plain(m.View(20, 5, true))
	if !strings.HasPrefix(got[4], " 41 ") {
		t.Fatalf("last row = %q, want line 41", got[4])
	}
	m = m.SetCursor(Pos{0, 0})
	if got = plain(m.View(20, 5, true)); !strings.HasPrefix(got[0], "  1 ") {
		t.Fatalf("first row = %q", got[0])
	}
}

func TestViewHighlight(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "SELECT 'x', 42, count(*) FROM t -- note")
	st := m.cfg.Styles
	out := m.View(60, 2, false)
	for name, want := range map[string]string{
		"keyword": st.SQLKeyword.Render("SELECT"),
		"string":  st.SQLString.Render("'x'"),
		"number":  st.SQLNumber.Render("42"),
		"comment": st.SQLComment.Render("-- note"),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("%s: %q not in %q", name, want, out)
		}
	}
}

func TestClassOf(t *testing.T) {
	t.Parallel()
	for tt, want := range map[chroma.TokenType]uint8{
		chroma.KeywordReserved:      clsKeyword,
		chroma.LiteralStringSingle:  clsString,
		chroma.LiteralNumberInteger: clsNumber,
		chroma.CommentSingle:        clsComment,
		chroma.CommentMultiline:     clsComment,
		chroma.NameFunction:         clsFunction,
		chroma.NameBuiltin:          clsFunction,
		chroma.OperatorWord:         clsOperator,
		chroma.Punctuation:          clsOperator,
		chroma.Name:                 clsNone,
		chroma.Text:                 clsNone,
	} {
		if got := classOf(tt); got != want {
			t.Errorf("classOf(%v) = %d, want %d", tt, got, want)
		}
	}
	m := newEditor(t, "")
	st := m.cfg.Styles
	if st.SQLFunction.Render("f") != m.styleOf(clsFunction).Render("f") || m.styleOf(clsNone).Render("f") != "f" {
		t.Error("styleOf does not map the style ids")
	}
}

func TestViewHighlightDialects(t *testing.T) {
	t.Parallel()
	for _, d := range []string{"postgres", "mysql", "sqlite", "other", ""} {
		m := newEditor(t, "SELECT 1")
		m.lex = lexerFor(d)
		if out := m.View(30, 1, false); !strings.Contains(out, m.cfg.Styles.SQLKeyword.Render("SELECT")) {
			t.Errorf("dialect %q: keyword not highlighted", d)
		}
	}
}

func TestViewMultilineCommentAbove(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "/* open\nmiddle\nclose */ SELECT 1").SetCursor(Pos{2, 0})
	out := m.View(40, 1, false)
	if !strings.Contains(out, m.cfg.Styles.SQLComment.Render("close */")) {
		t.Fatalf("comment tail not coloured: %q", out)
	}
}

func TestViewKeepsOpenCommentWhileTyping(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "/* open\nmiddle\nclose */ SELECT 1").SetCursor(Pos{2, 0})
	m.View(40, 1, true)
	m = press(m, typed("zz")...)
	out := m.View(40, 1, false)
	if !strings.Contains(out, m.cfg.Styles.SQLComment.Render("zzclose */")) {
		t.Fatalf("open comment lost after typing: %q", out)
	}
	// the comment is closed above the window: the context is retokenised and the keyword is back
	m = m.SetText("/* open\nmiddle */\nSELECT 1").SetCursor(Pos{2, 0})
	if out = m.View(40, 1, false); !strings.Contains(out, m.cfg.Styles.SQLKeyword.Render("SELECT")) {
		t.Fatalf("keyword not coloured: %q", out)
	}
	m = m.SetText("/* open\nmiddle\nSELECT 1").SetCursor(Pos{2, 0})
	if out = m.View(40, 1, false); strings.Contains(out, m.cfg.Styles.SQLKeyword.Render("SELECT")) {
		t.Fatalf("keyword coloured inside a comment: %q", out)
	}
}

func TestViewCachesByVersion(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "SELECT 1")
	m.View(30, 3, true)
	first := m.vw.classes
	m = m.SetCursor(Pos{0, 3})
	m.View(30, 3, true)
	if &first[0][0] != &m.vw.classes[0][0] {
		t.Fatal("a cursor move tokenised again")
	}
	m = press(m, typed("x")...)
	m.View(30, 3, true)
	if &first[0][0] == &m.vw.classes[0][0] {
		t.Fatal("an edit kept the cached tokens")
	}
}

func TestViewBracket(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "SELECT * FROM t WHERE id IN (1, 2)")
	st := m.cfg.Styles
	for _, col := range []int{33, 34} { // on ")" and just after it
		out := m.SetCursor(Pos{0, col}).View(60, 1, true)
		if !strings.Contains(out, st.Bracket.Render("(")) {
			t.Errorf("col %d: ( is not a Bracket: %q", col, out)
		}
	}
	out := m.SetCursor(Pos{0, 28}).View(60, 1, true) // on "("
	if !strings.Contains(out, st.Bracket.Render(")")) {
		t.Errorf(") is not a Bracket: %q", out)
	}
	if strings.Contains(m.SetCursor(Pos{0, 33}).View(60, 1, false), st.Bracket.Render("(")) {
		t.Error("bracket shown while unfocused")
	}
}

func TestMatchBracket(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		text string
		cur  Pos
		want Pos
		ok   bool
	}{
		{"nested forward", "a(b(c)d)e", Pos{0, 1}, Pos{0, 7}, true},
		{"nested backward", "a(b(c)d)e", Pos{0, 7}, Pos{0, 1}, true},
		{"across lines", "{\n\n  x\n}", Pos{0, 0}, Pos{3, 0}, true},
		{"back across lines", "[\n\n]", Pos{2, 0}, Pos{0, 0}, true},
		{"unmatched", "(a", Pos{0, 0}, Pos{}, false},
		{"unmatched backward", "a)", Pos{0, 1}, Pos{}, false},
		{"no bracket", "abc", Pos{0, 1}, Pos{}, false},
		{"empty", "", Pos{0, 0}, Pos{}, false},
		{"other type ignored", "(]x)", Pos{0, 0}, Pos{0, 3}, true},
	} {
		got, ok := newEditor(t, tc.text).SetCursor(tc.cur).matchBracket()
		if ok != tc.ok || got != tc.want {
			t.Errorf("%s: got %v %v, want %v %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
	far := "(" + strings.Repeat("x", maxBracketScan) + ")"
	if _, ok := newEditor(t, far).matchBracket(); ok {
		t.Error("matched a bracket further than the scan limit")
	}
	near := "(" + strings.Repeat("x", maxBracketScan-2) + ")"
	if _, ok := newEditor(t, near).matchBracket(); !ok {
		t.Error("missed a bracket inside the scan limit")
	}
}

func TestViewSelectionAndCursor(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "abc\ndef")
	st := m.cfg.Styles
	m = press(m, mod(tea.KeyRight, tea.ModShift), mod(tea.KeyRight, tea.ModShift))
	out := m.View(30, 2, true)
	if !strings.Contains(out, st.Selected.Render("ab")) || !strings.Contains(out, st.Cursor.Render("c")) {
		t.Fatalf("selection/cursor not rendered: %q", out)
	}
	m = press(m, mod(tea.KeyDown, tea.ModShift), mod(tea.KeyDown, tea.ModShift))
	out = m.View(30, 2, true)
	if !strings.Contains(out, st.Selected.Render("abc ")) && !strings.Contains(out, st.Selected.Render("abc")) {
		t.Fatalf("multi-line selection not rendered: %q", out)
	}
	// a cursor at the end of a line and on an empty line is a reverse space
	eol := newEditor(t, "ab\n").SetCursor(Pos{0, 2})
	if out := eol.View(20, 2, true); !strings.Contains(out, st.Cursor.Render(" ")) {
		t.Errorf("end of line cursor missing: %q", out)
	}
	if out := eol.SetCursor(Pos{1, 0}).View(20, 2, true); !strings.Contains(out, st.Cursor.Render(" ")) {
		t.Errorf("empty line cursor missing: %q", out)
	}
	if out := eol.SetCursor(Pos{1, 0}).View(20, 2, false); strings.Contains(out, st.Cursor.Render(" ")) {
		t.Errorf("cursor drawn while unfocused: %q", out)
	}
}

func TestViewVisualSelection(t *testing.T) {
	t.Parallel()
	m := keys(normalAt(t, "abc\ndef", 1, 1), "v l l")
	st := m.cfg.Styles
	out := m.View(30, 2, true)
	if !strings.Contains(out, st.Selected.Render("ab")) || !strings.Contains(out, st.Cursor.Render("c")) {
		t.Errorf("VISUAL not rendered: %q", out)
	}
	one := keys(normalAt(t, "abc", 1, 2), "v")
	if out := one.View(30, 1, false); !strings.Contains(out, st.Selected.Render("b")) {
		t.Errorf("one selected character not rendered: %q", out)
	}
	lines := keys(normalAt(t, "abc\ndef", 1, 1), "V j").View(30, 2, true)
	if !strings.Contains(lines, st.Selected.Render("abc ")) || !strings.Contains(lines, st.Selected.Render("ef")) {
		t.Errorf("V-LINE not rendered: %q", lines)
	}
}

func TestViewControlCharactersEscaped(t *testing.T) {
	t.Parallel()
	payload := "SELECT '\x1b]52;c;aGk=\x07'"
	m := newEditor(t, payload)
	for _, focused := range []bool{true, false} {
		out := m.View(60, 2, focused)
		if !strings.Contains(ansi.Strip(out), `\x1b]52;c;aGk=\x07`) {
			t.Fatalf("escaped payload not visible: %q", ansi.Strip(out))
		}
		if strings.Contains(out, "\x1b]") || strings.Contains(out, "\x07") {
			t.Fatalf("raw OSC or BEL in the output: %q", out)
		}
	}
	tab := newEditor(t, "a\tb")
	if first := plain(tab.View(30, 1, false))[0]; !strings.Contains(first, "a    b") {
		t.Errorf("tab = %q", first)
	}
}

func TestViewWideRunesAndTab(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "日本語x\ty").SetCursor(Pos{0, 3})
	first := plain(m.View(30, 1, true))[0]
	if !strings.Contains(first, "日本語x    y") || ansi.StringWidth(first) != 30 {
		t.Fatalf("line = %q (%d cells)", first, ansi.StringWidth(first))
	}
	if !strings.Contains(m.View(30, 1, true), m.cfg.Styles.Cursor.Render("x")) {
		t.Error("cursor not on the x after wide runes")
	}
	// scroll so a wide rune is cut at the left edge: the cell is blank, the width stays exact
	long := newEditor(t, strings.Repeat("日", 30)).SetCursor(Pos{0, 29})
	line := plain(long.View(20, 1, true))[0]
	if ansi.StringWidth(line) != 20 {
		t.Fatalf("scrolled line is %d cells: %q", ansi.StringWidth(line), line)
	}
}

func TestViewTinySize(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "abc")
	if m.View(0, 3, true) != "" || m.View(10, 0, true) != "" {
		t.Fatal("empty window must render nothing")
	}
	if got := plain(m.View(3, 1, true)); len(got) != 1 || ansi.StringWidth(got[0]) != 3 {
		t.Fatalf("narrow view = %q", got)
	}
}

func TestTypeMiddleOf5000LinesIsFast(t *testing.T) {
	const keys = 200
	var m Model
	best, all := perftest.Fastest(10*time.Millisecond, perftest.Batches, keys, func() func(int) {
		m = bigEditor(t)
		return func(int) {
			m = press(m, tea.KeyPressMsg{Code: 'x', Text: "x"})
			m.View(116, 13, true)
		}
	})
	t.Logf("best average Update+View on 5000 lines: %v (batches %v)", best, all)
	if best >= 10*time.Millisecond {
		t.Fatalf("average Update+View = %v in every batch %v, want under 10ms", best, all)
	}
	if got := m.Lines(); got != 5000 {
		t.Fatalf("lines = %d", got)
	}
}

func BenchmarkTypeMiddleOf5000Lines(b *testing.B) {
	th, _, _ := theme.Load("dracula", nil)
	m := bigEditorWith(theme.NewStyles(th, false))
	b.ResetTimer()
	for range b.N {
		m, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
		m.View(116, 13, true)
	}
}

func TestCellOfTheLastView(t *testing.T) {
	t.Parallel()
	m := newEditor(t, strings.Repeat("x\n", 9)+"界\tab"+strings.Repeat("y", 50))
	if _, _, ok := m.CellOf(Pos{0, 0}); ok {
		t.Error("a cell before any View")
	}
	m = m.SetCursor(Pos{9, 0})
	m.View(24, 4, true) // lines 7..10, a gutter of 3 and a space, 20 cells of text
	for _, tc := range []struct {
		p    Pos
		x, y int
		ok   bool
	}{
		{Pos{9, 0}, 4, 3, true},
		{Pos{9, 1}, 6, 3, true},   // after a wide rune
		{Pos{9, 3}, 11, 3, true},  // after a tab and a letter
		{Pos{9, 54}, 23, 3, true}, // clamped to the right edge
		{Pos{6, 1}, 5, 0, true},
		{Pos{5, 0}, 0, 0, false}, // above the window
	} {
		x, y, ok := m.CellOf(tc.p)
		if x != tc.x || y != tc.y || ok != tc.ok {
			t.Errorf("CellOf(%v) = %d,%d,%v want %d,%d,%v", tc.p, x, y, ok, tc.x, tc.y, tc.ok)
		}
	}
	m = m.SetCursor(Pos{9, 54})
	m.View(24, 4, true) // scrolled to the right
	if x, _, _ := m.CellOf(Pos{9, 0}); x != 4 {
		t.Errorf("a column left of the window is at %d, want the left edge 4", x)
	}
}

func bigEditor(t *testing.T) Model {
	t.Helper()
	th, _, _ := theme.Load("dracula", nil)
	return bigEditorWith(theme.NewStyles(th, false))
}

func bigEditorWith(st theme.Styles) Model {
	var sb strings.Builder
	for i := range 5000 {
		if i > 0 {
			sb.WriteByte('\n')
		}
		fmt.Fprintf(&sb, "SELECT %d, 'text %d' FROM t WHERE id = %d; -- line %d", i, i, i, i)
	}
	m := New(Config{Dialect: "postgres", Styles: st, Registry: keymap.Defaults()}).SetText(sb.String())
	return m.SetCursor(Pos{2499, 0})
}
