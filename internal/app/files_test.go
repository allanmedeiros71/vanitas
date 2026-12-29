package app

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
)

func sqlFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// openTyped opens the file prompt, pastes path and presses enter.
func openTyped(m Model, path string) Model {
	m = presses(m, "space", "o")
	m = send(m, tea.PasteMsg{Content: path})
	return send(m, press("enter"))
}

// filesModel is connected with no tab, the explorer focused.
func filesModel(t *testing.T, name string) Model {
	t.Helper()
	return started(t, tabTarget(name, ""))
}

func TestOpenFileShowsItInANewTab(t *testing.T) {
	t.Parallel()
	path := sqlFile(t, t.TempDir(), "report.sql", "SELECT 1\nFROM t")
	for _, vim := range []bool{true, false} {
		m := filesModel(t, "files-new")
		m.opts.Settings.VimMode = vim
		m = openTyped(m, path)
		titles, _ := m.Tabs()
		text, _ := m.EditorText()
		line, col, _ := m.EditorCursor()
		if strings.Join(titles, ",") != "report.sql" || text != "SELECT 1\nFROM t" || line != 1 || col != 1 || m.Focused() != "Editor" {
			t.Fatalf("vim %v: tabs %v text %q cursor %d,%d focus %s", vim, titles, text, line, col, m.Focused())
		}
		status, isErr := m.Status()
		want := "opened report.sql"
		if vim {
			want = "NORMAL · " + want
		}
		if isErr || !strings.HasPrefix(status, want) || m.statusKind != statusSuccess {
			t.Errorf("vim %v: status %q, want %q", vim, status, want)
		}
		if got := m.tabs[m.activeTab].q.File(); got != path {
			t.Errorf("file %q, want %q", got, path)
		}
	}
}

func TestOpenEmptyFileStartsInNormal(t *testing.T) {
	t.Parallel()
	m := openTyped(filesModel(t, "files-empty"), sqlFile(t, t.TempDir(), "empty.sql", ""))
	q, _, ok := m.activeQuery()
	if !ok || q.Editor().Mode() != editor.ModeNormal || q.Editor().Text() != "" {
		t.Errorf("status %q", m.status)
	}
}

func TestOpenTheSameFileFocusesItsTab(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	sqlFile(t, dir, "report.sql", "SELECT 1")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	m := openTyped(filesModel(t, "files-same"), "./report.sql")
	m = presses(m, "A", "0", "esc")
	m = send(m, ctrlKey('t'))
	sqlFile(t, dir, "report.sql", "changed on disk")
	m = openTyped(presses(m, "esc"), filepath.Join(wd, "report.sql"))
	titles, active := m.Tabs()
	if strings.Join(titles, ",") != "report.sql,query 1" || active != 0 || m.Focused() != "Editor" {
		t.Fatalf("tabs %v active %d", titles, active)
	}
	if text, _ := m.EditorText(); text != "SELECT 10" {
		t.Errorf("the buffer was reloaded: %q", text)
	}
	if status, _ := m.Status(); !strings.Contains(status, "opened report.sql") {
		t.Errorf("status %q", status)
	}
}

func TestOpenTheSameFileClearsTheMaximizedResults(t *testing.T) {
	t.Parallel()
	path := sqlFile(t, t.TempDir(), "a.sql", "SELECT 1")
	m := openTyped(filesModel(t, "files-max"), path)
	m = presses(m, "alt+3", "space", "m")
	m = openTyped(m, path)
	if m.Focused() != "Editor" || !strings.Contains(screen(m), "SELECT 1") {
		t.Errorf("focus %s:\n%s", m.Focused(), screen(m))
	}
}

func TestOpenFileWhoseTabClosedMeanwhileReadsIt(t *testing.T) {
	t.Parallel()
	path := sqlFile(t, t.TempDir(), "a.sql", "SELECT 1")
	m := filesModel(t, "files-closed")
	m = send(m, fileOpenedMsg{gen: m.explorerGen, typed: path, path: path, isOpen: true})
	if text, _ := m.EditorText(); text != "SELECT 1" {
		t.Errorf("text %q status %q", text, m.status)
	}
}

func TestOpenFileResultOfAGoneConnectionIsDropped(t *testing.T) {
	t.Parallel()
	m := filesModel(t, "files-stale")
	late := fileOpenedMsg{gen: m.explorerGen, typed: "a.sql", path: "/x/a.sql", text: "SELECT 1"}
	other := late
	other.gen--
	gone := presses(m, "space", "x")
	if gone.session.conn != nil {
		t.Fatal("still connected")
	}
	gone.status = "kept"
	m.status = "kept"
	for name, got := range map[string]Model{"disconnected": send(gone, late), "other connection": send(m, other)} {
		if titles, _ := got.Tabs(); len(titles) != 0 || got.status != "kept" {
			t.Errorf("%s: tabs %v status %q", name, titles, got.status)
		}
	}
	if _, cmd := gone.startOpenFile("a.sql"); cmd != nil {
		t.Error("a file is read without a connection")
	}
}

func TestFileBusyUntilEveryResultIsBack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := sqlFile(t, dir, "a.sql", "SELECT 1")
	m := filesModel(t, "files-busy")
	if m.FileBusy() {
		t.Fatal("busy before any file command")
	}
	results := func(m Model, typed string) (Model, tea.Msg) {
		t.Helper()
		m, cmd := m.startOpenFile(typed)
		if cmd == nil || !m.FileBusy() {
			t.Fatalf("%s: not busy after the start", typed)
		}
		return m, cmd()
	}
	for _, typed := range []string{path, path, filepath.Join(dir, "no.sql")} { // new tab, open tab, error
		started, msg := results(m, typed)
		if m = send(started, msg); m.FileBusy() {
			t.Errorf("%s: still busy after its result", typed)
		}
	}
	one, first := results(m, path)
	two, second := results(one, path)
	if got := send(two, first); !got.FileBusy() {
		t.Error("idle with a result still to come")
	} else if send(got, second).FileBusy() {
		t.Error("still busy after both results")
	}
}

