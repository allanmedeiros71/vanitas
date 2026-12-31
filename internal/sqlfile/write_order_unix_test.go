//go:build unix

package sqlfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Without overwrite, what sits at the path is reported by what it is (a directory, a broken link,
// a file that is not regular) before the question of an existing file (ErrExists).
func TestWriteWithoutOverwriteReportsTheTargetFirst(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	folder := filepath.Join(dir, "folder")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.sql")
	if err := os.Symlink("missing.sql", broken); err != nil {
		t.Fatal(err)
	}

	err := Write(context.Background(), folder, "new", false)
	if !errors.Is(err, ErrIsDir) || errors.Is(err, ErrExists) {
		t.Errorf("directory: %v, want %v", err, ErrIsDir)
	}
	err = Write(context.Background(), "/dev/null", "new", false)
	if !errors.Is(err, ErrNotRegular) || errors.Is(err, ErrExists) {
		t.Errorf("not regular: %v, want %v", err, ErrNotRegular)
	}
	err = Write(context.Background(), broken, "new", false)
	if Reason(err) != "file not found" || errors.Is(err, ErrExists) {
		t.Errorf("broken symlink: %v, want file not found", err)
	}
	noTemp(t, dir)
}
