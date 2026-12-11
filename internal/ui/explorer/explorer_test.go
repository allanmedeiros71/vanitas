package explorer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// fakeIntro is a catalog held in maps; unused methods panic through the nil embedded interface.
type fakeIntro struct {
	db.Introspector
	dbs     []string
	schemas map[string][]string
	objects map[string][]db.Object // "database/schema"
	cols    []db.ColumnInfo
	pk      []string
	fks     []db.ForeignKey
	failObj error
	failCol error
}

func (f *fakeIntro) Databases(context.Context) ([]string, error) { return f.dbs, nil }

func (f *fakeIntro) Schemas(_ context.Context, d string) ([]string, error) { return f.schemas[d], nil }

func (f *fakeIntro) Objects(_ context.Context, d, s string) ([]db.Object, error) {
	return f.objects[d+"/"+s], f.failObj
}

func (f *fakeIntro) Columns(context.Context, db.ObjectRef) ([]db.ColumnInfo, error) {
	return f.cols, f.failCol
}

func (f *fakeIntro) PrimaryKey(context.Context, db.ObjectRef) ([]string, error) { return f.pk, nil }

func (f *fakeIntro) ForeignKeys(context.Context, db.ObjectRef) ([]db.ForeignKey, error) {
	return f.fks, nil
}

func obj(kind db.ObjectKind, name string) db.Object { return db.Object{Kind: kind, Name: name} }

// exec runs cmd and every message it leads to, as a program would, and collects the messages that
// are not the explorer's own.
func exec(m Model, cmd tea.Cmd, others *[]tea.Msg) Model {
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			m = exec(m, c, others)
		}
	case LoadedMsg, TickMsg:
		var next tea.Cmd
		m, next = m.Update(msg)
		m = exec(m, next, others)
	default:
		if others != nil {
			*others = append(*others, msg)
		}
	}
	return m
}

func newModel(f *fakeIntro, connected string) Model {
	return New(Config{Intro: f, Driver: "fake", Connected: connected, Styles: theme.NewStyles(mustTheme(), true), Gen: 7})
}

func mustTheme() theme.Theme {
	th, _, err := theme.Load("vanitas", nil)
	if err != nil {
		panic(err)
	}
	return th
}

func started(f *fakeIntro, connected string) Model {
	m := newModel(f, connected)
	return exec(m, m.Init(), nil)
}

func press(m Model, keys ...string) (Model, []tea.Msg) {
	var others []tea.Msg
	for _, k := range keys {
		msg := tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		if k == "enter" {
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		}
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		m = exec(m, cmd, &others)
	}
	return m, others
}

func text(m Model) string { return ansi.Strip(m.View(40, 30)) }

func cursorLine(t *testing.T, m Model) string {
	t.Helper()
	for _, l := range strings.Split(text(m), "\n") {
		if strings.HasPrefix(l, "›") {
			return strings.TrimRight(l, " ")
		}
	}
	t.Fatalf("no cursor line:\n%s", text(m))
	return ""
}

func sqliteLike() *fakeIntro {
	return &fakeIntro{
		dbs:     []string{"main"},
		schemas: map[string][]string{"main": {"main"}},
		objects: map[string][]db.Object{"main/main": {
			obj(db.ObjectTrigger, "trg"), obj(db.ObjectView, "v1"),
			obj(db.ObjectTable, "users"), obj(db.ObjectTable, "teams"),
		}},
		cols: []db.ColumnInfo{
			{Name: "id", DBType: "INTEGER"},
			{Name: "team_id", DBType: "INTEGER"},
			{Name: "email", DBType: "VARCHAR(120)"},
			{Name: "key", DBType: "INT"},
		},
		pk:  []string{"id", "key"},
		fks: []db.ForeignKey{{Columns: []string{"team_id", "key"}}},
	}
}

func TestStartShowsLoadingThenTheTree(t *testing.T) {
	t.Parallel()
	f := sqliteLike()
	m := newModel(f, "main")
	if got := ansi.Strip(m.View(30, 5)); strings.Split(got, "\n")[0] != "⠋ Loading databases…" {
		t.Fatalf("loading view %q", got)
	}
	if lines := strings.Split(m.View(30, 5), "\n"); len(lines) != 5 {
		t.Fatalf("%d lines", len(lines))
	}
	m = exec(m, m.Init(), nil)
	want := []string{"›▾ main", "   ▸ tables (2)", "   ▸ views (1)", "   ▸ triggers (1)"}
	got := strings.Split(strings.TrimRight(text(m), "\n "), "\n")
	for i, w := range want {
		if strings.TrimRight(got[i], " ") != w {
			t.Fatalf("line %d is %q, want %q\n%s", i, got[i], w, text(m))
		}
	}
	if strings.Contains(text(m), "functions") {
		t.Fatal("an empty group is shown")
	}
}

