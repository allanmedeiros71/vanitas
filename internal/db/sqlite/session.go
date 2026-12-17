package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"sync"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

var (
	_ db.SessionOpener = (*Conn)(nil)

	errSessionClosed = errors.New("sqlite: session closed")
)

// OpenSession opens a handle of its own for the session, because the connection's handle has a
// single connection that serves the explorer and table reads. database is ignored.
func (c *Conn) OpenSession(ctx context.Context, _ string) (db.Session, error) {
	handle, err := sql.Open("sqlite", dsn(c.path, c.readOnly)+"&_pragma="+url.QueryEscape(fmt.Sprintf("busy_timeout(%d)", roBusyTimeoutMS)))
	if err != nil {
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	handle.SetMaxOpenConns(1)
	conn, err := handle.Conn(ctx)
	if err != nil {
		_ = handle.Close()
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	return &session{db: handle, conn: conn}, nil
}

// session is one pinned SQLite connection in autocommit.
type session struct {
	db   *sql.DB
	conn *sql.Conn

	mu     sync.Mutex
	closed bool
}

func (s *session) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// totalChanges is the number of rows changed since the connection opened.
func (s *session) totalChanges(ctx context.Context) (int64, error) {
	var n int64
	if err := s.conn.QueryRowContext(ctx, "SELECT total_changes()").Scan(&n); err != nil {
		return 0, fmt.Errorf("sqlite: %w", err)
	}
	return n, nil
}

// Run runs one statement as typed. A result with columns streams; one without is stepped to
// the end and reports the rows it changed.
func (s *session) Run(ctx context.Context, stmt string) (db.Result, error) {
	if s.isClosed() {
		return db.Result{}, errSessionClosed
	}
	before, err := s.totalChanges(ctx)
	if err != nil {
		return db.Result{}, err
	}
	rows, err := s.conn.QueryContext(ctx, stmt)
	if err != nil {
		return db.Result{}, fmt.Errorf("sqlite: %w", err)
	}
	cols, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return db.Result{}, fmt.Errorf("sqlite: %w", err)
	}
	if len(cols) > 0 {
		r, err := newRows(rows, nil)
		return db.Result{Rows: r}, err
	}
	// The engine runs the statement while stepping.
	for rows.Next() {
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return db.Result{}, fmt.Errorf("sqlite: %w", err)
	}
	after, err := s.totalChanges(context.WithoutCancel(ctx))
	if err != nil {
		return db.Result{}, err
	}
	return db.Result{RowsAffected: after - before}, nil
}

// Cancel does nothing: the engine interrupts a statement when its context is cancelled.
func (s *session) Cancel() {}

// Close closes the connection and the handle; later calls return nil.
func (s *session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	err := s.conn.Close()
	if herr := s.db.Close(); herr != nil && err == nil {
		err = herr
	}
	if err != nil {
		return fmt.Errorf("sqlite: %w", err)
	}
	return nil
}
