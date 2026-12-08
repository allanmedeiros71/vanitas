package connpicker

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
)

func newForm(t *testing.T, existing *conn.Connection, stored bool) Form {
	t.Helper()
	return NewForm(existing, stored, styles(t, false), keymap.Defaults())
}

// fkey builds a key press for the form tests.
func fkey(s string) tea.KeyPressMsg {
	special := map[string]tea.KeyPressMsg{
		"tab":       {Code: tea.KeyTab},
		"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift},
		"left":      {Code: tea.KeyLeft},
		"right":     {Code: tea.KeyRight},
		"up":        {Code: tea.KeyUp},
		"down":      {Code: tea.KeyDown},
		"esc":       {Code: tea.KeyEscape},
		"space":     {Code: tea.KeySpace, Text: " "},
		"ctrl+s":    {Code: 's', Mod: tea.ModCtrl},
		"ctrl+t":    {Code: 't', Mod: tea.ModCtrl},
	}
	if k, ok := special[s]; ok {
		return k
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

// send feeds the keys and returns the form plus the message of the last command, if any.
func send(f Form, keys ...string) (Form, tea.Msg) {
	var msg tea.Msg
	for _, k := range keys {
		var cmd tea.Cmd
		f, cmd = f.Update(fkey(k))
		msg = nil
		if cmd != nil {
			msg = cmd()
		}
	}
	return f, msg
}

func typed(f Form, text string) Form {
	for _, r := range text {
		f, _ = send(f, string(r))
	}
	return f
}

func plainView(f Form) string { return ansi.Strip(f.View(120, 30)) }

func TestFieldCountsPerDriver(t *testing.T) {
	t.Parallel()
	for driver, want := range map[string]int{"postgres": 12, "mysql": 11, "sqlite": 6} {
		if got := len(fieldsFor(driver)); got != want {
			t.Errorf("%s: %d fields, want %d", driver, got, want)
		}
	}
}

func TestTabVisitsEveryVisibleFieldOnceAndWraps(t *testing.T) {
	t.Parallel()
	for driver, want := range map[string]int{"postgres": 12, "mysql": 11, "sqlite": 6} {
		f := newForm(t, &conn.Connection{Name: "x", Driver: driver, Host: "h", Path: "p"}, false)
		seen := map[fieldID]bool{f.focus: true}
		for range want - 1 {
			f, _ = send(f, "tab")
			seen[f.focus] = true
		}
		if len(seen) != want {
			t.Errorf("%s: tab visited %d fields, want %d", driver, len(seen), want)
		}
		if f, _ = send(f, "tab"); f.focus != fName {
			t.Errorf("%s: tab did not wrap to Name", driver)
		}
		if f, _ = send(f, "shift+tab"); f.focus != fColor {
			t.Errorf("%s: shift+tab did not wrap to Color", driver)
		}
		if f, _ = send(f, "up"); f.focus != fProduction {
			t.Errorf("%s: up did not move back", driver)
		}
	}
}

func TestNewFormDefaults(t *testing.T) {
	t.Parallel()
	s := plainView(newForm(t, nil, false))
	for _, want := range []string{"New connection", "◂ postgres ▸", "localhost", "5432", "◂ prefer ▸", "[ ]"} {
		if !strings.Contains(s, want) {
			t.Errorf("view lacks %q:\n%s", want, s)
		}
	}
}

func TestPasswordIsMasked(t *testing.T) {
	t.Parallel()
	f := newForm(t, nil, false)
	f = f.focusOn(fPassword)
	f = typed(f, "s3cr3t-Pw")
	s := plainView(f)
	if !strings.Contains(s, strings.Repeat("•", 9)) {
		t.Errorf("no nine bullets:\n%s", s)
	}
	if strings.Contains(s, "s3cr3t") || strings.Contains(f.View(120, 30), "s3cr3t-Pw") {
		t.Errorf("the password is on screen:\n%s", s)
	}
}

func TestPasswordPlaceholderWhenEditing(t *testing.T) {
	t.Parallel()
	c := &conn.Connection{Name: "x", Driver: "postgres", Host: "h"}
	if s := plainView(newForm(t, c, true)); !strings.Contains(s, "stored in keyring") || !strings.Contains(s, "Edit connection") {
		t.Errorf("stored placeholder missing:\n%s", s)
	}
	if s := plainView(newForm(t, c, false)); !strings.Contains(s, "not stored") {
		t.Errorf("not-stored placeholder missing:\n%s", s)
	}
}

func TestDriverChangeUpdatesAnUntouchedPortOnly(t *testing.T) {
	t.Parallel()
	f, _ := send(newForm(t, nil, false), "tab") // Driver
	for _, step := range []struct{ key, port string }{{"right", "3306"}, {"right", ""}, {"right", "5432"}, {"left", ""}} {
		f, _ = send(f, step.key)
		if got := f.inputs[fPort].Value(); got != step.port {
			t.Fatalf("after %s the port is %q, want %q", step.key, got, step.port)
		}
	}
	// a typed port survives a driver change
	f, _ = send(f, "left", "tab", "tab") // mysql, Host, Port
	f = typed(f, "7")
	f, _ = send(f, "shift+tab", "shift+tab", "right")
	if got := f.inputs[fPort].Value(); got != "33067" {
		t.Errorf("edited port became %q", got)
	}
}

func TestSQLiteToPostgresInEditShowsDefaults(t *testing.T) {
	t.Parallel()
	f := newForm(t, &conn.Connection{Name: "x", Driver: "sqlite", Path: "/a.db"}, false)
	f, _ = send(f, "tab", "left", "left") // sqlite -> mysql -> postgres
	if f.inputs[fHost].Value() != "localhost" || f.inputs[fPort].Value() != "5432" {
		t.Errorf("host %q port %q", f.inputs[fHost].Value(), f.inputs[fPort].Value())
	}
}

func TestLeftRightAndSpaceBelongToTheTextInput(t *testing.T) {
	t.Parallel()
	f := typed(newForm(t, nil, false), "ab")
	f, _ = send(f, "left", "space", "right")
	if got := f.inputs[fName].Value(); got != "a b" {
		t.Errorf("name %q, want %q", got, "a b")
	}
	if f.checked[fReadOnly] || f.choice[fDriver] != 0 {
		t.Error("a choice or checkbox changed")
	}
}

func TestSpaceTogglesACheckboxAndChoicesWrap(t *testing.T) {
	t.Parallel()
	f := newForm(t, nil, false).focusOn(fReadOnly)
	f, _ = send(f, "space")
	if !f.checked[fReadOnly] || !strings.Contains(plainView(f), "[x]") {
		t.Error("space did not check the box")
	}
	f, _ = send(f, "space", "left", "right") // left and right do nothing on a checkbox
	if f.checked[fReadOnly] {
		t.Error("second space did not uncheck")
	}
	f = f.focusOn(fSSLMode)
	if f, _ = send(f, "right", "right", "right", "right"); f.choice[fSSLMode] != 0 {
		t.Errorf("ssl mode %d, want wrapped to disable", f.choice[fSSLMode])
	}
	if f, _ = send(f, "left"); sslModes[f.choice[fSSLMode]] != "verify-full" {
		t.Error("left did not wrap back")
	}
}

func TestSaveBuildsTheConnection(t *testing.T) {
	t.Parallel()
	f := typed(newForm(t, nil, false), "team")
	f = typed(f.focusOn(fUser), "app")
	f = typed(f.focusOn(fPassword), "pw")
	f = f.focusOn(fProduction)
	f, _ = send(f, "space")
	_, msg := send(f, "ctrl+s")
	save, ok := msg.(SaveMsg)
	if !ok {
		t.Fatalf("got %T, want SaveMsg", msg)
	}
	want := conn.Connection{Name: "team", Driver: "postgres", Host: "localhost", Port: 5432, User: "app", SSLMode: "prefer", Production: true}
	if save.Conn.Name != want.Name || save.Conn.Host != want.Host || save.Conn.Port != 5432 || save.Conn.User != "app" ||
		save.Conn.SSLMode != "prefer" || !save.Conn.Production || save.Conn.ReadOnly {
		t.Errorf("conn %+v, want %+v", save.Conn, want)
	}
	if save.OldName != "" || save.Password != "pw" {
		t.Errorf("old %q password %q", save.OldName, save.Password)
	}
}

func TestSaveValidatesAndFocusesTheField(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		setup func(Form) Form
		msg   string
		field fieldID
	}{
		{"name", func(f Form) Form { return f }, "name is required", fName},
		{"host", func(f Form) Form { f.inputs[fHost].SetValue(""); return typed(f, "x") }, "host is required", fHost},
		{"port", func(f Form) Form { f.inputs[fPort].SetValue("abc"); return typed(f, "x") }, "port must be a number from 1 to 65535", fPort},
		{"port range", func(f Form) Form { f.inputs[fPort].SetValue("70000"); return typed(f, "x") }, "port must be a number from 1 to 65535", fPort},
		{"color", func(f Form) Form { f.inputs[fColor].SetValue("red"); return typed(f, "x") }, "color must be #RRGGBB", fColor},
	} {
		f := tc.setup(newForm(t, nil, false))
		f, msg := send(f, "ctrl+s")
		if msg != nil {
			t.Errorf("%s: got %T, want nothing", tc.name, msg)
		}
		if f.focus != tc.field || !strings.Contains(plainView(f), tc.msg) {
			t.Errorf("%s: focus %d, view:\n%s", tc.name, f.focus, plainView(f))
		}
	}
}

func TestSQLiteNeedsAFile(t *testing.T) {
	t.Parallel()
	f := typed(newForm(t, nil, false), "lite")
	f = f.focusOn(fDriver)
	f, _ = send(f, "right", "right", "ctrl+s")
	if f.focus != fFile || !strings.Contains(plainView(f), "file is required") {
		t.Errorf("focus %d:\n%s", f.focus, plainView(f))
	}
	f = typed(f, "/a.db")
	_, msg := send(f, "ctrl+s")
	save, ok := msg.(SaveMsg)
	if !ok || save.Conn.Path != "/a.db" || save.Conn.Host != "" || save.Conn.Port != 0 || save.Password != "" {
		t.Errorf("save %+v", msg)
	}
}

func TestEditKeepsTemplatesPortZeroAndHiddenFields(t *testing.T) {
	t.Parallel()
	orig := conn.Connection{
		Name: "prod", Driver: "mysql", Host: "10.0.0.5", User: "${PROD_USER}",
		Params: map[string]string{"tls": "x"}, SSH: map[string]any{"host": "jump"},
	}
	f := newForm(t, &orig, true)
	if s := plainView(f); !strings.Contains(s, "${PROD_USER}") {
		t.Errorf("template not shown as written:\n%s", s)
	}
	_, msg := send(f, "ctrl+s")
	save, ok := msg.(SaveMsg)
	if !ok {
		t.Fatalf("got %T", msg)
	}
	c := save.Conn
	if c.User != "${PROD_USER}" || c.Port != 0 || c.SSLMode != "" || c.Params["tls"] != "x" || c.SSH["host"] != "jump" {
		t.Errorf("conn %+v", c)
	}
	if save.OldName != "prod" || save.Password != "" {
		t.Errorf("old %q password %q", save.OldName, save.Password)
	}
}

func TestTestMessageCarriesTheTypedPassword(t *testing.T) {
	t.Parallel()
	f := typed(newForm(t, nil, false), "x")
	f = typed(f.focusOn(fPassword), "pw")
	_, msg := send(f, "ctrl+t")
	got, ok := msg.(FormTestMsg)
	if !ok || got.Password != "pw" || got.Conn.Name != "x" {
		t.Errorf("msg %+v", msg)
	}
	if _, msg := send(newForm(t, nil, false), "ctrl+t"); msg != nil {
		t.Errorf("an invalid form tested: %T", msg)
	}
}

func TestEscCancels(t *testing.T) {
	t.Parallel()
	if _, msg := send(newForm(t, nil, false), "esc"); msg != (FormCancelledMsg{}) {
		t.Errorf("got %T", msg)
	}
}

func TestSetErrorShowsTheMessageAndFocusesItsField(t *testing.T) {
	t.Parallel()
	f := newForm(t, nil, false).SetError(&conn.FieldError{Field: "name", Msg: `a connection named "x" already exists`})
	if f.focus != fName || !strings.Contains(plainView(f), `a connection named "x" already exists`) {
		t.Errorf("focus %d:\n%s", f.focus, plainView(f))
	}
	f = f.focusOn(fUser).SetError(errors.New("could not save connections: disk full"))
	if f.focus != fUser || !strings.Contains(plainView(f), "disk full") {
		t.Errorf("a plain error moved the focus or was lost:\n%s", plainView(f))
	}
	// a field the driver hides is not focused
	f = newForm(t, nil, false).focusOn(fDriver)
	f, _ = send(f, "right", "right")
	if f = f.SetError(&conn.FieldError{Field: "host", Msg: "host is required"}); f.focus != fDriver {
		t.Errorf("focused the hidden field %d", f.focus)
	}
}

func TestFormViewTinyAreaAndKeyMap(t *testing.T) {
	t.Parallel()
	f := newForm(t, nil, false)
	if f.View(4, 4) != "" {
		t.Error("a tiny area must draw nothing")
	}
	if got := len(f.KeyMap()); got != 8 {
		t.Errorf("KeyMap has %d bindings, want 8", got)
	}
}

func TestPickerAddAndEditKeys(t *testing.T) {
	t.Parallel()
	m := newPicker(t, sample())
	if _, msg := do(m, "a"); msg != (AddMsg{}) {
		t.Errorf("a gave %T", msg)
	}
	if _, msg := do(m, "down", "e"); msg == nil || msg.(EditMsg).Conn.Name != "local-pg" {
		t.Errorf("e gave %+v", msg)
	}
	if _, msg := do(newPicker(t, nil), "e"); msg != nil {
		t.Errorf("e on an empty picker gave %T", msg)
	}
}

func TestPasteGoesToTheFocusedTextInput(t *testing.T) {
	t.Parallel()
	f, _ := newForm(t, nil, false).Update(tea.PasteMsg{Content: "pasted"})
	if got := f.inputs[fName].Value(); got != "pasted" {
		t.Errorf("name %q", got)
	}
}
