package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/sqlfile"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/fileprompt"
	"github.com/allanmedeiros71/vanitas/internal/ui/querytab"
)

// fileTimeout bounds reading a file.
const fileTimeout = 30 * time.Second

// filePromptModal adapts the file prompt to the app's modal overlay.
type filePromptModal struct{ p fileprompt.Model }

func (a filePromptModal) Update(msg tea.Msg) (modal, tea.Cmd) {
	p, cmd := a.p.Update(msg)
	return filePromptModal{p}, cmd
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
	return m.openModal(filePromptModal{fileprompt.New("Open SQL file", "", m.st, m.registry())})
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
