package querytab

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
)

type fakeRows struct {
	cols   []db.Column
	n      int // rows to deliver
	closed atomic.Int32
}

func (r *fakeRows) Columns() []db.Column { return r.cols }

func (r *fakeRows) Next(_ context.Context, n int) ([][]db.Value, error) {
	if r.n == 0 {
		return nil, io.EOF
	}
	k := min(n, r.n)
	out := make([][]db.Value, k)
	for i := range out {
		out[i] = []db.Value{{Text: strconv.Itoa(i)}}
	}
	r.n -= k
	return out, nil
}

func (r *fakeRows) Close() error { r.closed.Add(1); return nil }

type fakeSession struct {
	run       func(ctx context.Context, sql string) (db.Result, error)
	ran       []string
	cancelled atomic.Int32
	closed    atomic.Int32
}

func (s *fakeSession) Run(ctx context.Context, sql string) (db.Result, error) {
	s.ran = append(s.ran, sql)
	return s.run(ctx, sql)
}
func (s *fakeSession) Cancel()      { s.cancelled.Add(1) }
func (s *fakeSession) Close() error { s.closed.Add(1); return nil }

type fakeConn struct {
	db.Conn
	sess   *fakeSession
	opened atomic.Int32
	err    error
}

func (c *fakeConn) OpenSession(context.Context, string) (db.Session, error) {
	c.opened.Add(1)
	if c.err != nil {
		return nil, c.err
	}
	return c.sess, nil
}

func rowsResult(n int) func(context.Context, string) (db.Result, error) {
	return func(context.Context, string) (db.Result, error) {
		return db.Result{Rows: &fakeRows{cols: []db.Column{{Name: "id"}}, n: n}}, nil
	}
}

func typed(t *testing.T, cfg Config, text string) Model {
	t.Helper()
	m := newTab(t, cfg)
	return m.WithEditor(m.Editor().SetText(text))
}

// finish runs the Cmd of Run (the run, not the tick) and feeds the outcome back.
func finish(t *testing.T, m Model, cmd tea.Cmd) (Model, tea.Cmd) {
	t.Helper()
	done, _ := runBatch(cmd)
	return m.Update(done)
}

// runBatch runs the Cmd of Run (the tick excluded): the run returns a batch holding its outcome
// message first, then one RanMsg per statement that reached the database.
func runBatch(cmd tea.Cmd) (done tea.Msg, ran []RanMsg) {
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		msg = b[0]()
	}
	b, ok := msg.(tea.BatchMsg)
	if !ok {
		return msg, nil
	}
	for i, c := range b {
		switch v := c().(type) {
		case RanMsg:
			ran = append(ran, v)
		default:
			if i == 0 {
				done = v
			}
		}
	}
	return done, ran
}

func statusOf(t *testing.T, cmd tea.Cmd) StatusMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("no cmd")
	}
	s, ok := cmd().(StatusMsg)
	if !ok {
		t.Fatalf("cmd did not return a StatusMsg")
	}
	return s
}

// The tests that read the package counter of open sessions do not run in parallel.
func TestRunReusesTheSessionAndShowsRows(t *testing.T) {
	sess := &fakeSession{run: rowsResult(3)}
	c := &fakeConn{sess: sess}
	m := typed(t, Config{ID: 1, Conn: c}, "select 1;")
	before := OpenSessions()
	m, cmd := m.Run()
	if !m.Running() || len(m.StatusSegments()) != 1 || !strings.HasSuffix(m.StatusSegments()[0], "running…") {
		t.Fatalf("running %v segments %v", m.Running(), m.StatusSegments())
	}
	m, _ = finish(t, m, cmd)
	snap, ok := m.Snapshot()
	if !ok || len(snap.Rows) != 3 || m.Running() {
		t.Fatalf("grid %v rows %d running %v", ok, len(snap.Rows), m.Running())
	}
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "3 rows · ") || !strings.HasSuffix(seg[0], " ms") {
		t.Errorf("segments %v", seg)
	}
	sess.run = rowsResult(1)
	m, cmd = m.Run()
	m, _ = finish(t, m, cmd)
	if c.opened.Load() != 1 || OpenSessions() != before+1 {
		t.Errorf("opened %d, open sessions %d (before %d)", c.opened.Load(), OpenSessions(), before)
	}
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "1 row · ") {
		t.Errorf("segments %v", seg)
	}
	m.CloseWait(time.Second)
	if sess.closed.Load() != 1 || OpenSessions() != before {
		t.Errorf("closed %d open %d", sess.closed.Load(), OpenSessions())
	}
}

