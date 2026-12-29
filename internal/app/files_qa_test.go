package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file whose tab is open is not read again: when it is gone or no longer text, leader o still
// focuses its tab and reports nothing wrong.
func TestOpenTheSameFileIsNotReadAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := sqlFile(t, dir, "gone.sql", "SELECT 1")
	m := openTyped(filesModel(t, "files-not-read-again"), path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m = openTyped(m, path)
	if titles, active := m.Tabs(); strings.Join(titles, ",") != "gone.sql" || active != 0 || m.Focused() != "Editor" {
		t.Fatalf("after the file is gone: tabs %v active %d focus %s", titles, active, m.Focused())
	}
	if status, isErr := m.Status(); isErr || !strings.Contains(status, "opened gone.sql") {
		t.Errorf("after the file is gone: status %q", status)
	}
	if err := os.WriteFile(filepath.Join(dir, "gone.sql"), []byte{0xff}, 0o600); err != nil {
		t.Fatal(err)
	}
	m = openTyped(m, path)
	if titles, _ := m.Tabs(); strings.Join(titles, ",") != "gone.sql" || m.FileBusy() {
		t.Errorf("after the file is not text: tabs %v busy %v", titles, m.FileBusy())
	}
	if status, isErr := m.Status(); isErr || !strings.Contains(status, "opened gone.sql") {
		t.Errorf("after the file is not text: status %q", status)
	}
	if text, _ := m.EditorText(); text != "SELECT 1" {
		t.Errorf("the buffer changed: %q", text)
	}
}
