package querytab

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
)

const (
	// summaryTitle is the title of the sub-tab that lists every statement of a run.
	summaryTitle = "summary"
	stmtRunes    = 60
)

// sub is one result sub-tab: a grid, a text (rows affected) or the summary of a run.
type sub struct {
	title   string
	isGrid  bool
	grid    grid.Model
	cols    []db.Column
	rows    [][]db.Value // in arrival order
	t       string       // time to the first batch
	body    string       // the text of a sub-tab without a grid
	status  string       // the status segment of a sub-tab without a grid
	more    bool         // the result is open on the session
	cut     bool         // the result was cut at the first batch
	sorted  bool
	sortCol string
	desc    bool
}

// rowsOutcome is "<n> rows", or "<n>+ rows" while more may exist.
func rowsOutcome(n int, plus bool) string {
	if plus {
		return fmt.Sprintf("%d+ rows", n)
	}
	return rowsText(n)
}

// segments are the status bar segments of the sub-tab.
func (s sub) segments() []string {
	if !s.isGrid {
		return []string{s.status}
	}
	out := []string{rowsOutcome(len(s.rows), s.more || s.cut) + " · " + s.t}
	if s.sorted {
		dir := "asc"
		if s.desc {
			dir = "desc"
		}
		out = append(out, "sort: "+safe.Text(s.sortCol)+" "+dir)
	}
	return out
}

// shownRows are the rows in the order the grid shows them.
func (s sub) shownRows() [][]db.Value {
	if !s.sorted {
		return s.rows
	}
	ci := slices.IndexFunc(s.cols, func(c db.Column) bool { return c.Name == s.sortCol })
	if ci < 0 {
		return s.rows
	}
	return sortRows(s.rows, ci, s.cols[ci].Kind, s.desc)
}

// sortRows is a stable sort of a copy of rows by column ci; NULLs are last in both directions.
func sortRows(rows [][]db.Value, ci int, kind db.Kind, desc bool) [][]db.Value {
	out := slices.Clone(rows)
	slices.SortStableFunc(out, func(a, b []db.Value) int {
		x, y := a[ci], b[ci]
		switch {
		case x.Null && y.Null:
			return 0
		case x.Null:
			return 1
		case y.Null:
			return -1
		}
		c := compareText(kind, x.Text, y.Text)
		if desc {
			return -c
		}
		return c
	})
	return out
}

func compareText(kind db.Kind, a, b string) int {
	switch kind {
	case db.KindInteger, db.KindFloat, db.KindDecimal:
		fa, ea := strconv.ParseFloat(a, 64)
		fb, eb := strconv.ParseFloat(b, 64)
		switch {
		case ea == nil && eb == nil:
			return cmp.Compare(fa, fb)
		case ea == nil:
			return -1
		case eb == nil:
			return 1
		}
	case db.KindBool:
		return cmp.Compare(boolRank(a), boolRank(b))
	}
	return strings.Compare(a, b)
}

func boolRank(s string) int {
	switch strings.ToLower(s) {
	case "t", "true", "1", "y", "yes", "on":
		return 1
	}
	return 0
}

func (m Model) activeSub() (sub, bool) {
	if m.active < 0 || m.active >= len(m.subs) {
		return sub{}, false
	}
	return m.subs[m.active], true
}

// withActive replaces the active sub-tab without touching the slice the other copies share.
func (m Model) withActive(s sub) Model {
	subs := slices.Clone(m.subs)
	subs[m.active] = s
	m.subs = subs
	return m
}

// StatusSegments are the segments of the app status bar: the spinner while running, else the
// outcome of the active result.
func (m Model) StatusSegments() []string {
	if m.running {
		return []string{frames[m.frame] + " running…"}
	}
	if s, ok := m.activeSub(); ok && !m.stale {
		return s.segments()
	}
	return nil
}

// Snapshot is the grid of the active result; false without one.
func (m Model) Snapshot() (grid.Snapshot, bool) {
	if s, ok := m.activeSub(); ok && s.isGrid {
		return s.grid.Snapshot(), true
	}
	return grid.Snapshot{}, false
}

// ResultsCaptures reports whether the results pane takes k.
func (m Model) ResultsCaptures(k tea.KeyPressMsg) bool {
	s, ok := m.activeSub()
	return ok && s.isGrid && s.grid.Captures(k)
}

// ResultsUpdate gives a message to the active result's grid; when the cursor then sits on the last
// loaded row of a result with more rows, it starts loading the next batch.
func (m Model) ResultsUpdate(msg tea.Msg) (Model, tea.Cmd) {
	s, ok := m.activeSub()
	if !ok || !s.isGrid {
		return m, nil
	}
	var cmd tea.Cmd
	s.grid, cmd = s.grid.Update(msg)
	m = m.withActive(s)
	if !m.loading && !m.running && s.more && s.grid.AtLastRow() {
		m.loading = true
		return m, tea.Batch(cmd, m.loadMoreCmd())
	}
	return m, cmd
}

// HasResult reports whether sub-tab n (1-based) exists in a line of two or more.
func (m Model) HasResult(n int) bool { return len(m.subs) >= 2 && n >= 1 && n <= len(m.subs) }

// SelectResult makes sub-tab n (1-based) the active one when it exists.
func (m Model) SelectResult(n int) Model {
	if m.HasResult(n) {
		m.active = n - 1
	}
	return m
}

