package tabletab_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/grid"
	"github.com/allanmedeiros71/vanitas/internal/ui/tabletab"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// structIntro answers the structure reads of a table and counts them.
type structIntro struct {
	fakeIntro
	columns, constraints, fks, indexes atomic.Int32
	ddl                                string
	ddlErr                             error
	fkList                             []db.ForeignKey
	viewErr                            error // every read but Columns fails like on a view
}

func (i *structIntro) Columns(context.Context, db.ObjectRef) ([]db.ColumnInfo, error) {
	i.columns.Add(1)
	return []db.ColumnInfo{{Name: "id", DBType: "INTEGER"}, {Name: "name", DBType: "TEXT", Nullable: true}}, nil
}

func (i *structIntro) Constraints(context.Context, db.ObjectRef) ([]db.Constraint, error) {
	i.constraints.Add(1)
	return nil, i.viewErr
}

func (i *structIntro) ForeignKeys(context.Context, db.ObjectRef) ([]db.ForeignKey, error) {
	i.fks.Add(1)
	return i.fkList, i.viewErr
}

func (i *structIntro) Indexes(context.Context, db.ObjectRef) ([]db.Index, error) {
	i.indexes.Add(1)
	return nil, i.viewErr
}

func (i *structIntro) DDL(context.Context, db.ObjectRef) (string, error) { return i.ddl, i.ddlErr }

type structConn struct {
	*fakeConn
	intro *structIntro
}

func (c structConn) Introspector() db.Introspector { return c.intro }

func openStruct() (tabletab.Model, *structIntro, *fakeConn) {
	base := newConn(3, 3)
	intro := &structIntro{fakeIntro: fakeIntro{c: base}, ddl: "CREATE TABLE users (id)"}
	tab := newTab(structConn{base, intro})
	tab, _ = run(tab, tab.Init())
	return tab, intro, base
}

func pressKey(tab tabletab.Model, k string) (tabletab.Model, tea.Msg) {
	tab, cmd := tab.Update(key(k))
	var last tea.Msg
	var step func(tea.Cmd)
	step = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				step(c)
			}
		case tabletab.StructMsg, tabletab.TickMsg:
			var next tea.Cmd
			tab, next = tab.Update(msg)
			if _, tick := msg.(tabletab.TickMsg); !tick {
				step(next)
			}
		default:
			last = msg
		}
	}
	step(cmd)
	return tab, last
}

func TestColumnsAreReadOnceAndShown(t *testing.T) {
	t.Parallel()
	tab, intro, _ := openStruct()
	tab, _ = pressKey(tab, "2")
	view := ansi.Strip(tab.View(100, 10))
	for _, want := range []string{"Name", "Comment", "id", "INTEGER", "name", "yes"} {
		if !strings.Contains(view, want) {
			t.Errorf("columns view lacks %q:\n%s", want, view)
		}
	}
	tab, _ = pressKey(tab, "1")
	tab, _ = pressKey(tab, "2")
	if n := intro.columns.Load(); n != 1 {
		t.Errorf("Columns called %d times, want 1", n)
	}
	if segs := tab.StatusSegments(); len(segs) != 0 {
		t.Errorf("status segments on a structure sub-tab: %q", segs)
	}
}

func TestLoadingLineWhileTheSubTabReads(t *testing.T) {
	t.Parallel()
	tab, _, _ := openStruct()
	tab, cmd := tab.Update(key("3"))
	if cmd == nil || !strings.Contains(ansi.Strip(tab.View(80, 5)), "⠋ Loading users…") {
		t.Fatalf("no loading line:\n%s", ansi.Strip(tab.View(80, 5)))
	}
	if !strings.Contains(ansi.Strip(tab.View(80, 5)), "3 Constraints") {
		t.Error("the sub-tab line is missing")
	}
}

func TestEmptyListsShowTheirText(t *testing.T) {
	t.Parallel()
	for k, want := range map[string]string{"3": "No constraints", "4": "No foreign keys", "5": "No indexes"} {
		tab, _, _ := openStruct()
		tab, _ = pressKey(tab, k)
		if view := ansi.Strip(tab.View(80, 6)); !strings.Contains(view, want) {
			t.Errorf("key %s: view lacks %q:\n%s", k, want, view)
		}
	}
}

