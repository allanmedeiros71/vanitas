// Package tabletab is the body of a table tab: the sub-tab line and the grid with the first page
// of a table or view, and the row count. Every read runs in a tea.Cmd through internal/db/browse
// with a cancellable context; the component itself does no I/O.
package tabletab

import (
	"context"
	"fmt"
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
	whereCells      = 40 // width of the filter in the status bar

	// Actions of the table and prompt scopes the tab handles.
	actWhere    = "where"
	actNextPage = "next_page"
	actPrevPage = "prev_page"
	actCount    = "count"
	actSubmit   = "submit"
	actCancel   = "cancel"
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
	Meta     *Meta // set by the first read only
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

// Meta is what opening a table learns from the catalog before its first page.
type Meta struct {
	PK       []string // primary key columns; nil for a view or a table without one
	Estimate int64
	Known    bool // the catalog has an estimate
}

type reqKind int

const (
	kindOpen  reqKind = iota // first page; the catalog is read first
	kindPage                 // next or previous page
	kindSort                 // page 1 with another sort
	kindWhere                // page 1 with another filter
)

// request is the page read in flight: what the tab becomes when it succeeds.
type request struct {
	kind   reqKind
	where  string
	sort   []browse.Order
	offset int
}

// Model is one table tab.
type Model struct {
	cfg     Config
	ctx     context.Context
	cancel  context.CancelFunc
	grid    grid.Model
	pageSeq int
	pageRun bool // the page read is pending
	req     request
	frame   int
	loaded  bool
	offset  int
	n       int // rows on the current page
	where   string
	sort    []browse.Order // none or the one the user chose
	pk      []string
	in      input
	cnt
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
		pageSeq: 1, pageRun: true,
		cnt: cnt{cntSeq: 1},
	}
}

// Init reads the catalog and the first page; the spinner ticks meanwhile.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.pageCmd(), m.tickCmd())
}

// Close cancels every running read.
func (m Model) Close() {
	if m.cancel != nil {
		m.cancel()
	}
}

// order is the ORDER BY of a read: the user's sort, else the primary key so paging is stable.
func (m Model) order(sort []browse.Order) []browse.Order {
	if len(sort) > 0 {
		return sort
	}
	return pkOrder(m.pk)
}

func (m Model) query(where string, order []browse.Order, offset int) browse.Query {
	o := m.cfg.Object
	return browse.Query{
		Object: db.ObjectRef{Database: o.Database, Schema: o.Schema, Name: o.Name},
		Where:  where,
		Order:  order,
		Limit:  m.cfg.PageSize,
		Offset: offset,
	}
}

// readMeta reads the primary key (tables only) and the estimate; an error means "none"/"unknown".
func readMeta(ctx context.Context, c db.Conn, ref db.ObjectRef, table bool) *Meta {
	in := c.Introspector()
	meta := &Meta{}
	if table {
		if pk, err := in.PrimaryKey(ctx, ref); err == nil {
			meta.PK = pk
		}
	}
	if n, known, err := in.EstimatedRowCount(ctx, ref); err == nil {
		meta.Estimate, meta.Known = n, known
	}
	return meta
}

func (m Model) pageCmd() tea.Cmd {
	parent, c, d, id, seq, req := m.ctx, m.cfg.Conn, m.cfg.Dialect, m.cfg.ID, m.pageSeq, m.req
	q := m.query(req.where, m.order(req.sort), req.offset)
	table := m.cfg.Object.Kind == db.ObjectTable
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(parent)
		defer cancel()
		var meta *Meta
		if req.kind == kindOpen {
			meta = readMeta(ctx, c, q.Object, table)
			q.Order = pkOrder(meta.PK)
		}
		cols, rows, err := browse.ReadPage(ctx, c, d, q)
		return PageMsg{Tab: id, Seq: seq, Cols: cols, Rows: rows, Meta: meta, Err: err}
	}
}

func pkOrder(pk []string) []browse.Order {
	out := make([]browse.Order, len(pk))
	for i, c := range pk {
		out[i] = browse.Order{Column: c}
	}
	return out
}

func (m Model) tickCmd() tea.Cmd {
	id := m.cfg.ID
	return tea.Tick(tickEvery, func(time.Time) tea.Msg { return TickMsg{Tab: id} })
}