func TestSchemaLevelIsSkippedOnlyForASchemaNamedLikeItsDatabase(t *testing.T) {
	t.Parallel()
	f := &fakeIntro{
		dbs:     []string{"app", "reports"},
		schemas: map[string][]string{"app": {"public", "audit"}},
		objects: map[string][]db.Object{"app/public": {obj(db.ObjectTable, "t")}},
	}
	m := started(f, "app")
	s := text(m)
	for _, w := range []string{"▾ app", "▸ public", "▸ audit", "▸ reports"} {
		if !strings.Contains(s, w) {
			t.Fatalf("missing %q:\n%s", w, s)
		}
	}
	if strings.Contains(s, "tables") {
		t.Fatalf("objects loaded before the schema is expanded:\n%s", s)
	}
	// the other database loads only when expanded
	f.schemas["reports"] = []string{"reports"}
	f.objects["reports/reports"] = []db.Object{obj(db.ObjectSequence, "s")}
	m, _ = press(m, "G", "l")
	if s := text(m); !strings.Contains(s, "▾ reports") || !strings.Contains(s, "▸ sequences (1)") {
		t.Fatalf("reports not expanded:\n%s", s)
	}
}

func TestTheOnlyDatabaseIsExpandedWithoutAMatch(t *testing.T) {
	t.Parallel()
	f := &fakeIntro{dbs: []string{"x"}, schemas: map[string][]string{"x": {"a", "b"}}}
	if s := text(started(f, "other")); !strings.Contains(s, "▾ x") || !strings.Contains(s, "▸ a") {
		t.Fatalf("only database not expanded:\n%s", s)
	}
}

func TestEmptySchemaShowsEmpty(t *testing.T) {
	t.Parallel()
	f := &fakeIntro{dbs: []string{"d"}, schemas: map[string][]string{"d": {"d"}}}
	if s := text(started(f, "d")); !strings.Contains(s, "  (empty)") {
		t.Fatalf("no (empty):\n%s", s)
	}
}

func TestGroupOrderAndCounts(t *testing.T) {
	t.Parallel()
	f := &fakeIntro{
		dbs: []string{"d"}, schemas: map[string][]string{"d": {"d"}},
		objects: map[string][]db.Object{"d/d": {
			obj(db.ObjectTrigger, "a"), obj(db.ObjectSequence, "b"), obj(db.ObjectProcedure, "c"),
			obj(db.ObjectFunction, "d"), obj(db.ObjectFunction, "e"), obj(db.ObjectView, "f"), obj(db.ObjectTable, "g"),
		}},
	}
	got := strings.Join(strings.Fields(strings.ReplaceAll(text(started(f, "d")), "\n", " ")), " ")
	want := "›▾ d ▸ tables (1) ▸ views (1) ▸ functions (2) ▸ procedures (1) ▸ sequences (1) ▸ triggers (1)"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestColumnsShowPKAndFKMarks(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	m, _ = press(m, "j", "l", "l") // tables, expand, then onto the first table
	m, _ = press(m, "j", "l")
	s := text(m)
	for _, w := range []string{"id  INTEGER PK", "team_id  INTEGER FK", "email  VARCHAR(120)", "key  INT PK FK"} {
		if !strings.Contains(s, w) {
			t.Fatalf("missing %q:\n%s", w, s)
		}
	}
}

func TestViewColumnsHaveNoKeyMarks(t *testing.T) {
	t.Parallel()
	f := sqliteLike()
	f.pk, f.fks = []string{"id"}, nil
	m := started(f, "main")
	m, _ = press(m, "j", "j", "l", "j", "l") // views, expand, the view, expand
	if s := text(m); !strings.Contains(s, "id  INTEGER") || strings.Contains(s, "PK") || !strings.Contains(s, "▾ v1") {
		t.Fatalf("view columns:\n%s", s)
	}
}

func TestAFailingLoadLeavesTheNodeCollapsed(t *testing.T) {
	t.Parallel()
	f := sqliteLike()
	f.failCol = errors.New("no luck")
	var loaded []LoadedMsg
	// run the load by hand to read its message
	m := started(f, "main")
	m, _ = press(m, "j", "l", "j")
	m, cmd := m.Update(tea.KeyPressMsg{Code: 'l', Text: "l"})
	if cmd == nil {
		t.Fatal("expanding a table started no load")
	}
	if b, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range b {
			if l, ok := c().(LoadedMsg); ok {
				loaded = append(loaded, l)
			}
		}
	}
	if len(loaded) != 1 || loaded[0].Err == nil || loaded[0].Label != "users" && loaded[0].Label != "teams" {
		t.Fatalf("loaded %+v", loaded)
	}
	m, _ = m.Update(loaded[0])
	if s := text(m); strings.Contains(s, "id  INTEGER") {
		t.Fatalf("columns shown after a failed load:\n%s", s)
	}
	if !strings.Contains(cursorLine(t, m), "▸ ") {
		t.Fatalf("node not collapsed: %q", cursorLine(t, m))
	}
	// the node is not loaded: expanding again retries
	f.failCol = nil
	m, _ = press(m, "l")
	if !strings.Contains(text(m), "id  INTEGER PK") {
		t.Fatalf("retry did not load:\n%s", text(m))
	}
}

