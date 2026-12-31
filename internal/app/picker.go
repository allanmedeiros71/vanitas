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
		return m.startTest(conn.Target{Conn: msg.Conn})
	case connpicker.FormTestMsg:
		if msg.Password == "" && msg.OldName != "" && msg.OldName != msg.Conn.Name {
			// renamed in the form: the stored password is still under the old name
			r := m.opts.Resolver
			r.Secrets = renamedSecrets{Secrets: r.Secrets, name: msg.OldName}
			m.status, m.statusKind = "Testing "+msg.Conn.Name+"…", statusInfo
			return m, testTargetCmd(r, conn.Target{Conn: msg.Conn})
		}
		return m.startTest(conn.Target{Conn: msg.Conn, Password: msg.Password})
	case connpicker.AddMsg:
		return m.openForm(nil, false), nil
	case connpicker.EditMsg:
		return m, storedCmd(m.opts.Resolver.Secrets, msg.Conn)
	case editReadyMsg:
		return m.openForm(&msg.conn, msg.stored), nil
	case connpicker.SaveMsg:
		return m, saveCmd(m.opts.Store, m.opts.Resolver.Secrets, msg)
	case connpicker.FormCancelledMsg:
		m.formOpen = false
	case connSavedMsg:
		return m.onConnSaved(msg)
	case connpicker.DeleteMsg:
		m.confirm = confirm.New(
			fmt.Sprintf("Delete connection %q?", msg.Conn.Name),
			"The saved password is removed from the keyring too.", m.st, m.registry())
		m.deleting = msg.Conn.Name
		m.confirming = confirmConnection
		m.overlay = overlayConfirm
	case connpicker.ClosedMsg:
		m.pickerOpen = false
	}
	return m, nil
}

// onConfirm handles the answer of the delete confirmation.
func (m Model) onConfirm(msg tea.Msg) (Model, tea.Cmd) {
	switch m.confirming {
	case confirmHistory:
		return m.onHistoryConfirm(msg)
	case confirmOverwrite:
		return m.onOverwriteConfirm(msg)
	}
	m.overlay = overlayNone
	name := m.deleting
	m.deleting = ""
	if _, yes := msg.(confirm.YesMsg); !yes || name == "" {
		return m, nil
	}
	return m, deleteCmd(m.opts.Store, m.opts.Resolver.Secrets, name)
}

// confirmFooter shows the first key of each confirm binding, so "n/esc" reads "n"; the yes of the
// overwrite question reads "overwrite".
func confirmFooter(kind confirmKind, bs []keymap.Binding) []key.Binding {
	out := make([]key.Binding, 0, len(bs))
	for _, b := range bs {
		if !b.Footer {
			continue
		}
		h := b.Help()
		desc := h.Desc
		if kind == confirmOverwrite && b.Action == "yes" {
			desc = "overwrite"
		}
		first := b.Keys()[0]
		out = append(out, key.NewBinding(key.WithKeys(b.Keys()...), key.WithHelp(keymap.DisplayKey(first), desc)))
	}
	return out
}

// testResultMsg is the outcome of testing a connection from the picker.
type testResultMsg struct {
	name string
	info db.ServerInfo
	err  error // already redacted
}

// renamedSecrets reads every password from under name: the one a renamed connection still has.
type renamedSecrets struct {
	conn.Secrets
	name string
}

func (r renamedSecrets) Get(string) (string, error) {
	if r.Secrets == nil {
		return "", conn.ErrSecretNotFound
	}
	return r.Secrets.Get(r.name)
}

// startTest shows the progress and tests t off the update loop.
func (m Model) startTest(t conn.Target) (Model, tea.Cmd) {
	m.status, m.statusKind = "Testing "+t.Conn.Name+"…", statusInfo
	return m, testTargetCmd(m.opts.Resolver, t)
}

