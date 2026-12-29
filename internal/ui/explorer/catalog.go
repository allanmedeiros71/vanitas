package explorer

import (
	"context"

	"github.com/allanmedeiros71/vanitas/internal/sqlcomplete"
)

// Catalog is what the tree has loaded of the connected database, for completion. It never loads
// and never changes the tree.
func (m Model) Catalog() sqlcomplete.Catalog {
	cat := sqlcomplete.Catalog{
		Objects: map[string][]sqlcomplete.Object{},
		Columns: map[sqlcomplete.Ref][]string{},
	}
	switch d := m.connected(); {
	case d == nil:
	case d.skip:
		cat.DefaultSchema = d.schema
		addSchema(&cat, d)
	default:
		for _, s := range d.children {
			if s.kind == nkSchema {
				addSchema(&cat, s)
			}
		}
	}
	// whatever the search_path says (D-66)
	if m.cfg.Driver == "postgres" {
		cat.DefaultSchema = "public"
	}
	return cat
}

// addSchema adds the schema of n, a schema node or a database without the schema level.
func addSchema(cat *sqlcomplete.Catalog, n *node) {
	cat.Schemas = append(cat.Schemas, n.schema)
	if !n.loaded {
		return
	}
	objects := []sqlcomplete.Object{}
	for _, group := range n.children {
		for _, o := range group.children {
			if !o.isTableLike() {
				continue
			}
			ref := sqlcomplete.Ref{Schema: n.schema, Name: o.obj.Name}
			objects = append(objects, sqlcomplete.Object{Ref: ref, Kind: string(o.obj.Kind)})
			if !o.loaded {
				continue
			}
			cols := make([]string, len(o.children))
			for i, c := range o.children {
				cols[i] = c.label
			}
			cat.Columns[ref] = cols
		}
	}
	cat.Objects[n.schema] = objects
}

// connected is the node of the connected database, nil before the databases are known.
func (m Model) connected() *node {
	for _, r := range m.roots {
		if r.label == m.cfg.Connected || len(m.roots) == 1 {
			return r
		}
	}
	return nil
}

// Database is the name of the connected database, "" before it is known.
func (m Model) Database() string {
	if d := m.connected(); d != nil {
		return d.label
	}
	return ""
}

// Context ends with Close, for loads that must not outlive the explorer.
func (m Model) Context() context.Context { return m.ctx }

// Reloaded names what a successful reload replaces: a table, a schema (Name "") or, with the
// zero Ref, everything. It reports false for a first load and a failed one. Call it before
// Update, which marks the node as loaded.
func (l LoadedMsg) Reloaded() (sqlcomplete.Ref, bool) {
	n := l.res.req.n
	if l.Err != nil || n == nil || !n.loaded {
		return sqlcomplete.Ref{}, false
	}
	switch l.res.req.kind {
	case reqObjects:
		return sqlcomplete.Ref{Schema: n.schema}, true
	case reqColumns:
		return sqlcomplete.Ref{Schema: n.schema, Name: n.obj.Name}, true
	}
	return sqlcomplete.Ref{}, true
}
