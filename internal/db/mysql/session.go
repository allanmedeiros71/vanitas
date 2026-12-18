package mysql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

const (
	// cancelTimeout bounds the KILL QUERY statement.
	cancelTimeout = 2 * time.Second
	// killGrace is how long a killed statement may take to return before the connection is
	// closed (S-04-07: control back in under a second).
	killGrace = time.Second
)

var (
	_ db.SessionOpener = (*Conn)(nil)

	errSessionClosed = errors.New("mysql: session closed")
)

// OpenSession pins one pooled connection for the caller; MySQL ignores database.
func (c *Conn) OpenSession(ctx context.Context, _ string) (db.Session, error) {
	p, err := pin(ctx, c.pool)
	if err != nil {
		return nil, err
	}
	s := &session{c: c}
	s.set(p)
	return s, nil
}

// session is one pinned MySQL connection in autocommit. A statement counts as running from
// Run until its result is read to the end or closed, so Cancel and Close reach a result that
// is still streaming from the server.
type session struct {
	c *Conn

	// killMu is held while KILL QUERY is in flight and while a run starts, so a kill aimed at
	// one statement never reaches the next one on the same connection id. Order: killMu, mu.
	killMu sync.Mutex

	mu      sync.Mutex
	conn    *sql.Conn
	raw     io.Closer // the driver connection behind conn, to close it while a statement runs
	id      int64     // CONNECTION_ID() of conn, the target of KILL QUERY
	rows    db.Rows   // the result being streamed, closed with the session
	gen     uint64    // counts runs, so a late watchdog never closes a newer statement
	done    chan struct{}
	running bool
	closed  bool
	broken  bool
}

// pinned is a connection taken from the pool with its id and driver connection.
type pinned struct {
	conn *sql.Conn
	raw  io.Closer
	id   int64
}

// pin takes a connection from the pool and reads its id.
func pin(ctx context.Context, pool *sql.DB) (pinned, error) {
	conn, err := pool.Conn(ctx)
	if err != nil {
		return pinned{}, wrapErr(err)
	}
	var id int64
	if err := conn.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&id); err != nil {
		discard(conn)
		return pinned{}, wrapErr(err)
	}
	var raw io.Closer
	_ = conn.Raw(func(dc any) error {
		raw, _ = dc.(io.Closer)
		return nil
	})
	return pinned{conn: conn, raw: raw, id: id}, nil
}

// set makes p the session's connection. The caller holds mu or owns s alone.
func (s *session) set(p pinned) {
	s.conn, s.raw, s.id, s.broken = p.conn, p.raw, p.id, false
}

// discard drops conn instead of returning it to the pool, so session variables never reach it.
func discard(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}

// begin marks a statement as running and returns the connection to run it on and the run's
// number, pinning a new connection (outside mu) when the previous one was closed after a
// cancel that did not take.
func (s *session) begin(ctx context.Context) (*sql.Conn, uint64, error) {
	s.killMu.Lock()
	defer s.killMu.Unlock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, 0, errSessionClosed
	}
	old, repin := s.conn, s.broken || s.conn == nil
	if repin {
		s.conn, s.raw = nil, nil
	}
	s.mu.Unlock()
	var p pinned
	if repin {
		if old != nil {
			discard(old)
		}
		var err error
		if p, err = pin(ctx, s.c.pool); err != nil {
			return nil, 0, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		if p.conn != nil {
			discard(p.conn)
		}
		return nil, 0, errSessionClosed
	}
	if repin {
		s.set(p)
	}
	s.running = true
	s.gen++
	s.done = make(chan struct{})
	return s.conn, s.gen, nil
}

func (s *session) end() {
	s.mu.Lock()
	s.running = false
	close(s.done)
	s.mu.Unlock()
}

// watch cancels the statement when ctx is done while it runs; the returned func stops it. The
// driver would close the connection on a cancelled context, losing the session and leaving the
// query on the server, so statements run on a context that never cancels.
func (s *session) watch(ctx context.Context) (stop func()) {
	quit, exited := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-ctx.Done():
			s.Cancel()
		case <-quit:
		}
	}()
	return func() {
		close(quit)
		<-exited
	}
}

