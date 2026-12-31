//go:build unix

package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestOpenFileNameIsDrawnEscaped(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := sqlFile(t, dir, "n\x1b]52;c.sql", "SELECT 1")
	m := filesModel(t, "files-esc-name")
	prompt := send(presses(m, "space", "o"), tea.PasteMsg{Content: path})
	checkNoEscape(t, "prompt", prompt)
	got := presses(prompt, "enter")
	checkNoEscape(t, "tab bar and status", got)
	if status, _ := got.Status(); strings.Contains(status, "\x1b") || !strings.Contains(status, `n\x1b]52;c.sql`) {
		t.Errorf("status %q", status)
	}
	failed := openTyped(presses(got, "esc"), path+"x")
	checkNoEscape(t, "error status", failed)
}
