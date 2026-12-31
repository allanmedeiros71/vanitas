package editor

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/perftest"
)

// run sends keys and returns the messages of the Cmds.
func run(m Model, seq string) (Model, []tea.Msg) {
	var out []tea.Msg
	for _, s := range strings.Fields(seq) {
		var cmd tea.Cmd
		m, cmd = m.Update(vimKey(s))
		if cmd != nil {
			out = append(out, cmd())
		}
	}
	return m, out
}

type textCase struct {
	line, col int
	keys      string
	want      string
}

func runTexts(t *testing.T, text string, cases []textCase) {
	t.Helper()
	for _, c := range cases {
		if got := keys(normalAt(t, text, c.line, c.col), c.keys).Text(); got != c.want {
			t.Errorf("%q from (%d,%d) %q: %q, want %q", text, c.line, c.col, c.keys, got, c.want)
		}
	}
}

func TestOperatorsOfTheFeatureOutline(t *testing.T) {
	t.Parallel()
	const line = "SELECT id, name FROM users"
	runTexts(t, line, []textCase{
		{1, 8, "d w", "SELECT , name FROM users"},
		{1, 8, "d 2 w", "SELECT name FROM users"},
		{1, 8, "d f ,", "SELECT  name FROM users"},
		{1, 16, "d $", "SELECT id, name"},
		{1, 1, "3 x", line[3:]},
		{1, 8, "c w x esc", "SELECT x, name FROM users"},
		{1, 1, "A ; esc", "SELECT id, name FROM users;"},
		{1, 9, "I ( esc", "(SELECT id, name FROM users"},
		{1, 1, "y y p", line + "\n" + line},
		{1, 8, "d w u", line},
		{1, 8, "d w u ctrl+r", "SELECT , name FROM users"},
		{1, 8, "v e d", "SELECT , name FROM users"},
	})
}

func TestLineOperatorsOfTheFeatureOutline(t *testing.T) {
	t.Parallel()
	runTexts(t, "one\ntwo\nthree", []textCase{
		{2, 1, "d d", "one\nthree"},
		{1, 1, "2 d d", "three"},
		{1, 1, "d d p", "two\none\nthree"},
		{2, 1, "d d P", "one\ntwo\nthree"},
		{1, 1, "d j", "three"},
		{2, 1, "c c x esc", "one\nx\nthree"},
		{1, 1, "o x esc", "one\nx\ntwo\nthree"},
		{1, 1, "O x esc", "x\none\ntwo\nthree"},
		{1, 1, "V j d", "three"},
	})
}