func TestReloadOnAGroupKeepsTheCursorWhenTheCountChanges(t *testing.T) {
	t.Parallel()
	f := sqliteLike()
	m := started(f, "main")
	m, _ = press(m, "j", "l") // tables expanded
	f.objects["main/main"] = append(f.objects["main/main"], obj(db.ObjectTable, "audit_log"))
	m, _ = press(m, "R")
	if got := cursorLine(t, m); got != "›  ▾ tables (3)" {
		t.Fatalf("cursor line %q\n%s", got, text(m))
	}
	if !strings.Contains(text(m), "audit_log") {
		t.Fatal("the new table is missing")
	}
	// the group goes away: the cursor falls back on its parent
	f.objects["main/main"] = []db.Object{obj(db.ObjectView, "v1")}
	m, _ = press(m, "R")
	if got := cursorLine(t, m); got != "›▾ main" {
		t.Fatalf("cursor line %q\n%s", got, text(m))
	}
}

func TestReloadKeepsTheExpansionOfSurvivingChildren(t *testing.T) {
	t.Parallel()
	f := sqliteLike()
	m := started(f, "main")
	m, _ = press(m, "j", "l", "j", "l") // tables, first table expanded
	m, _ = press(m, "k", "R")
	if !strings.Contains(text(m), "id  INTEGER PK") {
		t.Fatalf("expansion lost:\n%s", text(m))
	}
}

func TestReloadOnOtherNodes(t *testing.T) {
	t.Parallel()
	f := sqliteLike()
	m := started(f, "main")
	m, _ = press(m, "j", "l", "j", "l", "j") // onto the column "id"
	f.cols = append(f.cols, db.ColumnInfo{Name: "added", DBType: "TEXT"})
	m, _ = press(m, "R")
	if !strings.Contains(text(m), "added  TEXT") || !strings.Contains(cursorLine(t, m), "id  INTEGER PK") {
		t.Fatalf("column reload:\n%s", text(m))
	}
	m, _ = press(m, "k", "R") // on the table
	m, _ = press(m, "g", "g", "R")
	if got := cursorLine(t, m); !strings.Contains(got, "main") {
		t.Fatalf("database reload moved the cursor: %q", got)
	}
}

func TestReloadOnASchemaAndOnALeaf(t *testing.T) {
	t.Parallel()
	f := &fakeIntro{
		dbs: []string{"d"}, schemas: map[string][]string{"d": {"public", "audit"}},
		objects: map[string][]db.Object{"d/public": {obj(db.ObjectFunction, "fn")}},
	}
	f.objects["d/public"][0].Database, f.objects["d/public"][0].Schema = "d", "public"
	m := started(f, "d")
	m, _ = press(m, "j", "l", "j", "l", "j") // public, expanded, functions, expanded, fn
	f.objects["d/public"] = append(f.objects["d/public"], obj(db.ObjectFunction, "fn2"))
	m, _ = press(m, "R") // on the leaf: reloads the schema's objects
	if !strings.Contains(text(m), "fn2") || !strings.Contains(cursorLine(t, m), "fn") {
		t.Fatalf("leaf reload:\n%s", text(m))
	}
	m, _ = press(m, "g", "g", "j", "R") // on the schema
	if got := cursorLine(t, m); !strings.Contains(got, "public") {
		t.Fatalf("cursor %q", got)
	}
	m, _ = press(m, "enter") // toggles the schema closed
	if strings.Contains(text(m), "fn2") {
		t.Fatalf("enter did not collapse the schema:\n%s", text(m))
	}
}

