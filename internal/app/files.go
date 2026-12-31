package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/sqlfile"
	"github.com/allanmedeiros71/vanitas/internal/ui/confirm"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/fileprompt"
	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

// fileTimeout bounds reading a file.
const fileTimeout = 30 * time.Second

// filePromptModal adapts the file prompt to the app's modal overlay; save says it asks where to
// save, not what to open.
type filePromptModal struct {
	p    fileprompt.Model
	save bool
}

func (a filePromptModal) Update(msg tea.Msg) (modal, tea.Cmd) {
	p, cmd := a.p.Update(msg)
	return filePromptModal{p, a.save}, cmd
}

func (a filePromptModal) View(width, height int) string { return a.p.View(width, height) }
func (a filePromptModal) Scope() keymap.Scope           { return keymap.ScopeFilePrompt }

// fileOpenedMsg is the outcome of opening the file typed in the prompt.
type fileOpenedMsg struct {
	gen    int    // the connection it was asked on
	typed  string // what was typed
	path   string // typed, resolved
	text   string
	isOpen bool // a tab had the file, so it was not read
	err    error
}

// openFilePrompt is leader o: it asks which file to open.
func (m Model) openFilePrompt() Model {
	if m.session.conn == nil {
		m.status, m.statusKind = "not connected", statusInfo
		return m
	}
	return m.openModal(filePromptModal{p: fileprompt.New("Open SQL file", "", m.st, m.registry())})
}

// saveFilePrompt is leader w: it asks where to save the buffer, prefilled with the tab's file.
func (m Model) saveFilePrompt() Model {
	q, _, ok := m.activeQuery()
	if !ok {
		m.status, m.statusKind = "no query tab", statusInfo
		return m
	}
	return m.openModal(filePromptModal{p: fileprompt.New("Save SQL file", q.File(), m.st, m.registry()), save: true})
}

// pendingSave is a save waiting for the answer to "Overwrite?".
type pendingSave struct {
	tabID int
	typed string
	path  string
	text  string
}

// fileSavedMsg is the outcome of saving the buffer to the file typed in the prompt.
type fileSavedMsg struct {
	pendingSave
	open bool // another tab has the file, so nothing was written
	err  error
}

// startSaveFile writes the buffer of the active tab to the file typed, unless another tab has it.
func (m Model) startSaveFile(typed string) (Model, tea.Cmd) {
	q, _, ok := m.activeQuery()
	if !ok {
		return m, nil
	}
	var others []string
	for _, t := range m.tabs {
		if t.query && t.q.ID() != q.ID() && t.q.File() != "" {
			others = append(others, t.q.File())
		}
	}
	m.fileBusy++
	return m, saveFileCmd(pendingSave{tabID: q.ID(), typed: typed, text: q.Editor().Text()}, q.File(), others)
}

// saveFileCmd resolves the path and writes the text off the update loop; the file is replaced
// without asking only when it is the tab's own. A path in others, or a link to one, is not written.
func saveFileCmd(p pendingSave, own string, others []string) tea.Cmd {
	return func() tea.Msg {
		res := fileSavedMsg{pendingSave: p}
		if res.path, res.err = resolveFile(p.typed); res.err != nil {
			return res
		}
		if res.path != own && slices.ContainsFunc(others, func(o string) bool { return sameFile(o, res.path) }) {
			res.open = true
			return res
		}
		res.err = writeFile(res.path, p.text, res.path == own)
		return res
	}
}

// sameFile reports whether a and b are the same file, a link to it included.
func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	return err == nil && os.SameFile(ia, ib)
}

// writeFile saves text to path within the file timeout.
func writeFile(path, text string, overwrite bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), fileTimeout)
	defer cancel()
	return sqlfile.Write(ctx, path, text, overwrite)
}

// overwriteCmd writes the saved text over the file the user agreed to replace.
func overwriteCmd(p pendingSave) tea.Cmd {
	return func() tea.Msg { return fileSavedMsg{pendingSave: p, err: writeFile(p.path, p.text, true)} }
}

