package connpicker

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Action ids of the connform scope, as registered in internal/keymap. The test action shares its
// id with the picker's.
const (
	actNextField  = "next_field"
	actPrevField  = "prev_field"
	actPrevChoice = "prev_choice"
	actNextChoice = "next_choice"
	actToggle     = "toggle"
	actSave       = "save"
	actCancel     = "cancel"
)

const (
	maskRune   = '•'
	inputWidth = 40
	minContent = 4 + 16 + inputWidth // marker, label column and input
)

// SaveMsg asks to save the connection; OldName is empty for a new one. Password is empty when the
// field was left empty.
type SaveMsg struct {
	OldName  string
	Conn     conn.Connection
	Password string
}

// FormTestMsg asks to test the connection as typed in the form; Password is empty when the field
// was left empty. OldName is the name the connection had when the form opened (empty for a new
// one): the stored password is still under it after a rename.
type FormTestMsg struct {
	OldName  string
	Conn     conn.Connection
	Password string
}

// FormCancelledMsg reports that the user left the form without saving.
type FormCancelledMsg struct{}

// Form is the add and edit modal of a connection. It does no I/O: saving and testing are
// requested through messages.
type Form struct {
	st         theme.Styles
	bindings   []keymap.Binding
	existing   *conn.Connection // nil when adding
	inputs     [fieldCount]textinput.Model
	choice     [fieldCount]int // selected index of the choice fields
	checked    [fieldCount]bool
	portEdited bool // the user changed the port, so a driver change keeps it
	focus      fieldID
	err        string
}

// NewForm builds the form: existing is the connection to edit, nil to add one. hasStoredPassword
// says whether the keyring holds a password for it. Its keys come from the connform scope of reg.
func NewForm(existing *conn.Connection, hasStoredPassword bool, st theme.Styles, reg *keymap.Registry) Form {
	f := Form{st: st, bindings: reg.Bindings(keymap.ScopeConnForm)}
	for i := range f.inputs {
		f.inputs[i] = f.newInput()
	}
	pw := &f.inputs[fPassword]
	pw.EchoMode, pw.EchoCharacter = textinput.EchoPassword, maskRune
	f.choice[fSSLMode] = slices.Index(sslModes, defaultSSLMode)
	if existing == nil {
		f.inputs[fHost].SetValue(defaultHost)
		f.inputs[fPort].SetValue(defaultPortText("postgres"))
	} else {
		c := *existing
		f.existing = &c
		f.load(c)
		pw.Placeholder = "not stored"
		if hasStoredPassword {
			pw.Placeholder = "stored in keyring"
		}
	}
	f.inputs[f.focus].Focus()
	return f
}

// load fills the fields with a stored connection, as written (templates stay unexpanded).
func (f *Form) load(c conn.Connection) {
	f.inputs[fName].SetValue(c.Name)
	f.choice[fDriver] = max(0, slices.Index(drivers, c.Driver))
	f.inputs[fHost].SetValue(c.Host)
	f.inputs[fPort].SetValue(portText(c.Port))
	f.portEdited = c.Port != 0
	f.inputs[fUser].SetValue(c.User)
	f.inputs[fDatabase].SetValue(c.Database)
	if i := slices.Index(sslModes, c.SSLMode); i >= 0 {
		f.choice[fSSLMode] = i
	}
	f.inputs[fPasswordCommand].SetValue(c.PasswordCommand)
	f.inputs[fFile].SetValue(c.Path)
	f.checked[fReadOnly], f.checked[fProduction] = c.ReadOnly, c.Production
	f.inputs[fColor].SetValue(c.Color)
}

// newInput is a text input that draws its own cursor and follows the theme.
func (f Form) newInput() textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.SetWidth(inputWidth)
	in.SetVirtualCursor(true)
	plain := lipgloss.NewStyle()
	state := textinput.StyleState{Text: plain, Placeholder: f.st.Muted, Prompt: plain, Suggestion: f.st.Muted}
	in.SetStyles(textinput.Styles{Focused: state, Blurred: state})
	return in
}

// KeyMap returns the bindings of the form, for the footer and the help modal.
func (f Form) KeyMap() []key.Binding {
	out := make([]key.Binding, len(f.bindings))
	for i, b := range f.bindings {
		out[i] = b.Binding
	}
	return out
}

// driver is the selected driver.
func (f Form) driver() string { return drivers[f.choice[fDriver]] }

// fields lists the visible fields for the selected driver.
func (f Form) fields() []fieldID { return fieldsFor(f.driver()) }

// action returns the form action bound to k. An action that does not apply to the focused field
// (a choice key on a text field) is skipped, so the key reaches the input.
func (f Form) action(k tea.KeyPressMsg) string {
	for _, b := range f.bindings {
		if !key.Matches(k, b.Binding) {
			continue
		}
		switch kind := kindOf(f.focus); {
		case (b.Action == actPrevChoice || b.Action == actNextChoice) && kind != kindChoice:
			continue
		case b.Action == actToggle && kind != kindCheck:
			continue
		}
		return b.Action
	}
	return ""
}

// Update handles a key press or a paste.
func (f Form) Update(msg tea.Msg) (Form, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return f.typeInto(msg)
	}
	switch f.action(k) {
	case actNextField:
		return f.move(1), nil
	case actPrevField:
		return f.move(-1), nil
	case actPrevChoice:
		return f.change(-1), nil
	case actNextChoice:
		return f.change(1), nil
	case actToggle:
		f.checked[f.focus] = !f.checked[f.focus]
		return f, nil
	case actSave:
		return f.submit(func(c conn.Connection, pw string) tea.Msg {
			old := ""
			if f.existing != nil {
				old = f.existing.Name
			}
			return SaveMsg{OldName: old, Conn: c, Password: pw}
		})
	case actTest:
		return f.submit(func(c conn.Connection, pw string) tea.Msg {
			old := ""
			if f.existing != nil {
				old = f.existing.Name
			}
			return FormTestMsg{OldName: old, Conn: c, Password: pw}
		})
	case actCancel:
		return f, func() tea.Msg { return FormCancelledMsg{} }
	}
	return f.typeInto(k)
}

