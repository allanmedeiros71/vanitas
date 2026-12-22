package editor

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
)

// StatusMsg is a text for the status bar.
type StatusMsg struct{ Text string }

// Searching returns the pattern being typed after /; false when the prompt is closed.
func (m Model) Searching() (pattern string, ok bool) { return m.pattern, m.searching }

// promptAction is the action of the prompt scope bound to k.
func (m Model) promptAction(k tea.KeyPressMsg) (string, bool) {
	if m.cfg.Registry == nil {
		return "", false
	}
	return m.cfg.Registry.Match(keymap.ScopePrompt, k.String())
}

// searchKey edits the pattern, or ends the prompt.
func (m *Model) searchKey(k tea.KeyPressMsg) {
	switch id, _ := m.promptAction(k); id {
	case "submit":
		m.submitSearch()
		return
	case "cancel":
		m.closeSearch()
		return
	}
	switch {
	case plainKey(k, tea.KeyBackspace):
		if m.pattern == "" {
			m.closeSearch()
			return
		}
		_, size := utf8.DecodeLastRuneInString(m.pattern)
		m.pattern = m.pattern[:len(m.pattern)-size]
	default:
		m.pattern += keyText(k)
	}
}

// searchPaste adds pasted text to the pattern, without its line breaks.
func (m *Model) searchPaste(s string) {
	m.pattern += strings.ReplaceAll(normalize(s), "\n", "")
}

func (m *Model) closeSearch() {
	m.searching, m.pattern, m.searchCount = false, "", 0
}

func (m *Model) submitSearch() {
	if m.pattern != "" {
		m.lastPattern = m.pattern
	}
	n := m.searchCount
	m.closeSearch()
	m.search(1, n)
}

// search moves to the nth match of the last pattern after (dir 1) or before (dir -1) the
// cursor, wrapping around the buffer.
func (m *Model) search(dir, n int) {
	if m.lastPattern == "" {
		return
	}
	pat := []rune(m.lastPattern)
	fold := !slices.ContainsFunc(pat, unicode.IsUpper)
	if fold {
		for i, r := range pat {
			pat[i] = unicode.ToLower(r)
		}
	}
	first, ok := m.findMatch(m.cur, dir, pat, fold)
	if !ok {
		m.emit = StatusMsg{Text: "pattern not found: " + m.lastPattern}
		return
	}
	p := first
	for i := 1; i < n; i++ {
		p, _ = m.findMatch(p, dir, pat, fold)
		if p == first { // back at the first match after i steps: skip the whole turns
			n = i + 1 + (n-1-i)%i
		}
	}
	m.jump(p, columnFree)
}

// findMatch is the start of the match that follows from in direction dir, wrapping.
func (m *Model) findMatch(from Pos, dir int, pat []rune, fold bool) (Pos, bool) {
	lines := len(m.buf.lines)
	same := func(a, b rune) bool {
		if fold {
			a = unicode.ToLower(a)
		}
		return a == b
	}
	// i == lines comes back to the first line, for the part on the other side of from
	for i := 0; i <= lines; i++ {
		n := ((from.Line+dir*i)%lines + lines) % lines
		line := m.buf.lines[n]
		last := len(line) - len(pat)
		col, end := 0, last
		if dir < 0 {
			col, end = last, 0
		}
		if i == 0 {
			if dir > 0 {
				col = from.Col + 1
			} else {
				col = min(from.Col-1, last)
			}
		}
		for ; col >= 0 && col <= last && (end-col)*dir >= 0; col += dir {
			if slices.EqualFunc(line[col:col+len(pat)], pat, same) {
				return Pos{n, col}, true
			}
		}
	}
	return from, false
}
