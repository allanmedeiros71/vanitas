// Package querytab is the query tab: the SQL editor above the results panel (S-16), and the
// session its statements run on.
package querytab

import (
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Pane is a panel of the tab.
type Pane int

// The panes of a query tab.
const (
	PaneNone Pane = iota
	PaneEditor
	PaneResults
)

// editorPlaceholder is shown in the empty editor.
const editorPlaceholder = "-- write SQL, ctrl+enter to run"

// Config is what New needs.
type Config struct {
	ID       int
	Title    string // "query 3"
	Conn     db.Conn
	Database string // "" = connected database (D-56)
	Dialect  dialect.Dialect
	Grid     grid.Options
	Styles   theme.Styles
	Registry *keymap.Registry
	Text     string // restored content
	Cursor   editor.Pos
}

// Model is a query tab.
type Model struct {
	cfg Config
	ed  editor.Model
	max Pane

	r       *runner // shared by the copies of the model
	dname   string  // dialect name
	running bool
	seq     int // grows on every run and cancel; a result of an older run is dropped
	frame   int
	grid    grid.Model
	hasGrid bool
	body    string // results text when the statement had no rows
	segment string // status segment of the last run
}

// New builds a query tab with its editor.
func New(cfg Config) Model {
	name := "sql"
	if cfg.Dialect != nil {
		name = cfg.Dialect.Name()
	}
	ed := editor.New(editor.Config{
		Dialect: name, Styles: cfg.Styles, Registry: cfg.Registry, Placeholder: editorPlaceholder,
	})
	ed = ed.SetText(cfg.Text).SetCursor(cfg.Cursor)
	return Model{cfg: cfg, ed: ed, r: &runner{}, dname: name}
}

// ID is the tab id.
func (m Model) ID() int { return m.cfg.ID }

// Title is the tab title.
func (m Model) Title() string { return m.cfg.Title }

// Editor returns the editor.
func (m Model) Editor() editor.Model { return m.ed }

// WithEditor replaces the editor.
func (m Model) WithEditor(e editor.Model) Model {
	m.ed = e
	return m
}

// ToggleMaximize maximizes p, or restores both panels when p is already maximized.
func (m Model) ToggleMaximize(p Pane) Model {
	if m.max == p {
		p = PaneNone
	}
	m.max = p
	return m
}

// Maximized is the maximized pane, PaneNone when none is.
func (m Model) Maximized() Pane { return m.max }

// View renders the panels in width x height cells; focus gets the focused border.
func (m Model) View(width, height int, focus Pane) string {
	switch m.max {
	case PaneEditor:
		return m.editorPanel(width, height, focus)
	case PaneResults:
		return m.resultsPanel(width, height, focus)
	}
	top := min(max(5, height*40/100), max(height-3, 2))
	return m.editorPanel(width, top, focus) + "\n" + m.resultsPanel(width, height-top, focus)
}

func (m Model) editorPanel(width, height int, focus Pane) string {
	body := m.ed.View(width-2, height-2, focus == PaneEditor)
	return m.cfg.Styles.RenderPanel("Editor", body, width, height, focus == PaneEditor)
}

func (m Model) resultsPanel(width, height int, focus Pane) string {
	body := m.cfg.Styles.Muted.Render("No results")
	switch {
	case m.hasGrid:
		body = m.grid.View(max(width-2, 0), max(height-2, 0))
	case m.body != "":
		body = m.body
	}
	return m.cfg.Styles.RenderPanel("Results", body, width, height, focus == PaneResults)
}