// typeInto gives msg to the focused input; choice and checkbox fields ignore it.
func (f Form) typeInto(msg tea.Msg) (Form, tea.Cmd) {
	if kindOf(f.focus) != kindText {
		return f, nil
	}
	before := f.inputs[f.focus].Value()
	var cmd tea.Cmd
	f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	if f.focus == fPort && f.inputs[fPort].Value() != before {
		f.portEdited = true
	}
	return f, cmd
}

// focusOn moves the keyboard focus to field id.
func (f Form) focusOn(id fieldID) Form {
	f.inputs[f.focus].Blur()
	f.focus = id
	f.inputs[id].Focus()
	return f
}

// move focuses the field step positions away, wrapping around.
func (f Form) move(step int) Form {
	fields := f.fields()
	i := slices.Index(fields, f.focus)
	return f.focusOn(fields[(i+step+len(fields))%len(fields)])
}

// change selects the previous or next value of the focused choice field.
func (f Form) change(step int) Form {
	n := len(sslModes)
	if f.focus == fDriver {
		n = len(drivers)
	}
	f.choice[f.focus] = (f.choice[f.focus] + step + n) % n
	if f.focus == fDriver {
		f = f.onDriverChanged()
	}
	return f
}

// onDriverChanged gives the new driver's defaults to what the user has not typed.
func (f Form) onDriverChanged() Form {
	if !f.portEdited {
		f.inputs[fPort].SetValue(defaultPortText(f.driver()))
	}
	if f.driver() != "sqlite" && f.inputs[fHost].Value() == "" {
		f.inputs[fHost].SetValue(defaultHost)
	}
	return f
}

// build returns the connection as typed and the typed password. Fields the form does not show
// (params, ssh) are kept from the connection being edited, and those of other drivers are dropped.
func (f Form) build() (conn.Connection, string) {
	var c conn.Connection
	if f.existing != nil {
		c = *f.existing
	}
	val := func(id fieldID) string { return f.inputs[id].Value() }
	c.Name, c.Driver = val(fName), f.driver()
	c.ReadOnly, c.Production, c.Color = f.checked[fReadOnly], f.checked[fProduction], val(fColor)
	c.Host, c.Port, c.User, c.Database, c.SSLMode, c.PasswordCommand, c.Path = "", 0, "", "", "", "", ""
	if c.Driver == "sqlite" {
		c.Path = val(fFile)
		return c, ""
	}
	c.Host, c.User, c.Database, c.PasswordCommand = val(fHost), val(fUser), val(fDatabase), val(fPasswordCommand)
	c.Port = parsePort(val(fPort))
	if c.Driver == "postgres" {
		c.SSLMode = sslModes[f.choice[fSSLMode]]
	}
	return c, val(fPassword)
}

// parsePort reads the port field: empty is 0 (the default); text that is not a number is -1, which
// conn.Validate rejects with the port message.
func parsePort(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

// submit validates the form and sends the message built from it; an invalid field is focused and
// its message shown.
func (f Form) submit(build func(conn.Connection, string) tea.Msg) (Form, tea.Cmd) {
	c, pw := f.build()
	if err := conn.Validate(c); err != nil {
		return f.SetError(err), nil
	}
	f.err = ""
	return f, func() tea.Msg { return build(c, pw) }
}

// SetError shows err under the fields. A *conn.FieldError also focuses its field.
func (f Form) SetError(err error) Form {
	f.err = err.Error()
	var fe *conn.FieldError
	if errors.As(err, &fe) {
		if id, ok := fieldOfError(fe.Field); ok && slices.Contains(f.fields(), id) {
			f = f.focusOn(id)
		}
	}
	return f
}

// title is the title of the modal.
func (f Form) title() string {
	if f.existing == nil {
		return "New connection"
	}
	return "Edit connection"
}

// value draws the value of one field.
func (f Form) value(id fieldID) string {
	switch kindOf(id) {
	case kindChoice:
		choices := sslModes
		if id == fDriver {
			choices = drivers
		}
		return "◂ " + choices[f.choice[id]] + " ▸"
	case kindCheck:
		if f.checked[id] {
			return "[x]"
		}
		return "[ ]"
	}
	return f.inputs[id].View()
}

// View draws the modal centred in a width x height area.
func (f Form) View(width, height int) string {
	if width < 6 || height < 5 {
		return ""
	}
	labelW := 0
	for _, l := range labels {
		labelW = max(labelW, lipgloss.Width(l))
	}
	var lines []string
	for _, id := range f.fields() {
		marker := " "
		if id == f.focus {
			marker = f.st.ModalTitle.Render("›")
		}
		pad := strings.Repeat(" ", labelW-lipgloss.Width(labels[id]))
		lines = append(lines, marker+" "+pad+labels[id]+"  "+f.value(id))
	}
	inner := max(minContent, lipgloss.Width(f.err))
	inner = min(inner, max(1, width-4))
	errLine := f.st.StatusError.Render(ansi.Truncate(f.err, inner, "…"))
	title := f.st.ModalTitle.Render(f.title())
	body := title + "\n" + strings.Join(lines, "\n") + "\n" + errLine
	box := f.st.Modal.Padding(0, 1).Width(inner + 4).Render(body)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
