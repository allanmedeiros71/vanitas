package editor

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

const sample = "SELECT 1\nFROM t\nWHERE x = 2"

func newEditor(t *testing.T, text string) Model {
	t.Helper()
	th, _, _ := theme.Load("dracula", nil)
	m := New(Config{
		Dialect: "postgres", Styles: theme.NewStyles(th, false), Registry: keymap.Defaults(),
		Placeholder: "-- write SQL, ctrl+enter to run",
	})
	return m.SetText(text)
}

// press sends keys given as the strings the registry knows ("shift+right", "ctrl+z" ...).
func press(m Model, keys ...tea.KeyPressMsg) Model {
	for _, k := range keys {
		m, _ = m.Update(k)
	}
	return m
}

func code(c rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: c} }

func mod(c rune, md tea.KeyMod) tea.KeyPressMsg { return tea.KeyPressMsg{Code: c, Mod: md} }

func typed(s string) []tea.KeyPressMsg {
	var out []tea.KeyPressMsg
	for _, r := range s {
		out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return out
}

func at(t *testing.T, m Model, want Pos) {
	t.Helper()
	if got := m.Cursor(); got != want {
		t.Fatalf("cursor = %v, want %v", got, want)
	}
}

func TestKeyArrows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		start Pos
		key   tea.KeyPressMsg
		want  Pos
	}{
		{"right", Pos{0, 0}, code(tea.KeyRight), Pos{0, 1}},
		{"right at line end", Pos{0, 8}, code(tea.KeyRight), Pos{1, 0}},
		{"right at buffer end", Pos{2, 11}, code(tea.KeyRight), Pos{2, 11}},
		{"left at line start", Pos{1, 0}, code(tea.KeyLeft), Pos{0, 8}},
		{"left", Pos{0, 3}, code(tea.KeyLeft), Pos{0, 2}},
		{"left at origin", Pos{0, 0}, code(tea.KeyLeft), Pos{0, 0}},
		{"down on last line", Pos{2, 4}, code(tea.KeyDown), Pos{2, 4}},
		{"up on first line", Pos{0, 4}, code(tea.KeyUp), Pos{0, 4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := newEditor(t, sample).SetCursor(tc.start)
			at(t, press(m, tc.key), tc.want)
		})
	}
	t.Run("preferred column", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, sample).SetCursor(Pos{0, 8})
		m = press(m, code(tea.KeyDown))
		at(t, m, Pos{1, 6})
		m = press(m, code(tea.KeyDown))
		at(t, m, Pos{2, 8})
		m = press(m, code(tea.KeyUp), code(tea.KeyUp))
		at(t, m, Pos{0, 8})
	})
}

func TestKeyHomeEnd(t *testing.T) {
	t.Parallel()
	m := newEditor(t, sample).SetCursor(Pos{2, 5})
	at(t, press(m, code(tea.KeyHome)), Pos{2, 0})
	at(t, press(m, code(tea.KeyEnd)), Pos{2, 11})
}

func TestKeyPageUpDown(t *testing.T) {
	t.Parallel()
	var text string
	for i := range 40 {
		if i > 0 {
			text += "\n"
		}
		text += "line"
	}
	m := newEditor(t, text)
	m.View(40, 13, true)
	m = press(m, code(tea.KeyPgDown))
	at(t, m, Pos{12, 0})
	m = press(m, code(tea.KeyPgUp))
	at(t, m, Pos{0, 0})
	m = m.SetCursor(Pos{35, 2})
	m = press(m, code(tea.KeyPgDown))
	at(t, m, Pos{39, 2})
	m = press(m, code(tea.KeyPgDown))
	at(t, m, Pos{39, 2})
}

