package state

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

// v1DDL is the version 1 schema written out literally, so a change to schemaV1 cannot hide a
// change to what a real version 1 file holds.
const v1DDL = `
CREATE TABLE buffers (conn TEXT NOT NULL, position INTEGER NOT NULL, title TEXT NOT NULL,
  content TEXT NOT NULL, cursor_line INTEGER NOT NULL, cursor_col INTEGER NOT NULL,
  active INTEGER NOT NULL, PRIMARY KEY (conn, position));
CREATE TABLE history (id INTEGER PRIMARY KEY AUTOINCREMENT, conn TEXT NOT NULL,
  text TEXT NOT NULL, started_at INTEGER NOT NULL, duration_ms INTEGER NOT NULL,
  ok INTEGER NOT NULL);
CREATE INDEX history_conn ON history (conn, id);`

// newV1 writes a version 1 state.db with 3 buffers of 2 connections and 5 history rows.
func newV1(t *testing.T, ddl string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	stmts := []string{ddl, "PRAGMA user_version = 1"}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if ddl != v1DDL {
		return path
	}
	for _, q := range []string{
		"INSERT INTO buffers VALUES ('a', 0, 'query 1', 'select 1', 0, 8, 0)",
		"INSERT INTO buffers VALUES ('a', 1, 'query 2', 'select' || char(10) || '2', 1, 1, 1)",
		"INSERT INTO buffers VALUES ('b', 0, 'query 1', 'x', 0, 1, 1)",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 5 {
		conn := "a"
		if i%2 == 1 {
			conn = "b"
		}
		if _, err := db.Exec("INSERT INTO history (conn, text, started_at, duration_ms, ok) VALUES (?, ?, ?, ?, ?)",
			conn, fmt.Sprintf("select %d", i), 1700000000000+i, i, i%2); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// dump returns every row of the table, column by column.
func dump(t *testing.T, db *sql.DB, query string) [][]any {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	cols, _ := rows.Columns()
	var out [][]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out = append(out, vals)
	}
	return out
}

func version(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestMigrateVersion1KeepsEveryRow(t *testing.T) {
	t.Parallel()
	path := newV1(t, v1DDL)
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	buffersBefore := dump(t, raw, "SELECT conn, position, title, content, cursor_line, cursor_col, active FROM buffers ORDER BY 1, 2")
	historyBefore := dump(t, raw, "SELECT * FROM history ORDER BY id")
	_ = raw.Close()
	if len(buffersBefore) != 3 || len(historyBefore) != 5 {
		t.Fatalf("fixture has %d buffers and %d history rows", len(buffersBefore), len(historyBefore))
	}

	for pass := range 2 { // the second Open finds a migrated file and changes nothing
		s, err := Open(context.Background(), path)
		if err != nil {
			t.Fatalf("Open %d: %v", pass, err)
		}
		buffers := dump(t, s.db, "SELECT conn, position, title, content, cursor_line, cursor_col, active FROM buffers ORDER BY 1, 2")
		history := dump(t, s.db, "SELECT * FROM history ORDER BY id")
		paths := dump(t, s.db, "SELECT path FROM buffers")
		_ = s.Close()
		if !reflect.DeepEqual(buffers, buffersBefore) || !reflect.DeepEqual(history, historyBefore) {
			t.Fatalf("pass %d changed rows:\n%v\n%v", pass, buffers, history)
		}
		for _, p := range paths {
			if p[0] != "" {
				t.Fatalf("pass %d: path %v, want empty", pass, p[0])
			}
		}
		if v := version(t, path); v != 2 {
			t.Fatalf("user_version = %d", v)
		}
	}
}

func TestMigratedSchemaEqualsANewFilesSchema(t *testing.T) {
	t.Parallel()
	migrated := newV1(t, v1DDL)
	s, err := Open(context.Background(), migrated)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	fresh, _ := openTemp(t)
	for _, table := range []string{"buffers", "history"} {
		q := fmt.Sprintf("SELECT name, type, \"notnull\", dflt_value, pk FROM pragma_table_info('%s')", table)
		if got, want := dump(t, s.db, q), dump(t, fresh.db, q); !reflect.DeepEqual(got, want) {
			t.Errorf("%s columns differ:\n%v\n%v", table, got, want)
		}
	}
	q := "SELECT name FROM sqlite_schema WHERE type = 'index' ORDER BY 1"
	if got, want := dump(t, s.db, q), dump(t, fresh.db, q); !reflect.DeepEqual(got, want) {
		t.Errorf("indexes differ:\n%v\n%v", got, want)
	}
}

func TestMigrateFailureRollsBack(t *testing.T) {
	t.Parallel()
	// version 1 without the table buffers: the ALTER fails, nothing may change
	path := newV1(t, `
CREATE TABLE history (id INTEGER PRIMARY KEY AUTOINCREMENT, conn TEXT NOT NULL,
  text TEXT NOT NULL, started_at INTEGER NOT NULL, duration_ms INTEGER NOT NULL, ok INTEGER NOT NULL);
INSERT INTO history (conn, text, started_at, duration_ms, ok) VALUES ('a', 'select 1', 1, 1, 1);`)
	if s, err := Open(context.Background(), path); err == nil {
		_ = s.Close()
		t.Fatal("Open succeeded without the table buffers")
	}
	if v := version(t, path); v != 1 {
		t.Fatalf("user_version = %d, want 1", v)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if rows := dump(t, raw, "SELECT text FROM history"); len(rows) != 1 {
		t.Fatalf("history rows = %v", rows)
	}
}

func TestConcurrentOpensMigrateOnce(t *testing.T) {
	t.Parallel()
	for rep := range 10 {
		path := newV1(t, v1DDL)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				s, err := Open(context.Background(), path)
				if err == nil {
					err = s.Close()
				}
				errs[i] = err
			}()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("rep %d: Open %d: %v", rep, i, err)
			}
		}
		s, err := Open(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		b, h := dump(t, s.db, "SELECT 1 FROM buffers"), dump(t, s.db, "SELECT 1 FROM history")
		_ = s.Close()
		if len(b) != 3 || len(h) != 5 {
			t.Fatalf("rep %d: %d buffers, %d history rows", rep, len(b), len(h))
		}
	}
}

func TestVersion3IsRefusedAndLeftAsItWas(t *testing.T) {
	t.Parallel()
	path := newV1(t, v1DDL)
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 3"); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	before, _ := os.ReadFile(path)
	_, err = Open(context.Background(), path)
	if err == nil || err.Error() != "state.db: unknown schema version 3" {
		t.Fatalf("error = %v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("file changed")
	}
}

func TestBufferPathRoundTrip(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	ctx := context.Background()
	bufs := []Buffer{{Title: "report.sql", Text: "a", Path: "/work/report.sql"}, {Title: "query 2", Text: "b", Active: true}}
	if err := s.SaveBuffers(ctx, "notes", bufs); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameConnection(ctx, "notes", "renamed"); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadBuffers(ctx, "renamed")
	if err != nil || !reflect.DeepEqual(got, bufs) {
		t.Fatalf("LoadBuffers = %+v, %v; want %+v", got, err, bufs)
	}
	if err := s.ForgetConnection(ctx, "renamed"); err != nil {
		t.Fatal(err)
	}
	if n := len(dump(t, s.db, "SELECT path FROM buffers")); n != 0 {
		t.Fatalf("%d rows left after ForgetConnection", n)
	}
}
