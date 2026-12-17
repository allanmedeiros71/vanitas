package postgres

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

const (
	// cancelTimeout bounds the cancel request and the close of a session connection.
	cancelTimeout = 2 * time.Second
	// deadlineDelay is how long a cancelled statement may take to answer before the socket
	// is given a deadline: control returns to the caller in under a second (S-04-07).
	deadlineDelay = time.Second
)

var (
	_ db.SessionOpener = (*Conn)(nil)

	errSessionClosed = errors.New("postgres: session closed")
)

// OpenSession opens a standalone connection, never a pool one, so session settings (SET, temp
// tables) never reach the pool. database "" is the connected one (D-49).
func (c *Conn) OpenSession(ctx context.Context, database string) (db.Session, error) {
	if database == "" {
		database = c.initial
	}
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return nil, errClosed
	}
	pc, err := buildConfig(c.cfg, database)
	if err != nil {
		return nil, err
	}
	cc := pc.ConnConfig
	// The default handler only closes the socket and leaves the statement running on the
	// server: ask the server to cancel it instead.
	cc.BuildContextWatcherHandler = func(pg *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: pg, CancelRequestDelay: 0, DeadlineDelay: deadlineDelay}
	}
	conn, err := pgx.ConnectConfig(ctx, cc)
	if err != nil {
		return nil, wrapErr(err, c.cfg.Password == "")
	}
	return &session{conn: conn, busy: make(chan struct{}, 1)}, nil
}

// session is one pinned PostgreSQL connection in autocommit.
type session struct {
	conn *pgx.Conn
	// busy is held by whoever is inside pgx on conn (Run, a result's Next or Close), so Close
	// never closes the connection under a read: pgx connections are not safe for concurrent use.
	busy chan struct{}

	mu      sync.Mutex
	gen     uint64 // counts runs, so a late close of an old result never ends a newer run
	running bool
	closed  bool
}

// begin marks a statement as running and returns its run number, or fails when the session
// is closed.
func (s *session) begin() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errSessionClosed
	}
	s.running = true
	s.gen++
	return s.gen, nil
}

// end marks run gen as finished.
func (s *session) end(gen uint64) {
	s.mu.Lock()
	if s.gen == gen {
		s.running = false
	}
	s.mu.Unlock()
}

// Run runs one statement as typed. A result with columns streams, and the statement keeps
// running (Cancel and Close reach it) until the result is read to the end or closed; one
// without columns is read to the end and reports the rows affected.
func (s *session) Run(ctx context.Context, sql string) (db.Result, error) {
	gen, err := s.begin()
	if err != nil {
		return db.Result{}, err
	}
	end := func() { s.end(gen) }
	s.acquire()
	defer s.release()
	if s.isClosed() {
		end()
		return db.Result{}, errSessionClosed
	}
	// The extended protocol with a describe, never the statement cache, for user SQL; bytea in
	// binary as everywhere else.
	rows, err := s.conn.Query(ctx, sql, pgx.QueryExecModeDescribeExec, resultFormats)
	if err != nil {
		end()
		return db.Result{}, wrapErr(err, false)
	}
	if len(rows.FieldDescriptions()) > 0 {
		r, err := newRows(rows, nil)
		if err != nil {
			end()
			return db.Result{}, err
		}
		return db.Result{Rows: &sessionRows{Rows: r, s: s, end: end}}, nil
	}
	defer end()
	for rows.Next() {
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return db.Result{}, wrapErr(err, false)
	}
	return db.Result{RowsAffected: rows.CommandTag().RowsAffected()}, nil
}

func (s *session) acquire() { s.busy <- struct{}{} }
func (s *session) release() { <-s.busy }

func (s *session) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// sessionRows is a streaming result that ends its run when it is read to the end or closed.
type sessionRows struct {
	db.Rows
	s   *session
	end func()
}

// Next returns the next batch; the end of the result or a driver error ends the run, a
// cancelled ctx does not (the result is still open).
func (r *sessionRows) Next(ctx context.Context, n int) ([][]db.Value, error) {
	r.s.acquire()
	defer r.s.release()
	if r.s.isClosed() {
		r.end()
		return nil, errSessionClosed
	}
	out, err := r.Rows.Next(ctx, n)
	if err != nil && ctx.Err() == nil {
		r.end()
	}
	return out, err
}

// Close releases the result and ends the run; after the session closed, the connection and
// the result are already gone.
func (r *sessionRows) Close() error {
	r.s.acquire()
	defer r.s.release()
	defer r.end()
	if r.s.isClosed() {
		return nil
	}
	return r.Rows.Close()
}

// Cancel asks the server to stop the running statement; it does nothing when none runs.
func (s *session) Cancel() {
	s.mu.Lock()
	running := s.running && !s.closed
	s.mu.Unlock()
	if running {
		s.cancelRequest()
	}
}

func (s *session) cancelRequest() {
	ctx, cancel := context.WithTimeout(context.Background(), cancelTimeout)
	defer cancel()
	_ = s.conn.PgConn().CancelRequest(ctx)
}

// Close cancels what runs and closes the connection; later calls return nil.
func (s *session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	running := s.running
	s.mu.Unlock()
	if running {
		s.cancelRequest()
	}
	// Wait for the cancelled read to return; past the timeout the connection is closed anyway.
	select {
	case s.busy <- struct{}{}:
		defer s.release()
	case <-time.After(cancelTimeout):
	}
	ctx, cancel := context.WithTimeout(context.Background(), cancelTimeout)
	defer cancel()
	return wrapErr(s.conn.Close(ctx), false)
}
