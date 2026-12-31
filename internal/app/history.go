package app

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/state"
	"github.com/allanmedeiros71/vanitas/internal/ui/confirm"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/history"
	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

// historySettle is how long a recorded statement waits before it is written: the statements of one
// run arrive in any order, so they are written together, oldest first.
const historySettle = 20 * time.Millisecond

// confirmKind says which question the confirm dialog asks.
type confirmKind int

const (
	confirmConnection confirmKind = iota // delete a saved connection (the picker)
	confirmHistory                       // delete the whole history of the open connection
	confirmOverwrite                     // write over a file that is not the tab's own
)

// pendingRun is a statement waiting to be written to the history of key.
type pendingRun struct {
	key   string
	entry state.Entry
	limit int
}

// Messages of the history.
type (
	// historyLoadedMsg carries the entries the modal opens with; err is the store error, if any.
	historyLoadedMsg struct {
		entries []state.Entry
		err     error
	}
	// stateRenamedMsg says the buffers and history of a renamed connection were moved to name.
	stateRenamedMsg struct{ name string }
)

// historyModal adapts the history component to the app's modal overlay.
type historyModal struct{ h history.Model }

func (a historyModal) Update(msg tea.Msg) (modal, tea.Cmd) {
	h, cmd := a.h.Update(msg)
	return historyModal{h}, cmd
}

func (a historyModal) View(width, height int) string { return a.h.View(width, height) }
func (a historyModal) Scope() keymap.Scope           { return keymap.ScopeHistory }

// queueRun remembers a statement to write; flushHistory writes it.
func (h *stateHolder) queueRun(p pendingRun) {
	h.pmu.Lock()
	h.pending = append(h.pending, p)
	h.pmu.Unlock()
}

// dropPending forgets the queued statements of key.
func (h *stateHolder) dropPending(key string) {
	if h == nil {
		return
	}
	h.pmu.Lock()
	h.pending = slices.DeleteFunc(h.pending, func(p pendingRun) bool { return p.key == key })
	h.pmu.Unlock()
}

// flushHistory writes the queued statements, oldest first. It never creates state.db for nothing:
// only a queued statement opens it.
func (h *stateHolder) flushHistory() error {
	if h == nil {
		return nil
	}
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.pmu.Lock()
	batch := h.pending
	h.pending = nil
	h.pmu.Unlock()
	if len(batch) == 0 {
		return nil
	}
	slices.SortStableFunc(batch, func(a, b pendingRun) int { return a.entry.StartedAt.Compare(b.entry.StartedAt) })
	s, err := h.get(true)
	if err != nil || s == nil {
		return err
	}
	for _, p := range batch {
		if err := withStateTimeout(func(ctx context.Context) error { return s.AddHistory(ctx, p.key, p.entry, p.limit) }); err != nil {
			return err
		}
	}
	return nil
}

// withStateTimeout runs op with the context of one state.db operation.
func withStateTimeout(op func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), stateTimeout)
	defer cancel()
	return op(ctx)
}

// flushCmd writes the queued statements off the update loop, once the statements of the run have
// all arrived.
func (h *stateHolder) flushCmd() tea.Cmd {
	return func() tea.Msg {
		time.Sleep(historySettle)
		return h.fail(h.flushHistory())
	}
}

// onRan records a statement the editor ran, when the history is on.
func (m Model) onRan(msg querytab.RanMsg) tea.Cmd {
	if !m.opts.Settings.History || m.stateKey == "" || m.state == nil {
		return nil
	}
	m.state.queueRun(pendingRun{
		key:   m.stateKey,
		entry: state.Entry{Text: msg.Text, StartedAt: msg.Started, Duration: msg.Elapsed, OK: msg.OK},
		limit: m.opts.Settings.HistoryLimit,
	})
	return m.state.flushCmd()
}

// loadHistoryCmd reads the history of key after writing what is still queued; with no state.db
// the list is empty.
func (h *stateHolder) loadHistoryCmd(key string) tea.Cmd {
	return func() tea.Msg {
		res := historyLoadedMsg{err: h.flushHistory()}
		s, err := h.get(false)
		if err == nil && s != nil && key != "" {
			err = withStateTimeout(func(ctx context.Context) error {
				var rerr error
				res.entries, rerr = s.History(ctx, key)
				return rerr
			})
		}
		if res.err == nil {
			res.err = err
		}
		return res
	}
}

// historyAction opens the history modal of the open connection.
func (m Model) historyAction() (Model, tea.Cmd) {
	if m.session.conn == nil {
		m.status, m.statusKind = "not connected", statusInfo
		return m, nil
	}
	return m, m.state.loadHistoryCmd(m.stateKey)
}

// onHistoryLoaded opens the modal, unless the screen changed while the history was read.
func (m Model) onHistoryLoaded(msg historyLoadedMsg) Model {
	if m.session.conn == nil || m.overlay != overlayNone {
		return m
	}
	if msg.err != nil {
		m.status, m.statusKind = "could not read history: "+strings.TrimPrefix(msg.err.Error(), "state.db: "), statusWarning
	}
	es := make([]history.Entry, len(msg.entries))
	for i, e := range msg.entries {
		es[i] = history.Entry{ID: e.ID, Text: e.Text, StartedAt: e.StartedAt, Duration: e.Duration, OK: e.OK}
	}
	return m.openModal(historyModal{history.New(history.Config{
		Connection:   m.session.name,
		Entries:      es,
		RecordingOff: !m.opts.Settings.History,
		Styles:       m.st,
		Registry:     m.registry(),
	})})
}