func TestFirstLastAndParentMovement(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	m, _ = press(m, "G")
	if got := cursorLine(t, m); !strings.Contains(got, "triggers (1)") {
		t.Fatalf("G: %q", got)
	}
	m, _ = press(m, "g", "g")
	if got := cursorLine(t, m); !strings.Contains(got, "main") {
		t.Fatalf("g g: %q", got)
	}
	m, _ = press(m, "g", "j") // not a sequence: g alone does nothing, j moves
	if got := cursorLine(t, m); !strings.Contains(got, "tables (2)") {
		t.Fatalf("g j: %q", got)
	}
	m, _ = press(m, "l", "j", "h")
	if got := cursorLine(t, m); !strings.Contains(got, "tables (2)") {
		t.Fatalf("h on a leaf-level node should go to its parent: %q", got)
	}
	m, _ = press(m, "h")
	if got := cursorLine(t, m); !strings.Contains(got, "▸ tables (2)") {
		t.Fatalf("h on an expanded group should collapse it: %q", got)
	}
	m, _ = press(m, "k", "k", "k", "h")
	if got := cursorLine(t, m); !strings.Contains(got, "▸ main") {
		t.Fatalf("h on the first line: %q", got)
	}
}

func TestOpenEmitsOpenMsgForTablesAndViewsOnly(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	if _, others := press(started(sqliteLike(), "main"), "enter"); len(others) != 0 { // the database toggles
		t.Fatalf("enter on a database emitted %v", others)
	}
	m, _ = press(m, "j", "l", "j")
	_, others := press(m, "enter")
	if len(others) != 1 {
		t.Fatalf("messages %v", others)
	}
	open, ok := others[0].(OpenMsg)
	if !ok || open.Driver != "fake" || open.Object.Kind != db.ObjectTable || open.Object.Database != "main" || open.Object.Schema != "main" {
		t.Fatalf("open message %#v", others[0])
	}
	m, _ = press(m, "G")
	_, others = press(m, "enter") // a trigger
	if len(others) != 0 {
		t.Fatalf("enter on a trigger emitted %v", others)
	}
}

func TestCapturesAndFilterKey(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	for k, want := range map[string]bool{"j": true, "g": true, "G": true, "R": true, "/": true, "?": false, "x": false, "tab": false} {
		msg := tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		if k == "tab" {
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		}
		if got := m.Captures(msg); got != want {
			t.Errorf("Captures(%q) = %v", k, got)
		}
	}
	m, _ = press(m, "g")
	if !m.Captures(tea.KeyPressMsg{Code: 'x', Text: "x"}) {
		t.Fatal("a pending prefix must capture the next key")
	}
	m, _ = press(m, "g")
	m, _ = press(m, "/")
	if !strings.HasPrefix(text(m), "Filter: ") {
		t.Fatalf("/ did not open the filter line:\n%s", text(m))
	}
}

func TestAnotherGenerationChangesNothing(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	before := text(m)
	m, cmd := m.Update(LoadedMsg{Gen: 1, Label: "x", Err: errors.New("e")})
	m, cmd2 := m.Update(TickMsg{Gen: 1})
	if cmd != nil || cmd2 != nil || text(m) != before || m.pending != 0 {
		t.Fatal("a message of another generation had an effect")
	}
}

func TestTicksStopWhenNoLoadIsPending(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	if m.ticking {
		t.Fatal("still ticking after the loads")
	}
	if _, cmd := m.Update(TickMsg{Gen: 7}); cmd != nil {
		t.Fatal("a tick was rescheduled with no load pending")
	}
	// while a load is pending the tick advances the frame and goes on
	m = newModel(sqliteLike(), "main")
	m, cmd := m.Update(TickMsg{Gen: 7})
	if cmd == nil || m.frame != 1 {
		t.Fatalf("tick while loading: frame %d, cmd %v", m.frame, cmd)
	}
	if got := ansi.Strip(m.View(30, 3)); !strings.HasPrefix(got, "⠙ Loading databases…") {
		t.Fatalf("view %q", got)
	}
}

