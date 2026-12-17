package querytab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/sqlparse"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
)

const (
	// firstRows is how many rows a run reads before the grid is shown (D-56).
	firstRows = 1000
	tickEvery = 100 * time.Millisecond

	errNoSession = "this connection cannot run queries"
)

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// openSessions counts the sessions opened and not yet closed.
var openSessions atomic.Int64

// OpenSessions is the number of query-tab sessions opened and not yet closed.
func OpenSessions() int { return int(openSessions.Load()) }

// Msg is a message of a query tab; the app routes it by TabID.
type Msg interface{ TabID() int }

// StatusMsg is a short message for the app's status bar.
type StatusMsg struct {
	Tab   int
	Text  string
	Error bool
}

// TickMsg advances the spinner while a statement runs.
type TickMsg struct{ Tab, Seq int }

// doneMsg is the outcome of a run.
type doneMsg struct {
	tab, seq int
	columns  []db.Column
	rows     [][]db.Value
	more     bool
	affected int64
	isRows   bool
	err      error
	elapsed  time.Duration
}

// TabID implements Msg.
func (m TickMsg) TabID() int { return m.Tab }

// TabID implements Msg.
func (m doneMsg) TabID() int { return m.tab }

// runner is the state shared by every copy of a tab's model: the session and what runs on it.
type runner struct {
	mu         sync.Mutex // serializes the session operations
	rows       db.Rows    // the open result, when more rows may follow (guarded by mu)
	rowsCancel context.CancelFunc

	cmu    sync.Mutex // guards the fields below; never held during I/O
	sess   db.Session
	cancel context.CancelFunc // of the current run
	closed bool
}

// setRun records the cancel func of the run being started.
func (r *runner) setRun(c context.CancelFunc) {
	r.cmu.Lock()
	r.cancel = c
	r.cmu.Unlock()
}

// cancelRun cancels the context of the current run.
func (r *runner) cancelRun() {
	r.cmu.Lock()
	c := r.cancel
	r.cmu.Unlock()
	if c != nil {
		c()
	}
}

func (r *runner) session() db.Session {
	r.cmu.Lock()
	defer r.cmu.Unlock()
	return r.sess
}

// cancelSession asks the server to stop what the session runs.
func (r *runner) cancelSession() {
	if s := r.session(); s != nil {
		s.Cancel()
	}
}

// closeResult closes the open result; mu must be held.
func (r *runner) closeResult() {
	if r.rows != nil {
		_ = r.rows.Close()
		r.rows = nil
	}
	if r.rowsCancel != nil {
		r.rowsCancel()
		r.rowsCancel = nil
	}
}

// shutdown marks the runner closed and cancels the run.
func (r *runner) shutdown() {
	r.cmu.Lock()
	r.closed = true
	r.cmu.Unlock()
	r.cancelRun()
}

// finish stops the session and closes the result and the session once nothing runs on it.
func (r *runner) finish() {
	r.cancelSession()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closeResult()
	r.cmu.Lock()
	s := r.sess
	r.sess = nil
	r.cmu.Unlock()
	if s != nil {
		_ = s.Close()
		openSessions.Add(-1)
	}
}

func (r *runner) isClosed() bool {
	r.cmu.Lock()
	defer r.cmu.Unlock()
	return r.closed
}

// ensureSession opens the session on first use; mu must be held.
func (r *runner) ensureSession(ctx context.Context, cfg Config) (db.Session, error) {
	if s := r.session(); s != nil {
		return s, nil
	}
	op, ok := cfg.Conn.(db.SessionOpener)
	if !ok {
		return nil, errors.New(errNoSession)
	}
	s, err := op.OpenSession(ctx, cfg.Database)
	if err != nil {
		return nil, err
	}
	openSessions.Add(1)
	r.cmu.Lock()
	r.sess = s
	r.cmu.Unlock()
	return s, nil
}

// execute runs sql on the session; it never touches the model.
func (r *runner) execute(ctx context.Context, cancel context.CancelFunc, cfg Config, sql string) (d doneMsg) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.isClosed() {
		cancel()
		d.err = context.Canceled
		return d
	}
	if r.rows != nil {
		r.cancelSession()
		r.closeResult()
	}
	keep := false
	defer func() {
		if !keep {
			cancel()
		}
	}()
	s, err := r.ensureSession(ctx, cfg)
	if err != nil {
		d.err = err
		return d
	}
	res, err := s.Run(ctx, sql)
	if err != nil {
		d.err = err
		return d
	}
	if res.Rows == nil {
		d.affected = res.RowsAffected
		return d
	}
	d.isRows = true
	d.columns = res.Rows.Columns()
	rows, err := res.Rows.Next(ctx, firstRows)
	if err != nil && !errors.Is(err, io.EOF) {
		_ = res.Rows.Close()
		d.err, d.isRows = err, false
		return d
	}
	d.rows = rows
	if len(rows) < firstRows {
		_ = res.Rows.Close()
		return d
	}
	d.more, keep = true, true
	r.rows, r.rowsCancel = res.Rows, cancel
	return d
}

// rowsText is "1 row" or "<n> rows".
func rowsText(n int) string {
	if n == 1 {
		return "1 row"
	}
	return fmt.Sprintf("%d rows", n)
}

