//go:build unix

package sqlfile

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestReadRefusesDevicesAndFIFOs(t *testing.T) {
	t.Parallel()
	fifo := filepath.Join(t.TempDir(), "pipe.sql")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/dev/zero", fifo} {
		done := make(chan error, 1)
		go func() {
			_, err := Read(context.Background(), path)
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, ErrNotRegular) {
				t.Errorf("%s: %v, want %v", path, err, ErrNotRegular)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s: still reading after 1s", path)
		}
	}
}

func TestReadWithoutPermission(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	p := write(t, []byte("SELECT 1"))
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(context.Background(), p); !errors.Is(err, fs.ErrPermission) || Reason(err) != "permission denied" {
		t.Errorf("err %v", err)
	}
}
