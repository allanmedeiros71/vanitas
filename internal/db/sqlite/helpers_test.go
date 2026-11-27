package sqlite

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dbtest"
)

// seedPath writes a seeded database file named name in a fresh temp dir.
func seedPath(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	dbtest.SQLiteSeed(t, p)
	return p
}

func openPath(t *testing.T, path string, readOnly bool) *Conn {
	t.Helper()
	c, err := Driver{}.Open(context.Background(), db.Config{Driver: "sqlite", Path: path, ReadOnly: readOnly})
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c.(*Conn)
}

// openSeed opens a fresh seeded copy, running setup statements on it first.
func openSeed(t *testing.T, readOnly bool, setup ...string) *Conn {
	t.Helper()
	p := seedPath(t, "seed.db")
	if len(setup) > 0 {
		rw := openPath(t, p, false)
		for _, s := range setup {
			if _, err := rw.Exec(context.Background(), s); err != nil {
				t.Fatalf("setup %q: %v", s, err)
			}
		}
		_ = rw.Close()
	}
	return openPath(t, p, readOnly)
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (db.Rows, error)
}

// queryAll reads every row of a statement.
func queryAll(t *testing.T, q querier, stmt string, args ...any) [][]db.Value {
	t.Helper()
	r, err := q.Query(context.Background(), stmt, args...)
	if err != nil {
		t.Fatalf("query %q: %v", stmt, err)
	}
	defer func() { _ = r.Close() }()
	var all [][]db.Value
	for {
		batch, err := r.Next(context.Background(), 1000)
		if errors.Is(err, io.EOF) {
			return all
		}
		if err != nil {
			t.Fatalf("next %q: %v", stmt, err)
		}
		all = append(all, batch...)
	}
}

// scalar returns the text of the first cell of the first row.
func scalar(t *testing.T, q querier, stmt string) string {
	t.Helper()
	rows := queryAll(t, q, stmt)
	if len(rows) == 0 {
		t.Fatalf("query %q returned no rows", stmt)
	}
	return rows[0][0].Text
}
