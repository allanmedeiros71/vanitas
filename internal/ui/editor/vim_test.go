package editor

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func newVimWith(t *testing.T, text string, reg *keymap.Registry) Model {
	t.Helper()
	th, _, _ := theme.Load("dracula", nil)
	m := New(Config{Dialect: "postgres", Styles: theme.NewStyles(th, false), Registry: reg, Vim: true})
	return m.SetText(text)
}

func newVim(t *testing.T, text string) Model {
	t.Helper()
	return newVimWith(t, text, keymap.Defaults())
}

var vimKeys = map[string]tea.KeyPressMsg{
	"esc": {Code: tea.KeyEscape}, "enter": {Code: tea.KeyEnter}, "tab": {Code: tea.KeyTab},
	"space": {Code: tea.KeySpace, Text: " "}, "backspace": {Code: tea.KeyBackspace},
	"delete": {Code: tea.KeyDelete}, "pgup": {Code: tea.KeyPgUp}, "pgdown": {Code: tea.KeyPgDown},
	"left": {Code: tea.KeyLeft}, "right": {Code: tea.KeyRight}, "up": {Code: tea.KeyUp},
	"down": {Code: tea.KeyDown}, "home": {Code: tea.KeyHome}, "end": {Code: tea.KeyEnd},
	"ctrl+c": {Code: 'c', Mod: tea.ModCtrl}, "ctrl+q": {Code: 'q', Mod: tea.ModCtrl},
	"ctrl+r": {Code: 'r', Mod: tea.ModCtrl}, "alt+1": {Code: '1', Mod: tea.ModAlt},
}

func vimKey(s string) tea.KeyPressMsg {
	if k, ok := vimKeys[s]; ok {
		return k
	}
	return typed(s)[0]
}

func TestModeNames(t *testing.T) {
	t.Parallel()
	for mode, want := range map[Mode]string{
		ModePlain: "", ModeNormal: "NORMAL", ModeInsert: "INSERT", ModeVisual: "VISUAL",
		ModeVisualLine: "V-LINE", Mode(-1): "", Mode(5): "",
	} {
		if got := mode.String(); got != want {
			t.Errorf("Mode(%d) = %q, want %q", int(mode), got, want)
		}
	}
}

func TestInsertAndNormal(t *testing.T) {
	t.Parallel()
	m := newVim(t, "")
	if m.Mode() != ModeInsert {
		t.Fatalf("starts in %s", m.Mode())
	}
	m = press(m, typed("  ab cd")...)
	m = keys(m, "esc")
	if m.Mode() != ModeNormal {
		t.Fatalf("mode %s after esc", m.Mode())
	}
	at(t, m, Pos{0, 6})
	for _, tc := range []struct {
		key string
		col int
	}{{"i", 4}, {"a", 5}, {"I", 2}, {"A", 7}, {"3 i", 4}} {
		got := keys(m.SetCursor(Pos{0, 4}), tc.key)
		if got.Mode() != ModeInsert || got.Cursor() != (Pos{0, tc.col}) || got.Text() != "  ab cd" {
			t.Errorf("%s: mode %s cursor %v", tc.key, got.Mode(), got.Cursor())
		}
	}
	at(t, keys(m.SetCursor(Pos{}), "i esc"), Pos{0, 0})
	at(t, keys(newVim(t, "").SetMode(ModeNormal), "a"), Pos{0, 0})
	// a blank line: I appends after the blanks
	at(t, keys(newVim(t, "  ").SetMode(ModeNormal), "I"), Pos{0, 2})
}

func TestCountIsDroppedByInsertCommands(t *testing.T) {
	t.Parallel()
	base := normalAt(t, "  ab cd", 1, 5)
	for key, col := range map[string]int{"3 a": 5, "3 I": 2, "3 A": 7} {
		got := keys(base, key)
		if got.Mode() != ModeInsert || got.Cursor() != (Pos{0, col}) || got.count != 0 {
			t.Errorf("%q: mode %s cursor %v count %d", key, got.Mode(), got.Cursor(), got.count)
		}
		at(t, keys(got, "esc"), Pos{0, col - 1})
	}
}

