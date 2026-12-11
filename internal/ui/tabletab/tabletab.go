// Package tabletab is the body of a table tab: the sub-tab line and the grid with the first page
// of a table or view, and the row count. Every read runs in a tea.Cmd through internal/db/browse
// with a cancellable context; the component itself does no I/O.
package tabletab

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/browse"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

const (
	tickEvery       = 100 * time.Millisecond
	defaultPageSize = 500
)

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// subTabs is the sub-tab line; only Records works in this phase step.
var subTabs = []string{"1 Records", "2 Columns", "3 Constraints", "4 FKs", "5 Indexes"}

// Config is what a table tab needs from the app.
type Config struct {
	ID       int
	Object   db.Object
	Conn     db.Conn
	Dialect  dialect.Dialect
	PageSize int
	Grid     grid.Options // MaxColumnWidth, Zebra from settings
	Styles   theme.Styles
	Registry *keymap.Registry
}

// Msg is implemented by every message addressed to one tab.
type Msg interface{ TabID() int }

// PageMsg is the outcome of a page read.
type PageMsg struct {
	Tab, Seq int
	Cols     []db.Column
	Rows     [][]db.Value
	Err      error
}

// CountMsg is the outcome of a row count.
type CountMsg struct {
	Tab, Seq int
	N        int64
	Err      error
}

// TickMsg advances the spinner while a read is pending.
type TickMsg struct{ Tab int }

// TabID implements Msg.
func (m PageMsg) TabID() int { return m.Tab }

// TabID implements Msg.
func (m CountMsg) TabID() int { return m.Tab }

// TabID implements Msg.
func (m TickMsg) TabID() int { return m.Tab }

// StatusMsg is a short message for the app's status bar.
type StatusMsg struct {
	Tab   int
	Text  string
	Error bool
}

// Model is one table tab.
type Model struct {
	cfg     Config
	ctx     context.Context
	cancel  context.CancelFunc
	grid    grid.Model
	pageSeq int
	cntSeq  int
	pageRun bool // the page read is pending
	cntRun  bool // the count is pending
	frame   int
	loaded  bool
	offset  int
	n       int // rows on the current page
	total   int64
	counted bool
}

// New builds the tab; Init starts its reads.
func New(cfg Config) Model {
	if cfg.PageSize <= 0 {
		cfg.PageSize = defaultPageSize
	}
	if cfg.Registry == nil {
		cfg.Registry = keymap.Defaults()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return Model{
		cfg: cfg, ctx: ctx, cancel: cancel,
		grid:    grid.New(cfg.Styles, cfg.Registry, cfg.Grid),
		pageSeq: 1, cntSeq: 1, pageRun: true, cntRun: true,
	}
}

// Init reads the first page and counts the rows; the spinner ticks after the reads.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.pageCmd(), m.countCmd(), m.tickCmd())
}

// Close cancels every running read.
func (m Model) Close() {
	if m.cancel != nil {
		m.cancel()
	}
}

func (m Model) query() browse.Query {
	o := m.cfg.Object
	return browse.Query{
		Object: db.ObjectRef{Database: o.Database, Schema: o.Schema, Name: o.Name},
		Limit:  m.cfg.PageSize,
		Offset: 0,
	}
}

func (m Model) pageCmd() tea.Cmd {
	parent, c, d, q, id, seq := m.ctx, m.cfg.Conn, m.cfg.Dialect, m.query(), m.cfg.ID, m.pageSeq
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(parent)
		defer cancel()
		cols, rows, err := browse.ReadPage(ctx, c, d, q)
		return PageMsg{Tab: id, Seq: seq, Cols: cols, Rows: rows, Err: err}
	}
}

func (m Model) countCmd() tea.Cmd {
	parent, c, d, q, id, seq := m.ctx, m.cfg.Conn, m.cfg.Dialect, m.query(), m.cfg.ID, m.cntSeq
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(parent)
		defer cancel()
		n, err := browse.Count(ctx, c, d, q)
		return CountMsg{Tab: id, Seq: seq, N: n, Err: err}
	}
}

