package explorer

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/sqlcomplete"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

func catalogModel(f *fakeIntro, driver, connected string) Model {
	m := New(Config{Intro: f, Driver: driver, Connected: connected, Styles: theme.NewStyles(mustTheme(), true), Gen: 7})
	return exec(m, m.Init(), nil)
}

func table(schema, name, kind string) sqlcomplete.Object {
	return sqlcomplete.Object{Ref: sqlcomplete.Ref{Schema: schema, Name: name}, Kind: kind}
}

func TestCatalogOfASkippedSchemaLevel(t *testing.T) {
	t.Parallel()
	m := catalogModel(sqliteLike(), "sqlite", "/tmp/x.db")
	cat := m.Catalog()
	want := []sqlcomplete.Object{table("main", "users", "table"), table("main", "teams", "table"), table("main", "v1", "view")}
	if !reflect.DeepEqual(cat.Objects["main"], want) {
		t.Fatalf("objects %+v", cat.Objects["main"])
	}
	if cat.DefaultSchema != "main" || !slices.Equal(cat.Schemas, []string{"main"}) || len(cat.Columns) != 0 {
		t.Fatalf("catalog %+v", cat)
	}
	if m.Database() != "main" {
		t.Fatalf("database %q", m.Database())
	}

	m, _ = press(m, "j", "l", "j", "l") // the tables group, then users
	cols := m.Catalog().Columns
	wantCols := map[sqlcomplete.Ref][]string{{Schema: "main", Name: "users"}: {"id", "team_id", "email", "key"}}
	if !reflect.DeepEqual(cols, wantCols) {
		t.Fatalf("columns %+v", cols)
	}
}

func TestCatalogOfPostgres(t *testing.T) {
	t.Parallel()
	f := &fakeIntro{
		dbs:     []string{"app", "other"},
		schemas: map[string][]string{"app": {"audit", "public"}},
		objects: map[string][]db.Object{"app/audit": {obj(db.ObjectTable, "events"), obj(db.ObjectFunction, "fn")}},
	}
	m := catalogModel(f, "postgres", "app")
	cat := m.Catalog()
	if !slices.Equal(cat.Schemas, []string{"audit", "public"}) || cat.DefaultSchema != "public" || len(cat.Objects) != 0 {
		t.Fatalf("catalog %+v", cat)
	}
	m, _ = press(m, "j", "l") // audit
	cat = m.Catalog()
	if _, ok := cat.Objects["public"]; ok || !reflect.DeepEqual(cat.Objects["audit"], []sqlcomplete.Object{table("audit", "events", "table")}) {
		t.Fatalf("objects %+v", cat.Objects)
	}
}

func TestCatalogOfMySQLHasOnlyTheConnectedDatabase(t *testing.T) {
	t.Parallel()
	f := &fakeIntro{
		dbs:     []string{"app", "other"},
		schemas: map[string][]string{"app": {"app"}, "other": {"other"}},
		objects: map[string][]db.Object{"app/app": {obj(db.ObjectTable, "a")}, "other/other": {obj(db.ObjectTable, "o")}},
	}
	m := catalogModel(f, "mysql", "app")
	m, _ = press(m, "G", "l") // the other database
	cat := m.Catalog()
	want := map[string][]sqlcomplete.Object{"app": {table("app", "a", "table")}}
	if !reflect.DeepEqual(cat.Objects, want) || cat.DefaultSchema != "app" || !slices.Equal(cat.Schemas, []string{"app"}) {
		t.Fatalf("catalog %+v", cat)
	}
}

func TestCatalogBeforeTheDatabasesAreKnown(t *testing.T) {
	t.Parallel()
	m := newModel(sqliteLike(), "main")
	cat := m.Catalog()
	if m.Database() != "" || len(cat.Schemas)+len(cat.Objects)+len(cat.Columns) != 0 || cat.DefaultSchema != "" {
		t.Fatalf("catalog %+v", cat)
	}
	if m.Context().Err() != nil {
		t.Fatal("context ended early")
	}
	m.Close()
	if m.Context().Err() == nil {
		t.Fatal("Close did not end the context")
	}
}

func TestCatalogChangesNothing(t *testing.T) {
	t.Parallel()
	m := catalogModel(sqliteLike(), "sqlite", "main")
	m, _ = press(m, "j", "l", "j", "l")
	entries, loads, view := m.Entries(), m.Loads(), text(m)
	m.Catalog()
	if !reflect.DeepEqual(m.Entries(), entries) || m.Loads() != loads || text(m) != view {
		t.Fatal("Catalog changed the explorer")
	}
}

// reloads feeds the keys and returns what each load message says it replaces.
func reloads(m Model, keys ...string) (Model, []sqlcomplete.Ref) {
	var got []sqlcomplete.Ref
	var run func(tea.Cmd)
	run = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				run(c)
			}
		case LoadedMsg:
			if ref, ok := msg.Reloaded(); ok {
				got = append(got, ref)
			}
			var next tea.Cmd
			m, next = m.Update(msg)
			run(next)
		}
	}
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
		run(cmd)
	}
	return m, got
}

func TestReloaded(t *testing.T) {
	t.Parallel()
	m := catalogModel(sqliteLike(), "sqlite", "main")
	m, got := reloads(m, "j", "l", "j", "l")
	if len(got) != 0 {
		t.Fatalf("first expansions reloaded %+v", got)
	}
	m, got = reloads(m, "R") // the table users
	if !slices.Equal(got, []sqlcomplete.Ref{{Schema: "main", Name: "users"}}) {
		t.Fatalf("table: %+v", got)
	}
	m, got = reloads(m, "k", "R") // the tables group: the objects of the skipped level
	if !slices.Equal(got, []sqlcomplete.Ref{{Schema: "main"}}) {
		t.Fatalf("group: %+v", got)
	}
	_, got = reloads(m, "g", "g", "R") // the database: everything, then its objects
	if !slices.Equal(got, []sqlcomplete.Ref{{}, {Schema: "main"}}) {
		t.Fatalf("database: %+v", got)
	}
}

func TestAFailedReloadReplacesNothing(t *testing.T) {
	t.Parallel()
	f := sqliteLike()
	m := catalogModel(f, "sqlite", "main")
	m, _ = press(m, "j", "l", "j", "l")
	f.failCol = errors.New("boom")
	if _, got := reloads(m, "R"); len(got) != 0 {
		t.Fatalf("failed reload replaced %+v", got)
	}
}
