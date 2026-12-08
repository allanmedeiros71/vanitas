// Package connpicker holds the connection picker: the list of saved connections with a filter.
// It does no I/O: it only reports what the user asked for through messages.
package connpicker

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Action ids of the connpicker scope, as registered in internal/keymap.
const (
	actConnect = "connect"
	actAdd     = "add"
	actEdit    = "edit"
	actDelete  = "delete"
	actTest    = "test"
	actFilter  = "filter"
	actClose   = "close"
	actUp      = "up"
	actDown    = "down"
)

// Texts of the empty states.
const (
	textEmpty   = "No connections yet · press a to add one"
	textNoMatch = "No matching connections"
)

// backspace edits the filter as text; it is not a keymap action and not rebindable.
var backspace = key.NewBinding(key.WithKeys("backspace"))

// ConnectMsg asks to connect to the selected connection.
type ConnectMsg struct{ Conn conn.Connection }

// TestMsg asks to test the selected connection.
type TestMsg struct{ Conn conn.Connection }

// AddMsg asks to open the form for a new connection.
type AddMsg struct{}

// EditMsg asks to open the form for the selected connection.
type EditMsg struct{ Conn conn.Connection }

// DeleteMsg asks to delete the selected connection.
type DeleteMsg struct{ Conn conn.Connection }

// ClosedMsg reports that the user closed the picker.
type ClosedMsg struct{}

// scroll is the first visible row. View keeps it so the selection stays in view; it is shared by
// the copies of a Model because View has a value receiver.
type scroll struct{ offset int }

// Model is the picker panel.
type Model struct {
	conns     []conn.Connection
	st        theme.Styles
	bindings  []keymap.Binding
	sel       string // name of the selected connection
	filter    string
	filtering bool
	focused   bool
	scroll    *scroll
}

// New builds a picker listing conns; its keys come from the connpicker scope of reg.
func New(conns []conn.Connection, st theme.Styles, reg *keymap.Registry) Model {
	m := Model{st: st, bindings: reg.Bindings(keymap.ScopeConnPicker), scroll: &scroll{}}
	return m.SetConnections(conns)
}

// Focus gives the picker the keyboard focus.
func (m Model) Focus() Model { m.focused = true; return m }

// Blur takes the keyboard focus away.
func (m Model) Blur() Model { m.focused = false; return m }

// KeyMap returns the bindings of the picker, for the footer and the help modal.
func (m Model) KeyMap() []key.Binding {
	out := make([]key.Binding, len(m.bindings))
	for i, b := range m.bindings {
		out[i] = b.Binding
	}
	return out
}

// SetConnections replaces the list. The selection stays on the same connection when it is still
// listed, otherwise it moves to the first row.
func (m Model) SetConnections(conns []conn.Connection) Model {
	m.conns = slices.Clone(conns)
	return m.keepSelection()
}

// Select selects the connection called name. A filter that hides it is cleared; an unknown name
// changes nothing.
func (m Model) Select(name string) Model {
	if !slices.ContainsFunc(m.conns, func(c conn.Connection) bool { return c.Name == name }) {
		return m
	}
	m.sel = name
	if !slices.ContainsFunc(m.visible(), func(c conn.Connection) bool { return c.Name == name }) {
		m.filter, m.filtering = "", false
	}
	return m
}

// Selected returns the selected connection; ok is false when no row is listed.
func (m Model) Selected() (conn.Connection, bool) {
	vis := m.visible()
	if len(vis) == 0 {
		return conn.Connection{}, false
	}
	return vis[m.index(vis)], true
}

// Filtering reports whether typing edits the filter.
func (m Model) Filtering() bool { return m.filtering }

// visible returns the connections that match the filter, in file order.
func (m Model) visible() []conn.Connection {
	if m.filter == "" {
		return m.conns
	}
	needle := strings.ToLower(m.filter)
	var out []conn.Connection
	for _, c := range m.conns {
		if strings.Contains(strings.ToLower(c.Name), needle) ||
			strings.Contains(strings.ToLower(c.Driver), needle) ||
			strings.Contains(strings.ToLower(c.Target()), needle) {
			out = append(out, c)
		}
	}
	return out
}

// index is the position of the selection in vis, the first row when it is not there.
func (m Model) index(vis []conn.Connection) int {
	if i := slices.IndexFunc(vis, func(c conn.Connection) bool { return c.Name == m.sel }); i >= 0 {
		return i
	}
	return 0
}

// keepSelection makes sel a listed connection: the same one if still visible, else the first row.
func (m Model) keepSelection() Model {
	vis := m.visible()
	if len(vis) == 0 {
		m.sel = ""
		return m
	}
	m.sel = vis[m.index(vis)].Name
	return m
}

// action returns the picker action bound to k. While filtering only moving, leaving and clearing
// are actions: every other key is text.
func (m Model) action(k tea.KeyPressMsg) string {
	for _, b := range m.bindings {
		if !key.Matches(k, b.Binding) {
			continue
		}
		if m.filtering && b.Action != actConnect && b.Action != actClose && b.Action != actUp && b.Action != actDown {
			continue
		}
		return b.Action
	}
	return ""
}

// Captures reports whether the picker wants k; keys it does not want fall through to the global
// keys (help, quit). While filtering every printable key is text.
func (m Model) Captures(k tea.KeyPressMsg) bool {
	if m.action(k) != "" {
		return true
	}
	return m.filtering && (k.Text != "" || key.Matches(k, backspace))
}