func (m Model) tickCmd() tea.Cmd {
	id := m.cfg.ID
	return tea.Tick(tickEvery, func(time.Time) tea.Msg { return TickMsg{Tab: id} })
}

// ID is the id the tab's messages carry.
func (m Model) ID() int { return m.cfg.ID }

// Object is the table or view the tab shows.
func (m Model) Object() db.Object { return m.cfg.Object }

// Loading reports whether the first page is still being read.
func (m Model) Loading() bool { return m.pageRun && !m.loaded }

// Snapshot returns the state of the grid for tests.
func (m Model) Snapshot() grid.Snapshot { return m.grid.Snapshot() }

// Captures reports whether the tab takes k: the grid's keys and the keys of the table scope.
func (m Model) Captures(k tea.KeyPressMsg) bool {
	if m.grid.Captures(k) {
		return true
	}
	_, ok := m.cfg.Registry.Match(keymap.ScopeTable, k.String())
	return ok
}

func status(tab int, err error) tea.Cmd {
	msg := StatusMsg{Tab: tab, Text: err.Error(), Error: true}
	return func() tea.Msg { return msg }
}

// Update handles the tab's messages and keys.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	if m.ctx.Err() != nil {
		return m, nil // closed: late results are dropped
	}
	switch msg := msg.(type) {
	case PageMsg:
		return m.onPage(msg)
	case CountMsg:
		return m.onCount(msg)
	case TickMsg:
		if !m.pageRun && !m.cntRun {
			return m, nil
		}
		m.frame = (m.frame + 1) % len(frames)
		return m, m.tickCmd()
	case tea.KeyPressMsg:
		if m.grid.Captures(msg) {
			var cmd tea.Cmd
			m.grid, cmd = m.grid.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m Model) onPage(msg PageMsg) (Model, tea.Cmd) {
	if msg.Seq != m.pageSeq {
		return m, nil
	}
	m.pageRun = false
	if msg.Err != nil {
		return m, status(m.cfg.ID, msg.Err)
	}
	m.grid = m.grid.SetData(msg.Cols, msg.Rows)
	m.loaded, m.n = true, len(msg.Rows)
	return m, nil
}

func (m Model) onCount(msg CountMsg) (Model, tea.Cmd) {
	if msg.Seq != m.cntSeq {
		return m, nil
	}
	m.cntRun = false
	if msg.Err != nil {
		return m, status(m.cfg.ID, msg.Err)
	}
	m.total, m.counted = msg.N, true
	return m, nil
}

// StatusSegments returns the segments of the app status bar: the rows shown and the total, or
// the find summary while a find is active.
func (m Model) StatusSegments() []string {
	if s, ok := m.grid.FindStatus(); ok {
		return []string{s}
	}
	if !m.loaded {
		return nil
	}
	if m.n == 0 {
		return []string{"0 rows"}
	}
	total := "counting…"
	switch {
	case m.counted:
		total = strconv.FormatInt(m.total, 10)
	case !m.cntRun:
		total = "?" // the count failed
	}
	return []string{fmt.Sprintf("%d–%d of %s", m.offset+1, m.offset+m.n, total)}
}

// View draws the sub-tab line and the grid (or the loading line) in width x height cells.
func (m Model) View(width, height int) string {
	if height <= 0 || width <= 0 {
		return ""
	}
	parts := make([]string, len(subTabs))
	for i, s := range subTabs {
		style := m.cfg.Styles.Muted
		if i == 0 {
			style = m.cfg.Styles.Accent
		}
		parts[i] = style.Render(s)
	}
	head := ansi.Truncate(strings.Join(parts, "  "), width, "")
	head += strings.Repeat(" ", max(0, width-lipgloss.Width(head)))
	if height == 1 {
		return head
	}
	if m.Loading() {
		text := frames[m.frame] + " Loading " + safe.Text(m.cfg.Object.Name) + "…"
		lines := []string{m.cfg.Styles.Muted.Render(ansi.Truncate(text, width, "…"))}
		for len(lines) < height-1 {
			lines = append(lines, "")
		}
		return head + "\n" + strings.Join(lines, "\n")
	}
	return head + "\n" + m.grid.View(width, height-1)
}
