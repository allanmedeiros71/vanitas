package editor

import (
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
)

func TestOperatorCountsAndWordEdges(t *testing.T) {
	t.Parallel()
	// counts multiply: 2d3w deletes six words
	runTexts(t, "a b c d e f g h", []textCase{{1, 1, "2 d 3 w", "g h"}})
	// dw whose last word ends its line stops at the end of that line, trailing blanks included
	runTexts(t, "one   \ntwo", []textCase{{1, 1, "d w", "\ntwo"}})
	// cw on a blank acts as the w range: it changes the blanks up to the next word
	runTexts(t, "one  two", []textCase{{1, 4, "c w x esc", "onextwo"}})
	// cw on the last character of a word changes only that character
	runTexts(t, "ab\ncd", []textCase{{1, 2, "c w x esc", "ax\ncd"}})
}

func TestLineOperatorEdges(t *testing.T) {
	t.Parallel()
	// 2cc leaves one empty line in INSERT, the rest of the lines are gone
	m := keys(normalAt(t, "one\ntwo\nthree", 1, 1), "2 c c")
	if m.Text() != "\nthree" || m.Mode() != ModeInsert || m.Cursor() != (Pos{}) {
		t.Errorf("2cc: %q %s %v", m.Text(), m.Mode(), m.Cursor())
	}
	// x on an empty line changes nothing
	empty := normalAt(t, "a\n\nb", 2, 1)
	if got := keys(empty, "x"); got.Text() != "a\n\nb" || got.Mode() != ModeNormal {
		t.Errorf("x on an empty line: %q %s", got.Text(), got.Mode())
	}
	// p of lines on the last line goes below it, cursor on the first non-blank of the new line
	yanked := keys(normalAt(t, "a\nb", 1, 1), "y y j")
	if got := keys(yanked, "p"); got.Text() != "a\nb\na" {
		t.Errorf("p on the last line: %q", got.Text())
	} else {
		at(t, got, Pos{2, 0})
	}
}

func TestNormalCursorStaysOnLastCharacter(t *testing.T) {
	t.Parallel()
	// the NORMAL cursor never rests after the last character of a non-empty line (S-21)
	at(t, keys(normalAt(t, "abc", 1, 3), "x"), Pos{0, 1})
	at(t, keys(normalAt(t, "abc", 1, 1), "$"), Pos{0, 2})
	at(t, keys(normalAt(t, "abc", 1, 3), "d l"), Pos{0, 1})
}

func TestRegisterSharedFromVisual(t *testing.T) {
	t.Parallel()
	reg := &Register{}
	build := func(text string) Model {
		return New(Config{Registry: keymap.Defaults(), Vim: true, Register: reg}).SetText(text).SetMode(ModeNormal)
	}
	a, b := build("one two"), build("x")
	keys(a, "v e y")
	if got := keys(b, "p").Text(); got != "xone" {
		t.Errorf("pasted %q after a visual yank in another editor", got)
	}
}
