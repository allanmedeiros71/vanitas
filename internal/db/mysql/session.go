package mysql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strconv"
	"sync"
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
	s := &session{c: c}
	if err := s.pin(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// session is one pinned MySQL connection in autocommit.
type session struct {
	c *Conn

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

// pin takes a connection from the pool and reads its id. The caller holds no lock or holds mu.
func (s *session) pin(ctx context.Context) error {
	conn, err := s.c.pool.Conn(ctx)
	if err != nil {
		return wrapErr(err)
	}
	var id int64
	if err := conn.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&id); err != nil {
		discard(conn)
		return wrapErr(err)
	}
	var raw io.Closer
	_ = conn.Raw(func(dc any) error {
		raw, _ = dc.(io.Closer)
		return nil
	})
	s.conn, s.raw, s.id, s.broken = conn, raw, id, false
	return nil
}

// discard drops conn instead of returning it to the pool, so session variables never reach it.
func discard(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}

// begin marks a statement as running and returns the connection to run it on, pinning a new
// one when the previous was closed after a cancel that did not take.
func (s *session) begin(ctx context.Context) (*sql.Conn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errSessionClosed
	}
	if s.broken || s.conn == nil {
		if s.conn != nil {
			discard(s.conn)
			s.conn, s.raw = nil, nil
		}
		if err := s.pin(ctx); err != nil {
			return nil, err
		}
	}
	s.running = true
	s.gen++
	s.done = make(chan struct{})
	return s.conn, nil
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

// Run runs one statement as typed. A result with columns streams; one without reports
// ROW_COUNT().
func (s *session) Run(ctx context.Context, stmt string) (db.Result, error) {
	conn, err := s.begin(ctx)
	if err != nil {
		return db.Result{}, err
	}
	defer s.end()
	defer s.watch(ctx)()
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
		s.mu.Lock()
		s.rows = r
		s.mu.Unlock()
		return db.Result{Rows: r}, err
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

// Cancel kills the running statement; if it has not returned a second later the connection is
// closed and the next Run pins a new one.
func (s *session) Cancel() {
	s.mu.Lock()
	if !s.running || s.closed {
		s.mu.Unlock()
		return
	}
	gen, id := s.gen, s.id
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
