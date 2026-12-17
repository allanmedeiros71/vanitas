//go:build integration

package mysql_test

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/mysql"
)

func openSession(t *testing.T, c db.Conn) db.Session {
	t.Helper()
	s, err := c.(db.SessionOpener).OpenSession(context.Background(), "")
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

// waitGone fails when a statement with this text is still on the processlist 2 s from now.
func waitGone(t *testing.T, c db.Conn, text string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		n, err := strconv.Atoi(scalar(t, c, "SELECT count(*) FROM information_schema.processlist WHERE info = ?", text))
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d statements %q still on the server", n, text)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestSessionReadOnly(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		ro := open(t, srv, func(c *db.Config) { c.ReadOnly = true })
		s := openSession(t, ro)
		_, err := s.Run(context.Background(), "DELETE FROM order_items")
		if err == nil || !strings.Contains(err.Error(), "1792") || !strings.HasPrefix(err.Error(), "mysql: ") {
			t.Fatalf("read-only DELETE error = %v", err)
		}
		if got := scalar(t, open(t, srv, nil), "SELECT count(*) FROM order_items"); got != "600" {
			t.Errorf("order_items = %s, want 600", got)
		}
	})
}

func TestSessionKeepsState(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		s := openSession(t, open(t, srv, nil))
		if res, err := s.Run(context.Background(), "SET @x = 41"); err != nil || res.Rows != nil {
			t.Fatalf("set: %+v %v", res, err)
		}
		if got := sessionScalar(t, s, "SELECT @x + 1"); got != "42" {
			t.Errorf("@x + 1 = %q", got)
		}
	})
}

func TestSessionRowsOrAffected(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		ctx := context.Background()
		s := openSession(t, open(t, srv, nil))
		res, err := s.Run(ctx, "UPDATE users SET balance = balance + 1 WHERE id <= 3")
		if err != nil || res.Rows != nil || res.RowsAffected != 3 {
			t.Fatalf("update: %+v %v", res, err)
		}
		if _, err := s.Run(ctx, "UPDATE users SET balance = balance - 1 WHERE id <= 3"); err != nil {
			t.Fatal(err)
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
	})
}

func TestSessionRunError(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		s := openSession(t, open(t, srv, nil))
		_, err := s.Run(context.Background(), "SELECT * FROM no_such_table")
		if err == nil || !strings.Contains(err.Error(), "1146") || !strings.HasPrefix(err.Error(), "mysql: ") {
			t.Errorf("error = %v", err)
		}
		if got := sessionScalar(t, s, "SELECT 1"); got != "1" {
			t.Errorf("after error SELECT 1 = %s", got)
		}
	})
}

func TestSessionCancel(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		c := open(t, srv, nil)
		s := openSession(t, c)
		if _, err := s.Run(context.Background(), "SET @x = 7"); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		out := make(chan time.Time, 1)
		go func() {
			res, err := s.Run(ctx, "SELECT SLEEP(30)")
			if err == nil && res.Rows != nil {
				_, _ = res.Rows.Next(context.Background(), 1)
				_ = res.Rows.Close()
			}
			out <- time.Now()
		}()
		time.Sleep(500 * time.Millisecond)
		start := time.Now()
		cancel()
		s.Cancel()
		select {
		case at := <-out:
			if d := at.Sub(start); d > time.Second {
				t.Errorf("returned %v after the cancel", d)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Run did not return after the cancel")
		}
		waitGone(t, c, "SELECT SLEEP(30)")
		if got := sessionScalar(t, s, "SELECT @x"); got != "7" {
			t.Errorf("session variable after cancel = %q, want 7 (connection kept)", got)
		}
	})
}

// streamStmt sends rows larger than the server's network buffer, one every 0.2 s, so Run
// returns while the statement still runs and the result streams.
const streamStmt = "SELECT REPEAT('x', 20000) AS pad, SLEEP(0.2) AS z FROM order_items"

func TestSessionCancelWhileStreaming(t *testing.T) {
	cases := []struct {
		name string
		stop func(s db.Session, r db.Rows, cancel context.CancelFunc)
	}{
		{"cancel", func(s db.Session, r db.Rows, _ context.CancelFunc) {
			s.Cancel()
			_, _ = r.Next(context.Background(), 1000)
			_ = r.Close()
		}},
		{"context", func(_ db.Session, r db.Rows, cancel context.CancelFunc) {
			cancel()
			time.Sleep(100 * time.Millisecond) // the watcher kills the statement
			_, _ = r.Next(context.Background(), 1000)
			_ = r.Close()
		}},
		{"close result", func(_ db.Session, r db.Rows, _ context.CancelFunc) {
			_ = r.Close()
		}},
	}
	eachServer(t, func(t *testing.T, srv server) {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				c := open(t, srv, nil)
				s := openSession(t, c)
				if _, err := s.Run(context.Background(), "SET @x = 9"); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				res, err := s.Run(ctx, streamStmt)
				if err != nil || res.Rows == nil {
					t.Fatalf("run: %+v %v", res, err)
				}
				if b, err := res.Rows.Next(context.Background(), 1); err != nil || len(b) != 1 {
					t.Fatalf("first row: %v %v", len(b), err)
				}
				start := time.Now()
				tc.stop(s, res.Rows, cancel)
				if d := time.Since(start); d > time.Second+200*time.Millisecond {
					t.Errorf("result ended %v after the stop", d)
				}
				waitGone(t, c, streamStmt)
				if got := sessionScalar(t, s, "SELECT @x"); got != "9" {
					t.Errorf("session variable after the stop = %q, want 9 (connection kept)", got)
				}
			})
		}
	})
}