func TestRunKeepsMoreRowsOpen(t *testing.T) {
	t.Parallel()
	rows := &fakeRows{cols: []db.Column{{Name: "id"}}, n: 1500}
	sess := &fakeSession{run: func(context.Context, string) (db.Result, error) { return db.Result{Rows: rows}, nil }}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select 1")
	m, cmd := m.Run()
	m, _ = finish(t, m, cmd)
	snap, _ := m.Snapshot()
	if seg := m.StatusSegments(); len(snap.Rows) != 1000 || len(seg) != 1 || !strings.HasPrefix(seg[0], "1000+ rows · ") {
		t.Errorf("rows %d segments %v", len(snap.Rows), seg)
	}
	if rows.closed.Load() != 0 {
		t.Error("rows closed while more may follow")
	}
	// the next run closes the open result
	sess.run = rowsResult(1)
	m, cmd = m.Run()
	finish(t, m, cmd)
	if rows.closed.Load() != 1 || sess.cancelled.Load() != 1 {
		t.Errorf("rows closed %d, session cancels %d", rows.closed.Load(), sess.cancelled.Load())
	}
	m.CloseWait(time.Second)
}

func TestRunAffectedRows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		n    int64
		body string
	}{{2, "2 rows affected"}, {1, "1 row affected"}, {0, "0 rows affected"}} {
		sess := &fakeSession{run: func(context.Context, string) (db.Result, error) {
			return db.Result{RowsAffected: tc.n}, nil
		}}
		m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "update t set a = 1")
		m, cmd := m.Run()
		m, _ = finish(t, m, cmd)
		if _, ok := m.Snapshot(); ok {
			t.Error("a grid for a statement without rows")
		}
		if !strings.Contains(m.View(60, 20, PaneEditor), tc.body) {
			t.Errorf("results do not show %q", tc.body)
		}
		if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], tc.body+" · ") {
			t.Errorf("segments %v want %q", seg, tc.body)
		}
		m.CloseWait(time.Second)
	}
}

func TestRunErrorKeepsPreviousResults(t *testing.T) {
	t.Parallel()
	sess := &fakeSession{run: rowsResult(2)}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select 1")
	m, cmd := m.Run()
	m, _ = finish(t, m, cmd)
	seg := m.StatusSegments()
	sess.run = func(context.Context, string) (db.Result, error) {
		return db.Result{}, errors.New("ERROR: relation \"nope\" does not exist (SQLSTATE 42P01)")
	}
	m, cmd = m.Run()
	m, cmd = finish(t, m, cmd)
	if s := statusOf(t, cmd); !s.Error || !strings.Contains(s.Text, "SQLSTATE 42P01") {
		t.Errorf("status %+v", s)
	}
	snap, ok := m.Snapshot()
	if !ok || len(snap.Rows) != 2 || strings.Join(m.StatusSegments(), "") != strings.Join(seg, "") || m.Running() {
		t.Errorf("previous results lost: %v %d %v", ok, len(snap.Rows), m.StatusSegments())
	}
	m.CloseWait(time.Second)
}

func TestRunWithoutSessionOpener(t *testing.T) {
	t.Parallel()
	m := typed(t, Config{ID: 1, Conn: struct{ db.Conn }{}}, "select 1")
	m, cmd := m.Run()
	_, cmd = finish(t, m, cmd)
	if s := statusOf(t, cmd); !s.Error || s.Text != "this connection cannot run queries" {
		t.Errorf("status %+v", s)
	}
}

