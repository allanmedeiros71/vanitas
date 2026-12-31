package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/state"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

const (
	// persistDelay is how long after the last change the query tabs are saved (D-57).
	persistDelay = time.Second
	// stateTimeout bounds one state.db operation.
	stateTimeout = 2 * time.Second
	// stateOpenTimeout bounds opening (and creating) state.db.
	stateOpenTimeout = 5 * time.Second
)

// stateHolder opens state.db lazily and once, and is shared by the copies of the model and by the
// commands that run on their own goroutines.
type stateHolder struct {
	mu       sync.Mutex
	path     string
	store    *state.Store
	err      error // the error of the one open attempt; never retried
	reported bool  // err was already shown to the user
	closed   bool

	pmu     sync.Mutex   // guards pending
	wmu     sync.Mutex   // serializes the writes of the history
	pending []pendingRun // statements run and not yet written to the history
}

// get returns the open store. Without a store yet it opens one, unless create is false and the
// file does not exist: connecting alone never creates state.db. A nil store with a nil error
// means there is nothing to read or persistence is off.
func (h *stateHolder) get(create bool) (*state.Store, error) {
	if h == nil || h.path == "" {
		return nil, nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.closed:
		return nil, nil
	case h.store != nil:
		return h.store, nil
	case h.err != nil:
		return nil, h.err
	}
	if _, err := os.Stat(h.path); !create && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), stateOpenTimeout)
	defer cancel()
	s, err := state.Open(ctx, h.path)
	if err != nil {
		h.err = err
		return nil, err
	}
	h.store = s
	return s, nil
}

// close closes the store; later calls to get find nothing.
func (h *stateHolder) close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	if h.store != nil {
		if err := h.store.Close(); err != nil {
			slog.Debug("close state.db", "err", err)
		}
		h.store = nil
	}
}

// fail turns an error into the message that shows it, once: after that the app runs on without
// persistence and says nothing more.
func (h *stateHolder) fail(err error) tea.Msg {
	if err == nil || h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reported {
		return nil
	}
	h.reported = true
	return stateErrMsg{err: err}
}

// save replaces the saved buffers of key; an empty list forgets them.
func (h *stateHolder) save(key string, bufs []state.Buffer) error {
	s, err := h.get(len(bufs) > 0)
	if err != nil || s == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), stateTimeout)
	defer cancel()
	return s.SaveBuffers(ctx, key, bufs)
}

// Messages of the persistence.
type (
	// persistTickMsg fires persistDelay after a change; only the latest generation saves.
	persistTickMsg struct{ gen int }
	// buffersLoadedMsg carries the saved buffers of a connection.
	buffersLoadedMsg struct {
		key  string
		bufs []state.Buffer
	}
	// stateErrMsg reports a state.db failure.
	stateErrMsg struct{ err error }
)

// stateKey names a connection in state.db: a saved one by its name (which cannot hold "/" or ":"),
// a temporary SQLite target by its absolute path and a temporary URL by driver, user, host, port
// and database, never the password.
func stateKey(c conn.Connection) string {
	if !c.Temporary {
		return c.Name
	}
	if c.Driver == "sqlite" {
		if p, err := filepath.Abs(c.Path); err == nil {
			return p
		}
		return c.Path
	}
	host, port := c.Host, c.Port
	if host == "" {
		host = "localhost"
	}
	if port == 0 {
		port = conn.DefaultPort(c.Driver)
	}
	u := url.URL{Scheme: c.Driver, Host: host + ":" + strconv.Itoa(port), Path: "/" + c.Database}
	if c.User != "" {
		u.User = url.User(c.User)
	}
	return u.String()
}

// tabSig is what makes a query tab worth saving again.
type tabSig struct {
	id     int
	ver    uint64
	active bool
	file   string
}

// queryTabs lists the query tabs in tab order with the one that counts as active: the active tab,
// or the last query tab when a table tab is active.
func (m Model) queryTabs() (tabs []querytab.Model, active int) {
	for i, t := range m.tabs {
		if !t.query {
			continue
		}
		tabs = append(tabs, t.q)
		if i == m.activeTab {
			active = len(tabs) - 1
		}
	}
	if m.activeTab < len(m.tabs) && !m.tabs[m.activeTab].query {
		active = len(tabs) - 1
	}
	return tabs, active
}

// signature is the ordered list of (tab id, editor version, active) of the query tabs.
func (m Model) signature() []tabSig {
	tabs, active := m.queryTabs()
	out := make([]tabSig, len(tabs))
	for i, q := range tabs {
		out[i] = tabSig{q.ID(), q.Editor().Version(), i == active, q.File()}
	}
	return out
}

// snapshot is the query tabs as they are saved.
func (m Model) snapshot() []state.Buffer {
	tabs, active := m.queryTabs()
	out := make([]state.Buffer, len(tabs))
	for i, q := range tabs {
		c := q.Editor().Cursor()
		out[i] = state.Buffer{Title: q.Title(), Text: q.Editor().Text(), Line: c.Line, Col: c.Col, Active: i == active, Path: q.File()}
	}
	return out
}

// saveCmd saves bufs under key off the update loop.
func (h *stateHolder) saveCmd(key string, bufs []state.Buffer) tea.Cmd {
	if h == nil || key == "" {
		return nil
	}
	return func() tea.Msg { return h.fail(h.save(key, bufs)) }
}

// restoreCmd reads the saved buffers of key; nothing is created when state.db does not exist.
func (h *stateHolder) restoreCmd(key string) tea.Cmd {
	if h == nil || key == "" {
		return nil
	}
	return func() tea.Msg { return h.load(key) }
}