// affectedText is "1 row affected" or "<n> rows affected".
func affectedText(n int64) string {
	if n == 1 {
		return "1 row affected"
	}
	return fmt.Sprintf("%d rows affected", n)
}

// elapsedText is "<ms> ms" under one second, else seconds with one decimal.
func elapsedText(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

func statusCmd(tab int, text string, isErr bool) tea.Cmd {
	return func() tea.Msg { return StatusMsg{Tab: tab, Text: text, Error: isErr} }
}

// statement is the SQL to run: the first statement of the selection, else the one under the
// cursor.
func (m Model) statement() (string, bool) {
	if sel, ok := m.ed.Selection(); ok {
		if st := sqlparse.Split(sel, m.dname); len(st) > 0 {
			return st[0].Text, true
		}
		return "", false
	}
	st, ok := sqlparse.At(m.ed.Text(), m.dname, m.ed.CursorOffset())
	return st.Text, ok
}

// Run runs the selection or the statement under the cursor on the tab's session.
func (m Model) Run() (Model, tea.Cmd) {
	if m.running {
		return m, statusCmd(m.cfg.ID, "a query is already running", false)
	}
	sql, ok := m.statement()
	if !ok {
		return m, statusCmd(m.cfg.ID, "nothing to run", false)
	}
	m.running = true
	m.seq++
	m.frame = 0
	r, cfg, seq := m.r, m.cfg, m.seq
	ctx, cancel := context.WithCancel(context.Background())
	r.setRun(cancel)
	start := time.Now()
	run := func() tea.Msg {
		d := r.execute(ctx, cancel, cfg, sql)
		d.tab, d.seq, d.elapsed = cfg.ID, seq, time.Since(start)
		return d
	}
	return m, tea.Batch(run, m.tickCmd())
}

func (m Model) tickCmd() tea.Cmd {
	id, seq := m.cfg.ID, m.seq
	return tea.Tick(tickEvery, func(time.Time) tea.Msg { return TickMsg{Tab: id, Seq: seq} })
}

// Cancel stops the running statement at once; the database is told in the background.
func (m Model) Cancel() (Model, tea.Cmd) {
	if !m.running {
		return m, nil
	}
	m.r.cancelRun()
	m.running, m.segment = false, ""
	m.seq++
	r, id := m.r, m.cfg.ID
	return m, func() tea.Msg {
		r.cancelSession()
		return StatusMsg{Tab: id, Text: "query cancelled"}
	}
}

// Close cancels the run and, in the background, closes the session.
func (m Model) Close() {
	m.r.shutdown()
	go m.r.finish()
}

// CloseWait is Close, waiting at most d for the session to close.
func (m Model) CloseWait(d time.Duration) {
	m.r.shutdown()
	done := make(chan struct{})
	go func() {
		m.r.finish()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d):
	}
}

// Running reports whether a statement is running.
func (m Model) Running() bool { return m.running }

// StatusSegments are the segments of the app status bar: the spinner while running, else the
// outcome of the last run.
func (m Model) StatusSegments() []string {
	switch {
	case m.running:
		return []string{frames[m.frame] + " running…"}
	case m.segment != "":
		return []string{m.segment}
	}
	return nil
}

// Snapshot is the grid of the results; false without one.
func (m Model) Snapshot() (grid.Snapshot, bool) {
	if !m.hasGrid {
		return grid.Snapshot{}, false
	}
	return m.grid.Snapshot(), true
}

// ResultsCaptures reports whether the results pane takes k.
func (m Model) ResultsCaptures(k tea.KeyPressMsg) bool { return m.hasGrid && m.grid.Captures(k) }

// ResultsUpdate gives a message to the results grid.
func (m Model) ResultsUpdate(msg tea.Msg) (Model, tea.Cmd) {
	if !m.hasGrid {
		return m, nil
	}
	var cmd tea.Cmd
	m.grid, cmd = m.grid.Update(msg)
	return m, cmd
}

// Update handles the messages of the tab: the outcome of a run and the spinner ticks.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case doneMsg:
		return m.onDone(msg)
	case TickMsg:
		if !m.running || msg.Seq != m.seq {
			return m, nil
		}
		m.frame = (m.frame + 1) % len(frames)
		return m, m.tickCmd()
	}
	return m, nil
}

func (m Model) onDone(d doneMsg) (Model, tea.Cmd) {
	if !m.running || d.seq != m.seq {
		return m, nil
	}
	m.running = false
	if d.err != nil {
		return m, statusCmd(m.cfg.ID, d.err.Error(), true)
	}
	t := elapsedText(d.elapsed)
	if !d.isRows {
		m.body, m.hasGrid = affectedText(d.affected), false
		m.segment = m.body + " · " + t
		return m, nil
	}
	m.grid = grid.New(m.cfg.Styles, m.cfg.Registry, m.cfg.Grid).SetData(d.columns, d.rows)
	m.hasGrid, m.body = true, ""
	if d.more {
		m.segment = fmt.Sprintf("%d+ rows · %s", firstRows, t)
	} else {
		m.segment = rowsText(len(d.rows)) + " · " + t
	}
	return m, nil
}
