//go:build integration

package mysql_test

import (
	"context"
	"testing"
	"time"
)

// TestSessionStopReturnsWithinOneSecond checks S-04-07 with the bound of the spec: control
// comes back within 1 s of the stop call, measured from the stop itself.
func TestSessionStopReturnsWithinOneSecond(t *testing.T) {
	eachServer(t, func(t *testing.T, srv server) {
		t.Run("session cancel", func(t *testing.T) {
			c := open(t, srv, nil)
			s := openSession(t, c)
			res, err := s.Run(context.Background(), streamStmt)
			if err != nil || res.Rows == nil {
				t.Fatalf("run: %+v %v", res, err)
			}
			if _, err := res.Rows.Next(context.Background(), 1); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			s.Cancel()
			_, _ = res.Rows.Next(context.Background(), 1000)
			if d := time.Since(start); d > time.Second {
				t.Errorf("Cancel: control back after %v, want < 1s", d)
			}
			_ = res.Rows.Close()
			waitGone(t, c, streamStmt)
		})
		t.Run("context cancel", func(t *testing.T) {
			c := open(t, srv, nil)
			s := openSession(t, c)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			res, err := s.Run(ctx, streamStmt)
			if err != nil || res.Rows == nil {
				t.Fatalf("run: %+v %v", res, err)
			}
			if _, err := res.Rows.Next(context.Background(), 1); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			cancel()
			_, _ = res.Rows.Next(context.Background(), 1000)
			if d := time.Since(start); d > time.Second {
				t.Errorf("ctx cancel: control back after %v, want < 1s", d)
			}
			_ = res.Rows.Close()
			waitGone(t, c, streamStmt)
		})
	})
}
