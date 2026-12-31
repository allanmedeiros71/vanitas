package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
)

// formatTab is a query tab holding text, in NORMAL mode when vim is on.
func formatTab(t *testing.T, name, text string, vim bool) Model {
	t.Helper()
	m := started(t, tabTarget(name, ""))
	m.opts.Settings.VimMode = vim
	m = send(m, ctrlKey('t'))
	if text != "" {
		m = send(m, tea.PasteMsg{Content: text})
	}
	if vim {
		m = presses(m, "esc")
	}
	return m
}

func formatEditor(t *testing.T, m Model) editor.Model {
	t.Helper()
	q, _, ok := m.activeQuery()
	if !ok {
		t.Fatal("no query tab")
	}
	return q.Editor()
}

func TestFormatErrorLeavesTheBufferAndSelection(t *testing.T) {
	t.Parallel()
	m := formatTab(t, "f-err", "select 'abc", true)
	m = presses(m, "V")
	ed := formatEditor(t, m)
	got := presses(m, "space", "f")
	after := formatEditor(t, got)
	sel, _ := after.Selection()
	if got.status != "cannot format: unterminated string" || got.statusKind != statusInfo ||
		after.Version() != ed.Version() || after.Mode() != editor.ModeVisualLine || sel != "select 'abc" {
		t.Errorf("status %q version %d/%d mode %s selection %q",
			got.status, after.Version(), ed.Version(), after.Mode(), sel)
	}
}

func TestFormatAlreadyFormattedAddsNoUndoStep(t *testing.T) {
	t.Parallel()
	m := formatTab(t, "f-same", "SELECT 1", true)
	m = presses(m, "space", "f")
	if m.status != "formatted" {
		t.Fatalf("status %q", m.status)
	}
	if line, col, _ := m.EditorCursor(); line != 1 || col != 1 {
		t.Errorf("cursor %d,%d, want the start", line, col)
	}
	m = presses(m, "u")
	if got, _ := m.EditorText(); got != "" {
		t.Errorf("u left %q, want the paste undone", got)
	}
}

func TestFormatNothing(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{"empty": "", "blank": "  \n "} {
		m := formatTab(t, "f-none-"+name, text, true)
		if got := presses(m, "space", "f"); got.status != "nothing to format" {
			t.Errorf("%s: status %q", name, got.status)
		}
	}
}

func TestFormatKeepsTheSpacesAroundASelection(t *testing.T) {
	t.Parallel()
	m := formatTab(t, "f-sel", "a;  select 1  ;b", true)
	m = presses(m, "0", "l", "l", "v")
	for range len("  select 1  ") - 1 {
		m = presses(m, "l")
	}
	m = presses(m, "space", "f")
	ed := formatEditor(t, m)
	if ed.Text() != "a;  SELECT 1  ;b" || ed.Mode() != editor.ModeNormal || ed.Cursor() != (editor.Pos{Col: 2}) {
		t.Errorf("text %q mode %s cursor %+v status %q", ed.Text(), ed.Mode(), ed.Cursor(), m.status)
	}
}

func TestFormatWithoutVimIsOneUndo(t *testing.T) {
	t.Parallel()
	const text = "select 1\nfrom t where a=1"
	m := formatTab(t, "f-plain", text, false)
	m, _ = m.queryAction(actFormat)
	if got, _ := m.EditorText(); got != "SELECT 1\nFROM t\nWHERE a = 1" {
		t.Fatalf("formatted %q", got)
	}
	m = send(m, ctrlKey('z'))
	if got, _ := m.EditorText(); got != text {
		t.Errorf("ctrl+z gave %q", got)
	}
}