// onDone shows the outcome of a run. One statement keeps the previous results on error; a list
// replaces them with one sub-tab per row-returning statement and a summary.
func (m Model) onDone(d doneMsg) (Model, tea.Cmd) {
	if !m.running || d.seq != m.seq || len(d.outs) == 0 {
		return m, nil
	}
	m.running = false
	last := d.outs[len(d.outs)-1]
	var cmd tea.Cmd
	if last.err != nil {
		cmd = statusCmd(m.cfg.ID, last.err.Error(), true)
	}
	if d.n == 1 {
		if last.err != nil {
			return m, cmd
		}
		m.subs, m.active, m.stale = []sub{m.resultSub(last, "")}, 0, false
		return m, nil
	}
	m.subs, m.stale = m.listSubs(d), false
	m.active = 0
	if end := len(m.subs) - 1; !m.subs[end].isGrid {
		m.active = end // the summary
	}
	return m, cmd
}

// resultSub is the sub-tab of a statement that ran without error.
func (m Model) resultSub(o outcome, title string) sub {
	t := elapsedText(o.elapsed)
	if !o.isRows {
		body := affectedText(o.affected)
		return sub{title: title, body: body, status: body + " · " + t}
	}
	g := grid.New(m.cfg.Styles, m.cfg.Registry, m.cfg.Grid).SetData(o.columns, o.rows)
	return sub{title: title, isGrid: true, grid: g, cols: o.columns, rows: o.rows, t: t, more: o.more, cut: o.truncated}
}

// listSubs builds the sub-tabs of a run of several statements.
func (m Model) listSubs(d doneMsg) []sub {
	var subs []sub
	needSummary := false
	for _, o := range d.outs {
		if o.isRows {
			subs = append(subs, m.resultSub(o, "result "+strconv.Itoa(len(subs)+1)))
		} else {
			needSummary = true
		}
	}
	if needSummary {
		subs = append(subs, summarySub(d))
	}
	return subs
}

// oneLine collapses every run of whitespace to a single space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// summarySub lists every statement run and how it ended.
func summarySub(d doneMsg) sub {
	lines := make([]string, 0, len(d.outs)+2)
	for i, o := range d.outs {
		lines = append(lines, summaryLine(i+1, o))
	}
	ran := fmt.Sprintf("ran %d of %d statements", len(d.outs), d.n)
	lines = append(lines, "", ran)
	return sub{title: summaryTitle, body: strings.Join(lines, "\n"), status: ran + " · " + elapsedText(d.elapsed)}
}

func summaryLine(i int, o outcome) string {
	stmt := []rune(oneLine(o.stmt))
	if len(stmt) > stmtRunes {
		stmt = stmt[:stmtRunes]
	}
	t := elapsedText(o.elapsed)
	var res string
	switch {
	case o.err != nil:
		res = oneLine(o.err.Error())
	case o.isRows:
		res = rowsOutcome(len(o.rows), o.truncated || o.more) + " · " + t
	default:
		res = affectedText(o.affected) + " · " + t
	}
	return safe.Text(fmt.Sprintf("%d. %s  %s", i, string(stmt), res))
}

// onMore appends a batch of rows to the open result.
func (m Model) onMore(msg moreMsg) (Model, tea.Cmd) {
	if msg.seq != m.seq || !m.loading {
		return m, nil
	}
	m.loading = false
	i := slices.IndexFunc(m.subs, func(s sub) bool { return s.more })
	if i < 0 {
		return m, nil
	}
	subs := slices.Clone(m.subs)
	s := subs[i]
	s.rows = slices.Concat(s.rows, msg.rows)
	if s.sorted {
		s.grid = s.grid.SetData(s.cols, s.shownRows())
	} else {
		s.grid = s.grid.AppendRows(msg.rows)
	}
	var cmd tea.Cmd
	if msg.eof {
		s.more, s.cut = false, msg.err != nil
	}
	if msg.err != nil {
		cmd = statusCmd(m.cfg.ID, msg.err.Error(), true)
	}
	subs[i] = s
	m.subs = subs
	return m, cmd
}

// onSort sorts the loaded rows of the active result by a column on the client; the same column
// and direction again restores the arrival order.
func (m Model) onSort(msg grid.SortMsg) Model {
	s, ok := m.activeSub()
	if !ok || !s.isGrid || !slices.ContainsFunc(s.cols, func(c db.Column) bool { return c.Name == msg.Column }) {
		return m
	}
	if s.sorted && s.sortCol == msg.Column && s.desc == msg.Desc {
		s.sorted = false
	} else {
		s.sorted, s.sortCol, s.desc = true, msg.Column, msg.Desc
	}
	s.grid = s.grid.SetData(s.cols, s.shownRows())
	return m.withActive(s)
}

// subLine is the line of sub-tabs, "1 result 1  2 result 2", shown above two or more.
func (m Model) subLine() string {
	parts := make([]string, len(m.subs))
	for i, s := range m.subs {
		style := m.cfg.Styles.Muted
		if i == m.active {
			style = m.cfg.Styles.Accent
		}
		parts[i] = style.Render(strconv.Itoa(i+1) + " " + s.title)
	}
	return strings.Join(parts, "  ")
}

// resultsBody is the inside of the results panel.
func (m Model) resultsBody(width, height int) string {
	s, ok := m.activeSub()
	if !ok {
		return m.cfg.Styles.Muted.Render("No results")
	}
	head := ""
	if len(m.subs) >= 2 {
		head, height = m.subLine()+"\n", height-1
	}
	if s.isGrid {
		return head + s.grid.View(width, max(height, 0))
	}
	lines := strings.Split(s.body, "\n")
	if len(lines) > height {
		lines = lines[:max(height, 0)]
	}
	return head + strings.Join(lines, "\n")
}
