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

// outcome is what one statement of a run produced.
type outcome struct {
	stmt      string
	columns   []db.Column
	rows      [][]db.Value
	more      bool // the last statement's result is still open on the session
	truncated bool // a result cut at the first batch because another statement follows
	isRows    bool
	affected  int64
	err       error
	started   time.Time // zero when the statement never reached the database
	elapsed   time.Duration
}

// doneMsg is the outcome of a run: one outcome per statement that ran, of n in the list.
type doneMsg struct {
	tab, seq int
	outs     []outcome
	n        int
	elapsed  time.Duration
}

// moreMsg is the next batch of the open result.
type moreMsg struct {
	tab, seq int
	rows     [][]db.Value
	eof      bool
	err      error
}

// RanMsg reports one statement that reached the database, for the history: its text, when it
// started, how long it took and whether it succeeded. It never carries rows or an error text, and
// it is never dropped for an old run: a cancelled statement is recorded when its goroutine returns.
type RanMsg struct {
	Tab     int
	Text    string
	Started time.Time
	Elapsed time.Duration
	OK      bool
}

// TabID implements Msg.
func (m moreMsg) TabID() int { return m.tab }

// TabID implements Msg.
func (m TickMsg) TabID() int { return m.Tab }

// TabID implements Msg.
func (m doneMsg) TabID() int { return m.tab }

