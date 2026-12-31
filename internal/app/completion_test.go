package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/sqlcomplete"
)

// compIntro serves the database "app" with the schema "public", two tables and their columns. A
// block channel makes Columns wait for its context; ended then receives ctx.Err().
type compIntro struct {
	db.Introspector
	fail  error
	block chan struct{}
	ended chan error
	// release makes Columns wait until it is closed; objects and columns replace the defaults.
	release chan struct{}
	objects []db.Object
	columns []db.ColumnInfo
}

func (f *compIntro) Databases(context.Context) ([]string, error) { return []string{"app"}, nil }

func (f *compIntro) Schemas(context.Context, string) ([]string, error) {
	return []string{"public"}, nil
}

func (f *compIntro) Objects(context.Context, string, string) ([]db.Object, error) {
	if f.objects != nil {
		return f.objects, nil
	}
	return []db.Object{{Name: "users", Kind: db.ObjectTable}, {Name: "orders", Kind: db.ObjectTable}}, nil
}

func (f *compIntro) Columns(ctx context.Context, _ db.ObjectRef) ([]db.ColumnInfo, error) {
	if f.block != nil {
		close(f.block)
		<-ctx.Done()
		f.ended <- ctx.Err()
		return nil, ctx.Err()
	}
	if f.release != nil {
		<-f.release
	}
	if f.columns != nil {
		return f.columns, f.fail
	}
	return []db.ColumnInfo{{Name: "email", DBType: "text"}}, f.fail
}

func (f *compIntro) PrimaryKey(context.Context, db.ObjectRef) ([]string, error) { return nil, nil }

func (f *compIntro) ForeignKeys(context.Context, db.ObjectRef) ([]db.ForeignKey, error) {
	return nil, nil
}

type compConn struct {
	db.Conn
	intro *compIntro
}

func (c compConn) ServerInfo() db.ServerInfo     { return db.ServerInfo{Database: "app"} }
func (c compConn) Introspector() db.Introspector { return c.intro }
func (c compConn) Close() error                  { return nil }

// compIntros holds the introspector of each connection name of the "compfake" driver.
var compIntros sync.Map

type compDriver struct{}

func (compDriver) Name() string             { return "compfake" }
func (compDriver) Dialect() dialect.Dialect { return dialect.Postgres() }
func (compDriver) Open(_ context.Context, cfg db.Config) (db.Conn, error) {
	v, _ := compIntros.Load(cfg.Name)
	return compConn{intro: v.(*compIntro)}, nil
}

func init() { db.Register("compfake", compDriver{}) }

func compTarget(name string, in *compIntro) conn.Target {
	compIntros.Store(name, in)
	return conn.Target{Conn: conn.Connection{Name: name, Driver: "compfake", Host: "up", Database: "app", Temporary: true}}
}

var (
	compUsers  = sqlcomplete.Ref{Schema: "public", Name: "users"}
	compOrders = sqlcomplete.Ref{Schema: "public", Name: "orders"}
)

func loadInBackground(m Model, refs ...sqlcomplete.Ref) Model {
	return runCmd(m, m.completion.src.Load(m.explorer.Database(), refs))
}

func merged(m Model) sqlcomplete.Catalog { return m.completion.src.Merge(m.explorer.Catalog()) }

func TestCompletionLoadsReachTheSourceAndLeaveTheExplorer(t *testing.T) {
	t.Parallel()
	m := started(t, compTarget("co-tree", &compIntro{}))
	m = presses(m, "j", "l", "j", "l") // public, its tables
	if m.explorer.Database() != "app" {
		t.Fatalf("database %q", m.explorer.Database())
	}
	view, entries := m.explorer.View(40, 30), m.explorer.Entries()
	filtered := presses(m, "/", "e", "m", "a", "i", "l").explorer.View(40, 30)
	m = presses(m, "esc")

	m = loadInBackground(m, compUsers)
	if got := merged(m).Columns[compUsers]; !reflect.DeepEqual(got, []string{"email"}) {
		t.Fatalf("columns %v", got)
	}
	if m.explorer.View(40, 30) != view || !reflect.DeepEqual(m.explorer.Entries(), entries) {
		t.Fatal("the load changed the explorer")
	}
	if got := presses(m, "/", "e", "m", "a", "i", "l").explorer.View(40, 30); got != filtered {
		t.Fatalf("filter result changed:\n%s", got)
	}
}

