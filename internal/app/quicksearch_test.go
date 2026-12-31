package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
	"github.com/allanmedeiros71/vanitas/internal/ui/quicksearch"
)

// dialectDriver is a driver that only carries a dialect: the tests name it in explorer messages.
type dialectDriver struct {
	name string
	d    dialect.Dialect
}

func (d dialectDriver) Name() string             { return d.name }
func (d dialectDriver) Dialect() dialect.Dialect { return d.d }
func (dialectDriver) Open(context.Context, db.Config) (db.Conn, error) {
	return nil, errors.New("dialect only")
}

func init() {
	db.Register("qs-sqlite", dialectDriver{"qs-sqlite", dialect.SQLite()})
	db.Register("qs-mysql", dialectDriver{"qs-mysql", dialect.MySQL()})
	db.Register("qs-pg", dialectDriver{"qs-pg", dialect.Postgres()})
}

func TestSelectQuotesWhatNeedsItAndRunsOnce(t *testing.T) {
	t.Parallel()
	for i, tc := range []struct {
		driver, database string
		path             []string
		want             string
		wantDB           string
	}{
		{"qs-sqlite", "main", []string{`we"ird`}, `SELECT * FROM "we""ird" LIMIT 100`, ""},
		{"qs-mysql", "app", []string{"we`ird"}, "SELECT * FROM `we``ird` LIMIT 100", ""},
		{"qs-mysql", "other", []string{"other", "t"}, "SELECT * FROM other.t LIMIT 100", ""},
		{"qs-pg", "other", []string{"public", "users"}, "SELECT * FROM public.users LIMIT 100", "other"},
		{"qs-pg", "app", []string{"public", "Users"}, `SELECT * FROM public."Users" LIMIT 100`, "app"},
		{"qs-sqlite", "main", []string{"order"}, `SELECT * FROM "order" LIMIT 100`, ""},
	} {
		name := "qs-sel-" + string(rune('a'+i))
		m := started(t, tabTarget(name, ""))
		o := db.Object{Database: tc.database, Name: tc.path[len(tc.path)-1], Kind: db.ObjectTable}
		m = send(m, explorer.SelectMsg{Object: o, Driver: tc.driver, Path: tc.path})
		if got, ok := m.EditorText(); !ok || got != tc.want {
			t.Fatalf("%v: editor %q (%v), want %q", tc.path, got, ok, tc.want)
		}
		if titles, active := m.Tabs(); titles[active] != "query 1" || m.Focused() != "Editor" {
			t.Fatalf("%v: tabs %v active %d focus %s", tc.path, titles, active, m.Focused())
		}
		waitFor(t, "the session", func() bool { return sessionOf(tabConnFor(name)) != nil })
		s := sessionOf(tabConnFor(name))
		waitFor(t, "the statement", func() bool { return len(s.statements()) > 0 })
		if got := s.statements(); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%v: the session ran %q, want exactly %q", tc.path, got, tc.want)
		}
		if s.database != tc.wantDB {
			t.Errorf("%v: session database %q, want %q", tc.path, s.database, tc.wantDB)
		}
		if line, col, _ := m.EditorCursor(); line != 1 || col != len([]rune(tc.want)) {
			t.Errorf("%v: cursor %d:%d is not on the last character", tc.path, line, col)
		}
	}
}

func TestInsertAddsTheQuotedNameAndOpensATabWhenThereIsNone(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("qs-ins", ""))
	m = send(m, explorer.InsertMsg{Driver: "qs-pg", Path: []string{"public", "Users"}})
	if got, _ := m.EditorText(); got != `public."Users"` {
		t.Fatalf("editor %q", got)
	}
	if titles, _ := m.Tabs(); len(titles) != 1 || m.Focused() != "Editor" {
		t.Fatalf("tabs %v focus %s", titles, m.Focused())
	}
	m = send(m, explorer.InsertMsg{Driver: "qs-sqlite", Path: []string{"t"}})
	if got, _ := m.EditorText(); got != `public."Users"t` {
		t.Fatalf("editor %q", got)
	}
}

