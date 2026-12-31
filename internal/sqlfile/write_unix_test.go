//go:build unix

package sqlfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func noTemp(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
}

func TestWriteNewFileIs0600(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "new.sql")
	if err := Write(context.Background(), p, "SELECT 1\n", false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil || info.Mode().Perm() != 0o600 || readString(t, p) != "SELECT 1\n" {
		t.Errorf("%v %v", info, err)
	}
	noTemp(t, dir)
}

func TestWriteKeepsTheMode(t *testing.T) {
	t.Parallel()
	p := write(t, []byte("old"))
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := Write(context.Background(), p, "new", true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil || info.Mode().Perm() != 0o640 || readString(t, p) != "new" {
		t.Errorf("%v %v", info, err)
	}
}

func TestWriteWithoutOverwriteRefuses(t *testing.T) {
	t.Parallel()
	p := write(t, []byte("old"))
	if err := Write(context.Background(), p, "new", false); !errors.Is(err, ErrExists) {
		t.Errorf("err %v", err)
	}
	if readString(t, p) != "old" {
		t.Error("content changed")
	}
	noTemp(t, filepath.Dir(p))
}

func TestWriteThroughSymlinks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "target.sql")
	l1, l2 := filepath.Join(dir, "l1.sql"), filepath.Join(dir, "l2.sql")
	for _, f := range []func() error{
		func() error { return os.WriteFile(target, []byte("old"), 0o600) },
		func() error { return os.Symlink("target.sql", l1) },
		func() error { return os.Symlink("l1.sql", l2) },
	} {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range []string{l1, l2} {
		if err := Write(context.Background(), l, "via "+filepath.Base(l), true); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Lstat(l); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s is no longer a symlink: %v", l, err)
		}
		if got := readString(t, target); got != "via "+filepath.Base(l) {
			t.Errorf("target %q", got)
		}
	}
	noTemp(t, dir)
}

func TestWriteFailuresKeepTheOldContent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ro := filepath.Join(dir, "ro.sql")
	if err := os.WriteFile(ro, []byte("old"), 0o400); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.sql")
	if err := os.Symlink("missing.sql", broken); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "folder")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		path string
		want string
	}{
		"read-only": {ro, "permission denied"},
		"broken":    {broken, "file not found"},
		"directory": {folder, "is a directory"},
		"no dir":    {filepath.Join(dir, "nowhere", "a.sql"), "directory not found"},
	} {
		err := Write(context.Background(), tc.path, "new", true)
		if err == nil || Reason(err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
	if readString(t, ro) != "old" {
		t.Error("read-only content changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "nowhere")); err == nil {
		t.Error("a directory was created")
	}
	noTemp(t, dir)
}

func TestWriteIntoAFileAsDirectory(t *testing.T) {
	t.Parallel()
	p := write(t, []byte("x"))
	if err := Write(context.Background(), filepath.Join(p, "a.sql"), "t", false); !errors.Is(err, ErrNoDir) {
		t.Errorf("err %v", err)
	}
}

func TestWriteDirectoryWithoutWritePermission(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "a.sql")
	if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	err := Write(context.Background(), p, "new", true)
	if err == nil || Reason(err) != "permission denied" {
		t.Errorf("err %v", err)
	}
	if readString(t, p) != "old" {
		t.Error("content changed")
	}
}

func TestWriteCancelled(t *testing.T) {
	t.Parallel()
	p := write(t, []byte("old"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Write(ctx, p, "new", true); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
	if readString(t, p) != "old" {
		t.Error("content changed")
	}
	noTemp(t, filepath.Dir(p))
}

func TestWriteNotRegular(t *testing.T) {
	t.Parallel()
	if err := Write(context.Background(), "/dev/null", "x", true); !errors.Is(err, ErrNotRegular) {
		t.Errorf("err %v", err)
	}
}