func TestViewsWithoutKeysShowEmptyTextsNotErrors(t *testing.T) {
	t.Parallel()
	base := newConn(3, 3)
	intro := &structIntro{fakeIntro: fakeIntro{c: base}, viewErr: errors.New("a view has none")}
	th, _, err := theme.Load("vanitas", nil)
	if err != nil {
		t.Fatal(err)
	}
	tab := tabletab.New(tabletab.Config{
		ID: 7, Object: db.Object{Schema: "main", Name: "v", Kind: db.ObjectView},
		Conn: structConn{base, intro}, Dialect: dialect.SQLite(), PageSize: 40,
		Styles: theme.NewStyles(th, true), Registry: keymap.Defaults(),
	})
	tab, st := run(tab, tab.Init())
	var msg tea.Msg
	tab, msg = pressKey(tab, "4")
	if _, bad := msg.(tabletab.StatusMsg); bad || len(st) != 0 {
		t.Fatalf("an error reached the status: %v", msg)
	}
	if !strings.Contains(ansi.Strip(tab.View(80, 6)), "No foreign keys") {
		t.Errorf("view:\n%s", ansi.Strip(tab.View(80, 6)))
	}
}

func TestForeignKeysRow(t *testing.T) {
	t.Parallel()
	tab, intro, _ := openStruct()
	intro.fkList = []db.ForeignKey{{Name: "fk", Columns: []string{"team_id"}, RefTable: "teams", RefColumns: []string{"id"}, OnDelete: "SET NULL"}}
	tab, _ = pressKey(tab, "4")
	view := ansi.Strip(tab.View(100, 6))
	if !strings.Contains(view, "teams(id)") || !strings.Contains(view, "SET NULL") {
		t.Errorf("view:\n%s", view)
	}
}

func TestPagingFilterAndCountDoNothingOnStructure(t *testing.T) {
	t.Parallel()
	tab, _, base := openStruct()
	tab, _ = pressKey(tab, "2")
	_, _, before, _ := base.snapshot()
	for _, k := range []string{"/", ">", "<", "#"} {
		var msg tea.Msg
		tab, msg = pressKey(tab, k)
		if msg != nil {
			t.Errorf("%s produced %v", k, msg)
		}
	}
	_, _, after, _ := base.snapshot()
	if len(after) != len(before) {
		t.Errorf("reads after the keys: %d, before %d", len(after), len(before))
	}
	if strings.Contains(ansi.Strip(tab.View(80, 5)), "WHERE") {
		t.Error("the filter opened")
	}
}

func TestYCopiesTheStructureRow(t *testing.T) {
	t.Parallel()
	tab, _, _ := openStruct()
	tab, _ = pressKey(tab, "2")
	_, msg := pressKey(tab, "y")
	cp, ok := msg.(grid.CopyMsg)
	if !ok || cp.What != "row" || cp.Text != "id\tINTEGER\tno\t\t✓\t" {
		t.Errorf("copy = %#v", msg)
	}
}

func TestOneReturnsToTheRecordsWithoutARead(t *testing.T) {
	t.Parallel()
	tab, _, base := openStruct()
	_, _, before, _ := base.snapshot()
	tab, _ = pressKey(tab, "2")
	tab, _ = pressKey(tab, "1")
	_, _, after, _ := base.snapshot()
	if len(after) != len(before) {
		t.Errorf("the records were read again")
	}
	if view := ansi.Strip(tab.View(80, 8)); !strings.Contains(view, "user 3") {
		t.Errorf("records view:\n%s", view)
	}
}

func TestDDLCopiesOnAnySubTab(t *testing.T) {
	t.Parallel()
	tab, _, _ := openStruct()
	for _, k := range []string{"D", "4", "D"} {
		var msg tea.Msg
		tab, msg = pressKey(tab, k)
		if k != "D" {
			continue
		}
		cp, ok := msg.(grid.CopyMsg)
		if !ok || cp.What != "DDL of users" || cp.Text != "CREATE TABLE users (id)" {
			t.Errorf("DDL copy = %#v", msg)
		}
	}
}

func TestDDLFailureIsAnErrorStatus(t *testing.T) {
	t.Parallel()
	tab, intro, _ := openStruct()
	intro.ddlErr = errors.New("boom")
	_, msg := pressKey(tab, "D")
	st, ok := msg.(tabletab.StatusMsg)
	if !ok || !st.Error || st.Text != "could not read DDL: boom" {
		t.Errorf("status = %#v", msg)
	}
}