func TestEscInInsertClearsTheSelection(t *testing.T) {
	t.Parallel()
	m := newVim(t, "abcd")
	m = press(m, mod(tea.KeyRight, tea.ModShift), mod(tea.KeyRight, tea.ModShift))
	m = keys(m, "esc")
	if _, ok := m.Selection(); ok || m.Mode() != ModeNormal {
		t.Errorf("selection kept or mode %s", m.Mode())
	}
	at(t, m, Pos{0, 1})
}

func TestPlainEditorHasNoModes(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "abcd").SetCursor(Pos{0, 4})
	m = press(m, mod(tea.KeyLeft, tea.ModShift))
	m = keys(m, "esc")
	if _, ok := m.Selection(); ok || m.Mode() != ModePlain {
		t.Errorf("selection kept or mode %s", m.Mode())
	}
	at(t, m, Pos{0, 3})
	m = m.SetMode(ModeNormal)
	if m.Mode() != ModePlain || m.AwaitsKey() {
		t.Errorf("SetMode changed the plain editor to %q", m.Mode())
	}
	if got := m.InsertText("x"); got.Mode() != ModePlain || got.Text() != "abcxd" {
		t.Errorf("InsertText: %q mode %q", got.Text(), got.Mode())
	}
}

func TestSetModeAndSetCursorClamp(t *testing.T) {
	t.Parallel()
	m := newVim(t, "abc").SetCursor(Pos{0, 3})
	at(t, m, Pos{0, 3})
	m = m.SetMode(ModeNormal)
	at(t, m, Pos{0, 2})
	at(t, m.SetCursor(Pos{0, 9}), Pos{0, 2})

	m = keys(m, "3 f")
	got := m.SetMode(ModeInsert)
	if got.AwaitsKey() || got.count != 0 || got.Mode() != ModeInsert {
		t.Errorf("SetMode kept the pending state: %v %d %s", got.AwaitsKey(), got.count, got.Mode())
	}
	m = press(newVim(t, "abc"), mod(tea.KeyRight, tea.ModShift))
	if _, ok := m.SetMode(ModeNormal).Selection(); ok {
		t.Error("SetMode kept the selection")
	}
}

func TestPendingState(t *testing.T) {
	t.Parallel()
	m := normalAt(t, "abc", 1, 1)
	for seq, want := range map[string]bool{"g": true, "f": true, "T": true, "3": false, "g g": false, "f esc": false} {
		if got := keys(m, seq).AwaitsKey(); got != want {
			t.Errorf("%q: AwaitsKey %v, want %v", seq, got, want)
		}
	}
	for _, seq := range []string{"3 g", "3 f"} {
		p := keys(m, seq).DropPending()
		if p.AwaitsKey() || p.count != 0 || p.Mode() != ModeNormal {
			t.Errorf("%q: DropPending left %v %d", seq, p.AwaitsKey(), p.count)
		}
	}
	if got := keys(m, "3").SetText("abc"); got.count != 0 {
		t.Errorf("SetText kept the count %d", got.count)
	}
	if got := keys(m, "9 9 9 9 9 9 9 9 9 9 9 9 9 9 9 9 9 9 9 9 9 9"); got.count != maxCount {
		t.Errorf("count %d, want the cap %d", got.count, maxCount)
	}
}

func TestSwallowedKeys(t *testing.T) {
	t.Parallel()
	m := press(newVim(t, "one\ntwo"), typed("x")...)
	m = keys(m, "esc")
	for _, seq := range []string{
		"X", "z", "Q", "backspace", "delete", "o", "O", "v", "V", "d", "c", "y", "x", "p", "P",
		"u", "ctrl+r", "/", "n", "N", "enter", "tab",
	} {
		got := keys(m, seq)
		if got.Text() != m.Text() || got.Cursor() != m.Cursor() || got.Version() != m.Version() || got.Mode() != ModeNormal {
			t.Errorf("%q: text %q cursor %v mode %s", seq, got.Text(), got.Cursor(), got.Mode())
		}
	}
}

