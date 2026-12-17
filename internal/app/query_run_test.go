package app

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// qSession is the session of a query tab on the fake connection: a statement containing "sleep"
// runs until its context ends, any other returns three rows.
type qSession struct {
	started   chan struct{}
	ctxDone   atomic.Int32
	cancelled atomic.Int32
	closed    atomic.Int32
	database  string // the database the session was opened for
	mu        sync.Mutex
	ran       []string // the statements it was given
}

var qSessions sync.Map // *tabConn -> *qSession

func (c *tabConn) OpenSession(_ context.Context, database string) (db.Session, error) {
	s := &qSession{started: make(chan struct{}, 4), database: database}
	qSessions.Store(c, s)
	return s, nil
}

func (s *qSession) statements() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.ran...)
}

func (s *qSession) Run(ctx context.Context, sql string) (db.Result, error) {
	s.mu.Lock()
	s.ran = append(s.ran, sql)
	s.mu.Unlock()
	s.started <- struct{}{}
	if strings.Contains(sql, "sleep") {
		<-ctx.Done()
		s.ctxDone.Add(1)
		return db.Result{}, ctx.Err()
	}
	rows := [][]db.Value{{{Text: "1"}}, {{Text: "2"}}, {{Text: "3"}}}
	return db.Result{Rows: &tabRows{cols: []db.Column{{Name: "id"}}, rows: rows}}, nil
}

func (s *qSession) Cancel()      { s.cancelled.Add(1) }
func (s *qSession) Close() error { s.closed.Add(1); return nil }

func sessionOf(c *tabConn) *qSession {
	v, _ := qSessions.Load(c)
	s, _ := v.(*qSession)
	return s
}

// startRun presses ctrl+r and runs the run command in the background, as the program would.
func startRun(t *testing.T, m Model) (Model, <-chan tea.Msg) {
	t.Helper()
	next, cmd := m.Update(ctrlKey('r'))
	m = next.(Model)
	if cmd == nil {
		t.Fatal("ctrl+r returned no command")
	}
	out := make(chan tea.Msg, 1)
	go func() {
		if b, ok := cmd().(tea.BatchMsg); ok {
			// the run returns its outcome message with the RanMsgs of the history
			if inner, ok := b[0]().(tea.BatchMsg); ok {
				out <- inner[0]()
			}
		}
	}()
	return m, out
}

