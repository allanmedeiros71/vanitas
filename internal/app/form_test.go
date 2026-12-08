package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/ui/connpicker"
)

func init() {
	namedKeys["ctrl+s"] = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	namedKeys["ctrl+t"] = tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl}
	namedKeys["ctrl+u"] = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	namedKeys["ctrl+k"] = tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl}
	namedKeys["left"] = tea.KeyPressMsg{Code: tea.KeyLeft}
	namedKeys["right"] = tea.KeyPressMsg{Code: tea.KeyRight}
}

// typeIn types text into the focused field of the form.
func typeIn(m Model, text string) Model {
	for _, r := range text {
		m = presses(m, string(r))
	}
	return m
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAddFormSavesTheConnectionAndThePassword(t *testing.T) {
	t.Parallel()
	m, sec, path := pickerModel(t, savedConn("fm-one", "up"))
	m = presses(m, "a")
	if !m.formOpen || !strings.Contains(screen(m), "New connection") {
		t.Fatalf("the form is not open:\n%s", screen(m))
	}
	if _, footer := lastLines(m); footer != "tab/down next field  ctrl+s save  ctrl+t test  esc cancel" {
		t.Fatalf("footer %q", footer)
	}
	m = typeIn(m, "fm-new")
	m = presses(m, "tab", "tab", "tab", "tab", "tab") // Driver, Host, Port, User, Password
	m = typeIn(m, "s3cr3t-Pw")
	if s := screen(m); strings.Contains(s, "s3cr3t-Pw") || !strings.Contains(s, "•••••••••") {
		t.Fatalf("password not masked:\n%s", s)
	}
	m = presses(m, "ctrl+s")
	status, _ := lastLines(m)
	if m.formOpen || status != "saved fm-new" || m.statusKind != statusSuccess {
		t.Fatalf("form open %v, status %q", m.formOpen, status)
	}
	if c, ok := m.picker.Selected(); !ok || c.Name != "fm-new" {
		t.Fatalf("selected %q", c.Name)
	}
	if sec.m["fm-new"] != "s3cr3t-Pw" || strings.Contains(fileText(t, path), "s3cr3t-Pw") {
		t.Fatalf("keyring %q, file:\n%s", sec.m["fm-new"], fileText(t, path))
	}
}

func TestSaveWithTheKeyringUnavailableWarns(t *testing.T) {
	t.Parallel()
	m, sec, path := pickerModel(t)
	sec.err = conn.ErrKeyringUnavailable
	m = presses(m, "a")
	m = typeIn(m, "fm-nokr")
	m = presses(m, "tab", "tab", "tab", "tab", "tab")
	m = typeIn(m, "s3cr3t-Pw")
	m = presses(m, "ctrl+s")
	status, _ := lastLines(m)
	if status != "saved fm-nokr; keyring unavailable, the password will be asked when connecting" || m.statusKind != statusWarning {
		t.Fatalf("status %q (%v)", status, m.statusKind)
	}
	if strings.Contains(fileText(t, path), "s3cr3t-Pw") {
		t.Fatal("the password reached the file")
	}
}

func TestSaveWithoutASecretStoreWarns(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t)
	m.opts.Resolver.Secrets = nil
	m = typeIn(presses(m, "a"), "fm-ns")
	m = presses(m, "tab", "tab", "tab", "tab", "tab")
	m = typeIn(m, "pw")
	m = presses(m, "ctrl+s")
	if status, _ := lastLines(m); !strings.HasPrefix(status, "saved fm-ns; keyring unavailable") {
		t.Fatalf("status %q", status)
	}
}

func TestEditingATemplateKeepsTheFileUnchanged(t *testing.T) {
	t.Parallel()
	tpl := conn.Connection{Name: "fm-tpl", Driver: "mysql", Host: "10.0.0.5", User: "${PROD_USER}"}
	m, _, path := pickerModel(t, tpl)
	before := fileText(t, path)
	m = presses(m, "e")
	if s := screen(m); !strings.Contains(s, "Edit connection") || !strings.Contains(s, "${PROD_USER}") || !strings.Contains(s, "not stored") {
		t.Fatalf("edit form:\n%s", s)
	}
	m = presses(m, "ctrl+s")
	if m.formOpen {
		t.Fatalf("the form is still open:\n%s", screen(m))
	}
	if after := fileText(t, path); after != before {
		t.Fatalf("file changed:\n%s\n---\n%s", before, after)
	}
}