func TestOperatorRanges(t *testing.T) {
	t.Parallel()
	runTexts(t, "one two\nx", []textCase{
		{1, 1, "w d w", "one \nx"},
		{1, 1, "d 2 w", "\nx"},
		{1, 1, "d 3 w", ""},
		{1, 5, "d W", "one \nx"},
		{1, 1, "c W z", "z two\nx"},
		{1, 4, "c w z", "oneztwo\nx"},
		{1, 5, "d b", "two\nx"},
		{2, 1, "d b", "one \nx"},
		{1, 5, "d h", "onetwo\nx"},
		{1, 1, "d l", "ne two\nx"},
		{1, 5, "d 0", "two\nx"},
		{1, 5, "d ^", "two\nx"},
		{1, 1, "d e", " two\nx"},
		{2, 1, "d g g", ""},
		{1, 1, "d G", ""},
		{1, 1, "d t w", "wo\nx"},
		{1, 4, "d t t", "onetwo\nx"}, // t next to the character deletes the one under the cursor
		{1, 5, "d F o", "two\nx"},
		{1, 5, "d T o", "otwo\nx"},
		{1, 1, "d f z", "one two\nx"},
		{1, 1, "d f esc", "one two\nx"},
		{1, 1, "d g x", "one two\nx"},
		{1, 1, "d x", "one two\nx"},
		{1, 1, "d c", "one two\nx"},
		{1, 1, "d esc", "one two\nx"},
		{1, 1, "d %", "one two\nx"},
		{2, 1, "9 d d", "one two"},
		{1, 7, "9 x", "one tw\nx"},
	})
	runTexts(t, "a\nb\n\nc", []textCase{
		{1, 1, "d }", "\n\nc"},
		{4, 1, "d {", "a\nb\n\nc"}, // ends at column 0: stops at the end of the empty line
		{4, 1, "d 2 {", "\nc"},
		{3, 1, "d w", "a\nb\n\nc"},
		{3, 1, "d d", "a\nb\nc"},
		{4, 1, "d }", "a\nb\n\nc"},
		{4, 1, "d d", "a\nb\n"},
		{2, 1, "d k", "\nc"},
		{4, 1, "d j", "a\nb\n\nc"},
		{1, 1, "d k", "a\nb\n\nc"},
	})
	runTexts(t, "ab cd", []textCase{
		{1, 1, "d }", ""},
		{1, 5, "d w", "ab c"},
		{1, 4, "d w", "ab "},
		{1, 5, "c w z", "ab cz"},
		{1, 5, "d e", "ab cd"},
	})
	// $ and l cover the last character of a line
	runTexts(t, "abc", []textCase{
		{1, 3, "d $", "ab"},
		{1, 3, "d l", "ab"},
		{1, 3, "c $ z esc", "abz"},
		{1, 3, "c l z esc", "abz"},
		{1, 3, "3 d l", "ab"},
		{1, 2, "2 d l", "a"},
		{1, 3, "2 d $", "ab"},
	})
	runTexts(t, "", []textCase{{1, 1, "d $", ""}, {1, 1, "c l z", ""}, {1, 1, "c $ z", ""}})
	// cw on the last character of a word
	runTexts(t, "one two", []textCase{
		{1, 3, "c w x esc", "onx two"},
		{1, 3, "c W x esc", "onx two"},
		{1, 3, "c 2 w x esc", "onx"},
		{1, 3, "2 c w x esc", "onx"},
		{1, 7, "c 2 w x esc", "one twx"},
	})
	runTexts(t, "a.b c d", []textCase{
		{1, 1, "c w x esc", "x.b c d"},
		{1, 1, "c W x esc", "x c d"},
		{1, 3, "c W x esc", "a.x c d"},
		{1, 5, "c 2 w x esc", "a.b x"},
	})
	runTexts(t, "a b c d e", []textCase{{1, 1, "2 d 2 w", "e"}})
	runTexts(t, "f(a, b)", []textCase{{1, 2, "d %", "f"}, {1, 7, "d %", "f"}})
	runTexts(t, "日本 語x\n\nz", []textCase{{1, 1, "d w", "語x\n\nz"}, {1, 4, "x", "日本 x\n\nz"}})
}

func TestOperatorEdges(t *testing.T) {
	t.Parallel()
	m := keys(normalAt(t, "only", 1, 1), "d d")
	if m.Text() != "" || m.Lines() != 1 {
		t.Errorf("dd on one line: %q %d", m.Text(), m.Lines())
	}
	m = keys(normalAt(t, "one two", 1, 1), "d z")
	if m.Text() != "one two" || m.AwaitsKey() {
		t.Errorf("d z: %q awaits %v", m.Text(), m.AwaitsKey())
	}
	at(t, keys(m, "w"), Pos{0, 4})
	if !keys(m, "d").AwaitsKey() || !keys(m, "d f").AwaitsKey() {
		t.Error("an operator does not await a key")
	}
	if got := keys(m, "d").DropPending(); got.AwaitsKey() {
		t.Error("DropPending kept the operator")
	}
	// c on an empty range still enters INSERT, d and y do nothing
	for _, seq := range []string{"c c", "c w"} {
		if got := keys(normalAt(t, "", 1, 1), seq); got.Mode() != ModeInsert || got.Text() != "" {
			t.Errorf("%q on an empty buffer: %s %q", seq, got.Mode(), got.Text())
		}
	}
	// cursor after linewise deletes
	at(t, keys(normalAt(t, "a\n  b\nc", 1, 1), "d d"), Pos{0, 2})
	at(t, keys(normalAt(t, "  a\nb", 2, 1), "d d"), Pos{0, 2})
	at(t, keys(normalAt(t, "one two", 1, 5), "d $"), Pos{0, 3})
	if got := keys(normalAt(t, "a\nb", 2, 1), "c c"); got.Cursor() != (Pos{1, 0}) || got.Mode() != ModeInsert {
		t.Errorf("cc: %v %s", got.Cursor(), got.Mode())
	}
}

