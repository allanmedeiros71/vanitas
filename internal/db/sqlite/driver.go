// Package sqlite implements db.Driver for existing SQLite 3.35+ files with the pure-Go
// modernc.org/sqlite engine.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	msqlite "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

func init() { db.Register("sqlite", Driver{}) }

// Driver opens SQLite files.
type Driver struct{}

// Name returns "sqlite".
func (Driver) Name() string { return "sqlite" }

// Dialect returns the SQLite dialect.
func (Driver) Dialect() dialect.Dialect { return dialect.SQLite() }

// Open opens the existing file cfg.Path. It never creates a file (D-28): a missing path is an
// error. A read-only config opens the file with mode=ro and query_only, so writes fail.
func (Driver) Open(ctx context.Context, cfg db.Config) (db.Conn, error) {
	path := cfg.Path
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("sqlite: file not found: %s", path)
	}
	if err != nil {
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	if st.IsDir() {
		return nil, fmt.Errorf("sqlite: not a file: %s", path)
	}
	sdb, err := sql.Open("sqlite", dsn(path, cfg.ReadOnly))
	if err != nil {
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	sdb.SetMaxOpenConns(1)
	// Read-only transactions run on a dedicated handle opened with mode=ro, whose connection
	// gets the readOnlyPolicy authorizer in BeginTx. It is separate even for a read-only config
	// so the policy never restricts the connection's own Query and Exec.
	ro, err := sql.Open("sqlite", roDSN(path))
	if err != nil {
		_ = sdb.Close()
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	ro.SetMaxOpenConns(1)
	c := &Conn{db: sdb, ro: ro, readOnly: cfg.ReadOnly, path: path}
	if err := c.init(ctx, path); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

// dsn builds the modernc URI: the path is percent-encoded so spaces, '?' and '#' survive, and
// mode=rw (never rwc) keeps SQLite itself from creating the file.
func dsn(path string, readOnly bool) string {
	q := url.Values{}
	q.Set("mode", "rw")
	q.Add("_pragma", "foreign_keys(1)")
	if readOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	}
	return "file:" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath() + "?" + q.Encode()
}

// roBusyTimeoutMS is how long a table read waits for a lock held by a commit on the write
// handle (or another process) before failing with "database is locked".
const roBusyTimeoutMS = 5000

// roDSN is the read-only DSN of the handle that serves read-only transactions.
func roDSN(path string) string {
	return dsn(path, true) + "&_pragma=" + url.QueryEscape(fmt.Sprintf("busy_timeout(%d)", roBusyTimeoutMS))
}

// readOnlyPolicy is the authorizer of the read-only transaction handle. modernc runs every
// statement of a multi-statement text, and mode=ro covers only the main file: ATTACH opens
// files with the connection's read-write|create flags, and PRAGMA or CREATE TEMP change state
// that outlives the transaction on the pooled connection. The engine therefore refuses, at
// prepare time, everything but reading: SELECT, column reads, functions, recursive CTEs,
// BEGIN/COMMIT/ROLLBACK, and PRAGMA without a value (a query such as PRAGMA query_only).
func readOnlyPolicy(action msqlite.AuthorizerActionCode, _, arg2, _, _ string) msqlite.AuthorizerReturnCode {
	switch action {
	case msqlite.AuthSelect, msqlite.AuthRead, msqlite.AuthFunction, msqlite.AuthRecursive, msqlite.AuthTransaction:
		return msqlite.AuthorizerOK
	case msqlite.AuthPragma:
		if arg2 == "" {
			return msqlite.AuthorizerOK
		}
	}
	return msqlite.AuthorizerDeny
}

// restrict installs readOnlyPolicy on the physical connection behind pinned.
func restrict(pinned *sql.Conn) error {
	return pinned.Raw(func(dc any) error {
		r, ok := dc.(msqlite.AuthorizerRegisterer)
		if !ok {
			return fmt.Errorf("sqlite: connection %T has no authorizer", dc)
		}
		return r.RegisterAuthorizer(readOnlyPolicy)
	})
}

// Conn is an open SQLite file.
type Conn struct {
	db       *sql.DB
	ro       *sql.DB // mode=ro handle for read-only transactions, restricted by readOnlyPolicy
	readOnly bool
	path     string // the file, for the handle of each query session
	info     db.ServerInfo
}

func (c *Conn) init(ctx context.Context, path string) error {
	if err := c.db.PingContext(ctx); err != nil {
		return fmt.Errorf("sqlite: %w", err)
	}
	var version string
	if err := c.db.QueryRowContext(ctx, "select sqlite_version()").Scan(&version); err != nil {
		return fmt.Errorf("sqlite: %w", err)
	}
	// SQLite reads the file lazily: touching the schema makes a non-database file fail here.
	var objects int
	if err := c.db.QueryRowContext(ctx, "select count(*) from sqlite_schema").Scan(&objects); err != nil {
		return fmt.Errorf("sqlite: %w", err)
	}
	c.info = db.ServerInfo{
		Product:  "SQLite",
		Version:  version,
		Database: filepath.Base(path),
		ReadOnly: c.readOnly,
	}
	return nil
}

// Query runs a statement and streams its rows.
func (c *Conn) Query(ctx context.Context, query string, args ...any) (db.Rows, error) {
	return newRows(c.db.QueryContext(ctx, query, args...))
}

// Exec runs a statement and reports the affected rows.
func (c *Conn) Exec(ctx context.Context, query string, args ...any) (db.ExecResult, error) {
	return execResult(c.db.ExecContext(ctx, query, args...))
}

// BeginTx starts a transaction on a pinned connection. The engine ignores
// sql.TxOptions.ReadOnly and runs every statement of a multi-statement text, so a read-only
// transaction runs on the mode=ro handle with readOnlyPolicy installed: the engine refuses any
// write, ATTACH, PRAGMA assignment or temp object in the text before running it.
func (c *Conn) BeginTx(ctx context.Context, readOnly bool) (db.Tx, error) {
	handle := c.db
	if readOnly {
		handle = c.ro
	}
	pinned, err := handle.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	if readOnly {
		if err := restrict(pinned); err != nil {
			_ = pinned.Close()
			return nil, fmt.Errorf("sqlite: %w", err)
		}
	}
	t, err := pinned.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly || c.readOnly})
	if err != nil {
		_ = pinned.Close()
		return nil, fmt.Errorf("sqlite: %w", err)
	}
	return &Tx{tx: t, conn: pinned}, nil
}

