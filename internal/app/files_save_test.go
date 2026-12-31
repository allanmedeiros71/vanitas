package app

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// saveTyped asks to save the buffer of the active query tab to path.
func saveTyped(m Model, path string) Model {
	m = presses(m, "esc", "space", "w")
	m = send(m, tea.PasteMsg{Content: path})
	return send(m, press("enter"))
}

// bufferModel is a query tab holding text, in NORMAL mode.
func bufferModel(t *testing.T, name, text string) Model {
	t.Helper()
	return presses(send(queryModel(t, name), tea.PasteMsg{Content: text}), "esc")
}

func savedText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSaveNewFileThenAgainWithoutAsking(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "new.sql")
	m := saveTyped(bufferModel(t, "save-own", "SELECT 2"), path)
	status, isErr := m.Status()
	if savedText(t, path) != "SELECT 2" || isErr || !strings.Contains(status, "saved new.sql") || m.statusKind != statusSuccess {
		t.Fatalf("status %q file %q", status, savedText(t, path))
	}
	if got := strings.Join(tabTitlesOf(m), ","); got != "new.sql" || m.tabs[m.activeTab].q.File() != path {
		t.Errorf("tabs %q file %q", got, m.tabs[m.activeTab].q.File())
	}
	m = presses(m, "esc", "space", "w")
	if !strings.Contains(screen(m), "Save SQL file") || !strings.Contains(screen(m), "new.sql") {
		t.Fatalf("not prefilled:\n%s", screen(m))
	}
	m = presses(m, "enter")
	if m.overlay != overlayNone || m.pendingSave != nil || m.FileBusy() {
		t.Errorf("the tab's own file asked: overlay %v", m.overlay)
	}
}

