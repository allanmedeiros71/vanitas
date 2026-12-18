package db

import "context"

// SessionOpener is implemented by connections that open a dedicated session for a query tab.
type SessionOpener interface {
	// OpenSession opens one connection kept for the caller; database "" is the connected
	// database (only PostgreSQL uses another one, D-49; the others ignore it).
	OpenSession(ctx context.Context, database string) (Session, error)
}

// Session runs statements one at a time on its own connection, in autocommit, so SET,
// temporary tables and session variables persist between runs.
type Session interface {
	// Run runs exactly one statement as typed (no arguments). Callers never run two at once.
	Run(ctx context.Context, sql string) (Result, error)
	// Cancel asks the server to stop the running statement; safe when nothing runs.
	Cancel()
	// Close cancels what runs and closes the connection; later calls return nil.
	Close() error
}

// Result is the outcome of one statement: Rows when the driver's result has columns, else
// RowsAffected (0 when the database does not report it).
type Result struct {
	Rows         Rows
	RowsAffected int64
}