func TestKeyShiftSelection(t *testing.T) {
	t.Parallel()
	shift := func(c rune) tea.KeyPressMsg { return mod(c, tea.ModShift) }
	t.Run("right then type", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, sample)
		m = press(m, shift(tea.KeyRight), shift(tea.KeyRight), shift(tea.KeyRight))
		if s, ok := m.Selection(); !ok || s != "SEL" {
			t.Fatalf("selection = %q %v", s, ok)
		}
		m = press(m, typed("x")...)
		if got := m.Text(); got != "xECT 1\nFROM t\nWHERE x = 2" {
			t.Fatalf("text = %q", got)
		}
		at(t, m, Pos{0, 1})
	})
	t.Run("left", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, sample).SetCursor(Pos{0, 4})
		m = press(m, shift(tea.KeyLeft), shift(tea.KeyLeft))
		if s, _ := m.Selection(); s != "LE" {
			t.Fatalf("selection = %q", s)
		}
	})
	t.Run("up", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, sample).SetCursor(Pos{1, 2})
		m = press(m, shift(tea.KeyUp))
		if s, _ := m.Selection(); s != "LECT 1\nFR" {
			t.Fatalf("selection = %q", s)
		}
	})
	t.Run("down", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, sample).SetCursor(Pos{0, 2})
		m = press(m, shift(tea.KeyDown))
		if s, _ := m.Selection(); s != "LECT 1\nFR" {
			t.Fatalf("selection = %q", s)
		}
	})
	t.Run("plain arrow clears", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, sample)
		m = press(m, shift(tea.KeyRight), shift(tea.KeyRight), code(tea.KeyRight))
		if _, ok := m.Selection(); ok {
			t.Fatal("selection kept after a plain arrow")
		}
		at(t, m, Pos{0, 3})
	})
}

func TestKeyUndoRedo(t *testing.T) {
	t.Parallel()
	ctrl := func(c rune) tea.KeyPressMsg { return mod(c, tea.ModCtrl) }
	t.Run("typing is one step", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, "")
		m = press(m, typed("SELECT 1")...)
		if m.Text() != "SELECT 1" {
			t.Fatalf("text = %q", m.Text())
		}
		m = press(m, ctrl('z'))
		if m.Text() != "" {
			t.Fatalf("after undo = %q", m.Text())
		}
		at(t, m, Pos{0, 0})
		m = press(m, ctrl('y'))
		if m.Text() != "SELECT 1" {
			t.Fatalf("after redo = %q", m.Text())
		}
		at(t, m, Pos{0, 8})
	})
	t.Run("paste is one step", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, "a")
		m, _ = m.Update(tea.PasteMsg{Content: "x\r\ny\nz"})
		if m.Text() != "x\ny\nza" {
			t.Fatalf("text = %q", m.Text())
		}
		m = press(m, ctrl('z'))
		if m.Text() != "a" {
			t.Fatalf("after undo = %q", m.Text())
		}
	})
	t.Run("new edit empties redo", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, "")
		m = press(m, typed("ab")...)
		m = press(m, ctrl('z'))
		m = press(m, typed("c")...)
		m = press(m, ctrl('y'))
		if m.Text() != "c" {
			t.Fatalf("text = %q", m.Text())
		}
	})
	t.Run("selection replacement restores text", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, sample)
		m = press(m, mod(tea.KeyRight, tea.ModShift), mod(tea.KeyRight, tea.ModShift))
		m = press(m, typed("Z")...)
		m = press(m, ctrl('z'))
		if m.Text() != sample {
			t.Fatalf("text = %q", m.Text())
		}
		if _, ok := m.Selection(); ok {
			t.Fatal("selection after undo")
		}
		at(t, m, Pos{0, 0})
	})
	t.Run("movement splits steps", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, "")
		m = press(m, typed("ab")...)
		m = press(m, code(tea.KeyLeft), code(tea.KeyRight))
		m = press(m, typed("cd")...)
		m = press(m, ctrl('z'))
		if m.Text() != "ab" {
			t.Fatalf("text = %q", m.Text())
		}
	})
	t.Run("limit", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, "")
		for range maxUndo + 5 {
			m = press(m, code(tea.KeyEnter))
		}
		for range maxUndo + 10 {
			m = press(m, ctrl('z'))
		}
		if m.Lines() != 6 {
			t.Fatalf("lines = %d, want 6", m.Lines())
		}
	})
	t.Run("nothing to undo", func(t *testing.T) {
		t.Parallel()
		m := newEditor(t, sample)
		m = press(m, ctrl('z'), ctrl('y'))
		if m.Text() != sample {
			t.Fatalf("text = %q", m.Text())
		}
	})
}