func TestRunOpenError(t *testing.T) {
	t.Parallel()
	c := &fakeConn{err: errors.New("boom")}
	m := typed(t, Config{ID: 1, Conn: c}, "select 1")
	m, cmd := m.Run()
	_, cmd = finish(t, m, cmd)
	if s := statusOf(t, cmd); !s.Error || s.Text != "boom" {
		t.Errorf("status %+v", s)
	}
}

func TestRunGuards(t *testing.T) {
	t.Parallel()
	sess := &fakeSession{run: rowsResult(1)}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select 1;\n\n-- only a comment")
	m = m.WithEditor(m.Editor().SetCursor(editor.Pos{Line: 1}))
	if _, cmd := m.Run(); statusOf(t, cmd).Text != "nothing to run" {
		t.Error("a blank line must say nothing to run")
	}
	empty := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "")
	if _, cmd := empty.Run(); statusOf(t, cmd).Text != "nothing to run" {
		t.Error("an empty buffer must say nothing to run")
	}
	m = m.WithEditor(m.Editor().SetCursor(editor.Pos{Line: 0, Col: 3}))
	m, cmd := m.Run()
	if _, again := m.Run(); statusOf(t, again).Text != "a query is already running" {
		t.Error("a second run must be refused")
	}
	finish(t, m, cmd)
	if len(sess.ran) != 1 || sess.ran[0] != "select 1" {
		t.Errorf("ran %q", sess.ran)
	}
	m.CloseWait(time.Second)
}

func TestRunSelectionInsteadOfStatement(t *testing.T) {
	t.Parallel()
	sess := &fakeSession{run: rowsResult(1)}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select 1; select 2;")
	ed := m.Editor().SetCursor(editor.Pos{Line: 0, Col: 10})
	for range 9 {
		ed, _ = ed.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	}
	m = m.WithEditor(ed)
	m, cmd := m.Run()
	finish(t, m, cmd)
	if len(sess.ran) != 1 || sess.ran[0] != "select 2" {
		t.Errorf("ran %q", sess.ran)
	}
	m.CloseWait(time.Second)
}

func TestStaleResultIsDropped(t *testing.T) {
	t.Parallel()
	sess := &fakeSession{run: rowsResult(1)}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select 1")
	m, cmd := m.Run()
	stale, _ := runBatch(cmd)
	m.seq++
	next, out := m.Update(stale)
	if _, ok := next.Snapshot(); ok || out != nil || !next.Running() {
		t.Error("a result of an older run must be dropped")
	}
	if _, c := next.Update(TickMsg{Tab: 1, Seq: 1}); c != nil {
		t.Error("an old tick must stop")
	}
	m.CloseWait(time.Second)
}

func TestTickAdvancesSpinner(t *testing.T) {
	t.Parallel()
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: &fakeSession{run: rowsResult(1)}}}, "select 1")
	m, _ = m.Run()
	before := m.StatusSegments()[0]
	m, cmd := m.Update(TickMsg{Tab: 1, Seq: m.seq})
	if cmd == nil || m.StatusSegments()[0] == before {
		t.Errorf("tick did not advance: %v", m.StatusSegments())
	}
	m.CloseWait(time.Second)
}

func TestCancelReturnsAtOnce(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	seen := make(chan struct{})
	sess := &fakeSession{}
	sess.run = func(ctx context.Context, _ string) (db.Result, error) {
		close(started)
		<-ctx.Done()
		close(seen)
		return db.Result{}, ctx.Err()
	}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select pg_sleep(30)")
	m, cmd := m.Run()
	var late tea.Msg
	lateDone := make(chan struct{})
	go func() {
		late, _ = runBatch(cmd)
		close(lateDone)
	}()
	<-started
	t0 := time.Now()
	m, cancel := m.Cancel()
	if m.Running() || len(m.StatusSegments()) != 0 || time.Since(t0) > 100*time.Millisecond {
		t.Fatalf("running %v segments %v", m.Running(), m.StatusSegments())
	}
	if s := statusOf(t, cancel); s.Text != "query cancelled" || s.Error {
		t.Errorf("status %+v", s)
	}
	select {
	case <-seen:
	case <-time.After(time.Second):
		t.Fatal("the run's context was not cancelled")
	}
	if sess.cancelled.Load() != 1 {
		t.Errorf("session cancels %d", sess.cancelled.Load())
	}
	<-lateDone
	if next, out := m.Update(late); out != nil {
		t.Error("late result produced a command")
	} else if _, ok := next.Snapshot(); ok {
		t.Error("late result changed the grid")
	}
	if _, c := m.Cancel(); c != nil {
		t.Error("cancel without a run must do nothing")
	}
	m.CloseWait(time.Second)
}

