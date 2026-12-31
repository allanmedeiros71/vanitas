// Package state stores what vanitas keeps between runs in state.db: query buffers and history.
// It never logs, and never stores result rows or error texts.
package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// SchemaVersion is the PRAGMA user_version of the schema this package creates and reads.
const SchemaVersion = 2

const schemaV1 = `
CREATE TABLE buffers (conn TEXT NOT NULL, position INTEGER NOT NULL, title TEXT NOT NULL,
  content TEXT NOT NULL, cursor_line INTEGER NOT NULL, cursor_col INTEGER NOT NULL,
  active INTEGER NOT NULL, PRIMARY KEY (conn, position));
CREATE TABLE history (id INTEGER PRIMARY KEY AUTOINCREMENT, conn TEXT NOT NULL,
  text TEXT NOT NULL, started_at INTEGER NOT NULL, duration_ms INTEGER NOT NULL,
  ok INTEGER NOT NULL);
CREATE INDEX history_conn ON history (conn, id);`

// Store is an open state.db.
type Store struct{ db *sql.DB }

// Buffer is one saved query tab.
type Buffer struct {
	Title     string // "query 2"
	Text      string
	Line, Col int    // cursor, 0-based line and rune column
	Active    bool   // the active (or most recent) query tab
	Path      string // absolute path of the tab's file, "" = none
}

// Open opens the state database at path, creating the directory (0700) and an empty file
// (0600) when they do not exist. An existing file is never chmod'ed, truncated or replaced.
func Open(ctx context.Context, path string) (*Store, error) {
	path = filepath.Clean(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("state.db: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	switch {
	case err == nil:
		if err := f.Close(); err != nil {
			return nil, fmt.Errorf("state.db: %w", err)
		}
	case !errors.Is(err, os.ErrExist):
		return nil, fmt.Errorf("state.db: %w", err)
	}
	u := (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()
	db, err := sql.Open("sqlite", "file:"+u+"?mode=rw&_txlock=immediate&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("state.db: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// migrate checks the schema version and creates the schema in an empty database.
func migrate(ctx context.Context, db *sql.DB) error {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("state.db: %w", err)
	}
	if version == SchemaVersion {
		return nil
	}
	// The version is read again under the write lock: a second process that started together
	// waits for the first one and then finds the file already migrated.
	return inTx(ctx, db, func(tx *sql.Tx) error {
		var version, objects int
		if err := tx.QueryRowContext(ctx,
			"SELECT (SELECT user_version FROM pragma_user_version), count(*) FROM sqlite_schema").Scan(&version, &objects); err != nil {
			return err
		}
		var steps []string
		switch {
		case version == SchemaVersion:
			return nil
		case version == 0 && objects == 0:
			steps = append(steps, schemaV1)
		case version != 1:
			return fmt.Errorf("unknown schema version %d", version)
		}
		// Step 1 -> 2 runs after the empty file got schemaV1, so both end with the same schema.
		steps = append(steps, "ALTER TABLE buffers ADD COLUMN path TEXT NOT NULL DEFAULT ''",
			fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion))
		for _, s := range steps {
			if _, err := tx.ExecContext(ctx, s); err != nil {
				return err
			}
		}
		return nil
	})
}

// inTx runs fn in a transaction, committing when it returns nil.
func inTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("state.db: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("state.db: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("state.db: %w", err)
	}
	return nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// SaveBuffers replaces every buffer of conn, in one transaction; the order is the slice order.
func (s *Store) SaveBuffers(ctx context.Context, conn string, bufs []Buffer) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM buffers WHERE conn = ?", conn); err != nil {
			return err
		}
		for i, b := range bufs {
			active := 0
			if b.Active {
				active = 1
			}
			if _, err := tx.ExecContext(ctx,
				"INSERT INTO buffers (conn, position, title, content, cursor_line, cursor_col, active, path) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
				conn, i, b.Title, b.Text, b.Line, b.Col, active, b.Path); err != nil {
				return err
			}
		}
		return nil
	})
}

// LoadBuffers returns the buffers of conn in saved order.
func (s *Store) LoadBuffers(ctx context.Context, conn string) ([]Buffer, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT title, content, cursor_line, cursor_col, active, path FROM buffers WHERE conn = ? ORDER BY position", conn)
	if err != nil {
		return nil, fmt.Errorf("state.db: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Buffer
	for rows.Next() {
		var b Buffer
		var active int
		if err := rows.Scan(&b.Title, &b.Text, &b.Line, &b.Col, &active, &b.Path); err != nil {
			return nil, fmt.Errorf("state.db: %w", err)
		}
		b.Active = active != 0
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("state.db: %w", err)
	}
	return out, nil
}

// ForgetConnection deletes the buffers and the history of conn.
func (s *Store) ForgetConnection(ctx context.Context, conn string) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, q := range []string{"DELETE FROM buffers WHERE conn = ?", "DELETE FROM history WHERE conn = ?"} {
			if _, err := tx.ExecContext(ctx, q, conn); err != nil {
				return err
			}
		}
		return nil
	})
}

// RenameConnection moves the buffers and the history of oldName to newName, replacing any
// rows already under newName (they belong to a former connection of that name).
func (s *Store) RenameConnection(ctx context.Context, oldName, newName string) error {
	if oldName == newName {
		return nil
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"DELETE FROM buffers WHERE conn = ?", []any{newName}},
			{"DELETE FROM history WHERE conn = ?", []any{newName}},
			{"UPDATE buffers SET conn = ? WHERE conn = ?", []any{newName, oldName}},
			{"UPDATE history SET conn = ? WHERE conn = ?", []any{newName, oldName}},
		} {
			if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
}