func TestDroppedFileResultsEndTheBusyState(t *testing.T) {
	t.Parallel()
	m, cmd := filesModel(t, "files-busy-stale").startOpenFile(sqlFile(t, t.TempDir(), "a.sql", "SELECT 1"))
	late := cmd().(fileOpenedMsg)
	other := late
	other.gen--
	for name, got := range map[string]Model{"disconnected": send(presses(m, "space", "x"), late), "other connection": send(m, other)} {
		if titles, _ := got.Tabs(); got.FileBusy() || len(titles) != 0 {
			t.Errorf("%s: busy %v tabs %v", name, got.FileBusy(), titles)
		}
	}
}

func TestQueryNumbersIgnoreFileTabs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := openTyped(filesModel(t, "files-num"), sqlFile(t, dir, "query 2", "SELECT 1"))
	m = send(m, ctrlKey('t'))
	m = send(m, ctrlKey('t'))
	if got := strings.Join(tabTitlesOf(m), ","); got != "query 2,query 1,query 2" {
		t.Errorf("tabs %q", got)
	}
}

func TestClosingAFileTabLeavesTheFile(t *testing.T) {
	t.Parallel()
	path := sqlFile(t, t.TempDir(), "a.sql", "SELECT 1")
	m := openTyped(filesModel(t, "files-close"), path)
	m = presses(m, "A", "0", "esc", "alt+3", "X")
	if titles, _ := m.Tabs(); len(titles) != 0 {
		t.Fatalf("tabs %v", titles)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "SELECT 1" {
		t.Errorf("file %q %v", got, err)
	}
}

func TestFilePromptKeys(t *testing.T) {
	t.Parallel()
	m := presses(filesModel(t, "files-prompt"), "space", "o")
	if !strings.Contains(screen(m), "Open SQL file") || footerText(m) != "enter open/save  esc cancel" {
		t.Fatalf("footer %q:\n%s", footerText(m), screen(m))
	}
	for _, typed := range []string{"", "  "} {
		got := presses(send(m, tea.PasteMsg{Content: typed}), "enter")
		if got.overlay != overlayModal || len(got.tabs) != 0 {
			t.Errorf("%q: enter closed the prompt", typed)
		}
	}
	got := send(m, tea.PasteMsg{Content: "a\nb.sql"})
	if !strings.Contains(screen(got), "Path: ab.sql") {
		t.Errorf("paste:\n%s", screen(got))
	}
	got = presses(got, "esc")
	if got.overlay != overlayNone || got.Focused() != "Explorer" || strings.Contains(screen(got), "Open SQL file") {
		t.Errorf("focus %s:\n%s", got.Focused(), screen(got))
	}
}

func TestOpenFileWithoutAConnection(t *testing.T) {
	t.Parallel()
	m := presses(sized(newTestModel(t, testOptions(t, "vanitas")), 120, 40), "space", "o")
	if m.status != "not connected" || m.overlay != overlayNone || strings.Contains(screen(m), "Open SQL file") {
		t.Errorf("status %q:\n%s", m.status, screen(m))
	}
}

func TestOpenFileErrorNamesTheFileOnly(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "hiddendir")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	bad := sqlFile(t, dir, "bad.sql", "\xff")
	m := queryModel(t, "files-err")
	for typed, want := range map[string]string{
		bad:                               "could not open bad.sql: not UTF-8 text",
		filepath.Join(dir, "no.sql"):      "could not open no.sql: file not found",
		filepath.Join(dir, "bad.sql/sub"): "could not open sub: ",
	} {
		got := openTyped(presses(m, "esc"), typed)
		status, isErr := got.Status()
		if !isErr || !strings.Contains(status, want) || strings.Contains(status, "hiddendir") || got.overlay != overlayNone {
			t.Errorf("status %q, want %q", status, want)
		}
		if titles, _ := got.Tabs(); len(titles) != 1 {
			t.Errorf("tabs %v", titles)
		}
	}
}

func TestOpenFileLogsNoPathNorContent(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	dir := t.TempDir()
	m := openTyped(filesModel(t, "files-log"), sqlFile(t, dir, "good-name.sql", "SELECT 'private'"))
	openTyped(presses(m, "esc"), sqlFile(t, dir, "bad-name.sql", "private\x00"))
	for _, secret := range []string{"good-name", "bad-name", "private", dir} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the log holds %q:\n%s", secret, log.String())
		}
	}
}

// checkNoEscape fails when the view writes the OSC 52 sequence of a file to the terminal.
func checkNoEscape(t *testing.T, where string, m Model) {
	t.Helper()
	if v := m.View().Content; strings.Contains(v, "\x1b]52") {
		t.Errorf("%s: raw escape in the view %q", where, v)
	}
}

func TestOpenFileContentIsDrawnEscaped(t *testing.T) {
	t.Parallel()
	m := openTyped(filesModel(t, "files-esc"), sqlFile(t, t.TempDir(), "a.sql", "-- \x1b]52;c;eA==\x07"))
	checkNoEscape(t, "editor", m)
	if !strings.Contains(screen(m), "]52;") {
		t.Errorf("the content is not shown:\n%s", screen(m))
	}
}