func TestCloseCancelsRunAndClosesSession(t *testing.T) {
	started := make(chan struct{})
	sess := &fakeSession{}
	sess.run = func(ctx context.Context, _ string) (db.Result, error) {
		close(started)
		<-ctx.Done()
		return db.Result{}, ctx.Err()
	}
	before := OpenSessions()
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select sleep(30)")
	m, cmd := m.Run()
	go cmd().(tea.BatchMsg)[0]()
	<-started
	if OpenSessions() != before+1 {
		t.Fatalf("open sessions %d before %d", OpenSessions(), before)
	}
	m.Close()
	deadline := time.Now().Add(2 * time.Second)
	for sess.closed.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if sess.closed.Load() != 1 || sess.cancelled.Load() < 1 || OpenSessions() != before {
		t.Errorf("closed %d cancelled %d open %d (before %d)", sess.closed.Load(), sess.cancelled.Load(), OpenSessions(), before)
	}
	// a run after close opens nothing
	late := m.r.execute(context.Background(), func() {}, m.cfg, []string{"select 1"})
	if late[0].err == nil || OpenSessions() != before {
		t.Errorf("run after close: err %v open %d", late[0].err, OpenSessions())
	}
}

func TestCloseWaitGivesUp(t *testing.T) {
	t.Parallel()
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: &fakeSession{run: rowsResult(1)}}}, "select 1")
	m.r.mu.Lock() // a run that never ends holds the session
	t0 := time.Now()
	m.CloseWait(50 * time.Millisecond)
	if d := time.Since(t0); d < 40*time.Millisecond || d > time.Second {
		t.Errorf("waited %v", d)
	}
	m.r.mu.Unlock()
}

func TestElapsedAndCountTexts(t *testing.T) {
	t.Parallel()
	for in, want := range map[time.Duration]string{
		0: "0 ms", 12 * time.Millisecond: "12 ms", 999 * time.Millisecond: "999 ms",
		time.Second: "1.0 s", 1250 * time.Millisecond: "1.2 s",
	} {
		if got := elapsedText(in); got != want {
			t.Errorf("elapsedText(%v) = %q want %q", in, got, want)
		}
	}
	if rowsText(0) != "0 rows" || rowsText(1) != "1 row" || rowsText(2) != "2 rows" {
		t.Error("rowsText")
	}
	if affectedText(0) != "0 rows affected" || affectedText(1) != "1 row affected" || affectedText(7) != "7 rows affected" {
		t.Error("affectedText")
	}
}

func TestResultsKeys(t *testing.T) {
	t.Parallel()
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: &fakeSession{run: rowsResult(3)}}}, "select 1")
	down := tea.KeyPressMsg{Code: tea.KeyDown}
	if m.ResultsCaptures(down) {
		t.Error("no grid, no captures")
	}
	if _, cmd := m.ResultsUpdate(down); cmd != nil {
		t.Error("no grid, no update")
	}
	m, cmd := m.Run()
	m, _ = finish(t, m, cmd)
	if !m.ResultsCaptures(down) {
		t.Fatal("the grid must capture down")
	}
	m, _ = m.ResultsUpdate(down)
	if snap, _ := m.Snapshot(); snap.Row != 1 {
		t.Errorf("row %d", snap.Row)
	}
	m.CloseWait(time.Second)
}