// saveRestoreCmd saves bufs under oldKey, then reads the buffers of key, in this order: a
// reconnect to the same key must not read what is older than the text just typed.
func (h *stateHolder) saveRestoreCmd(oldKey string, bufs []state.Buffer, key string) tea.Cmd {
	if h == nil {
		return nil
	}
	return func() tea.Msg {
		if err := h.save(oldKey, bufs); err != nil {
			return h.fail(err)
		}
		return h.load(key)
	}
}

// load reads the buffers of key; the message is nil when there is nothing to restore.
func (h *stateHolder) load(key string) tea.Msg {
	s, err := h.get(false)
	if err != nil || s == nil {
		return h.fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), stateTimeout)
	defer cancel()
	bufs, err := s.LoadBuffers(ctx, key)
	if err != nil {
		return h.fail(err)
	}
	return buffersLoadedMsg{key: key, bufs: bufs}
}

// afterUpdate runs after every update: it follows the connection's state key, restores and saves
// the query tabs. old is the model before the update.
func (m Model) afterUpdate(old Model, msg tea.Msg, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	connected := false
	switch msg := msg.(type) {
	case connectResultMsg:
		if msg.err == nil {
			m.stateKey, connected = stateKey(msg.target.Conn), true
		}
	case buffersLoadedMsg:
		m = m.onBuffersLoaded(msg)
	case stateErrMsg:
		text := strings.TrimPrefix(msg.err.Error(), "state.db: ")
		m.status, m.statusKind = "could not open state.db: "+text, statusWarning
	case connSavedMsg, deletedMsg:
		// a rename moves the key of the open connection and a delete drops it: neither is a
		// switch, and the old key's rows are moved or forgotten by their own command
		old.stateKey = m.stateKey
	}
	if m.session.conn == nil {
		m.stateKey = ""
	}
	m, extra := m.persistCmd(old, msg, connected)
	return m, tea.Batch(cmd, extra)
}

// persistCmd is the command that saves or restores the query tabs after an update, and the model
// with the generation of the debounced save it may have scheduled.
func (m Model) persistCmd(old Model, msg tea.Msg, connected bool) (Model, tea.Cmd) {
	switch {
	case old.stateKey != "" && (m.stateKey != old.stateKey || connected):
		// the old tabs still exist in old; a reconnect to the same key saves them before it
		// restores, so the restore never reads older text
		if connected {
			return m, m.state.saveRestoreCmd(old.stateKey, old.snapshot(), m.stateKey)
		}
		return m, old.state.saveCmd(old.stateKey, old.snapshot())
	case connected:
		return m, m.state.restoreCmd(m.stateKey)
	case m.stateKey == "":
		return m, nil
	}
	if tick, ok := msg.(persistTickMsg); ok {
		if tick.gen == m.persistGen {
			return m, m.state.saveCmd(m.stateKey, m.snapshot())
		}
		return m, nil
	}
	if slices.Equal(old.signature(), m.signature()) {
		return m, nil
	}
	m.persistGen++
	gen := m.persistGen
	return m, tea.Tick(persistDelay, func(time.Time) tea.Msg { return persistTickMsg{gen} })
}

// onBuffersLoaded opens one query tab per saved buffer when the connection is still the one they
// belong to and no query tab is open. Nothing runs: the text is only shown.
func (m Model) onBuffersLoaded(msg buffersLoadedMsg) Model {
	if msg.key != m.stateKey || len(msg.bufs) == 0 || slices.ContainsFunc(m.tabs, func(t workTab) bool { return t.query }) {
		return m
	}
	tabs := slices.Clone(m.tabs)
	active := m.activeTab
	for _, b := range msg.bufs {
		m.nextTabID++
		tabs = append(tabs, workTab{query: true, q: querytab.New(m.restoredConfig(m.nextTabID, b))})
		if b.Active {
			active = len(tabs) - 1
		}
	}
	m.tabs, m.activeTab = tabs, active
	return m
}

// restoredConfig is the configuration of a query tab restored from b.
func (m Model) restoredConfig(id int, b state.Buffer) querytab.Config {
	cfg := querytab.Config{
		ID:       id,
		Title:    b.Title,
		Conn:     m.session.conn,
		Grid:     grid.Options{MaxColumnWidth: m.opts.Settings.MaxColumnWidth, Zebra: m.opts.Settings.Zebra},
		Styles:   m.st,
		Registry: m.registry(),
		Text:     b.Text,
		Cursor:   editor.Pos{Line: b.Line, Col: b.Col},

		Vim:         m.opts.Settings.VimMode,
		StartNormal: true,
		Register:    m.register,
	}
	if d, ok := db.Lookup(m.driver); ok {
		cfg.Dialect = d.Dialect()
	}
	if b.Path != "" {
		// the file is neither read nor checked: the buffer comes from state.db (S-05-10)
		cfg.File, cfg.Title = b.Path, filepath.Base(b.Path)
	}
	return cfg
}

// flush saves the query tabs synchronously; the program calls it through Close, after it stopped.
func (m Model) flush() {
	if err := m.state.flushHistory(); err != nil {
		slog.Debug("save history", "err", fmt.Sprint(err))
	}
	if m.stateKey == "" {
		return
	}
	if err := m.state.save(m.stateKey, m.snapshot()); err != nil {
		slog.Debug("save buffers", "err", fmt.Sprint(err))
	}
}