// read starts the page read described by m.req.
func (m Model) read() (Model, tea.Cmd) {
	m.pageSeq++
	m.pageRun = true
	return m, m.pageCmd()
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
	if m.in.open {
		return k.Mod&(tea.ModCtrl|tea.ModAlt) == 0
	}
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

// info is a short message for the status bar.
func info(tab int, text string) tea.Cmd {
	msg := StatusMsg{Tab: tab, Text: text}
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
	case grid.SortMsg:
		return m.onSort(msg)
	case TickMsg:
		if !m.pageRun && !m.cntRun {
			return m, nil
		}
		m.frame = (m.frame + 1) % len(frames)
		return m, m.tickCmd()
	case tea.KeyPressMsg:
		return m.onKey(msg)
	}
	return m, nil
}

func (m Model) onKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.in.open {
		return m.inputKey(k)
	}
	if m.grid.Captures(k) {
		var cmd tea.Cmd
		m.grid, cmd = m.grid.Update(k)
		return m, cmd
	}
	id, _ := m.cfg.Registry.Match(keymap.ScopeTable, k.String())
	switch id {
	case actWhere:
		m.in = input{open: true, text: m.where}
	case actNextPage:
		return m.page(1)
	case actPrevPage:
		return m.page(-1)
	case actCount:
		return m.toggleCount()
	}
	return m, nil
}

// page moves one page forward or back; a page that cannot exist is a short message, not a read.
func (m Model) page(dir int) (Model, tea.Cmd) {
	if m.pageRun {
		return m, nil
	}
	next := m.offset + dir*m.cfg.PageSize
	switch {
	case dir < 0 && m.offset == 0:
		return m, info(m.cfg.ID, "first page")
	case dir > 0 && m.kind == totalExact && next >= int(m.total):
		return m, info(m.cfg.ID, "last page")
	}
	m.req = request{kind: kindPage, where: m.where, sort: m.sort, offset: max(next, 0)}
	return m.read()
}

// onSort reloads page 1 sorted by the column the grid named; the same column and direction again
// removes the sort.
func (m Model) onSort(s grid.SortMsg) (Model, tea.Cmd) {
	next := []browse.Order{{Column: s.Column, Desc: s.Desc}}
	if len(m.sort) == 1 && m.sort[0] == next[0] {
		next = nil
	}
	m.req = request{kind: kindSort, where: m.where, sort: next}
	return m.read()
}

func (m Model) onPage(msg PageMsg) (Model, tea.Cmd) {
	if msg.Seq != m.pageSeq {
		return m, nil
	}
	m.pageRun = false
	if msg.Err != nil {
		return m, status(m.cfg.ID, msg.Err)
	}
	req := m.req
	if req.kind == kindPage && len(msg.Rows) == 0 {
		// Nothing beyond the current page: keep the rows, the table ends where this page began.
		m.kind, m.total = totalExact, int64(req.offset)
		return m.cancelCount(), info(m.cfg.ID, "last page")
	}
	m.grid = m.grid.SetData(msg.Cols, msg.Rows)
	m.loaded, m.n, m.offset = true, len(msg.Rows), req.offset
	m.where, m.sort = req.where, req.sort
	if req.kind == kindWhere {
		m.in = input{}
	}
	if msg.Meta != nil {
		m.pk, m.est, m.estKnown = msg.Meta.PK, msg.Meta.Estimate, msg.Meta.Known
	}
	switch {
	case m.n < m.cfg.PageSize:
		m.kind, m.total = totalExact, int64(m.offset+m.n)
		return m.cancelCount(), nil
	case req.kind == kindOpen || req.kind == kindWhere:
		return m.applyCountPolicy()
	}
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
	rows := "0 rows"
	if m.n > 0 {
		rows = fmt.Sprintf("%d–%d of %s", m.offset+1, m.offset+m.n, m.totalText())
	}
	out := []string{rows}
	if m.where != "" {
		out = append(out, "where: "+ansi.Truncate(safe.Text(m.where), whereCells, "…"))
	}
	if len(m.sort) == 1 {
		dir := "asc"
		if m.sort[0].Desc {
			dir = "desc"
		}
		out = append(out, "sort: "+safe.Text(m.sort[0].Column)+" "+dir)
	}
	return out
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
	if m.in.open && height > 2 {
		return head + "\n" + m.inputLine(width) + "\n" + m.grid.View(width, height-2)
	}
	return head + "\n" + m.grid.View(width, height-1)
}