// runner is the state shared by every copy of a tab's model: the session and what runs on it.
type runner struct {
	mu         sync.Mutex // serializes the session operations
	rows       db.Rows    // the open result, when more rows may follow (guarded by mu)
	rowsCancel context.CancelFunc
	rowsCtx    context.Context //nolint:containedctx // the run's context, for the later batches of its open result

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
		r.rowsCancel, r.rowsCtx = nil, nil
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

// execute runs the statements in order on the session and stops at the first error; it never
// touches the model. The context is shared, so the result left open (the last statement's) keeps
// it alive; otherwise it is released at the end.
func (r *runner) execute(ctx context.Context, cancel context.CancelFunc, cfg Config, stmts []string) []outcome {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.isClosed() {
		cancel()
		return []outcome{{stmt: stmts[0], err: context.Canceled}}
	}
	if r.rows != nil {
		r.cancelSession()
		r.closeResult()
	}
	outs := make([]outcome, 0, len(stmts))
	for i, sql := range stmts {
		if i > 0 && ctx.Err() != nil {
			outs = append(outs, outcome{stmt: sql, err: ctx.Err()})
			break
		}
		o := r.exec(ctx, cancel, cfg, sql, i == len(stmts)-1)
		outs = append(outs, o)
		if o.err != nil {
			break
		}
	}
	if r.rows == nil {
		cancel()
	}
	return outs
}

// exec runs one statement; mu must be held. Only the last statement of a list keeps its rows open.
func (r *runner) exec(ctx context.Context, cancel context.CancelFunc, cfg Config, sql string, last bool) (o outcome) {
	o.stmt = sql
	start := time.Now()
	o.started = start
	defer func() { o.elapsed = time.Since(start) }()
	s, err := r.ensureSession(ctx, cfg)
	if err != nil {
		o.err = err
		return o
	}
	res, err := s.Run(ctx, sql)
	if err != nil {
		o.err = err
		return o
	}
	if res.Rows == nil {
		o.affected = res.RowsAffected
		return o
	}
	o.isRows = true
	o.columns = res.Rows.Columns()
	rows, err := res.Rows.Next(ctx, firstRows)
	if err != nil && !errors.Is(err, io.EOF) {
		_ = res.Rows.Close()
		o.err, o.isRows = err, false
		return o
	}
	o.rows = rows
	switch {
	case len(rows) < firstRows:
		_ = res.Rows.Close()
	case !last:
		// Another statement follows on this session: stop the rest of this result.
		s.Cancel()
		_ = res.Rows.Close()
		o.truncated = true
	default:
		o.more = true
		r.rows, r.rowsCancel, r.rowsCtx = res.Rows, cancel, ctx
	}
	return o
}

// loadMore reads the next batch of the open result and closes it at the end.
func (r *runner) loadMore() (rows [][]db.Value, eof bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rows == nil {
		return nil, true, nil
	}
	rows, err = r.rows.Next(r.rowsCtx, firstRows)
	if err != nil && !errors.Is(err, io.EOF) {
		r.closeResult()
		return nil, true, err
	}
	if err != nil || len(rows) < firstRows {
		r.closeResult()
		return rows, true, nil
	}
	return rows, false, nil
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

// statements are the SQL texts to run: every statement of the selection, else the one under the
// cursor.
func (m Model) statements() []string {
	if sel, ok := m.ed.Selection(); ok {
		return texts(sqlparse.Split(sel, m.dname))
	}
	st, ok := sqlparse.At(m.ed.Text(), m.dname, m.ed.CursorOffset())
	if !ok {
		return nil
	}
	return []string{st.Text}
}

func texts(st []sqlparse.Statement) []string {
	out := make([]string, len(st))
	for i, s := range st {
		out[i] = s.Text
	}
	return out
}

// Run runs the selection or the statement under the cursor on the tab's session.
func (m Model) Run() (Model, tea.Cmd) { return m.start(m.statements()) }

// RunAll runs every statement of the buffer in order, stopping at the first error (D-53).
func (m Model) RunAll() (Model, tea.Cmd) {
	return m.start(texts(sqlparse.Split(m.ed.Text(), m.dname)))
}

func (m Model) start(stmts []string) (Model, tea.Cmd) {
	if m.running {
		return m, statusCmd(m.cfg.ID, "a query is already running", false)
	}
	if len(stmts) == 0 {
		return m, statusCmd(m.cfg.ID, "nothing to run", false)
	}
	m.running, m.loading = true, false
	m.seq++
	m.frame = 0
	r, cfg, seq := m.r, m.cfg, m.seq
	ctx, cancel := context.WithCancel(context.Background())
	r.setRun(cancel)
	start := time.Now()
	run := func() tea.Msg {
		outs := r.execute(ctx, cancel, cfg, stmts)
		done := doneMsg{tab: cfg.ID, seq: seq, outs: outs, n: len(stmts), elapsed: time.Since(start)}
		return ranBatch(done)
	}
	return m, tea.Batch(run, m.tickCmd())
}

// ranBatch is the done message with one RanMsg per statement that reached the database, in run
// order.
func ranBatch(done doneMsg) tea.BatchMsg {
	batch := tea.BatchMsg{func() tea.Msg { return done }}
	for _, o := range done.outs {
		if o.started.IsZero() {
			continue
		}
		ran := RanMsg{Tab: done.tab, Text: o.stmt, Started: o.started, Elapsed: o.elapsed, OK: o.err == nil}
		batch = append(batch, func() tea.Msg { return ran })
	}
	return batch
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
	m.running, m.stale = false, true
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

// Loading reports whether a batch of rows is being loaded.
func (m Model) Loading() bool { return m.loading }

// Update handles the messages of the tab: the outcome of a run, the next batch of rows, a client
// sort and the spinner ticks.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case doneMsg:
		return m.onDone(msg)
	case moreMsg:
		return m.onMore(msg)
	case grid.SortMsg:
		return m.onSort(msg), nil
	case TickMsg:
		if !m.running || msg.Seq != m.seq {
			return m, nil
		}
		m.frame = (m.frame + 1) % len(frames)
		return m, m.tickCmd()
	}
	return m, nil
}

// loadMoreCmd reads the next batch off the update loop.
func (m Model) loadMoreCmd() tea.Cmd {
	r, id, seq := m.r, m.cfg.ID, m.seq
	return func() tea.Msg {
		rows, eof, err := r.loadMore()
		return moreMsg{tab: id, seq: seq, rows: rows, eof: eof, err: err}
	}
}
