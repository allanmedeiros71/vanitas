package sqlfile

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func write(t *testing.T, content []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.sql")
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadText(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ in, want string }{
		"plain":   {"SELECT 1", "SELECT 1"},
		"empty":   {"", ""},
		"bom":     {"\xef\xbb\xbfSELECT 1", "SELECT 1"},
		"crlf":    {"a\r\nb\rc\nd\r\n", "a\nb\nc\nd\n"},
		"unicode": {"SELECT 'é€'", "SELECT 'é€'"},
	} {
		got, err := Read(context.Background(), write(t, []byte(tc.in)))
		if err != nil || got != tc.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, tc.want)
		}
	}
}

func TestReadRefuses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		path string
		want error
	}{
		"nul":       {write(t, []byte("a\x00b")), ErrNotUTF8},
		"latin1":    {write(t, []byte("\xff")), ErrNotUTF8},
		"directory": {t.TempDir(), ErrIsDir},
		"missing":   {filepath.Join(t.TempDir(), "no.sql"), fs.ErrNotExist},
	} {
		got, err := Read(context.Background(), tc.path)
		if got != "" || !errors.Is(err, tc.want) {
			t.Errorf("%s: %q, %v, want %v", name, got, err, tc.want)
		}
	}
}

func TestReadSizeLimit(t *testing.T) {
	t.Parallel()
	got, err := Read(context.Background(), write(t, []byte(strings.Repeat("a", MaxSize))))
	if err != nil || len(got) != MaxSize {
		t.Errorf("10 MB: %d bytes, %v", len(got), err)
	}
	got, err = Read(context.Background(), write(t, []byte(strings.Repeat("a", MaxSize+1))))
	if got != "" || !errors.Is(err, ErrTooLarge) {
		t.Errorf("10 MB + 1: %d bytes, %v", len(got), err)
	}
}

func TestReadStopsWithTheContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Read(ctx, write(t, []byte("SELECT 1"))); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	home, wd := filepath.Join(root, "home"), filepath.Join(root, "work", "dir")
	for _, tc := range []struct{ in, want string }{
		{"~/a.sql", filepath.Join(home, "a.sql")},
		{"~", home},
		{"a.sql", filepath.Join(wd, "a.sql")},
		{"../a.sql", filepath.Join(root, "work", "a.sql")},
		{root + filepath.FromSlash("/x/./a.sql"), filepath.Join(root, "x", "a.sql")},
		{"~bob/a.sql", filepath.Join(wd, "~bob", "a.sql")},
	} {
		if got := Resolve(filepath.FromSlash(tc.in), home, wd); got != tc.want {
			t.Errorf("Resolve(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got, want := Resolve("~", "", wd), filepath.Join(wd, "~"); got != want {
		t.Errorf("without a home: %q, want %q", got, want)
	}
}

func TestReason(t *testing.T) {
	t.Parallel()
	nested := &fs.PathError{Op: "open", Path: "/secret/a", Err: &fs.PathError{Op: "stat", Path: "/secret/b", Err: syscall.ENOTDIR}}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&fs.PathError{Op: "stat", Path: "/secret/a", Err: fs.ErrNotExist}, "file not found"},
		{&fs.PathError{Op: "open", Path: "/secret/a", Err: fs.ErrPermission}, "permission denied"},
		{nested, syscall.ENOTDIR.Error()},
		{ErrNotUTF8, "not UTF-8 text"},
		{ErrTooLarge, "larger than 10 MB"},
		{ErrIsDir, "is a directory"},
		{ErrNotRegular, "not a regular file"},
	} {
		if got := Reason(tc.err); got != tc.want {
			t.Errorf("Reason(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
