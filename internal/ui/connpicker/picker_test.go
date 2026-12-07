package connpicker

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func styles(t *testing.T, noColor bool) theme.Styles {
	t.Helper()
	th, _, err := theme.Load("vanitas", nil)
	if err != nil {
		t.Fatal(err)
	}
	return theme.NewStyles(th, noColor)
}

func sample() []conn.Connection {
	return []conn.Connection{
		{Name: "notes", Driver: "sqlite", Path: "/data/seed.db"},
		{Name: "local-pg", Driver: "postgres", Host: "127.0.0.1", Port: 5432, User: "app", Database: "app"},
		{Name: "shop", Driver: "mysql", Host: "db.test", User: "report", Database: "shop", ReadOnly: true, Production: true, Color: "#dd1144"},
	}
}

func newPicker(t *testing.T, conns []conn.Connection) Model {
	t.Helper()
	return New(conns, styles(t, false), keymap.Defaults()).Focus()
}

func press(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

// do sends the keys and returns the model plus the message of the last command, if any.
func do(m Model, keys ...string) (Model, tea.Msg) {
	var msg tea.Msg
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = m.Update(press(k))
		msg = nil
		if cmd != nil {
			msg = cmd()
		}
	}
	return m, msg
}

func selectedName(t *testing.T, m Model) string {
	t.Helper()
	c, ok := m.Selected()
	if !ok {
		return ""
	}
	return c.Name
}

func TestFilterMatchesNameDriverTargetCaseInsensitively(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		filter string
		want   []string
	}{
		{"SH", []string{"shop"}},
		{"postgres", []string{"local-pg"}},
		{"MYSQL", []string{"shop"}},
		{"127.0.0.1", []string{"local-pg"}},
		{"/data", []string{"notes"}},
		{"o", []string{"notes", "local-pg", "shop"}},
		{"zzz", nil},
	} {
		m := newPicker(t, sample())
		m, _ = do(m, "/")
		for _, r := range tc.filter {
			m, _ = do(m, string(r))
		}
		var got []string
		for _, c := range m.visible() {
			got = append(got, c.Name)
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("filter %q lists %v, want %v", tc.filter, got, tc.want)
		}
	}
}

func TestSelectionStaysOnTheSameConnectionWhileFiltering(t *testing.T) {
	t.Parallel()
	m := newPicker(t, sample())
	m, _ = do(m, "down", "down") // shop
	m, _ = do(m, "/", "o")       // all three still match
	if got := selectedName(t, m); got != "shop" {
		t.Fatalf("selection %q after a filter that keeps it", got)
	}
	m, _ = do(m, "p") // "op": only shop
	if got := selectedName(t, m); got != "shop" {
		t.Fatalf("selection %q", got)
	}
	m, _ = do(m, "backspace", "backspace", "n") // "n": notes, none of the others... local-pg has no n? it has no "n"
	if got := selectedName(t, m); got != "notes" {
		t.Fatalf("selection %q after the selected row was filtered out", got)
	}
}

func TestEscClearsTheFilterBeforeClosing(t *testing.T) {
	t.Parallel()
	m := newPicker(t, sample())
	m, _ = do(m, "/", "s", "h")
	m, msg := do(m, "esc")
	if msg != nil || m.Filtering() || len(m.visible()) != 3 {
		t.Fatalf("esc in filter mode: msg %v, filtering %v, rows %d", msg, m.Filtering(), len(m.visible()))
	}
	m, _ = do(m, "/", "s", "h", "enter") // leave filter mode, keep the filter
	if m.Filtering() || len(m.visible()) != 1 {
		t.Fatalf("enter must leave filter mode and keep the filter: filtering %v, rows %d", m.Filtering(), len(m.visible()))
	}
	m, msg = do(m, "esc")
	if msg != nil || len(m.visible()) != 3 {
		t.Fatalf("esc with a filter set must clear it first: msg %v, rows %d", msg, len(m.visible()))
	}
	if _, msg = do(m, "esc"); msg != (ClosedMsg{}) {
		t.Fatalf("esc without a filter gave %v, want ClosedMsg", msg)
	}
}

func TestActionsEmitTheSelectedConnection(t *testing.T) {
	t.Parallel()
	m := newPicker(t, sample())
	m, _ = do(m, "down")
	for key, want := range map[string]tea.Msg{
		"enter": ConnectMsg{Conn: sample()[1]},
		"t":     TestMsg{Conn: sample()[1]},
		"d":     DeleteMsg{Conn: sample()[1]},
	} {
		_, got := do(m, key)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("key %q gave %v, want %v", key, got, want)
		}
	}
}

func TestMovementStopsAtTheEnds(t *testing.T) {
	t.Parallel()
	m := newPicker(t, sample())
	m, _ = do(m, "up")
	if got := selectedName(t, m); got != "notes" {
		t.Fatalf("up at the top: %q", got)
	}
	m, _ = do(m, "down", "down", "down", "down")
	if got := selectedName(t, m); got != "shop" {
		t.Fatalf("down at the bottom: %q", got)
	}
}

