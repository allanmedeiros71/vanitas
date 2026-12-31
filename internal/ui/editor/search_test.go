package editor

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSearchJumpsAndWraps(t *testing.T) {
	t.Parallel()
	m := keys(normalAt(t, "SELECT id\nFROM teams\nWHERE id = 1", 1, 1), "/ i d")
	if p, ok := m.Searching(); !ok || p != "id" || !m.AwaitsKey() {
		t.Fatalf("searching %q %v", p, ok)
	}
	m = keys(m, "enter")
	at(t, m, Pos{0, 7})
	m = keys(m, "n")
	at(t, m, Pos{2, 6})
	m = keys(m, "n")
	at(t, m, Pos{0, 7})
	m = keys(m, "N")
	at(t, m, Pos{2, 6})
	m, msgs := run(m, "/ z z z enter")
	at(t, m, Pos{2, 6})
	if len(msgs) != 1 || msgs[0] != (StatusMsg{"pattern not found: zzz"}) {
		t.Fatalf("messages %#v", msgs)
	}
	if _, ok := m.Searching(); ok || m.AwaitsKey() {
		t.Error("still searching")
	}
}

func TestSearchCaseCountAndPrompt(t *testing.T) {
	t.Parallel()
	base := normalAt(t, "x id ID id", 1, 1)
	at(t, keys(base, "/ I D enter"), Pos{0, 5})
	at(t, keys(base, "/ i d enter"), Pos{0, 2})
	at(t, keys(base, "/ i d enter n"), Pos{0, 5})
	at(t, keys(base, "2 / i d enter"), Pos{0, 5})
	at(t, keys(base, "/ i d enter 2 n"), Pos{0, 8})
	at(t, keys(base, "/ i d enter 9 9 9 9 9 9 n"), Pos{0, 2})
	at(t, keys(base, "/ i d enter 2 N"), Pos{0, 5})
	// enter on an empty pattern repeats the last one
	at(t, keys(base, "/ i d enter / enter"), Pos{0, 5})
	// backspace edits, then cancels on an empty pattern
	at(t, keys(base, "/ i x backspace d enter"), Pos{0, 2})
	for _, seq := range []string{"/ i esc", "/ backspace", "/ i backspace backspace", "n", "N", "/ enter"} {
		got := keys(base, seq)
		if _, ok := got.Searching(); ok || got.Cursor() != (Pos{}) {
			t.Errorf("%q: cursor %v", seq, got.Cursor())
		}
	}
	p, _ := keys(base, "/ a space").Update(tea.PasteMsg{Content: "b\r\nc"})
	if got, _ := p.Searching(); got != "a bc" || p.Text() != base.Text() {
		t.Errorf("pattern %q text %q", got, p.Text())
	}
	if got := keys(base, "/ i").DropPending(); got.AwaitsKey() {
		t.Error("DropPending kept the prompt")
	}
}

func TestSearchAcrossLinesAndWideRunes(t *testing.T) {
	t.Parallel()
	m := normalAt(t, "日本 é\n\nÉ é", 1, 1)
	m = press(m, vimKey("/"))
	m = press(m, typed("é")...)
	m = keys(m, "enter")
	at(t, m, Pos{0, 3})
	at(t, keys(m, "n"), Pos{2, 0})
	at(t, keys(m, "N"), Pos{2, 2})
	// the only match is under the cursor: it wraps back to it
	one := keys(normalAt(t, "ab", 1, 1), "/ a enter")
	at(t, one, Pos{0, 0})
	at(t, keys(one, "N"), Pos{0, 0})
}

func TestSearchExtendsVisual(t *testing.T) {
	t.Parallel()
	m := keys(normalAt(t, "one two", 1, 1), "v / t enter")
	if s, _ := m.Selection(); s != "one t" || m.Mode() != ModeVisual {
		t.Errorf("selection %q mode %s", s, m.Mode())
	}
}

func TestSearchCaptures(t *testing.T) {
	t.Parallel()
	m := keys(normalAt(t, "abc", 1, 1), "/")
	for s, want := range map[string]bool{
		"enter": true, "esc": true, "backspace": true, "?": true, "space": true, "tab": true,
		"ctrl+c": false, "alt+1": false,
	} {
		if got := m.Captures(vimKey(s)); got != want {
			t.Errorf("Captures(%q) = %v", s, got)
		}
	}
}
