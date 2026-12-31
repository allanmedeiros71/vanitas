// Package completion holds the metadata the SQL completion loads by itself, apart from the
// explorer tree.
package completion

import (
	"context"
	"maps"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db"
	"github.com/allanmedeiros71/vanitas/internal/sqlcomplete"
)

const loadTimeout = 30 * time.Second

// Config is what a Source needs: Ctx ends the loads, Gen marks their messages.
type Config struct {
	Ctx   context.Context
	Intro db.Introspector
	Gen   int
}

// LoadedMsg is the outcome of one background load.
type LoadedMsg struct {
	Gen     int
	ref     sqlcomplete.Ref
	seq     int
	objects []sqlcomplete.Object
	columns []string
	err     error
}

// Source loads each object once and keeps the result. Its methods run in Update.
type Source struct {
	cfg     Config
	objects map[string][]sqlcomplete.Object
	columns map[sqlcomplete.Ref][]string
	// started holds the sequence number of the load in force of each ref: loaded, in flight or
	// failed.
	started map[sqlcomplete.Ref]int
	pending int // commands whose message has not arrived
	loads   int // loads started so far
}

// NewSource builds an empty source.
func NewSource(cfg Config) *Source {
	return &Source{
		cfg:     cfg,
		objects: map[string][]sqlcomplete.Object{},
		columns: map[sqlcomplete.Ref][]string{},
		started: map[sqlcomplete.Ref]int{},
	}
}

// Merge returns cat with what the source loaded added; the entries of cat win and cat is not
// modified.
func (s *Source) Merge(cat sqlcomplete.Catalog) sqlcomplete.Catalog {
	cat.Objects = union(s.objects, cat.Objects)
	cat.Columns = union(s.columns, cat.Columns)
	return cat
}

func union[K comparable, V any](base, over map[K]V) map[K]V {
	out := make(map[K]V, len(base)+len(over))
	maps.Copy(out, base)
	maps.Copy(out, over)
	return out
}

// Load starts the loads of the refs not yet started (a Ref with Name "" is the objects of a
// schema) and returns nil when there is none.
func (s *Source) Load(database string, refs []sqlcomplete.Ref) tea.Cmd {
	var cmds []tea.Cmd
	for _, ref := range refs {
		if _, ok := s.started[ref]; ok {
			continue
		}
		s.loads++
		s.pending++
		s.started[ref] = s.loads
		cmds = append(cmds, s.loadCmd(database, LoadedMsg{Gen: s.cfg.Gen, ref: ref, seq: s.loads}))
	}
	return tea.Batch(cmds...)
}

// loadCmd fills msg off the update loop. It gets copies and never touches the Source.
func (s *Source) loadCmd(database string, msg LoadedMsg) tea.Cmd {
	parent, intro := s.cfg.Ctx, s.cfg.Intro
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, loadTimeout)
		defer cancel()
		if msg.ref.Name == "" {
			msg.objects, msg.err = fetchObjects(ctx, intro, database, msg.ref.Schema)
		} else {
			msg.columns, msg.err = fetchColumns(ctx, intro,
				db.ObjectRef{Database: database, Schema: msg.ref.Schema, Name: msg.ref.Name})
		}
		return msg
	}
}

// fetchObjects keeps only the tables and views of a schema.
func fetchObjects(ctx context.Context, in db.Introspector, database, schema string) ([]sqlcomplete.Object, error) {
	found, err := in.Objects(ctx, database, schema)
	out := []sqlcomplete.Object{}
	for _, o := range found {
		if o.Kind == db.ObjectTable || o.Kind == db.ObjectView {
			ref := sqlcomplete.Ref{Schema: schema, Name: o.Name}
			out = append(out, sqlcomplete.Object{Ref: ref, Kind: string(o.Kind)})
		}
	}
	return out, err
}

func fetchColumns(ctx context.Context, in db.Introspector, ref db.ObjectRef) ([]string, error) {
	found, err := in.Columns(ctx, ref)
	out := make([]string, len(found))
	for i, c := range found {
		out[i] = c.Name
	}
	return out, err
}

// Apply stores a result and reports whether something was added. A failure is silent, and a
// result whose ref was forgotten is dropped.
func (s *Source) Apply(msg LoadedMsg) bool {
	if msg.Gen != s.cfg.Gen {
		return false
	}
	s.pending--
	if seq, ok := s.started[msg.ref]; !ok || seq != msg.seq || msg.err != nil {
		return false
	}
	if msg.ref.Name == "" {
		s.objects[msg.ref.Schema] = msg.objects
	} else {
		s.columns[msg.ref] = msg.columns
	}
	return true
}

// Forget drops what was loaded for ref so it can be loaded again: a table, a schema with its
// tables (Name "") or, with the zero Ref, everything.
func (s *Source) Forget(ref sqlcomplete.Ref) {
	covered := func(r sqlcomplete.Ref) bool {
		switch {
		case ref == sqlcomplete.Ref{}:
			return true
		case ref.Name == "":
			return r.Schema == ref.Schema
		}
		return r == ref
	}
	maps.DeleteFunc(s.started, func(r sqlcomplete.Ref, _ int) bool { return covered(r) })
	maps.DeleteFunc(s.columns, func(r sqlcomplete.Ref, _ []string) bool { return covered(r) })
	maps.DeleteFunc(s.objects, func(schema string, _ []sqlcomplete.Object) bool {
		return covered(sqlcomplete.Ref{Schema: schema})
	})
}

// Loading reports whether a load has not returned yet.
func (s *Source) Loading() bool { return s.pending > 0 }

// Loads is the number of loads started so far.
func (s *Source) Loads() int { return s.loads }
