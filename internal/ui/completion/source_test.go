package completion

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/sqlcomplete"
)

// countingIntro counts the calls and answers from maps; unused methods panic.
type countingIntro struct {
	db.Introspector
	mu    sync.Mutex
	calls []string
	cols  map[string][]string // "database.schema.table"
	err   error
}

func (f *countingIntro) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *countingIntro) Objects(_ context.Context, d, s string) ([]db.Object, error) {
	f.record(d + "." + s)
	return []db.Object{
		{Name: "events", Kind: db.ObjectTable},
		{Name: "v", Kind: db.ObjectView},
		{Name: "trg", Kind: db.ObjectTrigger},
		{Name: "fn", Kind: db.ObjectFunction},
	}, f.err
}

func (f *countingIntro) Columns(_ context.Context, r db.ObjectRef) ([]db.ColumnInfo, error) {
	key := r.Database + "." + r.Schema + "." + r.Name
	f.record(key)
	var out []db.ColumnInfo
	for _, c := range f.cols[key] {
		out = append(out, db.ColumnInfo{Name: c})
	}
	return out, f.err
}

var (
	users  = sqlcomplete.Ref{Schema: "public", Name: "users"}
	orders = sqlcomplete.Ref{Schema: "public", Name: "orders"}
	public = sqlcomplete.Ref{Schema: "public"}
	audit  = sqlcomplete.Ref{Schema: "audit"}
	events = sqlcomplete.Ref{Schema: "audit", Name: "events"}
)

func newSource(f *countingIntro) *Source {
	return NewSource(Config{Ctx: context.Background(), Intro: f, Gen: 3})
}

// run executes cmd and returns the messages of its loads, in the order requested.
func run(t *testing.T, cmd tea.Cmd) []LoadedMsg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		var out []LoadedMsg
		for _, c := range msg {
			out = append(out, run(t, c)...)
		}
		return out
	case LoadedMsg:
		return []LoadedMsg{msg}
	default:
		t.Fatalf("unexpected message %T", msg)
		return nil
	}
}

func apply(s *Source, msgs []LoadedMsg) {
	for _, m := range msgs {
		s.Apply(m)
	}
}

func TestLoadsEachRefOnce(t *testing.T) {
	t.Parallel()
	for _, failure := range []error{nil, errors.New("boom")} {
		f := &countingIntro{err: failure}
		s := newSource(f)
		refs := []sqlcomplete.Ref{users}
		cmd := s.Load("app", refs)
		if s.Load("app", refs) != nil || !s.Loading() {
			t.Fatal("an in-flight ref was started again")
		}
		msgs := run(t, cmd)
		if got := s.Apply(msgs[0]); got != (failure == nil) {
			t.Fatalf("Apply = %v with error %v", got, failure)
		}
		if s.Load("app", refs) != nil || s.Loading() || len(f.calls) != 1 || s.Loads() != 1 {
			t.Fatalf("calls %v", f.calls)
		}
		s.Forget(users)
		run(t, s.Load("app", refs))
		if len(f.calls) != 2 || s.Loads() != 2 {
			t.Fatalf("after Forget: calls %v", f.calls)
		}
	}
}

func TestLoadKeepsTablesAndViews(t *testing.T) {
	t.Parallel()
	s := newSource(&countingIntro{})
	apply(s, run(t, s.Load("app", []sqlcomplete.Ref{audit, audit})))
	want := []sqlcomplete.Object{
		{Ref: events, Kind: "table"},
		{Ref: sqlcomplete.Ref{Schema: "audit", Name: "v"}, Kind: "view"},
	}
	if got := s.Merge(sqlcomplete.Catalog{}).Objects["audit"]; !reflect.DeepEqual(got, want) || s.Loads() != 1 {
		t.Fatalf("objects %+v after %d loads", got, s.Loads())
	}
}

func TestForgetASchemaForgetsItsTables(t *testing.T) {
	t.Parallel()
	f := &countingIntro{}
	s := newSource(f)
	all := []sqlcomplete.Ref{public, users, audit, events}
	apply(s, run(t, s.Load("app", all)))
	s.Forget(public)
	cat := s.Merge(sqlcomplete.Catalog{})
	if _, ok := cat.Columns[users]; ok || len(cat.Objects) != 1 || len(cat.Columns) != 1 {
		t.Fatalf("catalog %+v", cat)
	}
	run(t, s.Load("app", all))
	if s.Loads() != 6 {
		t.Fatalf("loads %d, calls %v", s.Loads(), f.calls)
	}
	s.Forget(sqlcomplete.Ref{})
	if cat = s.Merge(sqlcomplete.Catalog{}); len(cat.Objects)+len(cat.Columns) != 0 {
		t.Fatalf("catalog %+v", cat)
	}
	run(t, s.Load("app", all))
	if s.Loads() != 10 {
		t.Fatalf("loads %d", s.Loads())
	}
}

