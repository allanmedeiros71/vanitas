package explorer

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// countIntro counts the column loads, to prove that filtering never loads.
type countIntro struct {
	*fakeIntro
	columns atomic.Int32
}

func (c *countIntro) Columns(ctx context.Context, r db.ObjectRef) ([]db.ColumnInfo, error) {
	c.columns.Add(1)
	return c.fakeIntro.Columns(ctx, r)
}

func shopIntro() *fakeIntro {
	f := sqliteLike()
	f.objects["main/main"] = []db.Object{
		obj(db.ObjectTable, "orders"), obj(db.ObjectTable, "order_items"),
		obj(db.ObjectTable, "teams"), obj(db.ObjectView, "v1"),
	}
	return f
}

func key(k string) tea.KeyPressMsg {
	switch k {
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

func typed(m Model, s string) Model {
	for _, r := range s {
		m, _ = press(m, string(r))
	}
	return m
}

// expandedTables is the model with `tables (3)` expanded.
func expandedTables(f *fakeIntro) Model {
	m, _ := press(started(f, "main"), "j", "l")
	return m
}

func TestMatchPositions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		label, want string
		pos         []int
	}{
		{"order_items", "OrdIt", []int{0, 1, 2, 6, 7}},
		{"orders", "ordit", nil},
		{"abc", "", nil},
		{"aXbXc", "abc", []int{0, 2, 4}},
		{"héllo", "ÉL", []int{1, 2}},
	} {
		got := matchPositions(tc.label, []rune(tc.want))
		if len(got) != len(tc.pos) {
			t.Fatalf("%q in %q: %v, want %v", tc.want, tc.label, got, tc.pos)
		}
		for i := range got {
			if got[i] != tc.pos[i] {
				t.Fatalf("%q in %q: %v, want %v", tc.want, tc.label, got, tc.pos)
			}
		}
		if tc.want != "" && matches(tc.label, []rune(tc.want)) != (tc.pos != nil) {
			t.Fatalf("matches disagrees for %q in %q", tc.want, tc.label)
		}
	}
}

func TestFilterSkipsChildrenOfNeverExpandedGroups(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "/")
	m = typed(m, "v1")
	// the group label itself matches, but its never-expanded child "v1" must not be shown
	if s := text(m); !strings.Contains(s, "views (1)") || strings.Contains(s, " v1 ") {
		t.Fatalf("never-expanded group took part in the filter:\n%s", s)
	}
}

func TestFilterShowsMatchesAndAncestors(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "/")
	if !strings.HasPrefix(text(m), "Filter: \n") {
		t.Fatalf("filter line missing:\n%s", text(m))
	}
	m = typed(m, "OrdIt")
	s := text(m)
	for _, w := range []string{"Filter: OrdIt", "main", "tables (3)", "order_items"} {
		if !strings.Contains(s, w) {
			t.Fatalf("missing %q:\n%s", w, s)
		}
	}
	for _, w := range []string{"teams", "orders\n", "views"} {
		if strings.Contains(s, w) {
			t.Fatalf("shows %q:\n%s", w, s)
		}
	}
}

func TestFilterIgnoresCollapsedStateAndRestoresIt(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "h") // collapse tables (3)
	if strings.Contains(text(m), "teams") {
		t.Fatal("setup: tables still expanded")
	}
	m, _ = press(m, "/")
	m = typed(m, "team")
	if !strings.Contains(text(m), "teams") {
		t.Fatalf("a collapsed group hides a match:\n%s", text(m))
	}
	m, _ = press(m, "esc")
	s := text(m)
	if strings.Contains(s, "Filter:") || strings.Contains(s, "teams") || !strings.Contains(s, "▸ tables (3)") {
		t.Fatalf("esc did not restore the tree:\n%s", s)
	}
}

func TestFilterNeverLoads(t *testing.T) {
	t.Parallel()
	ci := &countIntro{fakeIntro: shopIntro()}
	m := New(Config{Intro: ci, Connected: "main", Styles: theme.NewStyles(mustTheme(), true), Gen: 1})
	m = exec(m, m.Init(), nil)
	m, _ = press(m, "j", "l") // tables (3); columns are not loaded
	m, _ = press(m, "/")
	m = typed(m, "id")
	if ci.columns.Load() != 0 {
		t.Fatalf("filtering loaded columns %d times", ci.columns.Load())
	}
	if !strings.Contains(text(m), "No matching objects") {
		t.Fatalf("unloaded columns must not match:\n%s", text(m))
	}
}

func TestFilterMatchesLoadedColumns(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "j", "j", "l") // orders: loads its columns
	m, _ = press(m, "/")
	m = typed(m, "email")
	s := text(m)
	if !strings.Contains(s, "email  VARCHAR(120)") || !strings.Contains(s, "order_items") || strings.Contains(s, "team_id") {
		t.Fatalf("column match:\n%s", s)
	}
}