// testTargetCmd resolves, opens, queries the server info of and closes t, off the update loop.
// Unlike a connection, an authentication failure without a known password is only a failure: no
// prompt.
func testTargetCmd(r conn.Resolver, t conn.Target) tea.Cmd {
	c := t.Conn
	return func() tea.Msg {
		res := testResultMsg{name: c.Name}
		rctx, cancel := context.WithTimeout(context.Background(), resolveTimeout)
		defer cancel()
		resolved, err := r.ResolveTarget(rctx, t)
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

// onDeleted shows the outcome of a delete; a deleted connection's history and buffers are
// forgotten too (S-04-05).
func (m Model) onDeleted(msg deletedMsg) (Model, tea.Cmd) {
	if msg.err != nil {
		m.status, m.statusKind = fmt.Sprintf("could not save connections: %v", msg.err), statusError
		return m, nil
	}
	m.picker = m.picker.SetConnections(m.savedConnections())
	m.status, m.statusKind = "deleted "+msg.name, statusSuccess
	if msg.warning != "" {
		m.status, m.statusKind = m.status+" · "+msg.warning, statusWarning
	}
	if m.stateKey == msg.name {
		// the open connection no longer exists: the live session stops writing under its name
		m.state.dropPending(msg.name)
		m.stateKey = ""
	}
	return m, m.state.forgetCmd(msg.name)
}

// editReadyMsg says whether the keyring holds a password for the connection about to be edited.
type editReadyMsg struct {
	conn   conn.Connection
	stored bool
}

// storedCmd asks the keyring, off the update loop; the password itself is dropped at once.
func storedCmd(sec conn.Secrets, c conn.Connection) tea.Cmd {
	return func() tea.Msg {
		stored := false
		if sec != nil {
			_, err := sec.Get(c.Name)
			stored = err == nil
		}
		return editReadyMsg{conn: c, stored: stored}
	}
}

// openForm shows the connection form; existing is nil to add a connection.
func (m Model) openForm(existing *conn.Connection, stored bool) Model {
	m.form = connpicker.NewForm(existing, stored, m.st, m.registry())
	m.formOpen = true
	return m
}

// formKey routes a key while the form is open: only quit is global, every other key is the form's.
func (m Model) formKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if id, ok := m.registry().Match(keymap.ScopeGlobal, msg.String()); ok && id == actQuit {
		return m, tea.Quit
	}
	var cmd tea.Cmd
	m.form, cmd = m.form.Update(msg)
	return m, cmd
}

// connSavedMsg is the outcome of saving a connection from the form.
type connSavedMsg struct {
	name    string
	oldName string // the name before an edit; "" for a new connection
	warning bool   // the keyring was unavailable
	err     error
}

// noKeyring stands in for a missing secret store: nothing is stored and nothing can be.
type noKeyring struct{}

func (noKeyring) Get(string) (string, error) { return "", conn.ErrSecretNotFound }
func (noKeyring) Set(string, string) error   { return conn.ErrKeyringUnavailable }
func (noKeyring) Delete(string) error        { return conn.ErrSecretNotFound }

// saveCmd writes the connection and its password off the update loop. A failed write leaves the
// store as it was, so the form can save again.
func saveCmd(s *conn.Store, sec conn.Secrets, msg connpicker.SaveMsg) tea.Cmd {
	if sec == nil {
		sec = noKeyring{}
	}
	c := msg.Conn
	return func() tea.Msg {
		if s == nil {
			return connSavedMsg{name: c.Name, err: errors.New("no connections file")}
		}
		prev, hadPrev := s.Get(msg.OldName)
		warn, err := conn.SaveConnection(s, sec, msg.OldName, c, msg.Password)
		var fe *conn.FieldError
		if err != nil && !errors.As(err, &fe) && !errors.Is(err, conn.ErrUnknownConnection) {
			if msg.OldName == "" {
				_ = s.Remove(c.Name)
			} else if hadPrev {
				_ = s.Update(c.Name, prev)
			}
		}
		return connSavedMsg{name: c.Name, oldName: msg.OldName, warning: warn != "", err: err}
	}
}

// onConnSaved closes the form on success; a renamed connection takes its history and buffers
// along (D-61), and the open one keeps saving under the new name.
func (m Model) onConnSaved(msg connSavedMsg) (Model, tea.Cmd) {
	if msg.err != nil {
		var fe *conn.FieldError
		if errors.As(msg.err, &fe) {
			m.form = m.form.SetError(msg.err)
		} else {
			m.form = m.form.SetError(fmt.Errorf("could not save connections: %w", msg.err))
		}
		return m, nil
	}
	m.formOpen = false
	m.picker = m.picker.SetConnections(m.savedConnections()).Select(msg.name)
	m.status, m.statusKind = "saved "+msg.name, statusSuccess
	if msg.warning {
		m.status, m.statusKind = "saved "+msg.name+"; keyring unavailable, the password will be asked when connecting", statusWarning
	}
	if msg.oldName == "" || msg.oldName == msg.name {
		return m, nil
	}
	if m.stateKey == msg.oldName {
		m.stateKey = msg.name
	}
	return m, m.state.renameCmd(msg.oldName, msg.name)
}

// bodyView is the body of the screen: an overlay, the form, the picker, or the shell.
func (m Model) bodyView(g geometry) string {
	switch {
	case m.formOpen:
		return m.form.View(m.width, g.bodyH)
	case m.overlay == overlayConfirm:
		return m.confirm.View(m.width, g.bodyH)
	case m.pickerOpen && m.overlay != overlayHelp && m.overlay != overlayPrompt:
		return m.picker.View(m.width, g.bodyH)
	}
	return m.body(g)
}
