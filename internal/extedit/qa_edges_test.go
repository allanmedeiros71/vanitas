package extedit

import (
	"context"
	"os"
	"testing"
	"time"
)

// A result replaced by a directory is reported at once and kept, as a FIFO is (S-05-05).
func TestFinishReportsADirectoryAtOnce(t *testing.T) {
	t.Parallel()
	path := prepared(t, "SELECT 1")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	done := make(chan Result, 1)
	go func() { done <- Finish(context.Background(), path, "SELECT 1", nil) }()
	select {
	case res := <-done:
		if res.Err == nil || res.Kept != path || res.Changed || res.Text != "" {
			t.Errorf("%+v", res)
		}
	case <-time.After(time.Second):
		t.Fatal("blocked on the directory")
	}
}