func TestFilterNoMatch(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "/")
	m = typed(m, "zzzz")
	lines := strings.Split(text(m), "\n")
	if lines[0] != "Filter: zzzz" || !strings.HasPrefix(lines[1], "No matching objects") {
		t.Fatalf("no-match view:\n%s", text(m))
	}
}

func TestFilterBackspaceKeepsFilterMode(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "/")
	m = typed(m, "ab")
	for range 3 { // the third one is a no-op on empty text
		m, _ = m.Update(key("backspace"))
	}
	s := text(m)
	if !strings.HasPrefix(s, "Filter: \n") || !strings.Contains(s, "teams") || !m.flt.filtering {
		t.Fatalf("empty filter in filter mode:\n%s", s)
	}
}

func TestFilterEnterKeepsTextAndNavigates(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "/")
	m = typed(m, "ord")
	m, _ = press(m, "enter")
	if m.flt.filtering || !strings.Contains(text(m), "Filter: ord") {
		t.Fatalf("enter did not keep the text:\n%s", text(m))
	}
	m, _ = press(m, "g", "g", "j", "j", "j")
	if got := cursorLine(t, m); !strings.Contains(got, "order_items") {
		// main, tables (3), orders, order_items
		t.Fatalf("j moved to %q\n%s", got, text(m))
	}
	// esc in tree mode clears a non-empty filter
	if !m.Captures(key("esc")) {
		t.Fatal("esc is not captured with a filter set")
	}
	m, _ = m.Update(key("esc"))
	if strings.Contains(text(m), "Filter:") {
		t.Fatalf("esc did not clear the filter:\n%s", text(m))
	}
	if m.Captures(key("esc")) {
		t.Fatal("esc captured without a filter")
	}
}

func TestFilterCaptures(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "/")
	for _, k := range []tea.KeyPressMsg{key("x"), key("?"), key("backspace"), key("esc"), {Code: tea.KeyEnter}} {
		if !m.Captures(k) {
			t.Errorf("filter mode does not capture %q", k.String())
		}
	}
	for _, k := range []tea.KeyPressMsg{{Code: 'q', Mod: tea.ModCtrl}, {Code: '1', Mod: tea.ModAlt}} {
		if m.Captures(k) {
			t.Errorf("filter mode captures %q", k.String())
		}
	}
}

func TestFilterCursorFollowsVisibleNode(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "G") // the view, not matching "team"
	m, _ = press(m, "/")
	m = typed(m, "team")
	if got := cursorLine(t, m); !strings.Contains(got, "main") {
		t.Fatalf("cursor %q, want the nearest shown ancestor", got)
	}
}

func TestFilterAccentOnMatchedRunes(t *testing.T) {
	t.Parallel()
	f := shopIntro()
	for _, noColor := range []bool{false, true} {
		m := New(Config{Intro: f, Connected: "main", Styles: theme.NewStyles(mustTheme(), noColor), Gen: 1})
		m = exec(m, m.Init(), nil)
		m, _ = press(m, "j", "l", "/")
		m = typed(m, "ord")
		m, _ = press(m, "enter", "g", "g") // the cursor leaves the matched lines
		raw := m.View(40, 30)
		accent := theme.NewStyles(mustTheme(), noColor).Accent.Render("ord")
		if noColor && strings.Contains(raw, "\x1b[38") {
			t.Errorf("NO_COLOR output has colour sequences: %q", raw)
		}
		if !noColor && !strings.Contains(raw, accent) {
			t.Errorf("no accent sequence around the matched runes: %q", raw)
		}
	}
}

func TestFilterAccentOnCursorLine(t *testing.T) {
	t.Parallel()
	m := New(Config{Intro: shopIntro(), Connected: "main", Styles: theme.NewStyles(mustTheme(), false), Gen: 1})
	m = exec(m, m.Init(), nil)
	m, _ = press(m, "j", "l", "/")
	m = typed(m, "ordit")
	m, _ = press(m, "enter", "j") // the cursor moves onto order_items
	raw := m.View(40, 30)
	st := theme.NewStyles(mustTheme(), false)
	if !strings.HasPrefix(cursorLine(t, m), "›") || !strings.Contains(raw, st.Selected.Inherit(st.Accent).Render("ord")) {
		t.Fatalf("cursor line lost its accent: %q", raw)
	}
}

func TestFilterAppliesToChildrenLoadedLater(t *testing.T) {
	t.Parallel()
	m := expandedTables(shopIntro())
	m, _ = press(m, "/")
	m = typed(m, "d")
	m, _ = press(m, "enter", "G")
	if strings.Contains(text(m), "INTEGER") {
		t.Fatal("setup: columns are not loaded yet")
	}
	m, _ = press(m, "l") // loads the columns of the last table, filter still set
	s := text(m)
	if !strings.Contains(s, "id  INTEGER") || strings.Contains(s, "email") {
		t.Fatalf("a column loaded under a filter must be filtered by it:\n%s", s)
	}
}
