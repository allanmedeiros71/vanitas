package state

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "state.db")
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func TestOpenCreatesSchema(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	ctx := context.Background()
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil || v != SchemaVersion {
		t.Fatalf("user_version = %d, %v", v, err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM sqlite_schema WHERE name IN ('buffers','history','history_conn')").Scan(&n); err != nil || n != 3 {
		t.Fatalf("objects = %d, %v", n, err)
	}
	if err := s.SaveBuffers(ctx, "a", []Buffer{{Title: "query 1"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer func() { _ = s2.Close() }()
	got, err := s2.LoadBuffers(ctx, "a")
	if err != nil || len(got) != 1 {
		t.Fatalf("LoadBuffers after reopen = %v, %v", got, err)
	}
}

func TestOpenNotADatabase(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "state.db")
	content := []byte("not a database")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), path)
	if err == nil {
		_ = s.Close()
		t.Fatal("Open succeeded on a non-database file")
	}
	if !strings.HasPrefix(err.Error(), "state.db:") {
		t.Errorf("error = %q, want prefix state.db:", err)
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil || string(got) != string(content) {
		t.Errorf("file changed: %q, %v", got, rerr)
	}
}

func TestOpenUnknownVersion(t *testing.T) {
	t.Parallel()
	for name, setup := range map[string]string{
		"version 7":              "PRAGMA user_version = 7",
		"version 0 with objects": "CREATE TABLE x (a)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "state.db")
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(setup); err != nil {
				t.Fatal(err)
			}
			_ = db.Close()
			before, _ := os.ReadFile(path)
			_, err = Open(context.Background(), path)
			want := "state.db: unknown schema version 7"
			if name != "version 7" {
				want = "state.db: unknown schema version 0"
			}
			if err == nil || err.Error() != want {
				t.Fatalf("error = %v, want %q", err, want)
			}
			after, _ := os.ReadFile(path)
			if string(before) != string(after) {
				t.Error("file changed")
			}
		})
	}
}

func TestOpenDirError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), filepath.Join(file, "state.db")); err == nil ||
		!strings.HasPrefix(err.Error(), "state.db:") {
		t.Fatalf("error = %v", err)
	}
}

func TestBuffers(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	ctx := context.Background()
	notes := []Buffer{
		{Title: "query 1", Text: "select 1", Line: 0, Col: 8},
		{Title: "query 2", Text: "select\n2", Line: 1, Col: 1, Active: true},
	}
	other := []Buffer{{Title: "query 1", Text: "x"}}
	for conn, b := range map[string][]Buffer{"notes": notes, "other": other} {
		if err := s.SaveBuffers(ctx, conn, b); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.LoadBuffers(ctx, "notes")
	if err != nil || !reflect.DeepEqual(got, notes) {
		t.Fatalf("LoadBuffers = %+v, %v; want %+v", got, err, notes)
	}
	// Saving replaces, it does not append.
	if err := s.SaveBuffers(ctx, "notes", notes[1:]); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.LoadBuffers(ctx, "notes"); !reflect.DeepEqual(got, notes[1:]) {
		t.Errorf("after replace = %+v", got)
	}
	if err := s.SaveBuffers(ctx, "notes", []Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.LoadBuffers(ctx, "notes"); len(got) != 0 {
		t.Errorf("notes = %+v, want none", got)
	}
	if got, _ := s.LoadBuffers(ctx, "other"); !reflect.DeepEqual(got, other) {
		t.Errorf("other = %+v, want %+v", got, other)
	}
}

func TestForgetConnection(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	ctx := context.Background()
	for _, c := range []string{"notes", "other"} {
		if err := s.SaveBuffers(ctx, c, []Buffer{{Title: "query 1"}}); err != nil {
			t.Fatal(err)
		}
		if err := s.AddHistory(ctx, c, Entry{Text: "select 1"}, 10); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ForgetConnection(ctx, "notes"); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.LoadBuffers(ctx, "notes"); len(b) != 0 {
		t.Errorf("notes buffers = %v", b)
	}
	if h, _ := s.History(ctx, "notes"); len(h) != 0 {
		t.Errorf("notes history = %v", h)
	}
	if b, _ := s.LoadBuffers(ctx, "other"); len(b) != 1 {
		t.Errorf("other buffers = %v", b)
	}
	if h, _ := s.History(ctx, "other"); len(h) != 1 {
		t.Errorf("other history = %v", h)
	}
}

func TestRenameConnection(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	ctx := context.Background()
	at := time.UnixMilli(1700000000000)
	bufs := []Buffer{{Title: "query 1", Text: "a"}, {Title: "query 2", Text: "b", Active: true}}
	if err := s.SaveBuffers(ctx, "notes", bufs); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"one", "two"} {
		if err := s.AddHistory(ctx, "notes", Entry{Text: q, StartedAt: at, OK: true}, 10); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := s.History(ctx, "notes")
	if err := s.SaveBuffers(ctx, "other", bufs[:1]); err != nil {
		t.Fatal(err)
	}
	if err := s.AddHistory(ctx, "other", Entry{Text: "o"}, 10); err != nil {
		t.Fatal(err)
	}
	// Stale rows of a former connection called notes2.
	if err := s.SaveBuffers(ctx, "notes2", []Buffer{{Title: "stale"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddHistory(ctx, "notes2", Entry{Text: "stale"}, 10); err != nil {
		t.Fatal(err)
	}

	if err := s.RenameConnection(ctx, "notes", "notes2"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.LoadBuffers(ctx, "notes2"); !reflect.DeepEqual(got, bufs) {
		t.Errorf("notes2 buffers = %+v", got)
	}
	if got, _ := s.History(ctx, "notes2"); !reflect.DeepEqual(got, before) {
		t.Errorf("notes2 history = %+v, want %+v", got, before)
	}
	if b, _ := s.LoadBuffers(ctx, "notes"); len(b) != 0 {
		t.Errorf("notes buffers = %v", b)
	}
	if h, _ := s.History(ctx, "notes"); len(h) != 0 {
		t.Errorf("notes history = %v", h)
	}
	if b, _ := s.LoadBuffers(ctx, "other"); len(b) != 1 {
		t.Errorf("other buffers = %v", b)
	}
	if h, _ := s.History(ctx, "other"); len(h) != 1 {
		t.Errorf("other history = %v", h)
	}

	// Same name: nothing changes.
	if err := s.RenameConnection(ctx, "notes2", "notes2"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.LoadBuffers(ctx, "notes2"); !reflect.DeepEqual(got, bufs) {
		t.Errorf("after same-name rename = %+v", got)
	}
}

func TestClosedStoreErrors(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	ctx := context.Background()
	_ = s.Close()
	if err := s.SaveBuffers(ctx, "a", nil); err == nil {
		t.Error("SaveBuffers on closed store succeeded")
	}
	if _, err := s.LoadBuffers(ctx, "a"); err == nil {
		t.Error("LoadBuffers on closed store succeeded")
	}
	if _, err := s.History(ctx, "a"); err == nil {
		t.Error("History on closed store succeeded")
	}
	if err := s.DeleteHistory(ctx, "a", 1); err == nil {
		t.Error("DeleteHistory on closed store succeeded")
	}
	if err := s.DeleteHistoryOf(ctx, "a"); err == nil {
		t.Error("DeleteHistoryOf on closed store succeeded")
	}
	if err := s.AddHistory(ctx, "a", Entry{}, 1); err == nil {
		t.Error("AddHistory on closed store succeeded")
	}
}