func TestSessionCloseWhileStreaming(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		c := open(t, srv, nil)
		s, err := c.(db.SessionOpener).OpenSession(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		res, err := s.Run(context.Background(), streamStmt)
		if err != nil || res.Rows == nil {
			t.Fatalf("run: %+v %v", res, err)
		}
		if _, err := res.Rows.Next(context.Background(), 1); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("close took %v", d)
		}
		waitGone(t, c, streamStmt)
		_ = res.Rows.Close()
	})
}

func TestSessionCancelOnlyContext(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		c := open(t, srv, nil)
		s := openSession(t, c)
		s.Cancel() // idle: no-op
		ctx, cancel := context.WithCancel(context.Background())
		out := make(chan struct{})
		go func() {
			if res, err := s.Run(ctx, "SELECT SLEEP(31)"); err == nil && res.Rows != nil {
				_ = res.Rows.Close() // a killed SLEEP may answer with a row
			}
			close(out)
		}()
		time.Sleep(500 * time.Millisecond)
		start := time.Now()
		cancel() // the session itself kills the statement
		select {
		case <-out:
			if d := time.Since(start); d > time.Second {
				t.Errorf("returned %v after the cancel", d)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Run did not return after the context was cancelled")
		}
		waitGone(t, c, "SELECT SLEEP(31)")
		if got := sessionScalar(t, s, "SELECT 1"); got != "1" {
			t.Errorf("SELECT 1 = %q", got)
		}
	})
}

func TestSessionClose(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		c := open(t, srv, nil)
		s, err := c.(db.SessionOpener).OpenSession(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		out := make(chan struct{})
		go func() {
			if res, err := s.Run(context.Background(), "SELECT SLEEP(32)"); err == nil && res.Rows != nil {
				_ = res.Rows.Close()
			}
			close(out)
		}()
		time.Sleep(500 * time.Millisecond)
		start := time.Now()
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("close took %v", d)
		}
		waitGone(t, c, "SELECT SLEEP(32)")
		select {
		case <-out:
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
	})
}

func TestSessionCancelledOpen(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		c := open(t, srv, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		s, err := c.(db.SessionOpener).OpenSession(ctx, "")
		if err == nil {
			_ = s.Close()
			t.Fatal("session opened with a cancelled context")
		}
		if !errors.Is(err, context.Canceled) || !strings.HasPrefix(err.Error(), "mysql: ") {
			t.Errorf("error = %v", err)
		}
	})
}

func TestSessionBrokenAfterSlowKill(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		c := open(t, srv, nil)
		s := openSession(t, c)
		if _, err := s.Run(context.Background(), "SET @x = 5"); err != nil {
			t.Fatal(err)
		}
		out := make(chan error, 1)
		go func() {
			res, err := s.Run(context.Background(), "SELECT SLEEP(34)")
			if err == nil && res.Rows != nil {
				_, err = res.Rows.Next(context.Background(), 1)
				_ = res.Rows.Close()
			}
			out <- err
		}()
		time.Sleep(500 * time.Millisecond)
		start := time.Now()
		mysql.BreakRun(s) // the watchdog fires: the pinned connection is closed
		select {
		case err := <-out:
			if err == nil {
				t.Error("statement on a closed connection succeeded")
			}
			if d := time.Since(start); d > time.Second {
				t.Errorf("returned %v after the watchdog", d)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Run did not return after the connection was closed")
		}
		// The next run pins a new connection: the session variable is gone.
		if got := sessionScalar(t, s, "SELECT @x IS NULL"); got != "1" {
			t.Errorf("@x after a broken session = %q, want NULL (new connection)", got)
		}
		mysql.BreakRun(s) // nothing runs: no-op
		if got := sessionScalar(t, s, "SELECT 1"); got != "1" {
			t.Errorf("SELECT 1 = %q", got)
		}
	})
}

func TestSessionVariablesStayOutOfPool(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		c := open(t, srv, nil)
		s, err := c.(db.SessionOpener).OpenSession(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Run(context.Background(), "SET @leak = 1"); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if got := scalar(t, c, "SELECT @leak IS NULL"); got != "1" {
			t.Errorf("@leak reached the pool: %q", got)
		}
	})
}
