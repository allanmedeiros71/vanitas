package app

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db"
)

// saved connections must use a driver the store accepts: the fake driver answers to "postgres" too
// (this package never links the real one).
func init() {
	db.Register("postgres", fakeDriver{})
	for name, code := range map[string]rune{"enter": tea.KeyEnter, "up": tea.KeyUp, "down": tea.KeyDown, "backspace": tea.KeyBackspace} {
		namedKeys[name] = tea.KeyPressMsg{Code: code}
	}
}

// memSecrets is an in-memory secret store; err, when set, makes every call fail.
type memSecrets struct {
	mu  sync.Mutex
	m   map[string]string
	err error
}

func (s *memSecrets) Get(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return "", s.err
	}
	pw, ok := s.m[name]
	if !ok {
		return "", conn.ErrSecretNotFound
	}
	return pw, nil
}

func (s *memSecrets) Set(name, pw string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.m[name] = pw
	return nil
}

func (s *memSecrets) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	if _, ok := s.m[name]; !ok {
		return conn.ErrSecretNotFound
	}
	delete(s.m, name)
	return nil
}

func savedConn(name, host string) conn.Connection {
	return conn.Connection{Name: name, Driver: "postgres", Host: host, Port: 5432, User: "app", Database: name}
}

// pickerModel is a 120x40 model with the picker open over the saved connections.
func pickerModel(t *testing.T, conns ...conn.Connection) (Model, *memSecrets, string) {
	t.Helper()
	opts := testOptions(t, "vanitas")
	path := filepath.Join(t.TempDir(), "connections.toml")
	s, _, err := conn.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range conns {
		if err := s.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	sec := &memSecrets{m: map[string]string{}}
	opts.Store, opts.Resolver = s, conn.Resolver{Secrets: sec}
	opts.Start.Picker = true
	return sized(newTestModel(t, opts), 120, 40), sec, path
}

func lastLines(m Model) (status, footer string) {
	lines := strings.Split(screen(m), "\n")
	return strings.TrimSpace(lines[len(lines)-2]), strings.TrimSpace(lines[len(lines)-1])
}

func TestPickerOpensAtStartupInPlaceOfTheBody(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("alpha", "up"), savedConn("beta", "up"))
	s := screen(m)
	for _, want := range []string{"vanitas ─ no connection", "Connections", "alpha", "beta"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "Explorer") || strings.Contains(s, "No tabs open") {
		t.Errorf("the body is still shown:\n%s", s)
	}
	if _, footer := lastLines(m); footer != "enter connect  a add  e edit  d delete  t test  / filter  esc close  ? help" {
		t.Errorf("footer %q", footer)
	}
}

func TestPickerViewFitsTheWindow(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {120, 40}} {
		m, _, _ := pickerModel(t, savedConn("alpha", "up"))
		m = sized(m, sz[0], sz[1])
		lines := strings.Split(screen(m), "\n")
		if len(lines) != sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for _, l := range lines {
			if w := len([]rune(l)); w != sz[0] {
				t.Errorf("%dx%d: a line is %d cells wide", sz[0], sz[1], w)
			}
		}
	}
}

func TestPickerConnectsAndClosesOnSuccess(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("pk-ok", "up"))
	m = presses(m, "enter")
	if m.pickerOpen || !strings.Contains(screen(m), "connected to pk-ok · Fake 1.0") {
		t.Fatalf("picker still open or not connected:\n%s", screen(m))
	}
	if got := strings.TrimRight(title(m), " "); got != "vanitas ─ conn: pk-ok ─ db: pk-ok" {
		t.Fatalf("title %q", got)
	}
}

func TestPickerStaysOpenOnAFailedConnectionAndKeepsTheOldOne(t *testing.T) {
	t.Parallel()
	m, sec, _ := pickerModel(t, savedConn("pk-a", "up"), savedConn("pk-bad", "down"))
	sec.m["pk-bad"] = "s3cr3t-Pw"
	m = presses(m, "enter") // pk-a
	old := fakeConnFor(t, "pk-a")
	m = presses(m, "space", "c")
	if !m.pickerOpen || !strings.Contains(screen(m), "› ") {
		t.Fatalf("leader c did not open the picker:\n%s", screen(m))
	}
	m = presses(m, "down", "enter")
	status, _ := lastLines(m)
	if !m.pickerOpen || !strings.HasPrefix(status, "could not connect to pk-bad: fake: connection refused") {
		t.Fatalf("picker open %v, status %q", m.pickerOpen, status)
	}
	if strings.Contains(screen(m), "s3cr3t-Pw") {
		t.Fatalf("password on screen:\n%s", screen(m))
	}
	if old.closed.Load() != 0 || !strings.Contains(title(m), "conn: pk-a") {
		t.Fatalf("the old connection was lost: closed %d, title %q", old.closed.Load(), title(m))
	}
}

