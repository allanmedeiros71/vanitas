package app

import (
	"context"
	"errors"
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/confirm"
	"github.com/allanmedeiros71/vanitas/internal/ui/connpicker"
)

const actSwitchConnection = "switch_connection"

// savedConnections lists the saved connections in file order.
func (m Model) savedConnections() []conn.Connection {
	if m.opts.Store == nil {
		return nil
	}
	return m.opts.Store.List()
}

// openPicker shows the picker in place of the body, with name selected when it is listed.
func (m Model) openPicker(name string) Model {
	m.picker = connpicker.New(m.savedConnections(), m.st, m.registry()).Focus().Select(name)
	m.pickerOpen = true
	return m
}

// pickerKey routes a key while the picker is open: the picker first, then only help and quit.
func (m Model) pickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.picker.Captures(msg) {
		var cmd tea.Cmd
		m.picker, cmd = m.picker.Update(msg)
		return m, cmd
	}
	only := map[string]handler{actHelp: globalHandlers[actHelp], actQuit: globalHandlers[actQuit]}
	return m.dispatch(msg, []keymap.Scope{keymap.ScopeGlobal}, only)
}

// onPickerMsg handles what the picker asks for.
func (m Model) onPickerMsg(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case connpicker.ConnectMsg:
		return m.startConnect(conn.Target{Conn: msg.Conn})
	case connpicker.TestMsg:
		m.status, m.statusKind = "Testing "+msg.Conn.Name+"…", statusInfo
		return m, testCmd(m.opts.Resolver, msg.Conn)
	case connpicker.DeleteMsg:
		m.confirm = confirm.New(
			fmt.Sprintf("Delete connection %q?", msg.Conn.Name),
			"The saved password is removed from the keyring too.", m.st, m.registry())
		m.deleting = msg.Conn.Name
		m.overlay = overlayConfirm
	case connpicker.ClosedMsg:
		m.pickerOpen = false
	}
	return m, nil
}

// onConfirm handles the answer of the delete confirmation.
func (m Model) onConfirm(msg tea.Msg) (Model, tea.Cmd) {
	m.overlay = overlayNone
	name := m.deleting
	m.deleting = ""
	if _, yes := msg.(confirm.YesMsg); !yes || name == "" {
		return m, nil
	}
	return m, deleteCmd(m.opts.Store, m.opts.Resolver.Secrets, name)
}

// confirmFooter shows the first key of each confirm binding, so "n/esc" reads "n".
func confirmFooter(bs []keymap.Binding) []key.Binding {
	out := make([]key.Binding, 0, len(bs))
	for _, b := range bs {
		if !b.Footer {
			continue
		}
		h := b.Help()
		first := b.Keys()[0]
		out = append(out, key.NewBinding(key.WithKeys(b.Keys()...), key.WithHelp(keymap.DisplayKey(first), h.Desc)))
	}
	return out
}

// testResultMsg is the outcome of testing a connection from the picker.
type testResultMsg struct {
	name string
	info db.ServerInfo
	err  error // already redacted
}

// testCmd resolves, opens, queries the server info of and closes c, off the update loop. Unlike a
// connection, an authentication failure without a known password is only a failure: no prompt.
func testCmd(r conn.Resolver, c conn.Connection) tea.Cmd {
	return func() tea.Msg {
		res := testResultMsg{name: c.Name}
		rctx, cancel := context.WithTimeout(context.Background(), resolveTimeout)
		defer cancel()
		resolved, err := r.ResolveTarget(rctx, conn.Target{Conn: c})
		if err != nil {
			res.err = conn.RedactError(err)
			return res
		}
		octx, ocancel := context.WithTimeout(context.Background(), openTimeout)
		defer ocancel()
		open, err := db.Open(octx, resolved.Config)
		if err != nil {
			res.err = conn.RedactError(err, resolved.Config.Password)
			return res
		}
		res.info = open.ServerInfo()
		if err := closeWithTimeout(open); err != nil {
			res.err = conn.RedactError(err, resolved.Config.Password)
		}
		return res
	}
}

func (m Model) onTested(msg testResultMsg) Model {
	if msg.err != nil {
		m.status, m.statusKind = "connection failed: "+msg.err.Error(), statusError
		return m
	}
	m.status, m.statusKind = fmt.Sprintf("connection ok: %s %s", msg.info.Product, msg.info.Version), statusSuccess
	return m
}

// deletedMsg is the outcome of deleting a connection.
type deletedMsg struct {
	name    string
	warning string
	err     error
}

// noSecrets stands in for a missing secret store: there is never a password to remove.
type noSecrets struct{ conn.Secrets }

func (noSecrets) Delete(string) error { return conn.ErrSecretNotFound }

// deleteCmd removes the connection from the file and its password from the keyring.
func deleteCmd(s *conn.Store, sec conn.Secrets, name string) tea.Cmd {
	if sec == nil {
		sec = noSecrets{}
	}
	return func() tea.Msg {
		if s == nil {
			return deletedMsg{name: name, err: errors.New("no connections file")}
		}
		warn, err := conn.DeleteConnection(s, sec, name)
		return deletedMsg{name: name, warning: warn, err: err}
	}
}

func (m Model) onDeleted(msg deletedMsg) Model {
	if msg.err != nil {
		m.status, m.statusKind = fmt.Sprintf("could not save connections: %v", msg.err), statusError
		return m
	}
	m.picker = m.picker.SetConnections(m.savedConnections())
	m.status, m.statusKind = "deleted "+msg.name, statusSuccess
	if msg.warning != "" {
		m.status, m.statusKind = m.status+" · "+msg.warning, statusWarning
	}
	return m
}

// bodyView is the body of the screen: an overlay, the picker, or the shell.
func (m Model) bodyView(g geometry) string {
	switch {
	case m.overlay == overlayConfirm:
		return m.confirm.View(m.width, g.bodyH)
	case m.pickerOpen && m.overlay != overlayHelp && m.overlay != overlayPrompt:
		return m.picker.View(m.width, g.bodyH)
	}
	return m.body(g)
}
