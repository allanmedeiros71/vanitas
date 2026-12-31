package editor

import (
	"strings"
	"testing"
)

// vimBuffer is the buffer of the "Motions and counts move the cursor" outline of vim.feature.
const vimBuffer = "SELECT id, name FROM users\n  WHERE (id > 10)\n\nSELECT 2"

// keys sends space-separated key names; esc and the named keys of vimKey are understood.
func keys(m Model, seq string) Model {
	for _, s := range strings.Fields(seq) {
		m = press(m, vimKey(s))
	}
	return m
}

// normalAt is a vim editor in NORMAL holding text, the cursor at the 1-based line and column.
func normalAt(t *testing.T, text string, line, col int) Model {
	t.Helper()
	return newVim(t, text).SetMode(ModeNormal).SetCursor(Pos{line - 1, col - 1})
}

type motionCase struct {
	line, col       int
	keys            string
	toLine, toColum int
}

func runMotions(t *testing.T, text string, cases []motionCase) {
	t.Helper()
	for _, c := range cases {
		m := keys(normalAt(t, text, c.line, c.col), c.keys)
		if got, want := m.Cursor(), (Pos{c.toLine - 1, c.toColum - 1}); got != want {
			t.Errorf("%q from (%d,%d) %q: cursor %v, want %v", text, c.line, c.col, c.keys, got, want)
		}
		if m.Text() != text || m.Mode() != ModeNormal || m.AwaitsKey() {
			t.Errorf("%q: text %q mode %s awaits %v", c.keys, m.Text(), m.Mode(), m.AwaitsKey())
		}
	}
}

func TestMotionsOfTheFeatureOutline(t *testing.T) {
	t.Parallel()
	runMotions(t, vimBuffer, []motionCase{
		{1, 1, "l", 1, 2},
		{1, 1, "3 l", 1, 4},
		{1, 22, "h", 1, 21},
		{1, 1, "j", 2, 1},
		{1, 1, "3 j", 4, 1},
		{4, 1, "k", 3, 1},
		{1, 1, "w", 1, 8},
		{1, 1, "2 w", 1, 10},
		{1, 1, "2 W", 1, 12},
		{1, 22, "b", 1, 17},
		{1, 22, "B", 1, 17},
		{1, 1, "e", 1, 6},
		{1, 1, "2 E", 1, 10},
		{2, 5, "0", 2, 1},
		{2, 17, "^", 2, 3},
		{1, 1, "$", 1, 26},
		{4, 1, "g g", 1, 1},
		{1, 1, "G", 4, 1},
		{1, 1, "2 G", 2, 3},
		{1, 1, "f ,", 1, 10},
		{1, 1, "t ,", 1, 9},
		{1, 22, "F n", 1, 12},
		{1, 22, "T n", 1, 13},
		{2, 17, "%", 2, 9},
		{1, 1, "}", 3, 1},
		{4, 1, "{", 3, 1},
	})
}

