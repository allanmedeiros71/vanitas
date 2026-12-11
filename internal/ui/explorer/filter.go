package explorer

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
)

const (
	actFilter = "filter"

	// Actions of the prompt scope the filter line reuses.
	actSubmit = "submit"
	actCancel = "cancel"
)

// filterState is the fuzzy filter: its text, whether keys edit it, and the nodes it keeps.
type filterState struct {
	text      []rune
	filtering bool
	// shown holds every loaded node that matches plus its ancestors; nil when the text is empty.
	shown map[*node]bool
}

func (f filterState) active() bool { return len(f.text) > 0 }

// matchPositions returns the rune indexes of the first left-to-right subsequence match of want in
// label, comparing case-insensitively, or nil when there is none.
func matchPositions(label string, want []rune) []int {
	if len(want) == 0 {
		return nil
	}
	pos := make([]int, 0, len(want))
	i := 0
	for idx, r := range label {
		if unicode.ToLower(r) != unicode.ToLower(want[i]) {
			continue
		}
		pos = append(pos, len([]rune(label[:idx])))
		if i++; i == len(want) {
			return pos
		}
	}
	return nil
}

// matches reports whether label contains want as a case-insensitive subsequence, without
// allocating.
func matches(label string, want []rune) bool {
	i := 0
	for _, r := range label {
		if unicode.ToLower(r) == unicode.ToLower(want[i]) {
			if i++; i == len(want) {
				return true
			}
		}
	}
	return false
}

// filterChildren returns the children that take part in the filter: those of a node the user has
// expanded at least once.
func (n *node) filterChildren() []*node {
	if !n.opened {
		return nil
	}
	return n.children
}

// refilter recomputes the shown set in one pass over the loaded nodes; it never loads anything.
func (m *Model) refilter() {
	if !m.flt.active() {
		m.flt.shown = nil
		return
	}
	shown := make(map[*node]bool)
	var walk func(n *node) bool
	walk = func(n *node) bool {
		keep := n.kind != nkEmpty && matches(n.label, m.flt.text)
		for _, c := range n.filterChildren() {
			if walk(c) {
				keep = true
			}
		}
		if keep {
			shown[n] = true
		}
		return keep
	}
	for _, r := range m.roots {
		walk(r)
	}
	m.flt.shown = shown
}

// setFilter replaces the text and keeps the cursor on a visible line.
func (m Model) setFilter(text []rune) Model {
	m.flt.text = text
	m.refilter()
	m.fixCursor()
	return m
}

// filterKey handles a key while the filter line is being edited.
func (m Model) filterKey(k tea.KeyPressMsg) Model {
	s := k.String()
	if id, ok := m.cfg.Registry.Match(keymap.ScopePrompt, s); ok {
		switch id {
		case actSubmit:
			m.flt.filtering = false
			return m
		case actCancel:
			m.flt.filtering = false
			return m.setFilter(nil)
		}
	}
	switch {
	case s == "backspace":
		if n := len(m.flt.text); n > 0 {
			return m.setFilter(append([]rune(nil), m.flt.text[:n-1]...))
		}
	case k.Text != "":
		return m.setFilter(append(append([]rune(nil), m.flt.text...), []rune(k.Text)...))
	}
	return m
}

// capturesFilter reports whether the filter takes k: every key but those with ctrl or alt while
// editing, and the cancel key while a filter is set.
func (m Model) capturesFilter(k tea.KeyPressMsg) bool {
	if m.flt.filtering {
		return k.Mod&(tea.ModCtrl|tea.ModAlt) == 0
	}
	if m.flt.active() && m.cfg.Registry != nil {
		id, ok := m.cfg.Registry.Match(keymap.ScopePrompt, k.String())
		return ok && id == actCancel
	}
	return false
}

// filterLine is the first line of the panel while filtering.
func (m Model) filterLine(width int) string {
	return truncate("Filter: "+string(m.flt.text), width)
}

func truncate(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	return string([]rune(s)[:max(0, width-1)]) + "…"
}

// highlight renders label with the runes at pos in hi and the others in base.
func highlight(label string, pos []int, base, hi lipgloss.Style) string {
	if len(pos) == 0 {
		return label
	}
	var b strings.Builder
	var run []rune
	marked := false
	flush := func() {
		if len(run) == 0 {
			return
		}
		st := base
		if marked {
			st = hi
		}
		b.WriteString(st.Render(string(run)))
		run = run[:0]
	}
	next := 0
	for i, r := range []rune(label) {
		is := next < len(pos) && pos[next] == i
		if is {
			next++
		}
		if is != marked {
			flush()
			marked = is
		}
		run = append(run, r)
	}
	flush()
	return b.String()
}
