// Package quicksearch holds the quick search palette: a fuzzy search over the objects and columns
// the explorer has already loaded (S-18). It never loads anything itself.
package quicksearch

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/fuzzy"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Action ids of the quicksearch scope, as registered in internal/keymap.
const (
	actUp    = "up"
	actDown  = "down"
	actOpen  = "open"
	actClose = "close"

	maxBoxWidth = 80
	maxResults  = 15
	title       = "Search objects"

	textEmpty   = "No objects loaded yet — expand the explorer"
	textNoMatch = "No matching objects"
)

// Item is a loaded object or column.
type Item struct {
	Name, Kind, Path string
	Object           db.Object
}

// Config is what the palette needs.
type Config struct {
	Items    []Item
	Styles   theme.Styles
	Registry *keymap.Registry
}

// Messages the palette emits.
type (
	// OpenMsg asks to open the item under the cursor.
	OpenMsg struct{ Item Item }
	// ClosedMsg asks to close the palette.
	ClosedMsg struct{}
)

// Model is the quick search palette.
type Model struct {
	cfg    Config
	input  []rune
	shown  []Item // the matches, best first, at most maxResults
	cursor int
}

// New builds the palette over cfg.Items.
func New(cfg Config) Model {
	if cfg.Registry == nil {
		cfg.Registry = keymap.Defaults()
	}
	return Model{cfg: cfg}.refilter()
}

type scored struct {
	it    Item
	span  int
	first int
}

func kindRank(k string) int {
	switch k {
	case "table":
		return 0
	case "view":
		return 1
	case "column":
		return 2
	}
	return 3
}

// refilter recomputes the matches for the input and puts the cursor on the first one.
func (m Model) refilter() Model {
	var hits []scored
	for _, it := range m.cfg.Items {
		pos, ok := fuzzy.Match(it.Name, m.input)
		if !ok {
			continue
		}
		s := scored{it: it, span: fuzzy.Span(pos)}
		if len(pos) > 0 {
			s.first = pos[0]
		}
		hits = append(hits, s)
	}
	slices.SortStableFunc(hits, func(a, b scored) int {
		if c := a.span - b.span; c != 0 {
			return c
		}
		if c := a.first - b.first; c != 0 {
			return c
		}
		if c := len([]rune(a.it.Name)) - len([]rune(b.it.Name)); c != 0 {
			return c
		}
		if c := strings.Compare(a.it.Name, b.it.Name); c != 0 {
			return c
		}
		return kindRank(a.it.Kind) - kindRank(b.it.Kind)
	})
	m.shown = nil
	for _, h := range hits[:min(len(hits), maxResults)] {
		m.shown = append(m.shown, h.it)
	}
	m.cursor = 0
	return m
}

// Update handles a key or a paste.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		text := strings.Join(strings.Fields(msg.Content), " ")
		return m.edit(append(slices.Clone(m.input), []rune(text)...)), nil
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m Model) edit(input []rune) Model {
	m.input = input
	return m.refilter()
}

func emit(msg tea.Msg) tea.Cmd { return func() tea.Msg { return msg } }

func (m Model) key(k tea.KeyPressMsg) (Model, tea.Cmd) {
	s := k.String()
	if id, ok := m.cfg.Registry.Match(keymap.ScopeQuickSearch, s); ok {
		switch id {
		case actUp:
			m.cursor = max(0, m.cursor-1)
		case actDown:
			m.cursor = max(0, min(m.cursor+1, len(m.shown)-1))
		case actOpen:
			if m.cursor < len(m.shown) {
				return m, emit(OpenMsg{Item: m.shown[m.cursor]})
			}
		case actClose:
			return m, emit(ClosedMsg{})
		}
		return m, nil
	}
	switch {
	case s == "backspace":
		if n := len(m.input); n > 0 {
			return m.edit(slices.Clone(m.input[:n-1])), nil
		}
	case k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0:
		return m.edit(append(slices.Clone(m.input), []rune(k.Text)...)), nil
	}
	return m, nil
}

func plain(it Item) string {
	return safe.Text(it.Name) + "  " + safe.Text(it.Kind) + "  " + safe.Text(it.Path)
}

// Lines returns the result lines as shown (plain, not cut to the box width).
func (m Model) Lines() []string {
	out := make([]string, len(m.shown))
	for i, it := range m.shown {
		out[i] = plain(it)
	}
	return out
}

// Notices returns the empty-state line shown instead of results (plain).
func (m Model) Notices() []string {
	switch {
	case len(m.shown) > 0:
		return nil
	case len(m.input) > 0 || len(m.cfg.Items) > 0:
		return []string{textNoMatch}
	}
	return []string{textEmpty}
}

// highlight renders label with the runes at pos in hi and the others in base.
func highlight(label string, pos []int, base, hi lipgloss.Style) string {
	var b strings.Builder
	next := 0
	for i, r := range []rune(label) {
		st := base
		if next < len(pos) && pos[next] == i {
			st = hi
			next++
		}
		b.WriteString(st.Render(string(r)))
	}
	return b.String()
}

// View draws the palette centred in a width x height area.
func (m Model) View(width, height int) string {
	if width < 12 || height < 6 {
		return ""
	}
	boxW := min(maxBoxWidth, width-4)
	inner := boxW - 4 // border and padding
	st := m.cfg.Styles
	lines := []string{
		st.ModalTitle.Render(title),
		ansi.Truncate("> "+safe.Text(string(m.input)), inner, "…"),
	}
	for i, it := range m.shown {
		lines = append(lines, m.line(it, inner, i == m.cursor))
	}
	for _, n := range m.Notices() {
		lines = append(lines, st.Muted.Render(ansi.Truncate(n, inner, "…")))
	}
	box := st.Modal.Padding(0, 1).Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

// line renders one result cut to width; the cursor line is selected.
func (m Model) line(it Item, width int, selected bool) string {
	st := m.cfg.Styles
	name := safe.Text(it.Name)
	pos, _ := fuzzy.Match(name, m.input)
	base, muted := lipgloss.NewStyle(), st.Muted
	hi := st.Accent
	if selected {
		base, muted, hi = st.Selected, st.Selected, st.Selected.Inherit(st.Accent)
	}
	text := highlight(name, pos, base, hi) +
		base.Render("  ") + muted.Render(safe.Text(it.Kind)) + base.Render("  ") + muted.Render(safe.Text(it.Path))
	text = ansi.Truncate(text, width, "…")
	if selected {
		text += base.Render(strings.Repeat(" ", max(0, width-lipgloss.Width(text))))
	}
	return text
}