func TestKeyTabIndent(t *testing.T) {
	t.Parallel()
	m := newEditor(t, sample).SetCursor(Pos{1, 0})
	m = press(m, code(tea.KeyTab))
	if m.Text() != "SELECT 1\n  FROM t\nWHERE x = 2" {
		t.Fatalf("text = %q", m.Text())
	}
	at(t, m, Pos{1, 2})
}

func TestKeyEscClearsSelection(t *testing.T) {
	t.Parallel()
	m := newEditor(t, sample)
	m = press(m, mod(tea.KeyRight, tea.ModShift), mod(tea.KeyRight, tea.ModShift), code(tea.KeyEscape))
	if _, ok := m.Selection(); ok {
		t.Fatal("selection kept after esc")
	}
	if m.Text() != sample {
		t.Fatalf("text = %q", m.Text())
	}
	at(t, m, Pos{0, 2})
}

func TestTextInput(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "")
	m = press(m, typed("a?")...)
	m = press(m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, tea.KeyPressMsg{Code: tea.KeySpace})
	m = press(m, code(tea.KeyEnter))
	m = press(m, typed("b")...)
	if m.Text() != "a?  \nb" {
		t.Fatalf("text = %q", m.Text())
	}
	m = press(m, code(tea.KeyHome), code(tea.KeyBackspace))
	if m.Text() != "a?  b" {
		t.Fatalf("after backspace join = %q", m.Text())
	}
	at(t, m, Pos{0, 4})
	m = press(m, code(tea.KeyBackspace), code(tea.KeyDelete))
	if m.Text() != "a? " {
		t.Fatalf("after backspace and delete = %q", m.Text())
	}
	m = newEditor(t, "ab\ncd").SetCursor(Pos{0, 2})
	m = press(m, code(tea.KeyDelete))
	if m.Text() != "abcd" {
		t.Fatalf("delete join = %q", m.Text())
	}
	m = press(m, code(tea.KeyBackspace), code(tea.KeyBackspace), code(tea.KeyBackspace), code(tea.KeyBackspace), code(tea.KeyBackspace))
	if m.Text() != "cd" {
		t.Fatalf("backspace at origin = %q", m.Text())
	}
	m = press(m, code(tea.KeyDelete), code(tea.KeyDelete), code(tea.KeyDelete))
	if m.Text() != "" {
		t.Fatalf("delete at end = %q", m.Text())
	}
	m = press(m, mod('a', tea.ModCtrl))
	if m.Text() != "" {
		t.Fatalf("ctrl+a typed: %q", m.Text())
	}
}

func TestDeleteSelection(t *testing.T) {
	t.Parallel()
	for _, k := range []tea.KeyPressMsg{code(tea.KeyBackspace), code(tea.KeyDelete)} {
		m := newEditor(t, sample)
		m = press(m, mod(tea.KeyRight, tea.ModShift), mod(tea.KeyRight, tea.ModShift), k)
		if m.Text() != "LECT 1\nFROM t\nWHERE x = 2" {
			t.Fatalf("text = %q", m.Text())
		}
		at(t, m, Pos{0, 0})
	}
}

