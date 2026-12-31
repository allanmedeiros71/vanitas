package editor

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

var ctrlZ, ctrlY = mod('z', tea.ModCtrl), mod('y', tea.ModCtrl)

func text(t *testing.T, m Model, want string) {
	t.Helper()
	if got := m.Text(); got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
}

func TestUndoTakesAWholeInsertSession(t *testing.T) {
	t.Parallel()
	m := keys(normalAt(t, "SELECT 1", 1, 1), "A")
	m = press(m, typed(" AS a")...)
	m = keys(m, "left")
	m = press(m, typed("bc")...)
	m = keys(m, "esc")
	edited := m.Text()
	m = keys(m, "u")
	text(t, m, "SELECT 1")
	at(t, m, Pos{0, 7})
	m = keys(m, "ctrl+r")
	text(t, m, edited)
	m = keys(m, "u")
	text(t, m, "SELECT 1")
	text(t, keys(m, "u ctrl+r ctrl+r"), edited)
}

func TestCtrlZInInsertUndoesOneStep(t *testing.T) {
	t.Parallel()
	m := keys(normalAt(t, "", 1, 1), "i")
	m = press(m, typed("ab")...)
	m = keys(m, "enter")
	m = press(m, typed("cd")...)
	m = press(m, ctrlZ)
	text(t, m, "ab\n")
	m = press(m, ctrlY)
	text(t, m, "ab\ncd")
	m = press(m, ctrlZ)
	m = keys(m, "esc u")
	text(t, m, "")
	// ctrl+r brings the whole group back, the step ctrl+z took included
	text(t, keys(m, "ctrl+r"), "ab\ncd")
}

func TestFirstInsertOfAnEmptyTabIsOneGroup(t *testing.T) {
	t.Parallel()
	m := press(newVim(t, ""), typed("ab")...)
	m = keys(m, "enter")
	m = press(m, typed("cd")...)
	text(t, keys(m, "esc u"), "")
}

func TestOneUndoPerCommand(t *testing.T) {
	t.Parallel()
	for _, seq := range []string{"o x esc", "c w x esc", "c c x esc", "2 d d"} {
		m := keys(normalAt(t, "one two\nthree", 1, 1), seq+" u")
		if m.Text() != "one two\nthree" || m.Cursor() != (Pos{}) {
			t.Errorf("%q u: %q %v", seq, m.Text(), m.Cursor())
		}
	}
	twice := func() Model { return keys(normalAt(t, "a\nb\nc", 1, 1), "d d d d") }
	m := keys(twice(), "u")
	text(t, m, "b\nc")
	text(t, keys(m, "u"), "a\nb\nc")
	text(t, keys(twice(), "2 u"), "a\nb\nc")
	text(t, keys(twice(), "2 u 2 ctrl+r"), "c")
	// the deleted last line comes back with the cursor on it
	at(t, keys(normalAt(t, "a\n  b", 2, 3), "d d u"), Pos{1, 2})
	// a typed rune never joins the step of another group
	n := keys(normalAt(t, "", 1, 1), "i")
	n = press(n, typed("a")...)
	n = keys(n, "esc a")
	n = press(n, typed("b")...)
	text(t, press(n, ctrlZ), "a")
}

func TestPasteInNormalIsItsOwnGroup(t *testing.T) {
	t.Parallel()
	m := normalAt(t, "x", 1, 1)
	m, _ = m.Update(tea.PasteMsg{Content: "a"})
	m, _ = m.Update(tea.PasteMsg{Content: "b"})
	text(t, keys(m, "u"), "xa")
}

func TestReplaceRange(t *testing.T) {
	t.Parallel()
	session := func(own bool) Model {
		m := keys(normalAt(t, "", 1, 1), "i")
		m = press(m, typed("aa")...)
		m = m.ReplaceRange(Pos{0, 0}, Pos{0, 2}, "bb", own)
		m = press(m, typed("c")...)
		return keys(m, "esc")
	}
	m := session(true)
	text(t, m, "bbc")
	m = keys(m, "u")
	text(t, m, "bb")
	m = keys(m, "u")
	text(t, m, "aa")
	text(t, keys(m, "u"), "")
	text(t, keys(session(false), "u"), "")

	fresh := func() Model { return normalAt(t, "one two", 1, 1) }
	base := fresh()
	same := base.ReplaceRange(Pos{0, 3}, Pos{0, 0}, "one", true)
	if same.Version() != base.Version() || len(same.undo) != 0 {
		t.Error("the same text made a change")
	}
	at(t, same, Pos{0, 3})
	got := keys(fresh(), "v l").ReplaceRange(Pos{0, 4}, Pos{0, 99}, "2", false)
	text(t, got, "one 2")
	at(t, got, Pos{0, 4})
	if got.Mode() != ModeNormal {
		t.Errorf("mode %s", got.Mode())
	}
	// outside INSERT there is no session to join
	two := keys(fresh(), "x").ReplaceRange(Pos{}, Pos{}, "z", false)
	text(t, keys(two, "u"), "ne two")
	ins := newVim(t, "ab").ReplaceRange(Pos{0, 1}, Pos{0, 1}, "\r\n", false)
	text(t, ins, "a\nb")
	if ins.Mode() != ModeInsert || ins.Cursor() != (Pos{1, 0}) {
		t.Errorf("%s %v", ins.Mode(), ins.Cursor())
	}
}

func TestSetModeStartsASession(t *testing.T) {
	t.Parallel()
	m := keys(normalAt(t, "", 1, 1), "i")
	m = press(m, typed("a")...)
	m = m.SetMode(ModeInsert)
	m = press(m, typed("b")...)
	text(t, keys(m, "esc u"), "")

	m = keys(normalAt(t, "", 1, 1), "i")
	m = press(m, typed("ab")...)
	m = m.SetMode(ModeNormal).SetMode(ModeInsert).SetCursor(Pos{0, 2})
	m = press(m, typed("c")...)
	text(t, keys(m, "esc u"), "ab")
}
