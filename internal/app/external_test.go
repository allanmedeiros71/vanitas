package app

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
)

// editorScript is an editor command running body, with the temporary file as "$1".
func editorScript(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script editor")
	}
	p := filepath.Join(t.TempDir(), "editor.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { // #nosec G306 -- a test script must be executable
		t.Fatal(err)
	}
	return "'" + p + "'"
}

// extModel is connected with a query tab holding text in NORMAL mode, its editor command set.
func extModel(t *testing.T, name, command, text string) Model {
	t.Helper()
	m := filesModel(t, name)
	m.opts.ExternalEditor, m.opts.Settings.VimMode = command, true
	return m.openQueryTab("", text)
}

// asked runs leader E up to the request to run the editor.
func asked(t *testing.T, m Model) (Model, ExternalEditorMsg) {
	t.Helper()
	m, cmd := m.queryAction(actExternalEditor)
	if cmd == nil {
		t.Fatalf("no command, status %q", m.status)
	}
	msg, ok := cmd().(ExternalEditorMsg)
	if !ok {
		t.Fatalf("message %T", msg)
	}
	return m, msg
}

// tempPath is the temporary file of msg.
func tempPath(msg ExternalEditorMsg) string { return msg.Cmd.Args[len(msg.Cmd.Args)-1] }

func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}

func TestExternalEditorAsksTheProgramToRunIt(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	m := extModel(t, "ext-ask", editorScript(t, "touch '"+ran+"'"), "SELECT 1")
	m, msg := asked(t, m)
	defer func() { _ = os.RemoveAll(filepath.Dir(tempPath(msg))) }()
	next, cmd := m.Update(msg)
	if cmd == nil || exists(ran) {
		t.Fatalf("command %v, ran %v", cmd != nil, exists(ran))
	}
	if _, again := next.(Model).queryAction(actExternalEditor); again != nil {
		t.Error("a second editor while one is open")
	}
}

func TestExternalEditorReloadsAsOneUndoStep(t *testing.T) {
	t.Parallel()
	m := extModel(t, "ext-reload", editorScript(t, `printf 'SELECT 22\nFROM t' > "$1"`), "SELECT 1\nFROM t")
	q, _, _ := m.activeQuery()
	m = m.withActiveQuery(q.WithEditor(q.Editor().SetCursor(editor.Pos{Line: 1, Col: 2})))
	m, msg := asked(t, m)
	m = send(m, msg.Done(msg.Cmd.Run()))
	text, _ := m.EditorText()
	line, col, _ := m.EditorCursor()
	if text != "SELECT 22\nFROM t" || line != 2 || col != 3 || m.status != "buffer reloaded" || m.statusKind != statusSuccess {
		t.Fatalf("text %q cursor %d,%d status %q", text, line, col, m.status)
	}
	q, _, _ = m.activeQuery()
	if q.Editor().Mode() != editor.ModeNormal {
		t.Errorf("mode %v", q.Editor().Mode())
	}
	if exists(filepath.Dir(tempPath(msg))) {
		t.Error("the temporary directory is left")
	}
	m = presses(m, "u")
	if text, _ := m.EditorText(); text != "SELECT 1\nFROM t" {
		t.Errorf("after undo %q", text)
	}
	if _, cmd := m.queryAction(actExternalEditor); cmd == nil {
		t.Error("the editor cannot be opened again")
	}
}

func TestExternalEditorOutcomes(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	const text = "SELECT 'user007@example.test'"
	for _, tc := range []struct {
		name, body, status string
		isError, kept      bool
		closed             bool
	}{
		{name: "unchanged", body: "true", status: "buffer unchanged"},
		{name: "final newline", body: `echo >> "$1"`, status: "buffer unchanged"},
		{name: "changed", body: `printf x > "$1"`, status: "buffer reloaded"},
		{name: "failed", body: "exit 1", status: "external editor failed: exit status 1", isError: true},
		{name: "not found", body: "/nonexistent/editor", status: "external editor failed: exit status 127", isError: true},
		{
			name: "not text", body: `printf '\377' > "$1"`, isError: true, kept: true,
			status: "could not reload the buffer: not UTF-8 text, kept in ",
		},
		{
			name: "too large", body: `head -c 10485761 /dev/zero > "$1"`, isError: true, kept: true,
			status: "could not reload the buffer: larger than 10 MB, kept in ",
		},
		{
			name: "tab closed", body: `printf edited > "$1"`, isError: true, kept: true, closed: true,
			status: "could not reload the buffer: the tab is closed, kept in ",
		},
		{
			name: "tab closed, unchanged", body: "true", isError: true, kept: true, closed: true,
			status: "could not reload the buffer: the tab is closed, kept in ",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := extModel(t, "ext-"+tc.name, editorScript(t, tc.body), text)
			m, msg := asked(t, m)
			path := tempPath(msg)
			t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(path)) })
			done := msg.Done(msg.Cmd.Run())
			if tc.closed {
				m.tabs = nil
			}
			m = send(m, done)
			want := tc.status
			if tc.kept {
				want += path
			}
			if m.status != want || (m.statusKind == statusError) != tc.isError {
				t.Errorf("status %q (%v), want %q", m.status, m.statusKind, want)
			}
			if exists(filepath.Dir(path)) != tc.kept {
				t.Errorf("directory left: %v", !tc.kept)
			}
			if got, ok := m.EditorText(); ok && tc.status != "buffer reloaded" && got != text {
				t.Errorf("buffer %q", got)
			}
			for _, secret := range []string{"user007", filepath.Dir(path), "editor.sh"} {
				if strings.Contains(log.String(), secret) {
					t.Errorf("the log holds %q:\n%s", secret, log.String())
				}
			}
		})
	}
}

func TestExternalEditorPrepareFailure(t *testing.T) {
	m := extModel(t, "ext-prepare", "true", "SELECT 1")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("TMP", os.Getenv("TMPDIR"))
	m, cmd := m.queryAction(actExternalEditor)
	m = send(m, cmd())
	if m.status != "external editor failed: file not found" || m.statusKind != statusError || m.externalOpen {
		t.Errorf("status %q open %v", m.status, m.externalOpen)
	}
}

func TestExternalEditorWithoutQueryTab(t *testing.T) {
	temp := t.TempDir()
	m := filesModel(t, "ext-no-tab")
	table := open(m, obj("public", "users"))
	t.Setenv("TMPDIR", temp)
	for name, mod := range map[string]Model{"no tab": m, "table tab": table} {
		got, cmd := mod.queryAction(actExternalEditor)
		if cmd != nil || got.status != "no query tab" || got.externalOpen {
			t.Errorf("%s: status %q, command %v", name, got.status, cmd != nil)
		}
	}
	if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
		t.Errorf("created %v, %v", entries, err)
	}
}

func TestRunReason(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&os.PathError{Op: "fork/exec", Path: "/secret/sh", Err: os.ErrPermission}, "permission denied"},
		{&os.PathError{Op: "fork/exec", Path: "/secret/sh", Err: os.ErrNotExist}, "file not found"},
		{&exec.Error{Name: "sh", Err: exec.ErrNotFound}, "could not start"},
		{errors.New("release terminal: /dev/secret"), "could not start"},
	} {
		if got := runReason(tc.err); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.err, got, tc.want)
		}
	}
}