// Update handles a key press.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	act := m.action(k)
	if m.filtering && act == "" {
		return m.edit(k), nil
	}
	switch act {
	case actUp:
		return m.move(-1), nil
	case actDown:
		return m.move(1), nil
	case actFilter:
		m.filtering = true
	case actConnect:
		if m.filtering {
			m.filtering = false
			return m, nil
		}
	case actClose:
		if m.filtering || m.filter != "" {
			m.filter, m.filtering = "", false
			return m.keepSelection(), nil
		}
	}
	return m, m.request(act)
}

// request returns the command that tells the app what the action asks for, or nil.
func (m Model) request(act string) tea.Cmd {
	switch act {
	case actConnect:
		return m.emit(func(c conn.Connection) tea.Msg { return ConnectMsg{Conn: c} })
	case actTest:
		return m.emit(func(c conn.Connection) tea.Msg { return TestMsg{Conn: c} })
	case actAdd:
		return func() tea.Msg { return AddMsg{} }
	case actEdit:
		return m.emit(func(c conn.Connection) tea.Msg { return EditMsg{Conn: c} })
	case actDelete:
		return m.emit(func(c conn.Connection) tea.Msg { return DeleteMsg{Conn: c} })
	case actClose:
		return func() tea.Msg { return ClosedMsg{} }
	}
	return nil
}

// emit returns a command that sends the message built for the selected connection, or nil.
func (m Model) emit(build func(conn.Connection) tea.Msg) tea.Cmd {
	c, ok := m.Selected()
	if !ok {
		return nil
	}
	return func() tea.Msg { return build(c) }
}

// edit types into or erases from the filter.
func (m Model) edit(k tea.KeyPressMsg) Model {
	switch {
	case key.Matches(k, backspace):
		if r := []rune(m.filter); len(r) > 0 {
			m.filter = string(r[:len(r)-1])
		}
	case k.Text != "":
		m.filter += k.Text
	default:
		return m
	}
	return m.keepSelection()
}

// move changes the selection by step rows, staying inside the list.
func (m Model) move(step int) Model {
	vis := m.visible()
	if len(vis) == 0 {
		return m
	}
	m.sel = vis[min(max(m.index(vis)+step, 0), len(vis)-1)].Name
	return m
}

// segment is a piece of a row drawn in one style.
type segment struct {
	text  string
	style lipgloss.Style
}

// plainColour reports whether the styles carry no colour at all (NO_COLOR).
func (m Model) plainColour() bool {
	_, plain := m.st.Muted.GetForeground().(lipgloss.NoColor)
	return plain
}

// row draws one connection: marker, colour dot, padded name, driver, target and tags.
func (m Model) row(c conn.Connection, selected bool, nameW, width int) string {
	base := lipgloss.NewStyle()
	marker, dot := " ", " "
	if selected {
		base, marker = m.st.Selected, "›"
	}
	dotStyle := base
	if c.Color != "" {
		dot = "●"
		if !m.plainColour() {
			dotStyle = base.Foreground(lipgloss.Color(c.Color))
		}
	}
	segs := []segment{
		{marker + " ", base},
		{dot, dotStyle},
		{" " + c.Name + strings.Repeat(" ", nameW-lipgloss.Width(c.Name)) + "  " + c.Driver + "  " + c.Target(), base},
	}
	if c.ReadOnly {
		segs = append(segs, segment{"  RO", base})
	}
	if c.Production {
		segs = append(segs, segment{"  ", base}, segment{"PROD", m.st.TitleProduction.Inherit(base)})
	}
	var b strings.Builder
	used := 0
	for _, s := range segs {
		text := ansi.Truncate(s.text, max(0, width-used), "")
		used += lipgloss.Width(text)
		b.WriteString(s.style.Render(text))
	}
	if selected { // the selection bar spans the whole row
		b.WriteString(base.Render(strings.Repeat(" ", max(0, width-used))))
	}
	return b.String()
}

// View draws the panel in exactly width x height cells.
func (m Model) View(width, height int) string {
	inner := max(0, width-2)
	var lines []string
	if m.filtering || m.filter != "" {
		lines = append(lines, "Filter: "+m.filter)
	}
	rowsH := max(0, height-2-len(lines))
	vis := m.visible()
	switch {
	case len(m.conns) == 0:
		lines = append(lines, m.st.Muted.Render(textEmpty))
	case len(vis) == 0:
		lines = append(lines, m.st.Muted.Render(textNoMatch))
	default:
		nameW := 0
		for _, c := range vis {
			nameW = max(nameW, lipgloss.Width(c.Name))
		}
		sel := m.index(vis)
		off := m.scrollTo(sel, rowsH, len(vis))
		for i := off; i < min(len(vis), off+rowsH); i++ {
			lines = append(lines, m.row(vis[i], i == sel, nameW, inner))
		}
	}
	return m.st.RenderPanel("Connections", strings.Join(lines, "\n"), width, height, m.focused)
}

// scrollTo moves the first visible row so that sel is inside a window of rowsH rows.
func (m Model) scrollTo(sel, rowsH, total int) int {
	if m.scroll == nil { // a zero Model: nothing to remember the offset in
		m.scroll = &scroll{}
	}
	off := m.scroll.offset
	if sel < off {
		off = sel
	}
	if sel >= off+rowsH {
		off = sel - rowsH + 1
	}
	off = max(0, min(off, total-rowsH))
	m.scroll.offset = off
	return off
}
