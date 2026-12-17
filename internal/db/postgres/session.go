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
	return &session{conn: conn}, nil
}

// session is one pinned PostgreSQL connection in autocommit.
type session struct {
	conn *pgx.Conn

	mu      sync.Mutex
	running bool
	closed  bool
}

// begin marks a statement as running, or fails when the session is closed.
func (s *session) begin() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errSessionClosed
	}
	s.running = true
	return nil
}

func (s *session) end() {
	s.mu.Lock()
	s.running = false
	s.mu.Unlock()
}

// Run runs one statement as typed. A result with columns streams; one without is read to the
// end and reports the rows affected.
func (s *session) Run(ctx context.Context, sql string) (db.Result, error) {
	if err := s.begin(); err != nil {
		return db.Result{}, err
	}
	defer s.end()
	// The extended protocol with a describe, never the statement cache, for user SQL; bytea in
	// binary as everywhere else.
	rows, err := s.conn.Query(ctx, sql, pgx.QueryExecModeDescribeExec, resultFormats)
	if err != nil {
		return db.Result{}, wrapErr(err, false)
	}
	if len(rows.FieldDescriptions()) > 0 {
		r, err := newRows(rows, nil)
		return db.Result{Rows: r}, err
	}
	for rows.Next() {
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return db.Result{}, wrapErr(err, false)
	}
	return db.Result{RowsAffected: rows.CommandTag().RowsAffected()}, nil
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
	ctx, cancel := context.WithTimeout(context.Background(), cancelTimeout)
	defer cancel()
	return wrapErr(s.conn.Close(ctx), false)
}