// sleepingQuery opens a query tab on a fake connection and starts a statement that never ends.
func sleepingQuery(t *testing.T, name string) (Model, *tabConn, *qSession) {
	t.Helper()
	m := queryModel(t, name)
	c := tabConnFor(name)
	m = send(m, tea.PasteMsg{Content: "select sleep(30)"})
	m, _ = startRun(t, m)
	waitFor(t, "the session", func() bool { return sessionOf(c) != nil })
	s := sessionOf(c)
	select {
	case <-s.started:
	case <-time.After(2 * time.Second):
		t.Fatal("the statement never started")
	}
	if !m.QueryRunning() {
		t.Fatal("the tab is not running")
	}
	return m, c, s
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func assertSessionClosed(t *testing.T, s *qSession) {
	t.Helper()
	waitFor(t, "the session to close", func() bool { return s.closed.Load() == 1 })
	if s.ctxDone.Load() != 1 || s.cancelled.Load() < 1 {
		t.Errorf("run context ended %d, session cancels %d", s.ctxDone.Load(), s.cancelled.Load())
	}
}

func TestClosingARunningQueryTabClosesItsSession(t *testing.T) {
	t.Parallel()
	m, _, s := sleepingQuery(t, "qr-close")
	m = presses(m, "alt+3", "X")
	assertSessionClosed(t, s)
	if len(m.tabs) != 0 {
		t.Errorf("tabs %d", len(m.tabs))
	}
}

func TestDisconnectClosesTheSessionOfAQueryTab(t *testing.T) {
	t.Parallel()
	m, c, s := sleepingQuery(t, "qr-disc")
	m = presses(m, "alt+3", "space", "x")
	assertSessionClosed(t, s)
	if len(m.tabs) != 0 || c.closed.Load() != 1 {
		t.Errorf("tabs %d, connection closed %d", len(m.tabs), c.closed.Load())
	}
}

func TestSwitchingConnectionClosesTheSessionOfAQueryTab(t *testing.T) {
	t.Parallel()
	m, _, s := sleepingQuery(t, "qr-switch")
	// another host: the same host and database would be the same connection, whose tab is restored
	target := tabTarget("qr-switch-2", "other")
	next, err := tabDriver{}.Open(context.Background(), db.Config{Name: "qr-switch-2", Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	m = send(m, connectResultMsg{target: target, name: "qr-switch-2", conn: next, info: next.ServerInfo()})
	assertSessionClosed(t, s)
	if len(m.tabs) != 0 {
		t.Errorf("tabs %d", len(m.tabs))
	}
}

func TestModelCloseClosesSessionsBeforeTheConnection(t *testing.T) {
	t.Parallel()
	m, c, s := sleepingQuery(t, "qr-exit")
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	// Close waits for the sessions: nothing to poll for
	if s.closed.Load() != 1 || s.ctxDone.Load() != 1 || s.cancelled.Load() < 1 || c.closed.Load() != 1 {
		t.Errorf("session closed %d, ctx ended %d, cancels %d, connection closed %d",
			s.closed.Load(), s.ctxDone.Load(), s.cancelled.Load(), c.closed.Load())
	}
}

func TestCtrlCCancelsTheRunningQuery(t *testing.T) {
	t.Parallel()
	m, _, s := sleepingQuery(t, "qr-cancel")
	next, cmd := m.Update(ctrlKey('c'))
	m = next.(Model)
	if m.QueryRunning() {
		t.Fatal("still running after ctrl+c")
	}
	m = runCmd(m, cmd)
	if got, _ := m.Status(); !strings.Contains(got, "query cancelled") {
		t.Errorf("status %q", got)
	}
	waitFor(t, "the run to end", func() bool { return s.ctxDone.Load() == 1 })
	if s.cancelled.Load() != 1 || s.closed.Load() != 0 {
		t.Errorf("cancels %d closed %d", s.cancelled.Load(), s.closed.Load())
	}
	if next, cmd := m.Update(ctrlKey('c')); cmd != nil || next.(Model).QueryRunning() {
		t.Error("ctrl+c without a run must do nothing")
	}
	m.Close() //nolint:errcheck // releases the session
}

func TestLeaderZCancelsTheRunningQuery(t *testing.T) {
	t.Parallel()
	m, _, s := sleepingQuery(t, "qr-leader")
	m = presses(m, "alt+3", "space", "z")
	if m.QueryRunning() {
		t.Error("still running after leader z")
	}
	waitFor(t, "the session cancel", func() bool { return s.cancelled.Load() == 1 })
	if got, _ := m.Status(); !strings.Contains(got, "query cancelled") {
		t.Errorf("status %q", got)
	}
	m.Close() //nolint:errcheck // releases the session
}

func TestLeaderZWithoutAQueryTab(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("qr-noq", ""))
	m = presses(m, "space", "z")
	if got, _ := m.Status(); got != "no query tab" {
		t.Errorf("status %q", got)
	}
}

func TestRunAllGivesSubTabsAndTheNumberKeysSwitchThem(t *testing.T) {
	t.Parallel()
	m := sized(queryModel(t, "qr-all"), 120, 40)
	m = send(m, tea.PasteMsg{Content: "select 1; select 2;"}, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	if !strings.Contains(screen(m), "1 result 1  2 result 2") {
		t.Fatalf("no sub-tab line:\n%s", screen(m))
	}
	m = presses(m, "alt+3", "2", "9", "J")
	snap, ok := m.GridSnapshot()
	if !ok || snap.Rows[0][0].Text != "3" {
		t.Errorf("grid %v after J: %+v", ok, snap.Rows)
	}
	if got, _ := m.Status(); !strings.Contains(got, "sort: id desc") {
		t.Errorf("status %q", got)
	}
	m.Close() //nolint:errcheck // releases the session
}

func TestLeaderARunsTheBuffer(t *testing.T) {
	t.Parallel()
	m := sized(queryModel(t, "qr-leadera"), 120, 40)
	m = send(m, tea.PasteMsg{Content: "select 1; select 2;"})
	m = presses(m, "alt+3", "space", "a")
	if !strings.Contains(screen(m), "1 result 1  2 result 2") {
		t.Errorf("leader a did not run the buffer:\n%s", screen(m))
	}
	m.Close() //nolint:errcheck // releases the session
	none := presses(started(t, tabTarget("qr-leadera-none", "")), "space", "a")
	if got, _ := none.Status(); got != "no query tab" {
		t.Errorf("status %q", got)
	}
}

func TestRunShowsRowsAndTheResultsKeys(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "qr-rows")
	m = send(m, tea.PasteMsg{Content: "select 1"})
	m, done := startRun(t, m)
	select {
	case msg := <-done:
		m = send(m, msg) // the outcome goes back to Update, as the program does
	case <-time.After(2 * time.Second):
		t.Fatal("the statement never ended")
	}
	snap, ok := m.GridSnapshot()
	if !ok || len(snap.Rows) != 3 {
		t.Fatalf("grid %v rows %d", ok, len(snap.Rows))
	}
	if got, _ := m.Status(); !strings.Contains(got, "3 rows · ") {
		t.Errorf("status %q", got)
	}
	m = presses(m, "alt+3", "j")
	if snap, _ := m.GridSnapshot(); snap.Row != 1 {
		t.Errorf("row %d after j", snap.Row)
	}
	if got := footerText(m); got != "K/J sort  v view  y copy  1-9 results  alt+2 editor  ? help" {
		t.Errorf("results footer %q", got)
	}
	m.Close() //nolint:errcheck // releases the session
}