func TestYankMessagesAndRegister(t *testing.T) {
	t.Parallel()
	// copies of a Model share the buffer: every case that edits takes a new one
	fresh := func() Model { return normalAt(t, "one\ntwo\nthree\nfour", 1, 2) }
	base := fresh()
	for seq, want := range map[string]YankMsg{
		"y y": {"one\n", 1}, "V y": {"one\n", 1}, "3 y y": {"one\ntwo\nthree\n", 3},
		"y j": {"one\ntwo\n", 2}, "y $": {"ne", 0}, "v l y": {"ne", 0}, "v j y": {"ne\ntw", 0},
		"l y $": {"e", 0}, "l y l": {"e", 0},
	} {
		got, msgs := run(base, seq)
		if len(msgs) != 1 || msgs[0] != want {
			t.Errorf("%q: %#v, want %#v", seq, msgs, want)
		}
		if got.Text() != base.Text() || got.Mode() != ModeNormal {
			t.Errorf("%q: text %q mode %s", seq, got.Text(), got.Mode())
		}
	}
	if _, msgs := run(normalAt(t, "one two", 1, 1), "y w"); len(msgs) != 1 || msgs[0] != (YankMsg{"one ", 0}) {
		t.Errorf("y w: %#v", msgs)
	}
	for seq, want := range map[string]Register{
		"d d": {"one", true}, "x": {"n", false}, "c w": {"ne", false}, "c c": {"one", true},
	} {
		got, msgs := run(fresh(), seq)
		if len(msgs) != 0 || *got.reg != want {
			t.Errorf("%q: msgs %v register %#v", seq, msgs, *got.reg)
		}
	}
	// cursor: yy stays, other yanks go to the start of the range
	at(t, keys(base, "y y"), Pos{0, 1})
	at(t, keys(base, "y j"), Pos{0, 0})
	at(t, keys(base.SetCursor(Pos{0, 2}), "y 0"), Pos{0, 0})
}

func TestSharedRegister(t *testing.T) {
	t.Parallel()
	reg := &Register{}
	build := func(text string) Model {
		return New(Config{Registry: keymap.Defaults(), Vim: true, Register: reg}).SetText(text).SetMode(ModeNormal)
	}
	a, b := build("one\ntwo"), build("x")
	keys(a, "d d")
	if got := keys(b, "p").Text(); got != "x\none" {
		t.Errorf("pasted %q", got)
	}
}

func TestPaste(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		reg  Register
		keys string
		text string
		cur  Pos
	}{
		// u puts the cursor where the change started: after the cursor for p of part of a line
		{Register{"XY", false}, "p", "aXYb\ncd", Pos{0, 2}},
		{Register{"XY", false}, "P", "XYab\ncd", Pos{0, 1}},
		{Register{"XY", false}, "2 p", "aXYXYb\ncd", Pos{0, 4}},
		{Register{"X\n", false}, "P", "X\nab\ncd", Pos{0, 0}},
		{Register{"  z", true}, "p", "ab\n  z\ncd", Pos{1, 2}},
		{Register{"  z", true}, "2 P", "  z\n  z\nab\ncd", Pos{0, 2}},
		{Register{"", true}, "p", "ab\n\ncd", Pos{1, 0}},
		{Register{"", false}, "p", "ab\ncd", Pos{0, 0}},
	} {
		m := normalAt(t, "ab\ncd", 1, 1)
		*m.reg = tc.reg
		got := keys(m, tc.keys)
		if got.Text() != tc.text || got.Cursor() != tc.cur {
			t.Errorf("%q of %#v: %q %v", tc.keys, tc.reg, got.Text(), got.Cursor())
		}
		home := Pos{}
		if !tc.reg.Lines && tc.keys != "P" && tc.reg.Text != "" {
			home.Col = 1
		}
		if back := keys(got, "u"); back.Text() != "ab\ncd" || back.Cursor() != home {
			t.Errorf("u after %q: %q %v", tc.keys, back.Text(), back.Cursor())
		}
	}
}

func TestPasteCountIsCapped(t *testing.T) {
	t.Parallel()
	for _, lines := range []bool{false, true} {
		// two copies fill the cap exactly. This comes first and is fatal: without a working cap
		// the paste below would take about 9 GB
		half := maxPaste / 2
		if lines {
			half-- // the line break of each copy counts
		}
		m := normalAt(t, "", 1, 1)
		*m.reg = Register{Text: strings.Repeat("a", half), Lines: lines}
		if n := strings.Count(keys(m, "3 p").Text(), "a"); n != 2*half {
			t.Fatalf("lines %v: 3p of half the cap inserted %d bytes, want %d", lines, n, 2*half)
		}
		m = normalAt(t, "", 1, 1)
		*m.reg = Register{Text: strings.Repeat("a", 1023), Lines: lines}
		start := time.Now()
		got := keys(m, "1 0 0 0 0 0 0 p")
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("paste took %v", d)
		}
		if n := len(got.Text()); n > maxPaste+1 || n < maxPaste-2048 {
			t.Errorf("lines %v: %d bytes inserted", lines, n)
		}
	}
}

