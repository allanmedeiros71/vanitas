package explorer

import (
	"slices"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func entryNames(es []Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Kind+" "+e.Name+" "+e.Path)
	}
	return out
}

func TestEntriesListOnlyWhatWasExpandedAndNeverLoad(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	if es := m.Entries(); len(es) != 0 {
		t.Fatalf("entries right after connecting: %v", entryNames(es))
	}
	loads := m.Loads()
	if loads == 0 {
		t.Fatal("the start loaded nothing")
	}
	m, _ = press(m, "j", "l") // tables (2)
	if got, want := entryNames(m.Entries()), []string{"table users main", "table teams main"}; !slices.Equal(got, want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	// a group never opened keeps its objects out, however loaded they are
	if slices.ContainsFunc(m.Entries(), func(e Entry) bool { return e.Kind == "view" || e.Kind == "trigger" }) {
		t.Fatalf("entries of collapsed groups: %v", entryNames(m.Entries()))
	}
	before := m.Loads()
	_ = m.Entries()
	_ = m.Entries()
	if m.Loads() != before {
		t.Fatalf("Entries changed the loads: %d -> %d", before, m.Loads())
	}
	m, _ = press(m, "j", "l") // users
	got := entryNames(m.Entries())
	for _, want := range []string{"column id users", "column team_id users", "column key users"} {
		if !slices.Contains(got, want) {
			t.Fatalf("entries lack %q: %v", want, got)
		}
	}
	for _, e := range m.Entries() {
		if e.Kind == "column" && e.Object.Name != "users" {
			t.Fatalf("a column carries the object %q, want its table", e.Object.Name)
		}
	}
	if m.Loads() != before+1 {
		t.Fatalf("expanding users started %d loads", m.Loads()-before)
	}
}

func TestSelectAndInsertOnATableCarryTheObjectAndPath(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	m, _ = press(m, "j", "l", "j") // users
	for key, want := range map[string]any{"s": SelectMsg{}, "i": InsertMsg{}} {
		_, others := press(m, key)
		if len(others) != 1 {
			t.Fatalf("%s: messages %v", key, others)
		}
		var got SelectMsg
		switch msg := others[0].(type) {
		case SelectMsg:
			got = msg
			if _, ok := want.(SelectMsg); !ok {
				t.Fatalf("%s emitted %T", key, msg)
			}
		case InsertMsg:
			got = SelectMsg(msg)
			if _, ok := want.(InsertMsg); !ok {
				t.Fatalf("%s emitted %T", key, msg)
			}
		default:
			t.Fatalf("%s emitted %T", key, msg)
		}
		if got.Object.Name != "users" || got.Driver != "fake" || !slices.Equal(got.Path, []string{"users"}) {
			t.Fatalf("%s: %#v", key, got)
		}
	}
}

func TestSelectOnAViewWorksAndOnOtherNodesHints(t *testing.T) {
	t.Parallel()
	m := started(sqliteLike(), "main")
	m, _ = press(m, "j", "j", "l", "j") // views (1) expanded, v1
	if _, others := press(m, "s"); len(others) != 1 {
		t.Fatalf("s on a view: %v", others)
	} else if sel, ok := others[0].(SelectMsg); !ok || sel.Object.Kind != db.ObjectView {
		t.Fatalf("s on a view emitted %#v", others[0])
	}
	m, _ = press(m, "k") // the views group
	for _, key := range []string{"s", "i"} {
		_, others := press(m, key)
		if len(others) != 1 || others[0] != (HintMsg{Text: "select a table or view"}) {
			t.Fatalf("%s on a group: %v", key, others)
		}
	}
}

func TestPathsFollowTheSchemaLevel(t *testing.T) {
	t.Parallel()
	pg := &fakeIntro{
		dbs: []string{"app"}, schemas: map[string][]string{"app": {"public"}},
		objects: map[string][]db.Object{"app/public": {obj(db.ObjectTable, "users")}},
		cols:    []db.ColumnInfo{{Name: "id", DBType: "int"}},
	}
	m := started(pg, "app")
	m, _ = press(m, "j", "l", "j", "l", "j") // public, tables, users
	_, others := press(m, "s")
	if sel, ok := others[0].(SelectMsg); !ok || !slices.Equal(sel.Path, []string{"public", "users"}) {
		t.Fatalf("postgres path: %#v", others)
	}
	m, _ = press(m, "l")
	if got, want := entryNames(m.Entries()), []string{"table users public", "column id public.users"}; !slices.Equal(got, want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
}

func TestMySQLObjectsOfAnotherDatabaseCarryTheirDatabase(t *testing.T) {
	t.Parallel()
	f := &fakeIntro{
		dbs:     []string{"app", "other_db"},
		schemas: map[string][]string{"app": {"app"}, "other_db": {"other_db"}},
		objects: map[string][]db.Object{
			"app/app":           {obj(db.ObjectTable, "mine")},
			"other_db/other_db": {obj(db.ObjectTable, "t")},
		},
	}
	m := New(Config{Intro: f, Driver: "mysql", Connected: "app", Styles: theme.NewStyles(mustTheme(), true), Gen: 7})
	m = exec(m, m.Init(), nil)
	m, _ = press(m, "j", "l", "j") // app: tables, expanded, mine
	if _, others := press(m, "s"); !slices.Equal(others[0].(SelectMsg).Path, []string{"mine"}) {
		t.Fatalf("connected database path: %#v", others)
	}
	m, _ = press(m, "G", "l", "j", "l", "j") // other_db, its tables, t
	_, others := press(m, "s")
	if sel, ok := others[0].(SelectMsg); !ok || !slices.Equal(sel.Path, []string{"other_db", "t"}) {
		t.Fatalf("other database path: %#v", others)
	}
	if got := entryNames(m.Entries()); !slices.Contains(got, "table t other_db") || !slices.Contains(got, "table mine app") {
		t.Fatalf("entries %v", got)
	}
}
