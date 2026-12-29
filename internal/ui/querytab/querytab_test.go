package querytab

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func newTab(t *testing.T, cfg Config) Model {
	t.Helper()
	th, _, _ := theme.Load("dracula", nil)
	cfg.Styles = theme.NewStyles(th, false)
	cfg.Registry = keymap.Defaults()
	if cfg.Dialect == nil {
		cfg.Dialect = dialect.Postgres()
	}
	return New(cfg)
}

func panelTitles(view string) (editorRows, resultRows int) {
	section := ""
	for _, l := range strings.Split(ansi.Strip(view), "\n") {
		switch {
		case strings.HasPrefix(l, "╭") && strings.Contains(l, "Editor"):
			section = "e"
		case strings.HasPrefix(l, "╭") && strings.Contains(l, "Results"):
			section = "r"
		}
		switch section {
		case "e":
			editorRows++
		case "r":
			resultRows++
		}
	}
	return editorRows, resultRows
}

func TestViewLayout(t *testing.T) {
	t.Parallel()
	m := newTab(t, Config{ID: 3, Title: "query 3"})
	view := m.View(90, 36, PaneEditor)
	if got := strings.Count(view, "\n") + 1; got != 36 {
		t.Fatalf("view has %d lines, want 36", got)
	}
	e, r := panelTitles(view)
	if e != 14 || r != 22 {
		t.Fatalf("editor %d lines, results %d lines; want 14 and 22", e, r)
	}
	plain := ansi.Strip(view)
	if !strings.Contains(plain, "No results") || !strings.Contains(plain, "-- write SQL, ctrl+enter to run") {
		t.Fatalf("missing results text or placeholder:\n%s", plain)
	}
	for i, l := range strings.Split(plain, "\n") {
		if w := ansi.StringWidth(l); w != 90 {
			t.Fatalf("line %d is %d cells, want 90", i, w)
		}
	}
	if m.ID() != 3 || m.Title() != "query 3" {
		t.Fatalf("id %d title %q", m.ID(), m.Title())
	}
}

func TestViewSmallHeight(t *testing.T) {
	t.Parallel()
	m := newTab(t, Config{})
	view := m.View(40, 8, PaneResults)
	if got := strings.Count(view, "\n") + 1; got != 8 {
		t.Fatalf("view has %d lines, want 8", got)
	}
	if e, r := panelTitles(view); e < 3 || r < 3 {
		t.Fatalf("editor %d lines, results %d lines", e, r)
	}
}

func TestFocusBorder(t *testing.T) {
	t.Parallel()
	m := newTab(t, Config{})
	if m.View(60, 20, PaneEditor) == m.View(60, 20, PaneResults) {
		t.Fatal("the focused panel is not drawn differently")
	}
}

func TestToggleMaximize(t *testing.T) {
	t.Parallel()
	m := newTab(t, Config{})
	if m.Maximized() != PaneNone {
		t.Fatal("new tab is maximized")
	}
	m = m.ToggleMaximize(PaneEditor)
	view := m.View(90, 36, PaneEditor)
	plain := ansi.Strip(view)
	if m.Maximized() != PaneEditor || strings.Count(view, "\n")+1 != 36 || strings.Contains(plain, "Results") {
		t.Fatalf("maximized editor wrong:\n%s", plain)
	}
	if !strings.Contains(plain, "Editor") {
		t.Fatal("editor panel missing")
	}
	m = m.ToggleMaximize(PaneEditor)
	if m.Maximized() != PaneNone {
		t.Fatal("second toggle did not restore")
	}
	e, r := panelTitles(m.View(90, 36, PaneEditor))
	if e != 14 || r != 22 {
		t.Fatalf("restored layout %d/%d", e, r)
	}
	m = m.ToggleMaximize(PaneResults)
	view = ansi.Strip(m.View(90, 36, PaneResults))
	if m.Maximized() != PaneResults || strings.Contains(view, "Editor") || !strings.Contains(view, "No results") {
		t.Fatalf("maximized results wrong:\n%s", view)
	}
	if m.ToggleMaximize(PaneEditor).Maximized() != PaneEditor {
		t.Fatal("maximizing another pane did not switch")
	}
	if m.ToggleMaximize(PaneNone).Maximized() != PaneNone {
		t.Fatal("toggling PaneNone did not restore")
	}
}

func TestStartModeAndDatabase(t *testing.T) {
	t.Parallel()
	reg := &editor.Register{}
	for _, tc := range []struct {
		cfg  Config
		want editor.Mode
	}{
		{Config{}, editor.ModePlain},
		{Config{StartNormal: true}, editor.ModePlain},
		{Config{Vim: true, Register: reg}, editor.ModeInsert},
		{Config{Vim: true, StartNormal: true, Text: "ab", Cursor: editor.Pos{Col: 2}, Database: "other"}, editor.ModeNormal},
	} {
		m := newTab(t, tc.cfg)
		if got := m.Editor().Mode(); got != tc.want {
			t.Errorf("%+v: mode %v, want %v", tc.cfg, got, tc.want)
		}
		if m.Database() != tc.cfg.Database {
			t.Errorf("database %q", m.Database())
		}
		if tc.want == editor.ModeNormal && m.Editor().Cursor() != (editor.Pos{Col: 1}) {
			t.Errorf("cursor %v, want on the last character", m.Editor().Cursor())
		}
	}
}

func TestRestoredContent(t *testing.T) {
	t.Parallel()
	m := newTab(t, Config{Text: "SELECT 1", Cursor: editor.Pos{Line: 0, Col: 3}})
	if got := m.Editor().Text(); got != "SELECT 1" {
		t.Fatalf("text = %q", got)
	}
	if got := m.Editor().Cursor(); got != (editor.Pos{Line: 0, Col: 3}) {
		t.Fatalf("cursor = %v", got)
	}
	m = m.WithEditor(m.Editor().SetText("SELECT 2"))
	if m.Editor().Text() != "SELECT 2" {
		t.Fatal("WithEditor did not replace the editor")
	}
	m.Close()
}

func TestWithFileNamesTheTab(t *testing.T) {
	t.Parallel()
	m := newTab(t, Config{Title: "query 1"})
	if m.File() != "" || m.Title() != "query 1" {
		t.Fatalf("new tab: file %q title %q", m.File(), m.Title())
	}
	path := filepath.Join(t.TempDir(), "report.sql")
	f := m.WithFile(path)
	if f.File() != path || f.Title() != "report.sql" || m.File() != "" {
		t.Errorf("file %q title %q, the old tab has %q", f.File(), f.Title(), m.File())
	}
}

func TestDialectName(t *testing.T) {
	t.Parallel()
	for _, d := range []dialect.Dialect{dialect.Postgres(), dialect.MySQL(), dialect.SQLite(), nil} {
		m := newTab(t, Config{Dialect: d, Text: "SELECT 1"})
		if !strings.Contains(ansi.Strip(m.View(60, 10, PaneEditor)), "SELECT 1") {
			t.Errorf("dialect %v: text not rendered", d)
		}
	}
}
