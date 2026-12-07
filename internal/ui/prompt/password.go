// Package prompt holds the modal that asks the user for a password.
package prompt

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Action ids of the prompt scope, as registered in internal/keymap.
const (
	actSubmit = "submit"
	actCancel = "cancel"
)

const (
	maskRune = "•"
	// minBoxWidth keeps the input usable for a short title.
	minBoxWidth = 40
)

// backspace edits the input as text; it is not a keymap action and not rebindable.
var backspace = key.NewBinding(key.WithKeys("backspace"))

// SubmittedMsg carries the text typed when the prompt was confirmed.
type SubmittedMsg struct{ Value string }

// CancelledMsg reports that the prompt was dismissed.
type CancelledMsg struct{}

// Model is a modal with one masked input. The typed text never reaches the screen: each rune
// is drawn as a bullet.
type Model struct {
	title          string
	st             theme.Styles
	value          []rune
	submit, cancel key.Binding
}

// New builds the prompt; its keys come from the prompt scope of reg.
func New(title string, st theme.Styles, reg *keymap.Registry) Model {
	m := Model{title: title, st: st}
	for _, b := range reg.Bindings(keymap.ScopePrompt) {
		switch b.Action {
		case actSubmit:
			m.submit = b.Binding
		case actCancel:
			m.cancel = b.Binding
		}
	}
	return m
}

// Update confirms, cancels or edits the input: typed and pasted text is appended, backspace
// removes the last rune.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		m.value = append(m.value[:len(m.value):len(m.value)], []rune(oneLine(msg.Content))...)
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, m.submit):
			v := string(m.value)
			return m, func() tea.Msg { return SubmittedMsg{Value: v} }
		case key.Matches(msg, m.cancel):
			return m, func() tea.Msg { return CancelledMsg{} }
		case key.Matches(msg, backspace):
			if n := len(m.value); n > 0 {
				m.value = m.value[: n-1 : n-1]
			}
		case msg.Text != "":
			m.value = append(m.value[:len(m.value):len(m.value)], []rune(oneLine(msg.Text))...)
		}
	}
	return m, nil
}

// oneLine drops line breaks: the password is a single line.
func oneLine(s string) string { return strings.NewReplacer("\r", "", "\n", "").Replace(s) }

// View draws the modal centred in a width x height area.
func (m Model) View(width, height int) string {
	if width < 6 || height < 5 {
		return ""
	}
	boxW := min(max(lipgloss.Width(m.title)+4, minBoxWidth), width)
	inner := boxW - 4 // border and padding
	title := m.st.ModalTitle.Render(ansi.Truncate(m.title, inner, ""))
	// keep the cursor in view when the password is longer than the box
	bullets := strings.Repeat(maskRune, min(len(m.value), max(0, inner-1)))
	box := m.st.Modal.Padding(0, 1).Width(boxW).Render(title + "\n" + bullets + m.st.Selected.Render(" "))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