func TestMoreMotions(t *testing.T) {
	t.Parallel()
	runMotions(t, vimBuffer, []motionCase{
		{1, 22, "w", 2, 3},
		{1, 1, "3 w", 1, 12},
		{1, 1, "b", 1, 1},
		{1, 1, "9 9 9 l", 1, 26},
		{1, 1, "9 9 j", 4, 1},
		{1, 1, "$ j", 2, 17},
		{1, 1, "$ j j j", 4, 8},
		{1, 1, "$ j 0 j", 3, 1},
		{1, 10, "j j j", 4, 8},
		{1, 10, "j j k k", 1, 10},
		{1, 1, "f z", 1, 1},
		{1, 1, "2 $", 2, 17},
		{1, 1, "9 9 9 9 9 9 9 $", 4, 8},
		{4, 8, "2 g g", 2, 3},
		{4, 8, "9 G", 4, 1},
		{2, 1, "k", 1, 1},
		{1, 1, "9 9 w", 4, 8},
		{4, 8, "w", 4, 8},
		{4, 1, "w", 4, 8},
		{2, 3, "b", 1, 22},
		{4, 1, "b", 3, 1},
		{3, 1, "b", 2, 17},
		{2, 3, "B", 1, 22},
		{2, 13, "e", 2, 16},
		{2, 17, "e", 4, 6},
		{4, 8, "e", 4, 8},
		{1, 1, "}", 3, 1},
		{3, 1, "}", 4, 8},
		{1, 5, "{", 1, 1},
		{2, 9, "%", 2, 17},
		{2, 1, "%", 2, 17},
		{2, 1, "3 %", 2, 17},
		{1, 3, "%", 1, 3},
		{1, 1, "2 f ,", 1, 1},
		{1, 26, "F S", 1, 1},
		{1, 26, "2 F S", 1, 26},
		{1, 1, "t S", 1, 1},
		{1, 1, "pgdown", 2, 1},
		{4, 1, "pgup", 3, 1},
		{1, 3, "right", 1, 4},
		{1, 3, "left", 1, 2},
		{1, 3, "down", 2, 3},
		{2, 3, "up", 1, 3},
		{1, 3, "end", 1, 26},
		{1, 3, "home", 1, 1},
		{1, 1, "1 0 l", 1, 11},
		{1, 8, "0", 1, 1},
		{1, 1, "3 esc l", 1, 2},
		{4, 1, "g esc g esc", 4, 1},
		{4, 1, "g x", 4, 1},
		{1, 1, "3 g x l", 1, 2},
		{1, 1, "3 z l", 1, 2},
		{1, 1, "3 i esc l", 1, 2},
		{1, 1, "f space", 1, 7},
		{1, 1, "2 f space", 1, 11},
		{1, 1, "f esc", 1, 1},
		{1, 1, "f enter l", 1, 2},
	})
	runMotions(t, "see here", []motionCase{{1, 1, "2 f e", 1, 3}})
	runMotions(t, "a(b", []motionCase{{1, 1, "%", 1, 1}})
	runMotions(t, "a.b  c_1;;", []motionCase{
		{1, 1, "w", 1, 2},
		{1, 1, "W", 1, 6},
		{1, 6, "e", 1, 8},
		{1, 10, "b", 1, 9},
	})
	runMotions(t, "   \nab   ", []motionCase{
		{1, 1, "^", 1, 3},
		{1, 1, "b", 1, 1},
		{1, 3, "b", 1, 1},
		{2, 1, "w", 2, 5},
		{2, 2, "e", 2, 2},
	})
	runMotions(t, "á\t世界 x", []motionCase{
		{1, 1, "w", 1, 3},
		{1, 3, "e", 1, 4},
		{1, 1, "$", 1, 6},
	})
}

func TestMotionsOnAnEmptyBuffer(t *testing.T) {
	t.Parallel()
	var cases []motionCase
	for _, k := range []string{
		"h", "j", "k", "l", "w", "W", "b", "B", "e", "E", "0", "^", "$", "g g", "G", "f a", "F a",
		"t a", "T a", "%", "{", "}", "pgup", "pgdown",
	} {
		cases = append(cases, motionCase{1, 1, k, 1, 1}, motionCase{1, 1, "5 " + k, 1, 1})
	}
	runMotions(t, "", cases)
}

func TestMotionKinds(t *testing.T) {
	t.Parallel()
	want := map[motionKind]string{
		exclusive: "left right next_word next_big_word prev_word prev_big_word line_start first_non_blank prev_paragraph next_paragraph",
		inclusive: "word_end big_word_end line_end match_bracket",
		linewise:  "up down page_up page_down first_line last_line",
	}
	n := 0
	for kind, ids := range want {
		for _, id := range strings.Fields(ids) {
			n++
			if mv, ok := motions[id]; !ok || mv.kind != kind {
				t.Errorf("%s: kind %v (known %v), want %v", id, mv.kind, ok, kind)
			}
		}
	}
	if n != len(motions) {
		t.Errorf("%d motions, %d checked", len(motions), n)
	}
	m := normalAt(t, "abcabc", 1, 1)
	for id, kind := range map[string]motionKind{
		"find_char": inclusive, "till_char": inclusive, "find_char_back": exclusive, "till_char_back": exclusive,
	} {
		if _, got := m.findTarget(id, 'c', 0); got != kind {
			t.Errorf("%s: kind %v, want %v", id, got, kind)
		}
	}
}
