// Package fileprompt holds the modal that asks the user for the path of a file (S-23).
package fileprompt

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Action ids of the fileprompt scope, as registered in internal/keymap.
const (
	actSubmit = "submit"
	actCancel = "cancel"
)

const (
	boxWidth = 60
	label    = "Path: "
)

// backspace edits the input as text; it is not a keymap action and not rebindable.
var backspace = key.NewBinding(key.WithKeys("backspace"))

// SubmittedMsg carries the path typed when the prompt was confirmed.
type SubmittedMsg struct{ Path string }

// CancelledMsg reports that the prompt was dismissed.
type CancelledMsg struct{}

// Model is a modal with one input holding a path.
type Model struct {
	title          string
	st             theme.Styles
	value          []rune
	submit, cancel key.Binding
}

// New builds the prompt with value typed in; its keys come from the fileprompt scope of reg.
func New(title, value string, st theme.Styles, reg *keymap.Registry) Model {
	m := Model{title: title, st: st, value: []rune(oneLine(value))}
	for _, b := range reg.Bindings(keymap.ScopeFilePrompt) {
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
// removes the last rune. A blank path cannot be confirmed.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		m = m.add(msg.Content)
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, m.submit):
			path := string(m.value)
			if strings.TrimSpace(path) == "" {
				return m, nil
			}
			return m, func() tea.Msg { return SubmittedMsg{Path: path} }
		case key.Matches(msg, m.cancel):
			return m, func() tea.Msg { return CancelledMsg{} }
		case key.Matches(msg, backspace):
			if n := len(m.value); n > 0 {
				m.value = m.value[: n-1 : n-1]
			}
		case msg.Text != "":
			m = m.add(msg.Text)
		}
	}
	return m, nil
}

// add appends s, without sharing the array with the copies of the model.
func (m Model) add(s string) Model {
	m.value = append(m.value[:len(m.value):len(m.value)], []rune(oneLine(s))...)
	return m
}

// oneLine drops line breaks: a path is a single line.
func oneLine(s string) string { return strings.NewReplacer("\r", "", "\n", "").Replace(s) }

// View draws the modal centred in a width x height area; the end of a long path stays visible.
func (m Model) View(width, height int) string {
	if width < 6 || height < 5 {
		return ""
	}
	boxW := min(boxWidth, width)
	inner := boxW - 4 // border and padding
	title := m.st.ModalTitle.Render(ansi.Truncate(safe.Text(m.title), inner, ""))
	full := safe.Text(string(m.value))
	shown := full
	room := max(inner-len(label)-1, 0) // 1 for the cursor
	// a wide rune may straddle the cut, so one more cell is cut until the rest fits
	for cut := ansi.StringWidth(full) - room; ansi.StringWidth(shown) > room; cut++ {
		shown = ansi.TruncateLeft(full, cut, "")
	}
	box := m.st.Modal.Padding(0, 1).Width(boxW).Render(title + "\n" + label + shown + m.st.Selected.Render(" "))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