// Run runs one statement as typed. A result with columns streams, and the statement keeps
// running (Cancel and ctx reach it) until the result is read to the end or closed; one
// without columns reports ROW_COUNT().
func (s *session) Run(ctx context.Context, stmt string) (db.Result, error) {
	conn, gen, err := s.begin(ctx)
	if err != nil {
		return db.Result{}, err
	}
	stop := s.watch(ctx)
	var once sync.Once
	finish := func() {
		once.Do(func() {
			stop()
			s.end()
		})
	}
	res, err := s.run(ctx, conn, stmt, gen, finish)
	if res.Rows == nil {
		finish()
	}
	return res, err
}

// run sends the statement on a context that never cancels; finish ends the run.
func (s *session) run(ctx context.Context, conn *sql.Conn, stmt string, gen uint64, finish func()) (db.Result, error) {
	bg := context.WithoutCancel(ctx)
	rows, err := conn.QueryContext(bg, stmt)
	if err != nil {
		return db.Result{}, wrapErr(err)
	}
	cols, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return db.Result{}, wrapErr(err)
	}
	if len(cols) > 0 {
		r, err := newRows(rows)
		if err != nil {
			return db.Result{}, err
		}
		sr := &sessionRows{Rows: r, s: s, gen: gen, finish: finish}
		s.mu.Lock()
		s.rows = sr
		s.mu.Unlock()
		return db.Result{Rows: sr}, nil
	}
	for rows.Next() {
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return db.Result{}, wrapErr(err)
	}
	var n int64
	if err := conn.QueryRowContext(bg, "SELECT ROW_COUNT()").Scan(&n); err != nil {
		return db.Result{}, wrapErr(err)
	}
	return db.Result{RowsAffected: max(n, 0)}, nil
}

// sessionRows is a streaming result that ends its run when it is read to the end or closed.
type sessionRows struct {
	db.Rows
	s      *session
	gen    uint64
	finish func()
	ended  atomic.Bool // the driver reached the end of the result or failed
}

// Next returns the next batch; the end of the result or a driver error ends the run, a
// cancelled ctx does not (the result is still open).
func (r *sessionRows) Next(ctx context.Context, n int) ([][]db.Value, error) {
	out, err := r.Rows.Next(ctx, n)
	if err != nil && ctx.Err() == nil {
		r.ended.Store(true)
		r.finish()
	}
	return out, err
}

// Close releases the result. A result not read to the end is killed first, so closing it
// does not read the rest of it from the server; its close error is then the kill's and is
// dropped.
func (r *sessionRows) Close() error {
	if r.ended.Load() {
		err := r.Rows.Close()
		r.finish()
		return err
	}
	r.s.cancel(r.gen)
	_ = r.Rows.Close()
	r.finish()
	return nil
}

// Cancel kills the running statement, or the result it is still streaming; if it has not
// ended a second later the connection is closed and the next Run pins a new one.
func (s *session) Cancel() {
	s.mu.Lock()
	gen := s.gen
	s.mu.Unlock()
	s.cancel(gen)
}

// cancel kills run gen when it is still running.
func (s *session) cancel(gen uint64) {
	s.killMu.Lock()
	defer s.killMu.Unlock()
	s.mu.Lock()
	if !s.running || s.closed || s.gen != gen {
		s.mu.Unlock()
		return
	}
	id := s.id
	s.mu.Unlock()
	s.kill(id)
	time.AfterFunc(killGrace, func() { s.breakRun(gen) })
}

// kill sends KILL QUERY for the connection id, an integer read from the server.
func (s *session) kill(id int64) {
	ctx, cancel := context.WithTimeout(context.Background(), cancelTimeout)
	defer cancel()
	_, _ = s.c.pool.ExecContext(ctx, "KILL QUERY "+strconv.FormatInt(id, 10)) // #nosec G202 -- id is an int64
}

// breakRun closes the connection when run gen is still going.
func (s *session) breakRun(gen uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || s.gen != gen || s.closed {
		return
	}
	s.broken = true
	if s.raw != nil {
		_ = s.raw.Close()
	}
}

// Close kills what runs and discards the connection; later calls return nil.
func (s *session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	running, done, id := s.running, s.done, s.id
	s.mu.Unlock()
	if running {
		s.kill(id)
		select {
		case <-done:
		case <-time.After(killGrace):
		}
	}
	// Closing the driver connection first makes an open result set and a stuck read fail fast
	// instead of draining the rest of the result.
	s.mu.Lock()
	rows, conn, raw := s.rows, s.conn, s.raw
	s.mu.Unlock()
	if raw != nil {
		_ = raw.Close()
	}
	if rows != nil {
		_ = rows.Close()
	}
	if conn != nil {
		discard(conn)
	}
	return nil
}
