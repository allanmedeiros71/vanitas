package sqlite

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func openSession(t *testing.T, c *Conn) db.Session {
	t.Helper()
	s, err := c.OpenSession(context.Background(), "")
	if err != nil {
		t.Fatalf("open session: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sessionScalar(t *testing.T, s db.Session, stmt string) string {
	t.Helper()
	res, err := s.Run(context.Background(), stmt)
	if err != nil {
		t.Fatalf("run %q: %v", stmt, err)
	}
	if res.Rows == nil {
		t.Fatalf("run %q: no rows", stmt)
	}
	defer func() { _ = res.Rows.Close() }()
	b, err := res.Rows.Next(context.Background(), 10)
	if err != nil || len(b) != 1 {
		t.Fatalf("next %q: %v %v", stmt, b, err)
	}
	return b[0][0].Text
}

func TestSessionReadOnlyRefusesWrites(t *testing.T) {
	t.Parallel()
	c := openSeed(t, true)
	s := openSession(t, c)
	_, err := s.Run(context.Background(), "DELETE FROM teams")
	if err == nil || !strings.Contains(err.Error(), "readonly") || !strings.HasPrefix(err.Error(), "sqlite: ") {
		t.Fatalf("read-only DELETE error = %v", err)
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("teams = %s, want 5", got)
	}
}

func TestSessionKeepsState(t *testing.T) {
	t.Parallel()
	s := openSession(t, openSeed(t, false))
	res, err := s.Run(context.Background(), "CREATE TEMP TABLE scratch (x INTEGER)")
	if err != nil || res.Rows != nil {
		t.Fatalf("create temp: %+v %v", res, err)
	}
	if got := sessionScalar(t, s, "SELECT count(*) FROM scratch"); got != "0" {
		t.Errorf("scratch count = %s", got)
	}
}

func TestSessionRowsOrAffected(t *testing.T) {
	t.Parallel()
	s := openSession(t, openSeed(t, false))
	ctx := context.Background()
	res, err := s.Run(ctx, "CREATE TABLE notes (n INTEGER)")
	if err != nil || res.Rows != nil || res.RowsAffected != 0 {
		t.Fatalf("create: %+v %v", res, err)
	}
	res, err = s.Run(ctx, "INSERT INTO notes VALUES (1), (2)")
	if err != nil || res.Rows != nil || res.RowsAffected != 2 {
		t.Fatalf("insert: %+v %v", res, err)
	}
	res, err = s.Run(ctx, "SELECT id FROM teams ORDER BY id")
	if err != nil || res.Rows == nil {
		t.Fatalf("select: %+v %v", res, err)
	}
	defer func() { _ = res.Rows.Close() }()
	var sizes []int
	for {
		b, err := res.Rows.Next(ctx, 3)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, len(b))
	}
	if len(sizes) != 2 || sizes[0] != 3 || sizes[1] != 2 {
		t.Errorf("batches = %v, want [3 2]", sizes)
	}
}

func TestSessionRunError(t *testing.T) {
	t.Parallel()
	s := openSession(t, openSeed(t, false))
	_, err := s.Run(context.Background(), "SELECT * FROM no_such_table")
	if err == nil || !strings.HasPrefix(err.Error(), "sqlite: ") || !strings.Contains(err.Error(), "no such table") {
		t.Errorf("error = %v", err)
	}
	if _, err := s.Run(context.Background(), "INSERT INTO no_such_table VALUES (1)"); err == nil {
		t.Error("insert into a missing table succeeded")
	}
}

func TestSessionStepError(t *testing.T) {
	t.Parallel()
	s := openSession(t, openSeed(t, false))
	ctx := context.Background()
	if _, err := s.Run(ctx, "CREATE TABLE uniq (n INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	res, err := s.Run(ctx, "INSERT INTO uniq VALUES (1), (1)")
	if err == nil || !strings.HasPrefix(err.Error(), "sqlite: ") || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("duplicate insert = %+v %v", res, err)
	}
	if got := sessionScalar(t, s, "SELECT count(*) FROM uniq"); got != "0" {
		t.Errorf("uniq = %s, want 0 (statement rolled back)", got)
	}
}

func TestSessionCancelledContext(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if s, err := c.OpenSession(ctx, ""); err == nil || !errors.Is(err, context.Canceled) || !strings.HasPrefix(err.Error(), "sqlite: ") {
		if s != nil {
			_ = s.Close()
		}
		t.Fatalf("open with a cancelled context = %v", err)
	}
	s := openSession(t, c)
	if _, err := s.Run(ctx, "SELECT 1"); err == nil || !errors.Is(err, context.Canceled) || !strings.HasPrefix(err.Error(), "sqlite: ") {
		t.Errorf("run with a cancelled context = %v", err)
	}
	if got := sessionScalar(t, s, "SELECT 2"); got != "2" {
		t.Errorf("after a cancelled run SELECT 2 = %s", got)
	}
}

func TestSessionCancelByContext(t *testing.T) {
	t.Parallel()
	s := openSession(t, openSeed(t, false))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	start := time.Now()
	res, err := s.Run(ctx, "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM c) SELECT count(*) FROM c")
	if err == nil {
		_, err = res.Rows.Next(ctx, 1)
		_ = res.Rows.Close()
	}
	if err == nil {
		t.Fatal("endless statement finished")
	}
	if d := time.Since(start); d > 1300*time.Millisecond {
		t.Errorf("returned %v after start, want within 1 s of the cancel", d)
	}
	s.Cancel() // no-op, must not panic
	if got := sessionScalar(t, s, "SELECT 1"); got != "1" {
		t.Errorf("after cancel SELECT 1 = %s", got)
	}
}

func TestSessionAndTableReadTogether(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	s := openSession(t, c)
	res, err := s.Run(context.Background(), "SELECT id FROM teams ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Rows.Close() }()
	if _, err := res.Rows.Next(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, c, "SELECT count(*) FROM teams"); got != "5" {
		t.Errorf("table read while the session reads = %s", got)
	}
}

// closeWithin fails when s.Close does not return within d.
func closeWithin(t *testing.T, s db.Session, d time.Duration) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("close: %v", err)
		}
	case <-time.After(d):
		t.Fatalf("Close did not return within %v", d)
	}
}