func TestReloadingATableForgetsOnlyIt(t *testing.T) {
	t.Parallel()
	m := started(t, compTarget("co-reload", &compIntro{}))
	m = loadInBackground(m, compUsers, compOrders)
	m = presses(m, "j", "l", "j", "l", "j", "l") // public, tables, users: first expansions
	if m = loadInBackground(m, compUsers, compOrders); m.completion.src.Loads() != 2 {
		t.Fatalf("an expansion forgot something: %d loads", m.completion.src.Loads())
	}
	m = presses(m, "R")
	if m = loadInBackground(m, compOrders); m.completion.src.Loads() != 2 {
		t.Fatal("R on users forgot orders")
	}
	if m = loadInBackground(m, compUsers); m.completion.src.Loads() != 3 {
		t.Fatal("R on users did not forget it")
	}
}

func TestCompletionLoadEndsWithItsConnection(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*testing.T, Model) Model{
		"disconnect": func(_ *testing.T, m Model) Model { return presses(m, "space", "x") },
		"switch": func(_ *testing.T, m Model) Model {
			m, cmd := m.startConnect(compTarget("co-next", &compIntro{}))
			return runCmd(m, cmd)
		},
		"close": func(t *testing.T, m Model) Model {
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			return m
		},
	} {
		in := &compIntro{block: make(chan struct{}), ended: make(chan error, 1)}
		m := started(t, compTarget("co-end-"+name, in))
		cmd := m.completion.src.Load(m.explorer.Database(), []sqlcomplete.Ref{compUsers})
		late := make(chan tea.Msg, 1)
		go func() { late <- cmd() }()
		<-in.block
		m = end(t, m)
		select {
		case err := <-in.ended:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("%s: %v", name, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s did not end the load", name)
		}

		if name != "switch" {
			m, again := m.startConnect(compTarget("co-again-"+name, &compIntro{}))
			m = runCmd(m, again)
			checkLateIgnored(t, m, <-late)
			continue
		}
		checkLateIgnored(t, m, <-late)
	}
}

func checkLateIgnored(t *testing.T, m Model, late tea.Msg) {
	t.Helper()
	before, status := merged(m), m.status
	m = send(m, late)
	if !reflect.DeepEqual(merged(m), before) || m.status != status || m.completion.src.Loading() {
		t.Fatalf("a late message changed something: %+v", merged(m))
	}
}

func TestCompletionMessageWithoutAConnectionIsDropped(t *testing.T) {
	t.Parallel()
	m := started(t, compTarget("co-gone", &compIntro{}))
	msg := m.completion.src.Load("app", []sqlcomplete.Ref{compUsers})()
	m = presses(m, "space", "x")
	if m = send(m, msg); m.completion.src != nil {
		t.Fatal("the source survived the disconnect")
	}
}

// not parallel: it replaces the default logger
func TestCompletionLoadsLogNoNames(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	for name, fail := range map[string]error{"co-log-ok": nil, "co-log-fail": errors.New("no table users.email")} {
		m := started(t, compTarget(name, &compIntro{fail: fail}))
		bar := m.statusBar()
		m = loadInBackground(m, sqlcomplete.Ref{Schema: "public"}, compUsers)
		if m.completion.src.Loads() != 2 || m.completion.src.Loading() {
			t.Fatalf("%s: loads not finished", name)
		}
		if m.statusBar() != bar {
			t.Fatalf("%s changed the status bar: %q", name, m.statusBar())
		}
	}
	for _, secret := range []string{"users", "orders", "email"} {
		if strings.Contains(log.String(), secret) {
			t.Fatalf("%q in the log:\n%s", secret, log.String())
		}
	}
}
