package extedit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolve(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ vanitas, setting, editor, visual, goos, want string }{
		{"nvim", "code --wait", "nano", "emacs", "linux", "nvim"},
		{"", "code --wait", "nano", "emacs", "linux", "code --wait"},
		{"", "", "nano", "emacs", "linux", "nano"},
		{"", "", "", "emacs", "darwin", "emacs"},
		{"", "", "", "", "linux", "vi"},
		{"", "", "", "", "windows", "notepad"},
		{"  ", "  ", "  ", "emacs", "linux", "emacs"},
		{"  ", "  ", "  ", "  ", "linux", "vi"},
	} {
		env := map[string]string{"VANITAS_EDITOR": tc.vanitas, "EDITOR": tc.editor, "VISUAL": tc.visual}
		got := Resolve(func(k string) string { return env[k] }, tc.setting, tc.goos)
		if got != tc.want {
			t.Errorf("%+v: got %q", tc, got)
		}
	}
}

func prepared(t *testing.T, text string) string {
	t.Helper()
	path, err := Prepare(text)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Remove(path) })
	return path
}

func gone(path string) bool {
	_, err := os.Stat(filepath.Dir(path))
	return errors.Is(err, os.ErrNotExist)
}

func TestPrepareWritesTheTextToQuerySQL(t *testing.T) {
	t.Parallel()
	path := prepared(t, "SELECT 1")
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil || string(data) != "SELECT 1" || filepath.Base(path) != "query.sql" {
		t.Fatalf("%q %q %v", path, data, err)
	}
	Remove(path)
	if !gone(path) {
		t.Error("the directory is left")
	}
}

func TestFinish(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, original, saved, text string
		changed                     bool
	}{
		{"changed", "SELECT 1", "SELECT 2", "SELECT 2", true},
		{"unchanged", "SELECT 1", "SELECT 1", "SELECT 1", false},
		{"final line break added", "SELECT 1", "SELECT 1\n", "SELECT 1", false},
		{"crlf added", "SELECT 1", "SELECT 1\r\n", "SELECT 1", false},
		{"two line breaks added", "SELECT 1", "SELECT 1\n\n", "SELECT 1\n\n", true},
		{"line break after one", "SELECT 1\n", "SELECT 1\n\n", "SELECT 1\n\n", true},
		{"emptied", "SELECT 1", "", "", true},
	} {
		path := prepared(t, tc.original)
		if err := os.WriteFile(path, []byte(tc.saved), 0o600); err != nil {
			t.Fatal(err)
		}
		res := Finish(context.Background(), path, tc.original, nil)
		if res.Err != nil || res.Kept != "" || res.Text != tc.text || res.Changed != tc.changed {
			t.Errorf("%s: %+v", tc.name, res)
		}
		if gone(path) {
			t.Errorf("%s: removed before the text was used", tc.name)
		}
	}
}

func TestFinishFailedRunRemoves(t *testing.T) {
	t.Parallel()
	path := prepared(t, "SELECT 1")
	runErr := errors.New("boom")
	res := Finish(context.Background(), path, "SELECT 1", runErr)
	if !errors.Is(res.Err, runErr) || res.Kept != "" || res.Changed || !gone(path) {
		t.Errorf("%+v", res)
	}
}

func TestFinishKeepsWhatCannotBeRead(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(string) error{
		"not UTF-8": func(p string) error { return os.WriteFile(p, []byte{0xff, 0xfe}, 0o600) },
		"too large": func(p string) error { return os.Truncate(p, 10<<20+1) },
		"directory": func(p string) error {
			if err := os.Remove(p); err != nil {
				return err
			}
			return os.Mkdir(p, 0o700)
		},
	} {
		path := prepared(t, "SELECT 1")
		if err := spoil(path); err != nil {
			t.Fatal(err)
		}
		res := Finish(context.Background(), path, "SELECT 1", nil)
		if res.Err == nil || res.Kept != path || res.Changed || gone(path) {
			t.Errorf("%s: %+v", name, res)
		}
	}
}
