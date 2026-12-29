package app

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"os/exec"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/extedit"
	"github.com/allanmedeiros71/vanitas/internal/sqlfile"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
)

// ExternalEditorMsg asks for the external editor to run on the terminal: Cmd is the process and
// Done takes the error of its run. Exported for harnesses that run it without a terminal.
type ExternalEditorMsg struct {
	Cmd  *exec.Cmd
	Done tea.ExecCallback
}

// externalFailedMsg reports that the temporary file could not be written.
type externalFailedMsg struct{ err error }

// externalDoneMsg is what came back from the editor for the tab it was opened from.
type externalDoneMsg struct {
	tab    int
	path   string // the temporary file
	result extedit.Result
}

// startExternalEditor is leader E: it opens the buffer of the active query tab in the user's
// editor. A second one while it is open does nothing.
func (m Model) startExternalEditor() (Model, tea.Cmd) {
	q, _, ok := m.activeQuery()
	if !ok {
		m.status, m.statusKind = "no query tab", statusInfo
		return m, nil
	}
	if m.externalOpen {
		return m, nil
	}
	m.externalOpen = true
	m.status, m.statusKind = "", statusInfo
	return m, externalEditorCmd(m.opts.ExternalEditor, q.ID(), q.Editor().Text())
}

// externalEditorCmd writes the temporary file off the update loop.
func externalEditorCmd(command string, tab int, text string) tea.Cmd {
	return func() tea.Msg {
		path, err := extedit.Prepare(text)
		if err != nil {
			return externalFailedMsg{err}
		}
		return ExternalEditorMsg{
			Cmd: extedit.Command(command, path),
			Done: func(runErr error) tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), fileTimeout)
				defer cancel()
				return externalDoneMsg{tab: tab, path: path, result: extedit.Finish(ctx, path, text, runErr)}
			},
		}
	}
}

// onExternalDone puts the edited text in its tab, as one undo step, or reports why it could not.
func (m Model) onExternalDone(msg externalDoneMsg) (Model, tea.Cmd) {
	m.externalOpen = false
	res := msg.result
	switch {
	case res.Kept != "":
		return m.reloadFailed(sqlfile.Reason(res.Err), res.Kept), nil
	case res.Err != nil:
		m.status, m.statusKind = "external editor failed: "+runReason(res.Err), statusError
		return m, nil
	}
	i := slices.IndexFunc(m.tabs, func(t workTab) bool { return t.query && t.q.ID() == msg.tab })
	if i < 0 {
		return m.reloadFailed("the tab is closed", msg.path), nil
	}
	m.status, m.statusKind = "buffer unchanged", statusInfo
	if res.Changed {
		m = m.closeCompletion()
		ed := m.tabs[i].q.Editor()
		cursor := ed.Cursor()
		end := editor.Pos{Line: ed.Lines() - 1, Col: math.MaxInt}
		ed = ed.ReplaceRange(editor.Pos{}, end, res.Text, true).SetMode(editor.ModeNormal).SetCursor(cursor)
		tabs := slices.Clone(m.tabs)
		tabs[i].q = tabs[i].q.WithEditor(ed)
		m.tabs = tabs
		m.status, m.statusKind = "buffer reloaded", statusSuccess
	}
	path := msg.path
	return m, func() tea.Msg {
		extedit.Remove(path)
		return nil
	}
}

// reloadFailed tells where the edited text was left.
func (m Model) reloadFailed(reason, path string) Model {
	m.status, m.statusKind = "could not reload the buffer: "+reason+", kept in "+path, statusError
	return m
}

// runReason is why the editor failed, without a path or a command.
func runReason(err error) string {
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return exit.Error() // "exit status N" or the signal
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission):
		return sqlfile.Reason(err)
	}
	return "could not start"
}