func TestEscLeavesVisual(t *testing.T) {
	t.Parallel()
	for _, mode := range []Mode{ModeVisual, ModeVisualLine} {
		m := newVim(t, "abc").SetMode(mode)
		if got := keys(m, "esc").Mode(); got != ModeNormal {
			t.Errorf("%s: esc gives %s", mode, got)
		}
	}
}

func TestCapturesInNormal(t *testing.T) {
	t.Parallel()
	m := normalAt(t, "abc", 1, 1)
	for s, want := range map[string]bool{
		"enter": false, "?": false, "space": false, "[": false, "]": false, "tab": false,
		"ctrl+c": false, "alt+1": false, "ctrl+q": false,
		"X": true, "z": true, "d": true, "backspace": true, "delete": true, "ctrl+r": true, "esc": true,
		"g": true, "3": true,
	} {
		if got := m.Captures(vimKey(s)); got != want {
			t.Errorf("Captures(%q) = %v, want %v", s, got, want)
		}
	}
	for _, pending := range []string{"f", "g"} {
		p := keys(m, pending)
		for s, want := range map[string]bool{"?": true, "space": true, "enter": true, "ctrl+c": true, "alt+1": false, "ctrl+q": false} {
			if got := p.Captures(vimKey(s)); got != want {
				t.Errorf("after %s: Captures(%q) = %v, want %v", pending, s, got, want)
			}
		}
	}
}

func TestKeymapOverridesInNormal(t *testing.T) {
	t.Parallel()
	reg := keymap.Defaults()
	if w := reg.Apply(keymap.Overrides{keymap.ScopeEditorNormal: {
		"next_word": {"z"}, "first_line": {"ctrl+g g"},
	}}); len(w) != 0 {
		t.Fatal(w)
	}
	m := newVimWith(t, "one two\nthree", reg).SetMode(ModeNormal)
	at(t, keys(m, "z"), Pos{0, 4})
	at(t, keys(m, "w"), Pos{0, 0})
	ctrlG := mod('g', tea.ModCtrl)
	if !m.Captures(ctrlG) {
		t.Error("a modified prefix is not captured")
	}
	at(t, press(m.SetCursor(Pos{1, 2}), ctrlG, vimKey("g")), Pos{0, 0})
}

func TestNoRegistry(t *testing.T) {
	t.Parallel()
	m := newVimWith(t, "abc", nil).SetMode(ModeNormal)
	if got := keys(m, "l g x"); got.Cursor() != (Pos{}) || got.Text() != "abc" {
		t.Errorf("cursor %v text %q", got.Cursor(), got.Text())
	}
	if !m.Captures(vimKey("l")) || m.Captures(vimKey("ctrl+q")) {
		t.Error("wrong keys captured without a registry")
	}
}

func TestPasteAndInsertTextInNormal(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		col  int
		want string
	}{{1, "abxy"}, {2, "xyab"}} {
		m := keys(normalAt(t, "xy", 1, tc.col), "3 f")
		pasted, _ := m.Update(tea.PasteMsg{Content: "ab"})
		if pasted.Text() != tc.want || pasted.Mode() != ModeNormal || pasted.AwaitsKey() || pasted.count != 0 {
			t.Errorf("paste at %d: %q mode %s", tc.col, pasted.Text(), pasted.Mode())
		}
		if col := pasted.Cursor().Col; col >= len(tc.want) {
			t.Errorf("paste at %d leaves the cursor after the line: %d", tc.col, col)
		}
		ins := normalAt(t, "xy", 1, tc.col).InsertText("ab")
		if ins.Text() != tc.want || ins.Mode() != ModeInsert {
			t.Errorf("InsertText at %d: %q mode %s", tc.col, ins.Text(), ins.Mode())
		}
	}
	empty, _ := normalAt(t, "xy", 1, 2).Update(tea.PasteMsg{})
	if empty.Cursor() != (Pos{0, 1}) || empty.Text() != "xy" {
		t.Errorf("empty paste: %v %q", empty.Cursor(), empty.Text())
	}
}
