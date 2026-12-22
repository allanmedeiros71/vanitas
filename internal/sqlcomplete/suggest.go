package sqlcomplete

import (
	"cmp"
	"slices"
	"strings"

	"github.com/allanmedeiros71/vanitas/internal/db/dialect"
	"github.com/allanmedeiros71/vanitas/internal/sqlparse"
)

// The kinds of Item and Object.
const (
	kindColumn   = "column"
	kindTable    = "table"
	kindView     = "view"
	kindSchema   = "schema"
	kindKeyword  = "keyword"
	kindFunction = "function"
)

// Object is a table or view of the database; Kind is "table" or "view".
type Object struct {
	Ref
	Kind string
}

// Catalog is the metadata loaded so far.
type Catalog struct {
	DefaultSchema string
	Schemas       []string
	Objects       map[string][]Object // by schema; no key = not loaded
	Columns       map[Ref][]string    // full Ref; no key = not loaded
}

// Item is a suggestion: Name is listed and Insert replaces the prefix.
type Item struct{ Name, Kind, Insert string }

// Suggest lists what completes the prefix of c, in the order to show.
func Suggest(c Context, cat Catalog, d dialect.Dialect) []Item {
	s := suggester{c: c, cat: cat, d: d}
	switch {
	case len(c.Qualifier) == 0 && c.Prefix == "":
		return nil
	case c.Tables && len(c.Qualifier) == 0:
		s.tablesPosition()
	case len(c.Qualifier) == 0:
		s.columns()
		s.words(kindKeyword, commonKeywords, dialectKeywords[d.Name()])
		s.words(kindFunction, commonFunctions, dialectFunctions[d.Name()])
	default:
		if schema, ok := cat.namedSchema(c); ok {
			s.objects(schema)
		} else {
			s.columns()
		}
	}
	return s.out
}

// Missing lists the metadata to load for c: a Ref with Name "" is the objects of a schema, any
// other the columns of a table.
func Missing(c Context, cat Catalog) []Ref {
	var out []Ref
	need := func(schema string) {
		name, ok := cat.schema(schema)
		if !ok {
			return
		}
		if _, loaded := cat.Objects[name]; !loaded && !slices.Contains(out, Ref{Schema: name}) {
			out = append(out, Ref{Schema: name})
		}
	}
	if c.Tables {
		need(cat.DefaultSchema)
	}
	for _, r := range c.Refs {
		switch {
		case r.CTE:
		case r.Schema == "":
			need(cat.DefaultSchema)
		default:
			need(r.Schema)
		}
	}
	if schema, ok := cat.namedSchema(c); ok {
		need(schema)
	}
	if len(c.Qualifier) == 2 {
		need(c.Qualifier[0])
	}
	for _, r := range usedTables(c) {
		full, ok := cat.find(r)
		if !ok {
			continue
		}
		if _, loaded := cat.Columns[full]; !loaded && !slices.Contains(out, full) {
			out = append(out, full)
		}
	}
	return out
}

// namedSchema is the schema the qualifier of c stands for: an alias or table of the statement
// comes first, except where only a table can be written.
func (cat Catalog) namedSchema(c Context) (string, bool) {
	if len(c.Qualifier) != 1 {
		return "", false
	}
	if _, ok := c.ref(c.Qualifier[0]); ok && !c.Tables {
		return "", false
	}
	return cat.schema(c.Qualifier[0])
}

// ref is the nearest table of the statement called name: by its alias (or its name when it has
// none) first, then by its name.
func (c Context) ref(name string) (TableRef, bool) {
	for _, r := range c.Refs {
		if strings.EqualFold(cmp.Or(r.Alias, r.Name), name) {
			return r, true
		}
	}
	for _, r := range c.Refs {
		if strings.EqualFold(r.Name, name) {
			return r, true
		}
	}
	return TableRef{}, false
}