func TestUnknownDriverOfSelectAndInsertIsReported(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("qs-unk", ""))
	for _, msg := range []any{
		explorer.SelectMsg{Driver: "nope", Path: []string{"t"}},
		explorer.InsertMsg{Driver: "nope", Path: []string{"t"}},
	} {
		next := send(m, msg)
		if next.status != "unknown driver nope" || next.statusKind != statusError || len(tabTitlesOf(next)) != 0 {
			t.Errorf("%T: status %q, tabs %v", msg, next.status, tabTitlesOf(next))
		}
	}
}

func TestHintShowsInTheStatusBar(t *testing.T) {
	t.Parallel()
	m := send(started(t, tabTarget("qs-hint", "")), explorer.HintMsg{Text: "select a table or view"})
	if !strings.Contains(screen(m), "select a table or view") {
		t.Fatalf("status %q", m.status)
	}
}

func TestQuickSearchNeedsAConnection(t *testing.T) {
	t.Parallel()
	m := sized(newTestModel(t, testOptions(t, "vanitas")), 120, 40)
	m = send(m, ctrlKey('p'))
	if m.status != "not connected" {
		t.Fatalf("status %q", m.status)
	}
	if _, open := m.QuickSearchLines(); open {
		t.Fatal("the palette opened without a connection")
	}
}

func TestQuickSearchOpensTypesAndCloses(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("qs-open", ""))
	m = send(m, ctrlKey('p'))
	lines, open := m.QuickSearchLines()
	if !open || !slices.Equal(lines, []string{"No objects loaded yet — expand the explorer"}) {
		t.Fatalf("lines %q open %v", lines, open)
	}
	if !strings.Contains(screen(m), "Search objects") {
		t.Fatalf("no title:\n%s", screen(m))
	}
	m = presses(m, "x")
	if lines, _ := m.QuickSearchLines(); !slices.Equal(lines, []string{"No matching objects"}) {
		t.Fatalf("lines %q", lines)
	}
	m = presses(m, "esc")
	if _, open := m.QuickSearchLines(); open || m.overlay != overlayNone {
		t.Fatal("esc did not close the palette")
	}
	m = presses(m, "space", "p") // the leader key opens it too
	if _, open := m.QuickSearchLines(); !open {
		t.Fatal("leader p did not open the palette")
	}
}

func TestQuickSearchOpensTheTableOfATableOrAColumnButNotOfATrigger(t *testing.T) {
	t.Parallel()
	m := started(t, tabTarget("qs-pick", ""))
	users := obj("public", "users")
	for _, kind := range []string{"table", "view", "column"} {
		o := users
		o.Name = "u_" + kind
		m = send(m, ctrlKey('p'))
		m = send(m, quicksearch.OpenMsg{Item: quicksearch.Item{Name: "x", Kind: kind, Object: o}})
		if _, open := m.QuickSearchLines(); open {
			t.Fatalf("%s: the palette is still open", kind)
		}
		if titles, active := m.Tabs(); titles[active] != o.Name {
			t.Fatalf("%s: active tab %q", kind, titles[active])
		}
	}
	m = send(m, ctrlKey('p'))
	m = send(m, quicksearch.OpenMsg{Item: quicksearch.Item{Name: "audit", Kind: "trigger"}})
	if m.status != "nothing to open for trigger" {
		t.Fatalf("status %q", m.status)
	}
	if _, open := m.QuickSearchLines(); !open {
		t.Fatal("the palette closed for a trigger")
	}
}

func TestEditorCtrlPOpensTheQuickSearch(t *testing.T) {
	t.Parallel()
	m := queryModel(t, "qs-editor")
	loads := m.ExplorerLoads()
	m = send(m, ctrlKey('p'))
	if _, open := m.QuickSearchLines(); !open {
		t.Fatal("ctrl+p in the editor did not open the palette")
	}
	if m.ExplorerLoads() != loads {
		t.Fatalf("opening the palette started %d loads", m.ExplorerLoads()-loads)
	}
}