func TestLeaderCSelectsTheCurrentConnectionAndEscReturns(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("pk-one", "up"), savedConn("pk-two", "up"))
	m = presses(m, "down", "enter") // connect to pk-two
	m = presses(m, "space", "c")
	c, ok := m.picker.Selected()
	if !ok || c.Name != "pk-two" {
		t.Fatalf("selected %q, want the current connection", c.Name)
	}
	m = presses(m, "esc")
	if m.pickerOpen || !strings.Contains(title(m), "conn: pk-two") {
		t.Fatalf("picker open %v, title %q", m.pickerOpen, title(m))
	}
}

func TestFailedStartTargetOpensThePickerSelectingIt(t *testing.T) {
	t.Parallel()
	opts := testOptions(t, "vanitas")
	bad := savedConn("pk-start", "down")
	s, _, err := conn.Load(filepath.Join(t.TempDir(), "connections.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add(bad); err != nil {
		t.Fatal(err)
	}
	opts.Store, opts.Start.Target = s, &conn.Target{Conn: bad}
	m := sized(newTestModel(t, opts), 120, 40)
	if m.pickerOpen {
		t.Fatal("the picker opened before the connection failed")
	}
	m = runCmd(m, m.Init())
	status, _ := lastLines(m)
	if !m.pickerOpen || !strings.HasPrefix(status, "could not connect to pk-start:") {
		t.Fatalf("picker open %v, status %q", m.pickerOpen, status)
	}
}

func TestPickerTestsAConnection(t *testing.T) {
	t.Parallel()
	m, sec, _ := pickerModel(t, savedConn("pk-t-up", "up"), savedConn("pk-t-down", "down"), savedConn("pk-t-auth", "auth"))
	sec.m["pk-t-down"] = "s3cr3t-Pw"
	m = presses(m, "t")
	if status, _ := lastLines(m); status != "connection ok: Fake 1.0" || m.statusKind != statusSuccess {
		t.Fatalf("status %q (%v)", status, m.statusKind)
	}
	if m.session.conn != nil {
		t.Fatal("testing must not leave a connection open")
	}
	if c := fakeConnFor(t, "pk-t-up"); c.closed.Load() != 1 {
		t.Fatalf("the tested connection was closed %d times", c.closed.Load())
	}
	m = presses(m, "down", "t")
	status, _ := lastLines(m)
	if !strings.HasPrefix(status, "connection failed: fake: connection refused") || m.statusKind != statusError {
		t.Fatalf("status %q (%v)", status, m.statusKind)
	}
	if strings.Contains(screen(m), "s3cr3t-Pw") {
		t.Fatalf("password on screen:\n%s", screen(m))
	}
	m = presses(m, "down", "t") // an authentication error with no known password: no prompt
	if status, _ = lastLines(m); !strings.HasPrefix(status, "connection failed:") || m.overlay != overlayNone || !m.pickerOpen {
		t.Fatalf("status %q, overlay %v", status, m.overlay)
	}
}

func TestTestingShowsProgress(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("pk-p", "up"))
	_, cmd := m.Update(press("t"))
	if cmd == nil {
		t.Fatal("no command")
	}
	next, test := m.Update(cmd()) // the picker's TestMsg; the test itself is the command it returns
	if test == nil {
		t.Fatal("no test command")
	}
	if status, _ := lastLines(next.(Model)); status != "Testing pk-p…" {
		t.Fatalf("status %q", status)
	}
}

func TestDeleteAfterConfirmation(t *testing.T) {
	t.Parallel()
	m, sec, path := pickerModel(t, savedConn("pk-keep", "up"), savedConn("pk-gone", "up"))
	sec.m["pk-gone"] = "s3cr3t-Pw"
	m = presses(m, "down", "d")
	s := screen(m)
	if !strings.Contains(s, `Delete connection "pk-gone"?`) || !strings.Contains(s, "The saved password is removed from the keyring too.") {
		t.Fatalf("no confirmation:\n%s", s)
	}
	if _, footer := lastLines(m); footer != "y delete  n cancel" {
		t.Fatalf("footer %q", footer)
	}
	m = presses(m, "x") // ignored
	if m.overlay != overlayConfirm {
		t.Fatal("a stray key closed the confirmation")
	}
	m = presses(m, "n")
	if m.overlay != overlayNone || len(m.savedConnections()) != 2 {
		t.Fatal("cancel deleted something or kept the modal")
	}
	m = presses(m, "d", "esc")
	if m.overlay != overlayNone || len(m.savedConnections()) != 2 {
		t.Fatal("esc must cancel")
	}
	m = presses(m, "d", "y")
	if status, _ := lastLines(m); status != "deleted pk-gone" || len(m.savedConnections()) != 1 {
		t.Fatalf("status %q, %d saved", status, len(m.savedConnections()))
	}
	if _, ok := sec.m["pk-gone"]; ok {
		t.Fatal("the password is still in the keyring")
	}
	reloaded, _, err := conn.Load(path)
	if err != nil || len(reloaded.List()) != 1 || reloaded.List()[0].Name != "pk-keep" {
		t.Fatalf("file holds %v (%v)", reloaded.List(), err)
	}
	if s := screen(m); strings.Contains(s, "pk-gone") && !strings.Contains(s, "deleted pk-gone") {
		t.Fatalf("the row is still listed:\n%s", s)
	}
}