// onHistoryMsg handles the messages of the history: a statement that ran, the loaded entries, what
// the modal asks for and the end of a rename. ok is false for any other message.
func (m Model) onHistoryMsg(msg tea.Msg) (next Model, cmd tea.Cmd, ok bool) {
	switch msg := msg.(type) {
	case querytab.RanMsg:
		return m, m.onRan(msg), true
	case historyLoadedMsg:
		return m.onHistoryLoaded(msg), nil, true
	case stateRenamedMsg:
		return m, m.onStateRenamed(msg), true
	case history.InsertMsg:
		return m.closeModal().insertIntoEditor(msg.Text), nil, true
	case history.CopyMsg:
		return m, m.copyCmd(grid.CopyMsg{Text: msg.Text, What: "query"}), true
	case history.DeleteMsg:
		return m, m.state.deleteHistoryCmd(m.stateKey, msg.ID), true
	case history.DeleteAllMsg:
		m.confirm = confirm.New("Delete all history of "+m.session.name+"?",
			"Every recorded query of this connection is removed.", m.st, m.registry())
		m.confirming, m.overlay = confirmHistory, overlayConfirm
		return m, nil, true
	case history.ClosedMsg:
		return m.closeModal(), nil, true
	}
	return m, nil, false
}

// onHistoryConfirm handles the answer of the delete-all question; either answer returns to the
// history modal.
func (m Model) onHistoryConfirm(msg tea.Msg) (Model, tea.Cmd) {
	m.confirming, m.overlay = confirmConnection, overlayNone
	if m.modal != nil {
		m.overlay = overlayModal
	}
	if _, yes := msg.(confirm.YesMsg); !yes {
		return m, nil
	}
	if hm, ok := m.modal.(historyModal); ok {
		m.modal = historyModal{hm.h.Clear()}
	}
	return m, m.state.deleteHistoryOfCmd(m.stateKey)
}

// deleteHistoryCmd removes one entry of key from state.db.
func (h *stateHolder) deleteHistoryCmd(key string, id int64) tea.Cmd {
	return h.storeCmd(key, nil, func(ctx context.Context, s *state.Store) error { return s.DeleteHistory(ctx, key, id) })
}

// deleteHistoryOfCmd removes every entry of key from state.db.
func (h *stateHolder) deleteHistoryOfCmd(key string) tea.Cmd {
	return h.storeCmd(key, nil, func(ctx context.Context, s *state.Store) error { return s.DeleteHistoryOf(ctx, key) })
}

// forgetCmd removes the history and the buffers of a deleted connection.
func (h *stateHolder) forgetCmd(name string) tea.Cmd {
	return h.storeCmd(name, nil, func(ctx context.Context, s *state.Store) error { return s.ForgetConnection(ctx, name) })
}

// renameCmd moves the history and the buffers of a renamed connection.
func (h *stateHolder) renameCmd(oldName, name string) tea.Cmd {
	return h.storeCmd(oldName, stateRenamedMsg{name}, func(ctx context.Context, s *state.Store) error {
		return s.RenameConnection(ctx, oldName, name)
	})
}

// storeCmd runs op on an existing state.db, off the update loop; without the file there is
// nothing to change and nothing is created. done is what the Cmd returns on success.
func (h *stateHolder) storeCmd(key string, done tea.Msg, op func(ctx context.Context, s *state.Store) error) tea.Cmd {
	if h == nil || key == "" {
		return nil
	}
	return func() tea.Msg {
		// what is still queued belongs to the connection as it was: write it before the change
		if err := h.flushHistory(); err != nil {
			return h.fail(err)
		}
		s, err := h.get(false)
		if err == nil && s != nil {
			err = withStateTimeout(func(ctx context.Context) error { return op(ctx, s) })
		}
		if err != nil {
			return h.fail(err)
		}
		return done
	}
}

// onStateRenamed saves the tabs under the new name when it is the open connection, so the edits
// made while the rows were moving land there.
func (m Model) onStateRenamed(msg stateRenamedMsg) tea.Cmd {
	if m.stateKey != msg.name {
		return nil
	}
	return m.state.saveCmd(msg.name, m.snapshot())
}

// insertIntoEditor inserts text at the cursor of the active query tab, else of the last query tab,
// else of a new one, and focuses its editor.
func (m Model) insertIntoEditor(text string) Model {
	i := -1
	if m.activeTab < len(m.tabs) && m.tabs[m.activeTab].query {
		i = m.activeTab
	}
	for j := len(m.tabs) - 1; j >= 0 && i < 0; j-- {
		if m.tabs[j].query {
			i = j
		}
	}
	if i < 0 {
		m = m.newQueryTab()
		i = m.activeTab
		if i >= len(m.tabs) || !m.tabs[i].query {
			return m // not connected
		}
	}
	tabs := slices.Clone(m.tabs)
	tabs[i].q = tabs[i].q.WithEditor(tabs[i].q.Editor().InsertText(text))
	m.tabs, m.activeTab = tabs, i
	return m.focusPanel(panelEditor)
}

// HistoryLines returns the lines of the open history modal as shown, with its empty-state lines
// when no entry is shown (read-only view for tests); false when it is not open.
func (m Model) HistoryLines() ([]string, bool) {
	hm, ok := m.modal.(historyModal)
	if !ok || (m.overlay != overlayModal && m.overlay != overlayConfirm) {
		return nil, false
	}
	return append(hm.h.Lines(), hm.h.Notices()...), true
}