// usedTables are the tables whose columns c asks for.
func usedTables(c Context) []Ref {
	switch {
	case len(c.Qualifier) == 2:
		return []Ref{{Schema: c.Qualifier[0], Name: c.Qualifier[1]}}
	case c.Tables:
		return nil
	case len(c.Qualifier) == 1:
		if r, ok := c.ref(c.Qualifier[0]); ok && !r.CTE {
			return []Ref{r.Ref}
		}
		return nil
	case len(c.Qualifier) > 2:
		return nil
	}
	near := c.Refs
	if c.near > 0 {
		near = near[:c.near]
	}
	var out []Ref
	for _, r := range near {
		if !r.CTE {
			out = append(out, r.Ref)
		}
	}
	return out
}

// matchName is the name in list that name stands for: the exact one, else the first that
// differs only in case.
func matchName(list []string, name string) (string, bool) {
	if slices.Contains(list, name) {
		return name, true
	}
	for _, v := range list {
		if strings.EqualFold(v, name) {
			return v, true
		}
	}
	return "", false
}

// schema is the catalog's spelling of a known schema.
func (cat Catalog) schema(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	known := append(slices.Clone(cat.Schemas), cat.DefaultSchema)
	for k := range cat.Objects {
		known = append(known, k)
	}
	return matchName(known, name)
}

// find is the full Ref of a loaded table or view.
func (cat Catalog) find(r Ref) (Ref, bool) {
	schema, ok := cat.schema(cmp.Or(r.Schema, cat.DefaultSchema))
	if !ok {
		return Ref{}, false
	}
	names := make([]string, len(cat.Objects[schema]))
	for i, o := range cat.Objects[schema] {
		names[i] = o.Name
	}
	name, ok := matchName(names, r.Name)
	return Ref{Schema: schema, Name: name}, ok
}

type suggester struct {
	c   Context
	cat Catalog
	d   dialect.Dialect
	out []Item
}

func (s *suggester) matches(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), strings.ToLower(s.c.Prefix))
}

// name is an item for a database object, quoted only when needed.
func (s *suggester) name(name, kind string) Item {
	insert := name
	if sqlparse.NeedsQuote(name, s.d.Name()) {
		insert = s.d.QuoteIdent(name)
	}
	return Item{Name: name, Kind: kind, Insert: insert}
}

// sorted adds the names that match, by lower-case name.
func (s *suggester) sorted(kind string, names []string) {
	names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !s.matches(n) })
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
	})
	for _, n := range names {
		s.out = append(s.out, s.name(n, kind))
	}
}

// objects adds the tables, then the views, of a schema.
func (s *suggester) objects(schema string) {
	for _, kind := range []string{kindTable, kindView} {
		var names []string
		for _, o := range s.cat.Objects[schema] {
			if o.Kind == kind {
				names = append(names, o.Name)
			}
		}
		s.sorted(kind, names)
	}
}

// tablesPosition adds what can follow FROM.
func (s *suggester) tablesPosition() {
	s.sorted(kindSchema, s.cat.Schemas)
	s.objects(s.cat.DefaultSchema)
	s.sorted(kindTable, s.c.CTEs)
}

// columns adds the columns of the tables in use, in table order, each name once.
func (s *suggester) columns() {
	seen := map[string]bool{}
	for _, r := range usedTables(s.c) {
		full, ok := s.cat.find(r)
		if !ok {
			continue
		}
		for _, col := range s.cat.Columns[full] {
			if !seen[col] && s.matches(col) {
				seen[col] = true
				s.out = append(s.out, s.name(col, kindColumn))
			}
		}
	}
}

// words adds keywords or functions in the case of the typed prefix.
func (s *suggester) words(kind string, lists ...string) {
	upper := s.c.Prefix != strings.ToLower(s.c.Prefix)
	var found []string
	for _, list := range lists {
		for _, w := range strings.Fields(list) {
			if s.matches(w) {
				found = append(found, w)
			}
		}
	}
	slices.Sort(found)
	for _, w := range found {
		if upper {
			w = strings.ToUpper(w)
		}
		s.out = append(s.out, Item{Name: w, Kind: kind, Insert: w})
	}
}
