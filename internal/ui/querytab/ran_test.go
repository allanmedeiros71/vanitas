package querytab

import (
	"context"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func TestRunAllSendsOneRanMsgPerStatementThatRan(t *testing.T) {
	t.Parallel()
	l := &log{}
	m := listTab(t, l, map[string]int{"select 1": 1, "select 3": 1}, "select 1; fail missing; select 3")
	m, cmd := m.RunAll()
	_, ran := runBatch(cmd)
	if len(ran) != 2 {
		t.Fatalf("RanMsgs %+v, want 2 (the statement after the error did not run)", ran)
	}
	if ran[0].Text != "select 1" || !ran[0].OK || ran[1].Text != "fail missing" || ran[1].OK {
		t.Errorf("RanMsgs %+v", ran)
	}
	if ran[0].Tab != 1 || ran[0].Started.IsZero() || ran[0].Elapsed < 0 {
		t.Errorf("first RanMsg %+v", ran[0])
	}
	m.CloseWait(time.Second)
}

func TestACancelledStatementIsRecordedAsFailed(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	sess := &fakeSession{}
	sess.run = func(ctx context.Context, _ string) (db.Result, error) {
		close(started)
		<-ctx.Done()
		return db.Result{}, ctx.Err()
	}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select pg_sleep(30)")
	m, cmd := m.Run()
	got := make(chan []RanMsg, 1)
	go func() {
		_, ran := runBatch(cmd)
		got <- ran
	}()
	<-started
	m, _ = m.Cancel()
	select {
	case ran := <-got:
		if len(ran) != 1 || ran[0].OK || ran[0].Text != "select pg_sleep(30)" {
			t.Errorf("RanMsgs %+v", ran)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the cancelled run never returned")
	}
	m.CloseWait(time.Second)
}

func TestStatementsAfterACancelAreNotRecorded(t *testing.T) {
	t.Parallel()
	var cancel func()
	sess := &fakeSession{}
	sess.run = func(context.Context, string) (db.Result, error) {
		cancel()
		return db.Result{}, nil
	}
	m := typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "select 1; select 2")
	cancel = func() { m.r.cancelRun() }
	m, cmd := m.RunAll()
	_, ran := runBatch(cmd)
	if len(ran) != 1 || ran[0].Text != "select 1" {
		t.Errorf("RanMsgs %+v, want only the statement that ran", ran)
	}
	m.CloseWait(time.Second)
}