// Introspector returns the catalog reader of the main database.
func (c *Conn) Introspector() db.Introspector { return introspector{db: c.db} }

// ServerInfo describes the file and the engine version.
func (c *Conn) ServerInfo() db.ServerInfo { return c.info }

// Close closes the file (both handles).
func (c *Conn) Close() error {
	err := c.db.Close()
	if rerr := c.ro.Close(); rerr != nil && err == nil {
		err = rerr
	}
	return err
}

// Tx is a SQLite transaction.
type Tx struct {
	tx   *sql.Tx
	conn *sql.Conn
}

// end releases the pinned connection after Commit or Rollback.
func (t *Tx) end(err error) error {
	if cerr := t.conn.Close(); cerr != nil && err == nil && !errors.Is(cerr, sql.ErrConnDone) {
		err = cerr
	}
	return err
}

// Query runs a statement in the transaction and streams its rows.
func (t *Tx) Query(ctx context.Context, query string, args ...any) (db.Rows, error) {
	return newRows(t.tx.QueryContext(ctx, query, args...))
}

// Exec runs a statement in the transaction and reports the affected rows.
func (t *Tx) Exec(ctx context.Context, query string, args ...any) (db.ExecResult, error) {
	return execResult(t.tx.ExecContext(ctx, query, args...))
}

// Commit commits the transaction.
func (t *Tx) Commit() error { return t.end(t.tx.Commit()) }

// Rollback aborts the transaction.
func (t *Tx) Rollback() error { return t.end(t.tx.Rollback()) }

func execResult(res sql.Result, err error) (db.ExecResult, error) {
	if err != nil {
		return db.ExecResult{}, fmt.Errorf("sqlite: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return db.ExecResult{}, fmt.Errorf("sqlite: %w", err)
	}
	return db.ExecResult{RowsAffected: n}, nil
}
