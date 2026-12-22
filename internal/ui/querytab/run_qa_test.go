package querytab

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// A statement that returns no rows is a grid with zero rows, and its count stays plural.
func TestRunZeroRowsKeepsAnEmptyGrid(t *testing.T) {
	t.Parallel()
	sess := &fakeSession{run: rowsResult(0)}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select 1 where false")
	m, cmd := m.Run()
	m, _ = finish(t, m, cmd)
	snap, ok := m.Snapshot()
	if !ok || len(snap.Rows) != 0 {
		t.Errorf("grid %v rows %d", ok, len(snap.Rows))
	}
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "0 rows · ") {
		t.Errorf("segments %v", seg)
	}
	m.CloseWait(time.Second)
}

// Cancel then Run again: the second run reuses the session the first one opened (Notes for QA).
func TestCancelThenRunReusesTheSession(t *testing.T) {
	t.Parallel()
	started := make(chan struct{}, 1)
	sess := &fakeSession{}
	sess.run = func(ctx context.Context, _ string) (db.Result, error) {
		started <- struct{}{}
		<-ctx.Done()
		return db.Result{}, ctx.Err()
	}
	c := &fakeConn{sess: sess}
	m := typed(t, Config{ID: 1, Conn: c}, "select pg_sleep(30)")
	m, cmd := m.Run()
	go func() { _ = cmd().(tea.BatchMsg)[0]() }()
	<-started
	m, cancel := m.Cancel()
	_ = cancel()
	sess.run = rowsResult(2)
	m, cmd = m.Run()
	m, _ = finish(t, m, cmd)
	if c.opened.Load() != 1 {
		t.Errorf("sessions opened %d", c.opened.Load())
	}
	if snap, ok := m.Snapshot(); !ok || len(snap.Rows) != 2 {
		t.Errorf("grid %v", ok)
	}
	if seg := m.StatusSegments(); len(seg) != 1 || !strings.HasPrefix(seg[0], "2 rows · ") {
		t.Errorf("segments %v", seg)
	}
	m.CloseWait(time.Second)
}