func TestCaptures(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "")
	for name, k := range map[string]tea.KeyPressMsg{
		"ctrl+r": mod('r', tea.ModCtrl), "ctrl+enter": mod(tea.KeyEnter, tea.ModCtrl),
		"alt+enter": mod(tea.KeyEnter, tea.ModAlt), "ctrl+shift+enter": mod(tea.KeyEnter, tea.ModCtrl|tea.ModShift),
		"ctrl+t": mod('t', tea.ModCtrl), "alt+3": mod('3', tea.ModAlt), "ctrl+h": mod('h', tea.ModCtrl),
		"ctrl+p": mod('p', tea.ModCtrl), "ctrl+w": mod('w', tea.ModCtrl), "ctrl+c": mod('c', tea.ModCtrl),
		"ctrl+q": mod('q', tea.ModCtrl), "shift+tab": mod(tea.KeyTab, tea.ModShift),
	} {
		if m.Captures(k) {
			t.Errorf("Captures(%s) = true, want false", name)
		}
	}
	for name, k := range map[string]tea.KeyPressMsg{
		"a": {Code: 'a', Text: "a"}, "space": {Code: tea.KeySpace, Text: " "}, "enter": code(tea.KeyEnter),
		"ctrl+z": mod('z', tea.ModCtrl), "ctrl+y": mod('y', tea.ModCtrl), "tab": code(tea.KeyTab),
		"esc": code(tea.KeyEscape), "home": code(tea.KeyHome), "pgdown": code(tea.KeyPgDown),
		"shift+up": mod(tea.KeyUp, tea.ModShift), "backspace": code(tea.KeyBackspace), "delete": code(tea.KeyDelete),
	} {
		if !m.Captures(k) {
			t.Errorf("Captures(%s) = false, want true", name)
		}
	}
}

func TestCapturesWithoutRegistry(t *testing.T) {
	t.Parallel()
	m := New(Config{})
	if m.Captures(code(tea.KeyLeft)) {
		t.Error("arrow captured without a registry")
	}
	if !m.Captures(tea.KeyPressMsg{Code: 'a', Text: "a"}) {
		t.Error("text input not captured without a registry")
	}
}

func TestBufferAPI(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "a\r\nbc\rd")
	if m.Text() != "a\nbc\nd" || m.Lines() != 3 {
		t.Fatalf("text = %q lines = %d", m.Text(), m.Lines())
	}
	m = m.SetCursor(Pos{9, 9})
	at(t, m, Pos{2, 1})
	if got := m.CursorOffset(); got != 6 {
		t.Fatalf("offset = %d, want 6", got)
	}
	m = m.SetCursor(Pos{1, 1})
	if got := m.CursorOffset(); got != 3 {
		t.Fatalf("offset = %d, want 3", got)
	}
	m = m.SetCursor(Pos{-3, -3})
	at(t, m, Pos{0, 0})
	v := m.Version()
	m = m.InsertText("日本\n語")
	if m.Version() != v+1 || m.Text() != "日本\n語a\nbc\nd" {
		t.Fatalf("version %d text %q", m.Version(), m.Text())
	}
	at(t, m, Pos{1, 1})
	if got := m.CursorOffset(); got != len("日本\n語") {
		t.Fatalf("offset = %d", got)
	}
	m = m.InsertText("")
	if m.Version() != v+1 {
		t.Fatal("empty insert changed the version")
	}
}

func TestInsertReplacesSelection(t *testing.T) {
	t.Parallel()
	m := newEditor(t, sample)
	m = press(m, mod(tea.KeyDown, tea.ModShift))
	m = m.InsertText("X")
	if m.Text() != "XFROM t\nWHERE x = 2" {
		t.Fatalf("text = %q", m.Text())
	}
}

func TestSetTextResets(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "abc")
	m = press(m, typed("d")...)
	m = m.SetText("zz")
	m = press(m, mod('z', tea.ModCtrl))
	if m.Text() != "zz" {
		t.Fatalf("undo crossed SetText: %q", m.Text())
	}
}

func TestUnknownMessageIgnored(t *testing.T) {
	t.Parallel()
	m := newEditor(t, "abc")
	m, cmd := m.Update(tea.WindowSizeMsg{Width: 3})
	if cmd != nil || m.Text() != "abc" {
		t.Fatal("unrelated message changed the editor")
	}
}