func TestVisual(t *testing.T) {
	t.Parallel()
	m := normalAt(t, "one\ntwo", 1, 1)
	sel := func(seq string) (Pos, Pos, string) {
		got := keys(m, seq)
		from, to, _ := got.SelectionRange()
		s, _ := got.Selection()
		return from, to, s
	}
	for _, tc := range []struct {
		keys     string
		from, to Pos
		text     string
	}{
		{"v", Pos{0, 0}, Pos{0, 1}, "o"},
		{"V j", Pos{0, 0}, Pos{1, 3}, "one\ntwo"},
		{"v V", Pos{0, 0}, Pos{0, 3}, "one"},
		{"V v", Pos{0, 0}, Pos{0, 1}, "o"},
		{"l v h", Pos{0, 0}, Pos{0, 2}, "on"},
		{"v f e", Pos{0, 0}, Pos{0, 3}, "one"},
	} {
		if from, to, s := sel(tc.keys); from != tc.from || to != tc.to || s != tc.text {
			t.Errorf("%q: %v %v %q", tc.keys, from, to, s)
		}
	}
	for seq, mode := range map[string]Mode{
		"v V": ModeVisualLine, "V V": ModeNormal, "v v": ModeNormal, "V esc": ModeNormal,
		"v u": ModeVisual, "v p": ModeVisual, "v o": ModeVisual, "v i": ModeVisual,
		"v A": ModeVisual, "v ctrl+r": ModeVisual, "v P": ModeVisual, "v O": ModeVisual,
	} {
		if got := keys(m, seq); got.Mode() != mode || got.Text() != "one\ntwo" {
			t.Errorf("%q: mode %s text %q", seq, got.Mode(), got.Text())
		}
	}
	runTexts(t, "one\ntwo", []textCase{
		{1, 2, "v l x", "o\ntwo"},
		{1, 2, "v j d", "oo"},
		{2, 2, "v k d", "oo"},
		{1, 1, "v l c z esc", "ze\ntwo"},
		{1, 1, "V c z esc", "z\ntwo"},
		{2, 1, "V d", "one"},
	})
	runTexts(t, "a\n\nb", []textCase{{2, 1, "v d", "a\nb"}})
	empty := keys(normalAt(t, "", 1, 1), "v")
	if _, _, ok := empty.SelectionRange(); ok {
		t.Error("an empty buffer has a selection")
	}
	if got := keys(empty, "d"); got.Mode() != ModeNormal || got.Version() != empty.Version() {
		t.Errorf("d on an empty selection: %s", got.Mode())
	}
}

func TestPasteAndInsertTextOverVisual(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		text, keys, ins, want string
	}{
		{"one two", "v e", "X", "X two"},
		{"a\nb", "V", "x", "x\nb"},
	} {
		base := keys(normalAt(t, tc.text, 1, 1), tc.keys)
		reg := *base.reg
		pasted, _ := base.Update(tea.PasteMsg{Content: tc.ins})
		if pasted.Text() != tc.want || pasted.Mode() != ModeNormal || *pasted.reg != reg {
			t.Errorf("paste: %q %s", pasted.Text(), pasted.Mode())
		}
		if got := keys(pasted, "u").Text(); got != tc.text {
			t.Errorf("u after paste: %q", got)
		}
		ins := keys(normalAt(t, tc.text, 1, 1), tc.keys).InsertText(tc.ins)
		if ins.Text() != tc.want || ins.Mode() != ModeInsert {
			t.Errorf("InsertText: %q %s", ins.Text(), ins.Mode())
		}
		if got := keys(ins, "esc u").Text(); got != tc.text {
			t.Errorf("u after InsertText: %q", got)
		}
	}
}

func TestVim5000LinesIsFast(t *testing.T) {
	cycle := []string{"j", "w", "d", "d", "p", "u"}
	const n = 200
	best, all := perftest.Fastest(10*time.Millisecond, perftest.Batches, n, func() func(int) {
		m := bigEditorVim(t)
		return func(i int) {
			m, _ = m.Update(vimKey(cycle[i%len(cycle)]))
			m.View(116, 13, true)
		}
	})
	t.Logf("best average Update+View of vim keys on 5000 lines: %v (batches %v)", best, all)
	if best >= 10*time.Millisecond {
		t.Fatalf("average Update+View = %v in every batch %v, want under 10ms", best, all)
	}
}

func bigEditorVim(t *testing.T) Model {
	t.Helper()
	return newVim(t, bigEditor(t).Text()).SetMode(ModeNormal).SetCursor(Pos{2499, 0})
}
