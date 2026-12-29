//go:build unix

package extedit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// recorder writes a script that records its arguments, one per line, and returns its path and
// the record's.
func recorder(t *testing.T) (script, record string) {
	t.Helper()
	dir := t.TempDir()
	script, record = filepath.Join(dir, "editor.sh"), filepath.Join(dir, "args")
	body := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + record + "'\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil { // #nosec G306 -- a test script must be executable
		t.Fatal(err)
	}
	return script, record
}

func TestCommandPassesThePathAsOneArgument(t *testing.T) {
	script, record := recorder(t)
	cwd := t.TempDir()
	t.Chdir(cwd)
	hostile := filepath.Join(t.TempDir(), "a b $(touch pwned) ;x")
	if err := os.Mkdir(hostile, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", hostile)
	path := prepared(t, "SELECT 'text of the buffer'")
	if filepath.Dir(filepath.Dir(path)) != hostile {
		t.Fatalf("path %q is not in %q", path, hostile)
	}
	cmd := Command("'"+script+"' --wait", path)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Clean(record))
	if err != nil || string(got) != "--wait\n"+path+"\n" {
		t.Errorf("arguments %q, %v", got, err)
	}
	for _, dir := range []string{cwd, hostile, filepath.Dir(path)} {
		if _, err := os.Stat(filepath.Join(dir, "pwned")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("pwned appeared in %q: %v", dir, err)
		}
	}
}

func TestPrepareModes(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	path := prepared(t, "SELECT 1")
	for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s: mode %o, want %o", p, got, want)
		}
	}
}

func TestPrepareFailsLeavingNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to any directory")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil { // #nosec G302 -- a directory needs its execute bit
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", dir)
	path, err := Prepare("SELECT 1")
	if !errors.Is(err, os.ErrPermission) || path != "" {
		t.Fatalf("path %q, error %v", path, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("left %v, %v", entries, err)
	}
}

func TestFinishReportsAFIFOAtOnce(t *testing.T) {
	t.Parallel()
	path := prepared(t, "SELECT 1")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan Result, 1)
	go func() { done <- Finish(context.Background(), path, "SELECT 1", nil) }()
	select {
	case res := <-done:
		if res.Err == nil || res.Kept != path {
			t.Errorf("%+v", res)
		}
	case <-time.After(time.Second):
		t.Fatal("blocked on the FIFO")
	}
}
