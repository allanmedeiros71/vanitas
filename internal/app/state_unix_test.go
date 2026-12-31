//go:build unix

package app

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/allanmedeiros71/vanitas/internal/state"
)

// A saved path that is now a FIFO must not block the start: the file is never opened.
func TestARestoredPathThatIsAFIFODoesNotBlock(t *testing.T) {
	t.Parallel()
	fifo := filepath.Join(t.TempDir(), "pipe.sql")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	done := make(chan *Model, 1)
	go func() {
		m := startedWithState(t, tabTarget("st-fifo", ""), []state.Buffer{
			{Title: "query 1", Text: "select 'kept'", Path: fifo, Active: true},
		})
		done <- &m
	}()
	select {
	case m := <-done:
		titles, _ := m.Tabs()
		if text, _ := m.EditorText(); len(titles) != 1 || titles[0] != "pipe.sql" || text != "select 'kept'" {
			t.Fatalf("tabs %v text %q", titles, text)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the start blocked on the FIFO")
	}
}
