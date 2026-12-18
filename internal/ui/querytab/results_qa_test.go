package querytab

import (
	"context"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

// Cancel while a list runs: the statements after the cancelled one must not run, even when the
// driver's Run returns a result instead of the context error (spec T-04-07: the remaining
// statements do not run).
func TestCancelDuringAListStopsTheRestOfIt(t *testing.T) {
	t.Parallel()
	l := &log{}
	base := scripted(l, nil)
	var m Model
	sess := &fakeSession{}
	sess.run = func(ctx context.Context, sql string) (db.Result, error) {
		if sql == "create a" {
			m.r.cancelRun()
		}
		return base(ctx, sql)
	}
	m = typed(t, Config{ID: 1, Conn: &fakeConn{sess: sess}}, "create a; create b;")
	m, cmd := m.RunAll()
	m, _ = finish(t, m, cmd)
	for _, ev := range l.events() {
		if ev == "run create b" {
			t.Errorf("the statement after a cancel ran: %v", l.events())
		}
	}
	m.CloseWait(time.Second)
}
