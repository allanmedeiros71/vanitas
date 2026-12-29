// Package sqlfile reads the .sql files opened in query tabs (D-69). No error it returns is shown
// as it is: Reason gives the text for the status, which never holds a path.
package sqlfile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// MaxSize is the largest file Read accepts.
const MaxSize = 10 << 20

// Why Read refuses a file.
var (
	ErrNotUTF8    = errors.New("not UTF-8 text")
	ErrTooLarge   = errors.New("larger than 10 MB")
	ErrIsDir      = errors.New("is a directory")
	ErrNotRegular = errors.New("not a regular file")
)

var bom = []byte{0xef, 0xbb, 0xbf}

// Resolve makes a typed path absolute and clean: "~" and "~/x" start at home and a relative path
// at wd. "~user" is not expanded.
func Resolve(path, home, wd string) string {
	if home != "" {
		if path == "~" {
			path = home
		} else if len(path) > 1 && path[0] == '~' && os.IsPathSeparator(path[1]) {
			path = filepath.Join(home, path[2:])
		}
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(wd, path)
	}
	return filepath.Clean(path)
}

// Read returns the text of the regular file at path, without its BOM and with "\n" line breaks.
func Read(ctx context.Context, path string) (string, error) {
	// checked before opening: opening a FIFO blocks until it has a writer
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if err := checkRegular(info); err != nil {
		return "", err
	}
	f, err := os.Open(path) // #nosec G304 -- the user typed the path of the file to open
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // only read from
	// the path may name another file by now
	if info, err = f.Stat(); err != nil {
		return "", err
	}
	if err := checkRegular(info); err != nil {
		return "", err
	}
	if info.Size() > MaxSize {
		return "", ErrTooLarge
	}
	// the file may grow while it is read, or report no size at all
	data, err := io.ReadAll(ctxReader{ctx, io.LimitReader(f, MaxSize+1)})
	if err != nil {
		return "", err
	}
	if len(data) > MaxSize {
		return "", ErrTooLarge
	}
	return decode(data)
}

func checkRegular(info fs.FileInfo) error {
	switch {
	case info.IsDir():
		return ErrIsDir
	case !info.Mode().IsRegular():
		return ErrNotRegular
	}
	return nil
}

// decode turns the bytes of a file into editor text.
func decode(data []byte) (string, error) {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", ErrNotUTF8
	}
	s := string(bytes.TrimPrefix(data, bom))
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"), nil
}

// ctxReader stops reading once ctx is done.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// Reason is why a file operation failed, for the status line: it never holds a path.
func Reason(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "file not found"
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	}
	var pe *fs.PathError
	for errors.As(err, &pe) {
		err = pe.Err
	}
	return err.Error()
}
