package state

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Entry is one executed statement: only its text, time, duration and success, never rows or
// error texts.
type Entry struct {
	ID        int64
	Text      string
	StartedAt time.Time     // stored as Unix milliseconds
	Duration  time.Duration // stored as milliseconds
	OK        bool
}

// AddHistory records e for conn and keeps only the newest limit entries of that connection.
// With limit 0 nothing is stored and the connection's history is deleted.
func (s *Store) AddHistory(ctx context.Context, conn string, e Entry, limit int) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if limit > 0 {
			ok := 0
			if e.OK {
				ok = 1
			}
			if _, err := tx.ExecContext(ctx,
				"INSERT INTO history (conn, text, started_at, duration_ms, ok) VALUES (?, ?, ?, ?, ?)",
				conn, e.Text, e.StartedAt.UnixMilli(), e.Duration.Milliseconds(), ok); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx,
			"DELETE FROM history WHERE conn = ? AND id NOT IN (SELECT id FROM history WHERE conn = ? ORDER BY id DESC LIMIT ?)",
			conn, conn, limit)
		return err
	})
}

// History returns the entries of conn, newest first.
func (s *Store) History(ctx context.Context, conn string) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, text, started_at, duration_ms, ok FROM history WHERE conn = ? ORDER BY id DESC", conn)
	if err != nil {
		return nil, fmt.Errorf("state.db: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Entry
	for rows.Next() {
		var e Entry
		var started, dur int64
		var ok int
		if err := rows.Scan(&e.ID, &e.Text, &started, &dur, &ok); err != nil {
			return nil, fmt.Errorf("state.db: %w", err)
		}
		e.StartedAt = time.UnixMilli(started)
		e.Duration = time.Duration(dur) * time.Millisecond
		e.OK = ok != 0
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("state.db: %w", err)
	}
	return out, nil
}

// DeleteHistory removes one entry of conn.
func (s *Store) DeleteHistory(ctx context.Context, conn string, id int64) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM history WHERE conn = ? AND id = ?", conn, id); err != nil {
		return fmt.Errorf("state.db: %w", err)
	}
	return nil
}

// DeleteHistoryOf removes every entry of conn.
func (s *Store) DeleteHistoryOf(ctx context.Context, conn string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM history WHERE conn = ?", conn); err != nil {
		return fmt.Errorf("state.db: %w", err)
	}
	return nil
}