func TestSaveOverAnotherFileAsksFirst(t *testing.T) {
	t.Parallel()
	other := sqlFile(t, t.TempDir(), "report.sql", "SELECT 1")
	for answer, want := range map[string]string{"y": "SELECT 2", "n": "SELECT 1", "esc": "SELECT 1"} {
		m := saveTyped(bufferModel(t, "save-ask-"+answer, "SELECT 2"), other)
		if m.overlay != overlayConfirm || !strings.Contains(screen(m), "Overwrite report.sql?") || savedText(t, other) != "SELECT 1" {
			t.Fatalf("%s: overlay %v:\n%s", answer, m.overlay, screen(m))
		}
		if got := footerText(m); got != "y overwrite  n cancel" {
			t.Errorf("footer %q", got)
		}
		m = presses(m, answer)
		if m.overlay != overlayNone || m.pendingSave != nil || m.Focused() != "Editor" || m.FileBusy() {
			t.Errorf("%s: overlay %v focus %s", answer, m.overlay, m.Focused())
		}
		if got := savedText(t, other); got != want {
			t.Errorf("%s: file %q, want %q", answer, got, want)
		}
		if (m.tabs[m.activeTab].q.File() == other) != (answer == "y") {
			t.Errorf("%s: tab file %q", answer, m.tabs[m.activeTab].q.File())
		}
		if err := os.WriteFile(other, []byte("SELECT 1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSaveNeedsAQueryTab(t *testing.T) {
	t.Parallel()
	table := filesModel(t, "save-table")
	table.tabs = []workTab{{}} // a table tab
	for name, m := range map[string]Model{"no tab": filesModel(t, "save-none"), "table": table} {
		m = presses(m, "space", "w")
		if m.status != "no query tab" || m.overlay != overlayNone {
			t.Errorf("%s: status %q overlay %v", name, m.status, m.overlay)
		}
	}
}

func TestSaveFailureKeepsTheTab(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := saveTyped(bufferModel(t, "save-fail", "SELECT 2"), filepath.Join(dir, "nowhere", "new.sql"))
	status, isErr := m.Status()
	if !isErr || !strings.Contains(status, "could not save new.sql: directory not found") || strings.Contains(status, dir) {
		t.Errorf("status %q", status)
	}
	if _, err := os.Stat(filepath.Join(dir, "nowhere")); err == nil {
		t.Error("a directory was created")
	}
	if text, _ := m.EditorText(); text != "SELECT 2" || m.tabs[m.activeTab].q.File() != "" {
		t.Errorf("text %q file %q", text, m.tabs[m.activeTab].q.File())
	}
}

func TestSaveRefusesAFileOpenInAnotherTab(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	report := sqlFile(t, dir, "report.sql", "SELECT 1")
	link := filepath.Join(dir, "link.sql")
	if err := os.Symlink(report, link); err != nil {
		t.Fatal(err)
	}
	m := openTyped(filesModel(t, "save-open"), report)
	m = send(presses(m, "esc"), ctrlKey('t'))
	m = presses(send(m, tea.PasteMsg{Content: "SELECT 2"}), "esc")
	for typed, name := range map[string]string{report: "report.sql", link: "link.sql"} {
		got := saveTyped(m, typed)
		status, isErr := got.Status()
		if !isErr || !strings.Contains(status, name+" is open in another tab") || got.overlay != overlayNone ||
			savedText(t, report) != "SELECT 1" || got.tabs[got.activeTab].q.File() != "" {
			t.Errorf("%s: status %q overlay %v", typed, status, got.overlay)
		}
	}
	// the tab that has the file saves to it without a question
	first := presses(m, "[")
	if got := presses(first, "esc", "space", "w", "enter"); got.overlay != overlayNone || !strings.Contains(got.status, "saved report.sql") {
		t.Errorf("own file: overlay %v status %q", got.overlay, got.status)
	}
	// once that tab is gone the same save asks
	gone := m
	gone.tabs = gone.tabs[1:]
	gone.activeTab = 0
	if got := saveTyped(gone, report); got.overlay != overlayConfirm {
		t.Errorf("after the other tab closed: overlay %v", got.overlay)
	}
}

func TestSaveSameFileNeedsBothToExist(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := sqlFile(t, dir, "a.sql", "x")
	b := sqlFile(t, dir, "b.sql", "x")
	gone := filepath.Join(dir, "gone.sql")
	for _, tc := range []struct {
		x, y string
		want bool
	}{{a, a, true}, {a, b, false}, {gone, a, false}, {a, gone, false}, {gone, gone, true}} {
		if got := sameFile(tc.x, tc.y); got != tc.want {
			t.Errorf("sameFile(%s, %s) = %v", filepath.Base(tc.x), filepath.Base(tc.y), got)
		}
	}
}

func TestSaveWithoutAQueryTabStartsNothing(t *testing.T) {
	t.Parallel()
	m, cmd := filesModel(t, "save-notab").startSaveFile("a.sql")
	if cmd != nil || m.FileBusy() {
		t.Error("a save started")
	}
}

func TestSaveTextTypedMeanwhileStaysOutOfTheFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "new.sql")
	m := presses(bufferModel(t, "save-race", "SELECT 2"), "space", "w")
	m = send(m, tea.PasteMsg{Content: path})
	next, submit := m.Update(press("enter"))
	next, save := next.(Model).Update(submit())
	m = presses(next.(Model), "A", "X")
	m = send(m, save())
	if got := savedText(t, path); got != "SELECT 2" {
		t.Errorf("file %q", got)
	}
	if text, _ := m.EditorText(); text != "SELECT 2X" {
		t.Errorf("buffer %q", text)
	}
}

func TestSaveWithTheTabClosedMeanwhile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "new.sql")
	m := presses(bufferModel(t, "save-closed", "SELECT 2"), "space", "w")
	m = send(m, tea.PasteMsg{Content: path})
	next, submit := m.Update(press("enter"))
	next, save := next.(Model).Update(submit())
	m = next.(Model)
	m.tabs = nil
	m = send(m, save())
	if got := savedText(t, path); got != "SELECT 2" || m.status != "saved new.sql" {
		t.Errorf("file %q status %q", got, m.status)
	}
}

func TestSaveLogsNoPathNorContent(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	dir := t.TempDir()
	m := saveTyped(bufferModel(t, "save-log", "SELECT 'private'"), filepath.Join(dir, "good-name.sql"))
	saveTyped(m, filepath.Join(dir, "no", "bad-name.sql"))
	for _, secret := range []string{"good-name", "bad-name", "private", dir} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the log holds %q:\n%s", secret, log.String())
		}
	}
}