func TestForgetATableKeepsItsSchema(t *testing.T) {
	t.Parallel()
	s := newSource(&countingIntro{})
	apply(s, run(t, s.Load("app", []sqlcomplete.Ref{public, users, orders})))
	s.Forget(users)
	cat := s.Merge(sqlcomplete.Catalog{})
	if _, ok := cat.Columns[orders]; !ok || len(cat.Columns) != 1 || len(cat.Objects["public"]) != 2 {
		t.Fatalf("catalog %+v", cat)
	}
}

func TestMergeLeavesItsArgumentAndTheExplorerWins(t *testing.T) {
	t.Parallel()
	s := newSource(&countingIntro{cols: map[string][]string{"app.public.users": {"old"}, "app.public.orders": {"total"}}})
	apply(s, run(t, s.Load("app", []sqlcomplete.Ref{users, orders, public, audit})))
	mine := []sqlcomplete.Object{{Ref: users, Kind: "table"}}
	in := sqlcomplete.Catalog{
		DefaultSchema: "public",
		Schemas:       []string{"public"},
		Objects:       map[string][]sqlcomplete.Object{"public": mine},
		Columns:       map[sqlcomplete.Ref][]string{users: {"id"}},
	}
	out := s.Merge(in)
	if len(in.Objects) != 1 || len(in.Columns) != 1 {
		t.Fatalf("Merge modified its argument: %+v", in)
	}
	if !reflect.DeepEqual(out.Objects["public"], mine) || out.Columns[users][0] != "id" ||
		out.Columns[orders][0] != "total" || len(out.Objects["audit"]) != 2 || out.DefaultSchema != "public" {
		t.Fatalf("merged %+v", out)
	}
}

func TestResultsInAnyOrder(t *testing.T) {
	t.Parallel()
	f := &countingIntro{cols: map[string][]string{"app.public.users": {"id"}, "app.public.orders": {"total"}}}
	refs := []sqlcomplete.Ref{users, orders, audit}

	a, b := newSource(f), newSource(f)
	apply(a, run(t, a.Load("app", refs)))
	msgs := run(t, b.Load("app", refs))
	for i := len(msgs) - 1; i >= 0; i-- {
		if !b.Loading() || !b.Apply(msgs[i]) {
			t.Fatalf("message %d", i)
		}
	}
	if b.Loading() || !reflect.DeepEqual(a.Merge(sqlcomplete.Catalog{}), b.Merge(sqlcomplete.Catalog{})) {
		t.Fatalf("order changed the result: %+v", b.Merge(sqlcomplete.Catalog{}))
	}
}

func TestAResultOfAForgottenLoadIsDropped(t *testing.T) {
	t.Parallel()
	f := &countingIntro{cols: map[string][]string{"app.public.users": {"old"}}}
	s := newSource(f)
	first := run(t, s.Load("app", []sqlcomplete.Ref{users}))
	s.Forget(users)
	f.cols["app.public.users"] = []string{"new"}
	second := run(t, s.Load("app", []sqlcomplete.Ref{users}))

	if !s.Apply(second[0]) || !s.Loading() {
		t.Fatal("the second result was not stored, or the first is no longer awaited")
	}
	if s.Apply(first[0]) || s.Loading() {
		t.Fatal("the stale result was stored, or something is still loading")
	}
	if got := s.Merge(sqlcomplete.Catalog{}).Columns[users]; !reflect.DeepEqual(got, []string{"new"}) {
		t.Fatalf("columns %v", got)
	}
}

func TestAResultAfterForgetWithoutANewLoadIsDropped(t *testing.T) {
	t.Parallel()
	s := newSource(&countingIntro{})
	msgs := run(t, s.Load("app", []sqlcomplete.Ref{audit}))
	s.Forget(audit)
	if s.Apply(msgs[0]) || len(s.Merge(sqlcomplete.Catalog{}).Objects) != 0 {
		t.Fatal("a forgotten result was stored")
	}
}

func TestAnotherGenerationIsIgnored(t *testing.T) {
	t.Parallel()
	s := newSource(&countingIntro{})
	msgs := run(t, s.Load("app", []sqlcomplete.Ref{audit}))
	msgs[0].Gen++
	if s.Apply(msgs[0]) || !s.Loading() {
		t.Fatal("a message of another generation was taken")
	}
}