func TestSessionCloseWithOpenResult(t *testing.T) {
	t.Parallel()
	s, err := openSeed(t, false).OpenSession(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Run(context.Background(), "SELECT id FROM teams ORDER BY id")
	if err != nil || res.Rows == nil {
		t.Fatalf("run: %+v %v", res, err)
	}
	if _, err := res.Rows.Next(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	closeWithin(t, s, time.Second)
	if b, err := res.Rows.Next(context.Background(), 10); err == nil {
		t.Errorf("result still reads after Close: %d rows", len(b))
	}
	_ = res.Rows.Close()
}

func TestSessionCloseWhileRunning(t *testing.T) {
	t.Parallel()
	s, err := openSeed(t, false).OpenSession(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	errc := make(chan error, 1)
	go func() {
		_, err := s.Run(context.Background(), "CREATE TABLE endless AS WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM c) SELECT x FROM c")
		errc <- err
	}()
	time.Sleep(300 * time.Millisecond)
	closeWithin(t, s, time.Second)
	select {
	case err := <-errc:
		if err == nil {
			t.Error("endless statement finished")
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not return after Close")
	}
}

func TestSessionClose(t *testing.T) {
	t.Parallel()
	c := openSeed(t, false)
	s, err := c.OpenSession(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err := s.Run(context.Background(), "SELECT 1"); err == nil || !strings.Contains(err.Error(), "session closed") {
		t.Errorf("run after close = %v", err)
	}
}