func TestEditShowsTheStoredPasswordPlaceholderAndKeepsItOnRename(t *testing.T) {
	t.Parallel()
	m, sec, _ := pickerModel(t, savedConn("fm-old", "up"))
	sec.m["fm-old"] = "s3cr3t-Pw"
	m = presses(m, "e")
	if !strings.Contains(screen(m), "stored in keyring") {
		t.Fatalf("no placeholder:\n%s", screen(m))
	}
	m = presses(m, "ctrl+u", "ctrl+k")
	m = typeIn(m, "fm-renamed")
	m = presses(m, "ctrl+s")
	if sec.m["fm-renamed"] != "s3cr3t-Pw" || sec.m["fm-old"] != "" {
		t.Fatalf("keyring %v", sec.m)
	}
	if c, _ := m.picker.Selected(); c.Name != "fm-renamed" {
		t.Fatalf("selected %q", c.Name)
	}
}

func TestSaveErrorsStayInTheForm(t *testing.T) {
	t.Parallel()
	m, _, path := pickerModel(t, savedConn("fm-dup", "up"))
	m = typeIn(presses(m, "a"), "fm-dup")
	m = presses(m, "ctrl+s")
	if s := screen(m); !m.formOpen || !strings.Contains(s, `a connection named "fm-dup" already exists`) {
		t.Fatalf("duplicate not reported:\n%s", s)
	}
	// a write failure keeps the form, says so and leaves the store as it was
	m = presses(m, "ctrl+u", "ctrl+k")
	m = typeIn(m, "fm-fail")
	// the directory of the file becomes a plain file, so nothing can be written there
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Dir(path), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m = presses(m, "ctrl+s")
	if s := screen(m); !m.formOpen || !strings.Contains(s, "could not save connections:") {
		t.Fatalf("write failure not reported:\n%s", s)
	}
	if got := len(m.savedConnections()); got != 1 {
		t.Fatalf("%d connections kept in memory, want 1", got)
	}
	// a rename that cannot be written is undone in memory
	m = presses(m, "esc", "e")
	m = typeIn(m, "x")
	m = presses(m, "ctrl+s")
	if c := m.savedConnections()[0]; c.Name != "fm-dup" {
		t.Fatalf("the failed rename stayed in memory: %q", c.Name)
	}
}

func TestFormTestKeepsTheFormOpen(t *testing.T) {
	t.Parallel()
	m, sec, _ := pickerModel(t, savedConn("fm-t", "up"))
	sec.m["fm-t"] = "s3cr3t-Pw"
	m = presses(m, "e", "ctrl+t")
	status, _ := lastLines(m)
	if !m.formOpen || status != "connection ok: Fake 1.0" || m.statusKind != statusSuccess {
		t.Fatalf("form open %v, status %q", m.formOpen, status)
	}
	m = presses(m, "tab", "tab") // Driver, Host
	m = presses(m, "ctrl+u", "ctrl+k")
	m = typeIn(m, "down")
	m = presses(m, "ctrl+t")
	if status, _ = lastLines(m); !m.formOpen || !strings.HasPrefix(status, "connection failed:") {
		t.Fatalf("status %q", status)
	}
}

func TestFormCancelAndKeys(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("fm-c", "up"))
	m = presses(m, "a")
	m = presses(m, "?", "d", "q") // plain text, not help or the picker's keys
	if m.overlay != overlayNone || !strings.Contains(screen(m), "?dq") {
		t.Fatalf("keys did not reach the field:\n%s", screen(m))
	}
	m = send(m, tea.PasteMsg{Content: "ab"})
	if !strings.Contains(screen(m), "?dqab") {
		t.Fatalf("paste lost:\n%s", screen(m))
	}
	m = presses(m, "esc")
	if m.formOpen || !m.pickerOpen || strings.Contains(screen(m), "New connection") {
		t.Fatal("esc did not return to the picker")
	}
	m = presses(m, "a")
	if _, cmd := m.Update(press("ctrl+q")); cmd == nil {
		t.Fatal("ctrl+q must quit from the form")
	}
	// a paste while no form is open is ignored
	m = presses(m, "esc")
	if next, cmd := m.Update(tea.PasteMsg{Content: "x"}); cmd != nil || next.(Model).formOpen {
		t.Fatal("paste outside the form did something")
	}
}

func TestSaveAndEditHelpersWithoutDependencies(t *testing.T) {
	t.Parallel()
	got := saveCmd(nil, nil, connpicker.SaveMsg{Conn: conn.Connection{Name: "x"}})()
	if saved, ok := got.(connSavedMsg); !ok || saved.err == nil {
		t.Fatalf("saving without a store gave %+v", got)
	}
	ready := storedCmd(nil, conn.Connection{Name: "x"})().(editReadyMsg)
	if ready.stored || ready.conn.Name != "x" {
		t.Fatalf("ready %+v", ready)
	}
}