func TestSpinnerFollowsALoadingNode(t *testing.T) {
	t.Parallel()
	f := sqliteLike()
	m := started(f, "main")
	m, _ = press(m, "j", "l")
	m, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	m, cmd := m.Update(tea.KeyPressMsg{Code: 'l', Text: "l"})
	if cmd == nil {
		t.Fatal("no load")
	}
	if s := text(m); !strings.Contains(s, "⠋") {
		t.Fatalf("no spinner on the loading node:\n%s", s)
	}
	// a second expand while loading does nothing
	if _, c := m.Update(tea.KeyPressMsg{Code: 'l', Text: "l"}); c != nil {
		t.Fatal("expanding a loading node started another load")
	}
	if !m.ticking {
		t.Fatal("not ticking while loading")
	}
}

func TestLabelsAreMadeSafe(t *testing.T) {
	t.Parallel()
	f := &fakeIntro{
		dbs: []string{"d"}, schemas: map[string][]string{"d": {"d"}},
		objects: map[string][]db.Object{"d/d": {obj(db.ObjectFunction, "\x1b]0;x\x07")}},
	}
	m := started(f, "d")
	m, _ = press(m, "j", "l")
	raw := m.View(60, 10)
	if !strings.Contains(raw, `\x1b]0;x\x07`) {
		t.Fatalf("label not escaped:\n%s", raw)
	}
	if strings.ContainsAny(ansi.Strip(raw), "\x1b\x07") {
		t.Fatal("control characters reach the output")
	}
}

func TestViewIsBoundedForBigTrees(t *testing.T) {
	t.Parallel()
	objs := make([]db.Object, 5000)
	for i := range objs {
		objs[i] = obj(db.ObjectTable, fmt.Sprintf("table_with_a_rather_long_name_%04d", i))
	}
	f := &fakeIntro{dbs: []string{"d"}, schemas: map[string][]string{"d": {"d"}}, objects: map[string][]db.Object{"d/d": objs}}
	m := started(f, "d")
	m, _ = press(m, "j", "l")
	for _, size := range [][2]int{{24, 10}, {30, 37}, {5, 3}} {
		for step := 0; step < 3; step++ {
			out := m.View(size[0], size[1])
			lines := strings.Split(out, "\n")
			if len(lines) != size[1] {
				t.Fatalf("%d lines, want %d", len(lines), size[1])
			}
			for _, l := range lines {
				if w := lipgloss.Width(l); w > size[0] {
					t.Fatalf("line %q is %d cells wide, max %d", l, w, size[0])
				}
			}
			m, _ = press(m, "G")
			if !strings.Contains(ansi.Strip(m.View(size[0], size[1])), "›") {
				t.Fatalf("the cursor is outside the window at G")
			}
			m, _ = press(m, "g", "g")
		}
	}
	m, _ = press(m, "G")
	if s := ansi.Strip(m.View(60, 8)); !strings.Contains(s, "4999") || strings.Contains(s, "0000") {
		t.Fatalf("window did not scroll to the end:\n%s", s)
	}
}

func TestZeroSizeAndCloseOfAZeroModel(t *testing.T) {
	t.Parallel()
	var zero Model
	zero.Close()
	if got := zero.View(0, 5) + zero.View(5, 0); got != "" {
		t.Fatalf("view %q", got)
	}
	m := started(sqliteLike(), "main")
	m.Close()
	if m.ctx.Err() == nil {
		t.Fatal("Close did not cancel the loads")
	}
}

func TestRegistryDrivenKeys(t *testing.T) {
	t.Parallel()
	if _, ok := keymap.Defaults().Match(keymap.ScopeExplorer, "g g"); !ok {
		t.Fatal("g g is not bound in the explorer scope")
	}
	m := newModel(sqliteLike(), "main")
	m.cfg.Registry = nil
	if m.Captures(tea.KeyPressMsg{Code: 'j', Text: "j"}) {
		t.Fatal("a model without registry captured a key")
	}
	if _, cmd := m.onKey(tea.KeyPressMsg{Code: 'j', Text: "j"}); cmd != nil {
		t.Fatal("a model without registry reacted to a key")
	}
}