// onFileSaved gives the tab its file, asks before replacing another, or reports why nothing was
// written. The tab may be gone by now: the file is written all the same.
func (m Model) onFileSaved(msg fileSavedMsg) (Model, tea.Cmd) {
	m.fileBusy--
	name := filepath.Base(msg.typed)
	switch {
	case msg.open:
		m.status, m.statusKind = name+" is open in another tab", statusError
	case errors.Is(msg.err, sqlfile.ErrExists):
		p := msg.pendingSave
		m.pendingSave = &p
		m.confirm = confirm.New("Overwrite "+name+"?", "The file already exists.", m.st, m.registry())
		m.confirming, m.overlay = confirmOverwrite, overlayConfirm
	case msg.err != nil:
		m.status, m.statusKind = "could not save "+name+": "+sqlfile.Reason(msg.err), statusError
	default:
		if i := slices.IndexFunc(m.tabs, func(t workTab) bool { return t.query && t.q.ID() == msg.tabID }); i >= 0 {
			tabs := slices.Clone(m.tabs)
			tabs[i].q = tabs[i].q.WithFile(msg.path)
			m.tabs = tabs
		}
		m.status, m.statusKind = "saved "+name, statusSuccess
	}
	return m, nil
}

// onOverwriteConfirm handles the answer to "Overwrite <name>?"; either answer closes the dialog.
func (m Model) onOverwriteConfirm(msg tea.Msg) (Model, tea.Cmd) {
	p := m.pendingSave
	m.pendingSave, m.confirming, m.overlay = nil, confirmConnection, overlayNone
	m = m.focusPanel(panelEditor)
	if _, yes := msg.(confirm.YesMsg); !yes || p == nil {
		return m, nil
	}
	m.fileBusy++
	return m, overwriteCmd(*p)
}

// FileBusy reports whether a file command is running.
func (m Model) FileBusy() bool { return m.fileBusy > 0 }

// startOpenFile reads the file typed, unless a tab already has it.
func (m Model) startOpenFile(typed string) (Model, tea.Cmd) {
	if m.session.conn == nil {
		return m, nil
	}
	var open []string
	for _, t := range m.tabs {
		if t.query && t.q.File() != "" {
			open = append(open, t.q.File())
		}
	}
	m.fileBusy++
	return m, openFileCmd(m.explorerGen, typed, open)
}

// openFileCmd resolves and reads the file off the update loop; a path in open is not read.
func openFileCmd(gen int, typed string, open []string) tea.Cmd {
	return func() tea.Msg {
		res := fileOpenedMsg{gen: gen, typed: typed}
		if res.path, res.err = resolveFile(typed); res.err != nil {
			return res
		}
		if res.isOpen = slices.Contains(open, res.path); res.isOpen {
			return res
		}
		ctx, cancel := context.WithTimeout(context.Background(), fileTimeout)
		defer cancel()
		res.text, res.err = sqlfile.Read(ctx, res.path)
		return res
	}
}

// resolveFile is the absolute path of what was typed.
func resolveFile(typed string) (string, error) {
	home, _ := os.UserHomeDir() // without one "~" is an ordinary name
	wd, err := os.Getwd()
	path := sqlfile.Resolve(typed, home, wd)
	if err != nil && !filepath.IsAbs(path) {
		return "", err
	}
	return path, nil
}

// onFileOpened shows the file in its tab, a new one when none has it, or reports why it could not
// be opened. A result of a connection that is gone is dropped.
func (m Model) onFileOpened(msg fileOpenedMsg) (Model, tea.Cmd) {
	m.fileBusy--
	if m.session.conn == nil || msg.gen != m.explorerGen {
		return m, nil
	}
	name := filepath.Base(msg.typed)
	if msg.err != nil {
		m.status, m.statusKind = "could not open "+name+": "+sqlfile.Reason(msg.err), statusError
		return m, nil
	}
	i := slices.IndexFunc(m.tabs, func(t workTab) bool { return t.query && t.q.File() == msg.path })
	switch {
	case i >= 0:
		m = m.closeCompletion().dropPending()
		m.activeTab = i
		m = m.focusPanel(panelEditor)
	case msg.isOpen: // its tab was closed meanwhile
		return m.startOpenFile(msg.typed)
	default:
		m = m.closeCompletion().dropPending().openQueryTab("", msg.text, func(c *querytab.Config) {
			c.File, c.Title = msg.path, filepath.Base(msg.path)
			c.Cursor, c.StartNormal = editor.Pos{}, true
		})
	}
	m.status, m.statusKind = "opened "+name, statusSuccess
	return m, nil
}
