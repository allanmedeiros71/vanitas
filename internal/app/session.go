package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/prompt"
)

// Time limits of a connection attempt: resolving the password (a password_command may run) and
// opening the connection.
const (
	resolveTimeout = 35 * time.Second
	openTimeout    = 10 * time.Second
	closeTimeout   = 10 * time.Second

	// queryCloseBudget is how long exit waits for the sessions of the query tabs to close.
	queryCloseBudget = 3 * time.Second
)

// Start says what the app does first: Target connects at once; Picker is for the connection picker.
type Start struct {
	Picker bool
	Target *conn.Target
}

// session is the open connection and what the title bar and the explorer show about it.
type session struct {
	conn       db.Conn
	name       string
	tags       string // " (RO)", " (PROD)", " (RO, PROD)" or ""
	production bool
	info       db.ServerInfo
}

// connectResultMsg is the outcome of a connection attempt.
type connectResultMsg struct {
	target conn.Target
	name   string
	known  bool // the password was known, so an authentication failure is final
	conn   db.Conn
	info   db.ServerInfo
	err    error // already redacted
}

// disconnectedMsg reports that a connection was closed.
type disconnectedMsg struct {
	name string
	err  error
}

// connectCmd resolves and opens t off the update loop. Every error text is redacted here, so no
// password can reach a message, the status bar or the log.
func connectCmd(r conn.Resolver, t conn.Target) tea.Cmd {
	return func() tea.Msg {
		res := connectResultMsg{target: t, name: t.Conn.Name}
		rctx, cancel := context.WithTimeout(context.Background(), resolveTimeout)
		defer cancel()
		resolved, err := r.ResolveTarget(rctx, t)
		if err != nil {
			res.err = conn.RedactError(err, t.Password)
			return res
		}
		cfg := resolved.Config
		res.known = resolved.PasswordKnown
		slog.Debug("connect", "conn", cfg)
		octx, ocancel := context.WithTimeout(context.Background(), openTimeout)
		defer ocancel()
		c, err := db.Open(octx, cfg)
		if err != nil {
			res.err = conn.RedactError(err, cfg.Password, t.Password)
			return res
		}
		res.conn, res.info = c, c.ServerInfo()
		return res
	}
}

// closeCmd closes c off the update loop.
func closeCmd(c db.Conn, name string) tea.Cmd {
	return func() tea.Msg { return disconnectedMsg{name: name, err: closeWithTimeout(c)} }
}

// closeWithTimeout closes c, giving up after closeTimeout.
func closeWithTimeout(c db.Conn) error {
	done := make(chan error, 1)
	go func() { done <- c.Close() }()
	select {
	case err := <-done:
		return err
	case <-time.After(closeTimeout):
		return errors.New("timed out")
	}
}

// startConnect shows the progress and returns the command that connects to t.
func (m Model) startConnect(t conn.Target) (Model, tea.Cmd) {
	m.status, m.statusKind = "Connecting to "+t.Conn.Name+"…", statusInfo
	return m, connectCmd(m.opts.Resolver, t)
}

// Init implements tea.Model: a start target connects at once.
func (m Model) Init() tea.Cmd {
	if t := m.opts.Start.Target; t != nil {
		return connectCmd(m.opts.Resolver, *t)
	}
	return nil
}

// onConnected handles the result of a connection attempt.
func (m Model) onConnected(msg connectResultMsg) (Model, tea.Cmd) {
	if msg.err != nil {
		slog.Debug("connect failed", "err", msg.err)
		if errors.Is(msg.err, db.ErrAuth) && !msg.known {
			return m.askPassword(msg.target), nil
		}
		m.status, m.statusKind = fmt.Sprintf("could not connect to %s: %v", msg.name, msg.err), statusError
		if !m.pickerOpen {
			m = m.openPicker(msg.name)
		}
		return m, nil
	}
	old := m.session
	m.session = session{
		conn: msg.conn, name: msg.name, info: msg.info,
		tags:       tagsOf(msg.target.Conn),
		production: msg.target.Conn.Production,
	}
	m.overlay = overlayNone
	m.pickerOpen = false
	m.pending = nil
	m.status = fmt.Sprintf("connected to %s · %s %s", msg.name, msg.info.Product, msg.info.Version)
	m.statusKind = statusSuccess
	m, start := m.startExplorer(msg.conn, msg.info, msg.target)
	if old.conn != nil {
		return m, tea.Batch(closeCmd(old.conn, old.name), start)
	}
	return m, start
}

// tagsOf renders the flags of a connection for the title bar.
func tagsOf(c conn.Connection) string {
	f := c.Flags()
	if f == "" {
		return ""
	}
	return " (" + strings.ReplaceAll(f, ",", ", ") + ")"
}

// askPassword opens the password prompt for t, which stays pending until it is answered.
func (m Model) askPassword(t conn.Target) Model {
	m.pending = &t
	m.status, m.statusKind = "", statusInfo // the prompt is the message now
	m.prompt = prompt.New("Password for "+t.Conn.Name, m.st, m.registry())
	m.overlay = overlayPrompt
	return m
}

// onPrompt handles the answer of the password prompt.
func (m Model) onPrompt(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case prompt.SubmittedMsg:
		m.overlay = overlayNone
		if m.pending == nil {
			return m, nil
		}
		t := *m.pending
		m.pending = nil
		// the password is used for this attempt only: it is never stored
		t.Password = msg.Value
		return m.startConnect(t)
	case prompt.CancelledMsg:
		m.overlay, m.pending = overlayNone, nil
		m.status, m.statusKind = "connection cancelled", statusInfo
	}
	return m, nil
}

// disconnect closes the open connection.
func (m Model) disconnect() (Model, tea.Cmd) {
	if m.session.conn == nil {
		m.status, m.statusKind = "not connected", statusInfo
		return m, nil
	}
	old := m.session
	m.session = session{}
	m = m.resetExplorer()
	m.status, m.statusKind = "disconnected from "+old.name, statusInfo
	return m, closeCmd(old.conn, old.name)
}

// onDisconnected reports a failure to close; success was already shown.
func (m Model) onDisconnected(msg disconnectedMsg) Model {
	if msg.err != nil {
		slog.Debug("close failed", "err", msg.err)
		m.status, m.statusKind = fmt.Sprintf("could not close %s: %v", msg.name, msg.err), statusError
	}
	return m
}

// Close closes the open connection, if any. The program calls it once it has stopped.
func (m Model) Close() error {
	defer m.state.close()
	m.flush()
	m.explorer.Close()
	m.closeTabsWait(queryCloseBudget)
	if m.session.conn == nil {
		return nil
	}
	return m.session.conn.Close()
}

// titleText is the title bar: the connection with its tags and database, or "no connection".
func (m Model) titleText() string {
	if m.session.conn == nil {
		return "vanitas ─ no connection"
	}
	s := "vanitas ─ conn: " + m.session.name + m.session.tags
	if d := m.session.info.Database; d != "" {
		s += " ─ db: " + d
	}
	return s
}