func TestEmptyAndNoMatchTexts(t *testing.T) {
	t.Parallel()
	m := newPicker(t, nil)
	if v := ansi.Strip(m.View(80, 20)); !strings.Contains(v, "No connections yet · press a to add one") {
		t.Fatalf("empty picker:\n%s", v)
	}
	if _, msg := do(m, "enter"); msg != nil {
		t.Fatalf("nothing is selected, yet enter gave %v", msg)
	}
	if _, ok := m.Selected(); ok {
		t.Fatal("empty picker has a selection")
	}
	m = newPicker(t, sample())
	m, _ = do(m, "/", "z", "z")
	v := ansi.Strip(m.View(80, 20))
	if !strings.Contains(v, "No matching connections") || !strings.Contains(v, "Filter: zz") {
		t.Fatalf("no match:\n%s", v)
	}
	if _, msg := do(m, "enter"); msg != nil {
		t.Fatalf("leaving filter mode emitted %v", msg)
	}
}

func TestRowsText(t *testing.T) {
	t.Parallel()
	m := newPicker(t, sample())
	v := ansi.Strip(m.View(100, 12))
	for _, want := range []string{
		"Connections",
		"› ",
		"notes     sqlite  /data/seed.db",
		"local-pg  postgres  app@127.0.0.1:5432/app",
		"● shop      mysql  report@db.test:3306/shop  RO  PROD",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
	if strings.Count(v, "›") != 1 {
		t.Errorf("exactly one row carries the marker:\n%s", v)
	}
}

func TestViewNeverWiderThanTheWidth(t *testing.T) {
	t.Parallel()
	for _, noColor := range []bool{false, true} {
		for _, sz := range [][2]int{{80, 24}, {120, 40}, {30, 6}} {
			m := New(sample(), styles(t, noColor), keymap.Defaults()).Focus()
			m, _ = do(m, "/", "o")
			v := m.View(sz[0], sz[1])
			if w, h := lipgloss.Width(v), lipgloss.Height(v); w != sz[0] || h != sz[1] {
				t.Errorf("noColor=%v %dx%d: view is %dx%d", noColor, sz[0], sz[1], w, h)
			}
		}
	}
}

func TestManyConnectionsScrollWithTheSelectionVisible(t *testing.T) {
	t.Parallel()
	var conns []conn.Connection
	for i := range 50 {
		conns = append(conns, conn.Connection{Name: fmt.Sprintf("c%02d", i), Driver: "sqlite", Path: "x.db"})
	}
	m := newPicker(t, conns)
	for i := range 49 {
		m, _ = do(m, "down")
		var marked string
		for _, line := range strings.Split(ansi.Strip(m.View(80, 10)), "\n") {
			if strings.Contains(line, "› ") {
				marked = line
			}
		}
		if !strings.Contains(marked, fmt.Sprintf("c%02d", i+1)) {
			t.Fatalf("selection c%02d not visible: marked row %q", i+1, marked)
		}
	}
	v := ansi.Strip(m.View(80, 10))
	if !strings.Contains(v, "c49") || strings.Contains(v, "c00") {
		t.Fatalf("not scrolled to the end:\n%s", v)
	}
	for range 49 {
		m, _ = do(m, "up")
	}
	if v = ansi.Strip(m.View(80, 10)); !strings.Contains(v, "c00") || strings.Contains(v, "c49") {
		t.Fatalf("not scrolled back to the top:\n%s", v)
	}
}

func TestSelectAndSetConnections(t *testing.T) {
	t.Parallel()
	m := newPicker(t, sample())
	m = m.Select("shop")
	if got := selectedName(t, m); got != "shop" {
		t.Fatalf("Select: %q", got)
	}
	if got := selectedName(t, m.Select("missing")); got != "shop" {
		t.Fatalf("selecting an unknown name changed the selection to %q", got)
	}
	m, _ = do(m, "/", "n", "o") // "no": notes only
	m = m.Select("shop")        // hidden by the filter: the filter is cleared
	if got := selectedName(t, m); got != "shop" || m.Filtering() || len(m.visible()) != 3 {
		t.Fatalf("Select of a hidden row: %q, filtering %v, rows %d", got, m.Filtering(), len(m.visible()))
	}
	after := m.SetConnections(sample()[:2]) // shop was removed
	if got := selectedName(t, after); got != "notes" {
		t.Fatalf("after removing the selection: %q", got)
	}
	if got := selectedName(t, m.SetConnections(sample()[1:])); got != "shop" {
		t.Fatalf("a kept selection moved: %q", got)
	}
}

func TestCapturesAndKeyMap(t *testing.T) {
	t.Parallel()
	m := newPicker(t, sample())
	for k, want := range map[string]bool{"enter": true, "d": true, "/": true, "x": false, "?": false} {
		if got := m.Captures(press(k)); got != want {
			t.Errorf("Captures(%q) = %v outside filter mode", k, got)
		}
	}
	m, _ = do(m, "/")
	for k, want := range map[string]bool{"x": true, "?": true, "d": true, "backspace": true, "enter": true} {
		if got := m.Captures(press(k)); got != want {
			t.Errorf("Captures(%q) = %v in filter mode", k, got)
		}
	}
	if m.Captures(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl}) {
		t.Error("ctrl+q must fall through to the global quit while filtering")
	}
	if got := len(m.KeyMap()); got != 7 {
		t.Errorf("KeyMap has %d bindings, want 7", got)
	}
	if got := m.Blur().focused; got {
		t.Error("Blur did not blur")
	}
}

func TestZeroModelViewDoesNotPanic(t *testing.T) {
	t.Parallel()
	var m Model
	if v := m.View(20, 5); v == "" {
		t.Fatal("empty view")
	}
}
