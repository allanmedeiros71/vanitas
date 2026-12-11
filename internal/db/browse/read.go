package browse

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
)

// run executes the single statement sql in a read-only transaction on the database that
// holds the object and hands its rows to read. The transaction is always rolled back: a
// read-only transaction has nothing to commit.
func run(ctx context.Context, c db.Conn, q Query, sql string, read func(db.Rows) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	var tx db.Tx
	if m, ok := c.(db.MultiDatabaseConn); ok {
		tx, err = m.BeginTxIn(ctx, q.Object.Database, true)
	} else {
		tx, err = c.BeginTx(ctx, true)
	}
	if err != nil {
		return withCtx(ctx, err)
	}
	defer func() {
		if rerr := tx.Rollback(); rerr != nil && err == nil {
			err = rerr
		}
	}()
	rows, err := tx.Query(ctx, sql)
	if err != nil {
		return withCtx(ctx, err)
	}
	defer func() { _ = rows.Close() }()
	return withCtx(ctx, read(rows))
}

// withCtx makes a failure caused by a cancelled context match context.Canceled even when the
// driver's error does not.
func withCtx(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if cerr := ctx.Err(); cerr != nil && !errors.Is(err, cerr) {
		return fmt.Errorf("%w: %w", err, cerr)
	}
	return err
}

// filtered reports whether q carries a WHERE clause (a blank filter is dropped).
func filtered(q Query) bool { return whereClause(q.Where) != "" }

// ReadPage reads one page of q and returns its columns and at most q.Limit rows.
func ReadPage(ctx context.Context, c db.Conn, d dialect.Dialect, q Query) ([]db.Column, [][]db.Value, error) {
	var (
		cols []db.Column
		out  [][]db.Value
	)
	if q.Limit <= 0 || q.Offset < 0 {
		return nil, nil, errors.New("browse: limit must be positive and offset not negative")
	}
	err := run(ctx, c, q, PageSQL(d, q), func(rows db.Rows) error {
		cols = rows.Columns()
		for len(out) < q.Limit {
			batch, err := rows.Next(ctx, q.Limit-len(out))
			out = append(out, batch...)
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	slog.Debug("browse read", "object", q.Object.String(), "rows", len(out), "filtered", filtered(q))
	return cols, out, nil
}

// Count returns the number of rows of q that match its filter.
func Count(ctx context.Context, c db.Conn, d dialect.Dialect, q Query) (int64, error) {
	var n int64
	err := run(ctx, c, q, CountSQL(d, q), func(rows db.Rows) error {
		batch, err := rows.Next(ctx, 1)
		if err != nil {
			return err
		}
		if len(batch) != 1 || len(batch[0]) != 1 {
			return errors.New("count: unexpected result shape")
		}
		n, err = strconv.ParseInt(batch[0][0].Text, 10, 64)
		return err
	})
	if err != nil {
		return 0, err
	}
	slog.Debug("browse read", "object", q.Object.String(), "rows", n, "filtered", filtered(q))
	return n, nil
}
