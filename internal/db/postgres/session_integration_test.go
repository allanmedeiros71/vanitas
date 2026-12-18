//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
)

func openSession(t *testing.T, c db.Conn, database string) db.Session {
	t.Helper()
	s, err := c.(db.SessionOpener).OpenSession(context.Background(), database)
	if err != nil {
		t.Fatalf("open session: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sessionScalar(t *testing.T, s db.Session, stmt string) string {
	t.Helper()
	res, err := s.Run(context.Background(), stmt)
	if err != nil || res.Rows == nil {
		t.Fatalf("run %q: %+v %v", stmt, res, err)
	}
	rows := readAll(t, res.Rows, 10)
	_ = res.Rows.Close()
	if len(rows) != 1 {
		t.Fatalf("run %q: %d rows", stmt, len(rows))
	}
	return rows[0][0].Text
}

// waitGone fails when a statement with this text is still running 2 s from now.
func waitGone(t *testing.T, c db.Conn, text string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		n := activeCount(t, c, text)
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d statements %q still active on the server", n, text)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func activeCount(t *testing.T, c db.Conn, text string) int {
	t.Helper()
	r, err := c.Query(context.Background(), "SELECT count(*) FROM pg_stat_activity WHERE state = 'active' AND query = $1", text)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	n, err := strconv.Atoi(readAll(t, r, 1)[0][0].Text)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSessionReadOnly(t *testing.T) {
	ro := open(t, func(c *db.Config) { c.ReadOnly = true })
	s := openSession(t, ro, "")
	_, err := s.Run(context.Background(), "DELETE FROM order_items")
	if err == nil || !strings.Contains(err.Error(), "25006") || !strings.HasPrefix(err.Error(), "postgres: ") {
		t.Fatalf("read-only DELETE error = %v", err)
	}
	if got := sessionScalar(t, openSession(t, open(t, nil), ""), "SELECT count(*) FROM order_items"); got != "600" {
		t.Errorf("order_items = %s, want 600", got)
	}
}

func TestSessionKeepsState(t *testing.T) {
	s := openSession(t, open(t, nil), "")
	if res, err := s.Run(context.Background(), "SET application_name = 'vanitas-tab'"); err != nil || res.Rows != nil {
		t.Fatalf("set: %+v %v", res, err)
	}
	if got := sessionScalar(t, s, "SELECT current_setting('application_name')"); got != "vanitas-tab" {
		t.Errorf("application_name = %q", got)
	}
}

func TestSessionRowsOrAffected(t *testing.T) {
	ctx := context.Background()
	s := openSession(t, open(t, nil), "")
	res, err := s.Run(ctx, "UPDATE users SET balance = balance WHERE id <= 3")
	if err != nil || res.Rows != nil || res.RowsAffected != 3 {
		t.Fatalf("update: %+v %v", res, err)
	}
	res, err = s.Run(ctx, "CREATE TABLE t_tmp (id int)")
	if err != nil || res.Rows != nil || res.RowsAffected != 0 {
		t.Fatalf("create: %+v %v", res, err)
	}
	if _, err := s.Run(ctx, "DROP TABLE t_tmp"); err != nil {
		t.Fatal(err)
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
	s := openSession(t, open(t, nil), "")
	_, err := s.Run(context.Background(), "SELECT * FROM no_such_table")
	if err == nil || !strings.Contains(err.Error(), "42P01") || !strings.HasPrefix(err.Error(), "postgres: ") {
		t.Errorf("error = %v", err)
	}
	if got := sessionScalar(t, s, "SELECT 1"); got != "1" {
		t.Errorf("after error SELECT 1 = %s", got)
	}
}

func TestSessionCancel(t *testing.T) {
	c := open(t, nil)
	s := openSession(t, c, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type outcome struct {
		err error
		at  time.Time
	}
	out := make(chan outcome, 1)
	go func() {
		res, err := s.Run(ctx, "SELECT pg_sleep(30)")
		if err == nil && res.Rows != nil {
			_, err = res.Rows.Next(ctx, 1)
			_ = res.Rows.Close()
		}
		out <- outcome{err, time.Now()}
	}()
	time.Sleep(500 * time.Millisecond)
	start := time.Now()
	cancel()
	s.Cancel()
	select {
	case o := <-out:
		if o.err == nil {
			t.Error("cancelled statement reported no error")
		}
		if d := o.at.Sub(start); d > time.Second {
			t.Errorf("returned %v after the cancel", d)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after the cancel")
	}
	waitGone(t, c, "SELECT pg_sleep(30)")
	if got := sessionScalar(t, s, "SELECT 1"); got != "1" {
		t.Errorf("after cancel SELECT 1 = %s", got)
	}
}

func TestSessionCancelWithoutContext(t *testing.T) {
	c := open(t, nil)
	s := openSession(t, c, "")
	s.Cancel() // idle: no-op
	errc := make(chan error, 1)
	go func() {
		_, err := s.Run(context.Background(), "SELECT pg_sleep(31)")
		errc <- err
	}()
	time.Sleep(500 * time.Millisecond)
	s.Cancel()
	select {
	case err := <-errc:
		if err == nil || !strings.Contains(err.Error(), "57014") {
			t.Errorf("error = %v, want query_canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after Cancel")
	}
}

// streamStmt sends rows larger than the server's send buffer, one every 0.2 s, so Run returns
// while the statement still runs and the result streams.
const streamStmt = "SELECT repeat('x', 20000) AS pad, pg_sleep(0.2) AS z FROM generate_series(1, 600)"

// startStream runs streamStmt on s and reads its first row.
func startStream(t *testing.T, s db.Session) db.Rows {
	t.Helper()
	res, err := s.Run(context.Background(), streamStmt)
	if err != nil || res.Rows == nil {
		t.Fatalf("run: %+v %v", res, err)
	}
	if b, err := res.Rows.Next(context.Background(), 1); err != nil || len(b) != 1 {
		t.Fatalf("first row: %d %v", len(b), err)
	}
	return res.Rows
}

func TestSessionCancelWhileStreaming(t *testing.T) {
	c := open(t, nil)
	s := openSession(t, c, "")
	rows := startStream(t, s)
	start := time.Now()
	s.Cancel()
	var err error
	for err == nil {
		_, err = rows.Next(context.Background(), 1000)
	}
	if !strings.Contains(err.Error(), "57014") {
		t.Errorf("error = %v, want query_canceled", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("result ended %v after the cancel", d)
	}
	_ = rows.Close()
	waitGone(t, c, streamStmt)
	s.Cancel() // the result ended: no-op
	if got := sessionScalar(t, s, "SELECT 1"); got != "1" {
		t.Errorf("after cancel SELECT 1 = %s", got)
	}
}

func TestSessionCloseWhileStreaming(t *testing.T) {
	c := open(t, nil)
	s, err := c.(db.SessionOpener).OpenSession(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	rows := startStream(t, s)
	start := time.Now()
	if err := s.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("close took %v", d)
	}
	waitGone(t, c, streamStmt)
	_ = rows.Close()
}

func TestSessionClose(t *testing.T) {
	c := open(t, nil)
	s, err := c.(db.SessionOpener).OpenSession(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	errc := make(chan error, 1)
	go func() {
		_, err := s.Run(context.Background(), "SELECT pg_sleep(32)")
		errc <- err
	}()
	time.Sleep(500 * time.Millisecond)
	start := time.Now()
	if err := s.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("close took %v", d)
	}
	waitGone(t, c, "SELECT pg_sleep(32)")
	select {
	case <-errc:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after Close")
	}
	if err := s.Close(); err != nil {
		t.Errorf("second close: %v", err)
	}
	if _, err := s.Run(context.Background(), "SELECT 1"); err == nil || !strings.Contains(err.Error(), "session closed") {
		t.Errorf("run after close = %v", err)
	}
	s.Cancel() // after close: no-op
}

func TestSessionOtherDatabase(t *testing.T) {
	s := openSession(t, open(t, nil), "reports")
	if got := sessionScalar(t, s, "SELECT current_database()"); got != "reports" {
		t.Errorf("database = %q", got)
	}
}

func TestSessionMissingDatabase(t *testing.T) {
	c := open(t, nil)
	s, err := c.(db.SessionOpener).OpenSession(context.Background(), "no_such_db")
	if err == nil {
		_ = s.Close()
		t.Fatal("session opened on a missing database")
	}
	if !strings.HasPrefix(err.Error(), "postgres: ") || !strings.Contains(err.Error(), "3D000") {
		t.Errorf("error = %v", err)
	}
}

func TestSessionAfterConnClose(t *testing.T) {
	c := open(t, nil)
	_ = c.Close()
	if _, err := c.(db.SessionOpener).OpenSession(context.Background(), ""); err == nil {
		t.Error("session opened on a closed connection")
	}
}
