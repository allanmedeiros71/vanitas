package sqlfile

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Why Write refuses to write.
var (
	ErrExists = errors.New("file exists")
	ErrNoDir  = errors.New("directory not found")
)

// Write saves text to the file at path through a temporary file renamed over it, so a failure
// leaves the old content. It never creates a directory. A symlink at path is followed: the file it
// points to is replaced and the link stays. An existing file keeps its permission bits, a new one
// is 0600. Without overwrite an existing file is not touched and the error is ErrExists.
func Write(ctx context.Context, path, text string, overwrite bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return ErrNoDir
		}
		return err
	}
	target, mode, err := writeTarget(path, overwrite)
	if err != nil {
		return err
	}
	return replace(ctx, path, target, text, mode, overwrite)
}

// writeTarget is the file Write replaces and the permission bits it keeps.
func writeTarget(path string, overwrite bool) (string, fs.FileMode, error) {
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return path, 0o600, nil
		}
		return "", 0, err
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", 0, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", 0, err
	}
	if err := checkRegular(info); err != nil {
		return "", 0, err
	}
	if !overwrite {
		return "", 0, ErrExists
	}
	// a read-only file fails here, before anything is written
	f, err := os.OpenFile(target, os.O_WRONLY, 0) // #nosec G304 -- the user typed the path to save to
	if err != nil {
		return "", 0, err
	}
	_ = f.Close() // opened for nothing
	return target, info.Mode().Perm(), nil
}

// replace writes text to a temporary file beside target and renames it over target.
func replace(ctx context.Context, path, target, text string, mode fs.FileMode, overwrite bool) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close() // already closed on most paths
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.WriteString(text); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmp.Name(), mode); err != nil { // #nosec G302 -- the mode of the file it replaces
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// something may have been created since the first look
	if _, statErr := os.Lstat(path); !overwrite && statErr == nil {
		return ErrExists
	}
	return os.Rename(tmp.Name(), target)
}
