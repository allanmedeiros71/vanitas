package quicksearch

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func styles(t *testing.T) theme.Styles {
	t.Helper()
	th, _, err := theme.Load("vanitas", nil)
	if err != nil {
		t.Fatal(err)
	}
	return theme.NewStyles(th, true)
}

func item(name, kind, path string) Item {
	return Item{Name: name, Kind: kind, Path: path, Object: db.Object{Name: name}}
}

func sample() []Item {
	return []Item{
		item("orders", "table", "public"),
		item("order_items", "table", "public"),
		item("users", "table", "public"),
		item("external_id", "column", "users"),
		item("audit", "trigger", "public"),
	}
}

func newModel(t *testing.T, items []Item) Model {
	t.Helper()
	return New(Config{Items: items, Styles: styles(t)})
}

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "ctrl+n":
		return tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl}
	case "ctrl+p":
		return tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

// feed gives the keys to m and returns the last message a command produced.
func feed(m Model, keys ...string) (Model, tea.Msg) {
	var out tea.Msg
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = m.Update(key(k))
		if cmd != nil {
			out = cmd()
		}
	}
	return m, out
}

func typed(m Model, s string) Model {
	for _, r := range s {
		m, _ = feed(m, string(r))
	}
	return m
}

func TestRankingPutsTheTightestMatchFirst(t *testing.T) {
	t.Parallel()
	m := typed(newModel(t, sample()), "ordit")
	if lines := m.Lines(); len(lines) != 1 || lines[0] != "order_items  table  public" {
		t.Fatalf("lines %q", lines)
	}
	m = typed(newModel(t, sample()), "ord")
	if lines := m.Lines(); len(lines) != 2 || !strings.HasPrefix(lines[0], "orders  ") {
		t.Fatalf("shorter name first: %q", lines)
	}
	m = typed(newModel(t, sample()), "extid")
	if lines := m.Lines(); len(lines) != 1 || lines[0] != "external_id  column  users" {
		t.Fatalf("lines %q", lines)
	}
}

func TestOrderTiesBreakByNameThenKind(t *testing.T) {
	t.Parallel()
	items := []Item{
		item("ab", "column", "t"), item("ab", "view", "public"), item("ab", "table", "public"),
		item("aa", "sequence", "public"), item("ab", "function", "public"),
	}
	var got []string
	for _, l := range newModel(t, items).Lines() {
		got = append(got, strings.Join(strings.Fields(l), " "))
	}
	want := []string{"aa sequence public", "ab table public", "ab view public", "ab column t", "ab function public"}
	if !slices.Equal(got, want) {
		t.Fatalf("order %q, want %q", got, want)
	}
}

func TestAtMostFifteenLines(t *testing.T) {
	t.Parallel()
	var items []Item
	for i := range 40 {
		items = append(items, item(fmt.Sprintf("t%02d", i), "table", "public"))
	}
	m := newModel(t, items)
	if n := len(m.Lines()); n != 15 {
		t.Fatalf("%d lines", n)
	}
	if got := strings.Count(ansi.Strip(m.View(100, 40)), "public"); got != 15 {
		t.Fatalf("%d lines drawn", got)
	}
}

func TestControlCharactersAreEscaped(t *testing.T) {
	t.Parallel()
	m := newModel(t, []Item{item("a\x1b[31mb", "table", "p\x07")})
	if l := m.Lines()[0]; strings.ContainsAny(l, "\x1b\x07") || !strings.Contains(l, `\x1b`) {
		t.Fatalf("line %q", l)
	}
	if v := m.View(100, 30); strings.ContainsAny(ansi.Strip(v), "\x1b\x07") {
		t.Fatalf("the view passes a control character: %q", ansi.Strip(v))
	}
}

func TestEmptyAndNoMatchTexts(t *testing.T) {
	t.Parallel()
	m := newModel(t, nil)
	if n := m.Notices(); !slices.Equal(n, []string{"No objects loaded yet — expand the explorer"}) {
		t.Fatalf("notices %q", n)
	}
	if !strings.Contains(ansi.Strip(m.View(100, 30)), "No objects loaded yet") {
		t.Fatal("the text is not drawn")
	}
	if n := typed(m, "x").Notices(); !slices.Equal(n, []string{"No matching objects"}) {
		t.Fatalf("no items, some input: %q", n)
	}
	if n := typed(newModel(t, sample()), "zzz").Notices(); !slices.Equal(n, []string{"No matching objects"}) {
		t.Fatalf("no match: %q", n)
	}
	if n := newModel(t, sample()).Notices(); n != nil {
		t.Fatalf("notices with results: %q", n)
	}
}

func TestCursorKeysAndOpen(t *testing.T) {
	t.Parallel()
	m, _ := feed(newModel(t, sample()), "ctrl+n", "ctrl+n", "ctrl+p")
	_, msg := feed(m, "enter")
	open, ok := msg.(OpenMsg)
	if !ok || open.Item.Name != m.shown[1].Name {
		t.Fatalf("message %#v, want the second item", msg)
	}
	m, _ = feed(m, "down", "down", "down", "down", "down", "down")
	if m.cursor != len(m.shown)-1 {
		t.Fatalf("cursor %d past the end", m.cursor)
	}
	m, _ = feed(m, "ctrl+p", "ctrl+p", "ctrl+p", "ctrl+p", "ctrl+p", "ctrl+p", "ctrl+p")
	if m.cursor != 0 {
		t.Fatalf("cursor %d before the start", m.cursor)
	}
}

func TestEnterWithNothingShownAndEscape(t *testing.T) {
	t.Parallel()
	m := typed(newModel(t, sample()), "zzz")
	if _, msg := feed(m, "enter"); msg != nil {
		t.Fatalf("enter emitted %#v", msg)
	}
	if _, msg := feed(m, "esc"); msg != (ClosedMsg{}) {
		t.Fatalf("esc emitted %#v", msg)
	}
}

func TestBackspaceAndPasteEditTheInput(t *testing.T) {
	t.Parallel()
	m := typed(newModel(t, sample()), "zz")
	m, _ = feed(m, "backspace", "backspace", "backspace") // one more than typed
	if len(m.Lines()) != len(sample()) {
		t.Fatalf("empty input shows %d lines", len(m.Lines()))
	}
	m, _ = m.Update(tea.PasteMsg{Content: "ord\n"})
	if string(m.input) != "ord" || len(m.Lines()) != 2 {
		t.Fatalf("input %q lines %q", string(m.input), m.Lines())
	}
	m, _ = m.Update(tea.PasteMsg{Content: "er"})
	if string(m.input) != "order" {
		t.Fatalf("input %q", string(m.input))
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	if string(m.input) != "order" {
		t.Fatalf("a control key edited the input: %q", string(m.input))
	}
}

func TestViewShowsTitleInputAndTheCursorLine(t *testing.T) {
	t.Parallel()
	m := typed(newModel(t, sample()), "ord")
	v := ansi.Strip(m.View(100, 30))
	for _, want := range []string{"Search objects", "> ord", "orders  table  public"} {
		if !strings.Contains(v, want) {
			t.Fatalf("view lacks %q:\n%s", want, v)
		}
	}
	if m.View(5, 30) != "" {
		t.Fatal("a tiny area draws something")
	}
}
