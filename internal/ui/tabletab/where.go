package tabletab

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
)

// input is the WHERE line (S-12).
type input struct {
	open bool
	text string
}

// inputKey edits the WHERE line; every key reaches it except the ctrl and alt ones.
func (m Model) inputKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	id, _ := m.cfg.Registry.Match(keymap.ScopePrompt, k.String())
	switch {
	case id == actSubmit:
		return m.applyWhere(strings.TrimSpace(m.in.text))
	case id == actCancel:
		return m.cancelInput()
	case k.Code == tea.KeyBackspace:
		if _, size := utf8.DecodeLastRuneInString(m.in.text); size > 0 {
			m.in.text = m.in.text[:len(m.in.text)-size]
		}
	default:
		m.in.text += k.Text
	}
	return m, nil
}

// applyWhere reads page 1 with the filter; the input closes only when the read succeeds.
func (m Model) applyWhere(where string) (Model, tea.Cmd) {
	m.req = request{kind: kindWhere, where: where, sort: m.sort}
	return m.read()
}

// cancelInput closes the line; on an empty line it removes the filter that was set.
func (m Model) cancelInput() (Model, tea.Cmd) {
	if m.in.text != "" || m.where == "" {
		m.in = input{}
		return m, nil
	}
	m.in = input{}
	return m.applyWhere("")
}

// inputLine draws `WHERE <text>` in width cells.
func (m Model) inputLine(width int) string {
	line := m.cfg.Styles.Accent.Render("WHERE ") + safe.Text(m.in.text) + "▏"
	return ansi.Truncate(line, width, "…")
}
