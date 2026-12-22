//go:build unix

package cli

import (
	"syscall"
	"testing"
	"time"
)

type fakeProgram struct{ quit chan struct{} }

func (f fakeProgram) Quit() { close(f.quit) }

func TestHangupQuitsTheProgram(t *testing.T) {
	p := fakeProgram{quit: make(chan struct{})}
	stop := quitOnHangup(p)
	defer stop()
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.quit:
	case <-time.After(2 * time.Second):
		t.Fatal("SIGHUP did not quit the program")
	}
}

func TestStoppedWatcherIgnoresHangup(t *testing.T) {
	p := fakeProgram{quit: make(chan struct{})}
	quitOnHangup(p)()
	// another watcher keeps the signal handled, so the test process survives the signal
	other := fakeProgram{quit: make(chan struct{})}
	defer quitOnHangup(other)()
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case <-other.quit:
	case <-time.After(2 * time.Second):
		t.Fatal("the active watcher did not quit")
	}
	select {
	case <-p.quit:
		t.Fatal("a stopped watcher quit the program")
	default:
	}
}
