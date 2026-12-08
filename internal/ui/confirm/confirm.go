// Package confirm holds the yes/no modal that asks the user to confirm a destructive action.
package confirm

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Action ids of the confirm scope, as registered in internal/keymap.
const (
	actYes = "yes"
	actNo  = "no"
)

// minBoxWidth keeps the modal readable for a short title.
const minBoxWidth = 40

// YesMsg reports that the user confirmed.
type YesMsg struct{}

// NoMsg reports that the user declined or dismissed the modal.
type NoMsg struct{}

// Model is a modal with a title and a body; it has no state beyond what it shows.
type Model struct {
	title, body string
	st          theme.Styles
	yes, no     key.Binding
}

// New builds the modal; its keys come from the confirm scope of reg.
func New(title, body string, st theme.Styles, reg *keymap.Registry) Model {
	m := Model{title: title, body: body, st: st}
	for _, b := range reg.Bindings(keymap.ScopeConfirm) {
		switch b.Action {
		case actYes:
			m.yes = b.Binding
		case actNo:
			m.no = b.Binding
		}
	}
	return m
}

// Update answers yes or no; any other key is ignored.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch {
	case key.Matches(k, m.yes):
		return m, func() tea.Msg { return YesMsg{} }
	case key.Matches(k, m.no):
		return m, func() tea.Msg { return NoMsg{} }
	}
	return m, nil
}

// View draws the modal centred in a width x height area.
func (m Model) View(width, height int) string {
	if width < 6 || height < 5 {
		return ""
	}
	boxW := min(max(lipgloss.Width(m.title)+4, lipgloss.Width(m.body)+4, minBoxWidth), width)
	inner := boxW - 4 // border and padding
	title := m.st.ModalTitle.Render(ansi.Truncate(m.title, inner, ""))
	box := m.st.Modal.Padding(0, 1).Width(boxW).Render(title + "\n" + ansi.Truncate(m.body, inner, ""))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