func TestDeleteWithTheKeyringUnavailableWarns(t *testing.T) {
	t.Parallel()
	m, sec, path := pickerModel(t, savedConn("pk-nokr", "up"))
	sec.err = conn.ErrKeyringUnavailable
	m = presses(m, "d", "y")
	status, _ := lastLines(m)
	if !strings.HasPrefix(status, "deleted pk-nokr · keyring unavailable") || m.statusKind != statusWarning {
		t.Fatalf("status %q (%v)", status, m.statusKind)
	}
	if reloaded, _, err := conn.Load(path); err != nil || len(reloaded.List()) != 0 {
		t.Fatalf("the entry is still in the file: %v (%v)", reloaded.List(), err)
	}
	if !strings.Contains(screen(m), "No connections yet") {
		t.Fatalf("picker not refreshed:\n%s", screen(m))
	}
}

func TestDeleteFailureIsShown(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("pk-f", "up"))
	next, _ := m.Update(deletedMsg{name: "pk-f", err: errors.New("disk full")})
	status, _ := lastLines(next.(Model))
	if status != "could not save connections: disk full" || next.(Model).statusKind != statusError {
		t.Fatalf("status %q", status)
	}
	if got := deleteCmd(nil, nil, "x")().(deletedMsg); got.err == nil {
		t.Fatal("deleting without a store must fail")
	}
}

func TestDeleteWithoutASecretStore(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("pk-ns", "up"))
	m.opts.Resolver.Secrets = nil
	m = presses(m, "d", "y")
	if status, _ := lastLines(m); status != "deleted pk-ns" {
		t.Fatalf("status %q", status)
	}
}

func TestPickerHelpAndGlobalKeys(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("alpha", "up"))
	m = presses(m, "?")
	s := screen(m)
	if !strings.Contains(s, "Help — Connections") || !strings.Contains(s, "enter  connect") || !strings.Contains(s, "Global") {
		t.Fatalf("help:\n%s", s)
	}
	m = presses(m, "esc")
	if m.overlay != overlayNone || !m.pickerOpen {
		t.Fatal("closing the help must return to the picker")
	}
	m = presses(m, "space")
	if m.overlay != overlayNone {
		t.Fatal("the leader must not open over the picker")
	}
	_, cmd := m.Update(press("ctrl+q"))
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("ctrl+q must quit from the picker")
	}
	m = presses(m, "/", "?", "q")
	if m.overlay != overlayNone || !m.picker.Filtering() {
		t.Fatal("while filtering ? is text, not help")
	}
	_, cmd = m.Update(press("ctrl+q"))
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("ctrl+q must quit while filtering too")
	}
}

func TestPickerEscClosesTheStartupPicker(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("alpha", "up"))
	m = presses(m, "esc")
	if m.pickerOpen || !strings.Contains(screen(m), "Explorer") {
		t.Fatalf("the shell is not back:\n%s", screen(m))
	}
}

func TestPromptCancelReturnsToThePicker(t *testing.T) {
	t.Parallel()
	m, _, _ := pickerModel(t, savedConn("pk-auth", "auth"))
	m = presses(m, "enter")
	if m.overlay != overlayPrompt {
		t.Fatalf("no password prompt:\n%s", screen(m))
	}
	m = presses(m, "x", "esc")
	if !m.pickerOpen || m.overlay != overlayNone {
		t.Fatal("cancelling the prompt must leave the picker open")
	}
	m = presses(m, "enter", "w", "r", "o", "n", "g", "enter")
	status, _ := lastLines(m)
	if !m.pickerOpen || !strings.HasPrefix(status, "could not connect to pk-auth:") || strings.Contains(screen(m), "wrong") {
		t.Fatalf("picker open %v, status %q", m.pickerOpen, status)
	}
}
