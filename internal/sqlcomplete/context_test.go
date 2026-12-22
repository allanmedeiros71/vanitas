package sqlcomplete

import (
	"reflect"
	"strings"
	"testing"
)

// cut removes the '|' that marks the cursor.
func cut(t *testing.T, marked string) (string, int) {
	t.Helper()
	i := strings.IndexByte(marked, '|')
	if i < 0 {
		t.Fatalf("no cursor in %q", marked)
	}
	return marked[:i] + marked[i+1:], i
}

func at(t *testing.T, marked, dialect string) Context {
	t.Helper()
	sql, offset := cut(t, marked)
	c, ok := At(sql, dialect, offset)
	if !ok {
		t.Fatalf("At(%q, %s) = false", marked, dialect)
	}
	return c
}

func ref(name, alias string) TableRef { return TableRef{Ref: Ref{Name: name}, Alias: alias} }

func TestAtNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ marked, dialect string }{
		{"|", "sqlite"},
		{"|SELECT", "sqlite"},
		{"SELECT |", "sqlite"},
		{"SELECT se |", "sqlite"},
		{"SELECT u. |", "sqlite"},
		{"SELECT 'se|", "sqlite"},
		{"SELECT 'se|'", "sqlite"},
		{"SELECT 'se'|", "sqlite"},
		{"SELECT 1 -- se|", "sqlite"},
		{"SELECT 1 -- se|\nFROM t", "sqlite"},
		{"SELECT 1 # se|", "mysql"},
		{"SELECT 1 /* se|", "sqlite"},
		{"SELECT 1 /* se| */", "sqlite"},
		{"SELECT 1 /* se */|", "sqlite"},
		{"SELECT \"se|", "sqlite"},
		{"SELECT \"se|", "mysql"},
		{"SELECT `se|", "mysql"},
		{"SELECT [se|", "sqlite"},
		{"SELECT $$ se|", "postgres"},
		{"SELECT 1|", "sqlite"},
		{"SELECT 1.|", "sqlite"},
		{"SELECT u.1|", "sqlite"},
		{"SELECT count(*).|", "sqlite"},
		{"SELECT 'a'.se|", "sqlite"},
		{"(.se|", "sqlite"},
		{"SELECT \"a\".|", "mysql"},
		{"SELECT a;|", "sqlite"},
	} {
		sql, offset := cut(t, tc.marked)
		if c, ok := At(sql, tc.dialect, offset); ok {
			t.Errorf("At(%q, %s) = %+v, want nothing", tc.marked, tc.dialect, c)
		}
	}
}

func TestAtPrefixAndQualifier(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		marked, dialect, prefix string
		start                   int
		qualifier               []string
	}{
		{"SELECT 'a' se|", "sqlite", "se", 11, nil},
		{"SELECT /* x */ se|", "sqlite", "se", 15, nil},
		{"SELECT u./* x */na|", "sqlite", "na", 16, []string{"u"}},
		{"SELECT se|lect", "sqlite", "se", 7, nil},
		{"se|", "sqlite", "se", 0, nil},
		{"SELECT 1; SELECT ab|", "sqlite", "ab", 17, nil},
		{"SELECT u.|", "sqlite", "", 9, []string{"u"}},
		{"SELECT u.|name FROM users u", "sqlite", "", 9, []string{"u"}},
		{"SELECT u . na|", "sqlite", "na", 11, []string{"u"}},
		{"SELECT s.t.co|", "sqlite", "co", 11, []string{"s", "t"}},
		{`SELECT "a""b".|`, "sqlite", "", 14, []string{`a"b`}},
		{"SELECT `a``b`.|", "mysql", "", 14, []string{"a`b"}},
		{"SELECT [a b].x|", "sqlite", "x", 13, []string{"a b"}},
	} {
		c := at(t, tc.marked, tc.dialect)
		if c.Prefix != tc.prefix || c.Start != tc.start || !reflect.DeepEqual(c.Qualifier, tc.qualifier) {
			t.Errorf("At(%q) = %q at %d, qualifier %q; want %q at %d, %q",
				tc.marked, c.Prefix, c.Start, c.Qualifier, tc.prefix, tc.start, tc.qualifier)
		}
	}
}

func TestAtClampsTheOffset(t *testing.T) {
	t.Parallel()
	if c, ok := At("se", "sqlite", 99); !ok || c.Prefix != "se" || c.Start != 0 {
		t.Errorf("past the end = %+v, %v", c, ok)
	}
	if _, ok := At("se", "sqlite", -1); ok {
		t.Error("before the start must find nothing")
	}
}

func TestAtTables(t *testing.T) {
	t.Parallel()
	for marked, want := range map[string]bool{
		"SELECT * FROM us|":                                   true,
		"SELECT * from public.us|":                            true,
		"SELECT * FROM /* x */ us|":                           true,
		"SELECT * FROM users u, -- x\nor|":                    true,
		"SELECT * FROM users u JOIN te|":                      true,
		"SELECT * FROM users u LEFT JOIN te|":                 true,
		"UPDATE te|":                                          true,
		"INSERT INTO te|":                                     true,
		"DELETE FROM te|":                                     true,
		"SELECT * FROM users u, or|":                          true,
		"SELECT * FROM a, b AS c, or|":                        true,
		"SELECT * FROM a JOIN b, or|":                         true,
		"SELECT * FROM (SELECT 1) x, or|":                     true,
		"SELECT * FROM a WHERE id IN (SELECT id FROM b|)":     true,
		"SELECT a, b|":                                        false,
		"SELECT * FROM a ORDER BY b, c|":                      false,
		"SELECT * FROM a WHERE x IN (1, c|)":                  false,
		"SELECT * FROM a JOIN b ON a.x = b.x, c|":             false,
		"UPDATE a SET b = 1, c|":                              false,
		"INSERT INTO orders (st|":                             false,
		"SELECT * FROM users wh|":                             false,
		"SELECT extract(year FROM cr|) FROM orders":           false,
		"SELECT * FROM a WHERE x IS DISTINCT FROM y|":         false,
		"SELECT * FROM a FOR UPDATE sk|":                      false,
		"INSERT INTO a VALUES (1) ON DUPLICATE KEY UPDATE i|": false,
	} {
		if got := at(t, marked, "mysql").Tables; got != want {
			t.Errorf("At(%q).Tables = %v, want %v", marked, got, want)
		}
	}
}

func TestAtRefs(t *testing.T) {
	t.Parallel()
	qualified := func(schema, name, alias string) TableRef {
		return TableRef{Ref: Ref{schema, name}, Alias: alias}
	}
	for marked, want := range map[string][]TableRef{
		"SELECT x| FROM t":                                      {ref("t", "")},
		"SELECT x| FROM s.t a":                                  {qualified("s", "t", "a")},
		"SELECT x| FROM db.s.t":                                 {qualified("s", "t", "")},
		`SELECT x| FROM "T" AS "A"`:                             {ref("T", "A")},
		"SELECT x| FROM t AS a, u b":                            {ref("t", "a"), ref("u", "b")},
		"SELECT x| FROM t é":                                    {ref("t", "é")},
		"SELECT x| FROM t a$":                                   {ref("t", "a$")},
		"SELECT x| FROM t WHERE 1":                              {ref("t", "")},
		"SELECT x| FROM t LEFT JOIN u ON 1":                     {ref("t", ""), ref("u", "")},
		"SELECT x| FROM t RETURNING":                            {ref("t", "")},
		"SELECT x| FROM t for update":                           {ref("t", "")},
		"SELECT x| FROM (SELECT 1) d, u":                        {ref("u", "")},
		"SELECT x| FROM generate_series(1, 2) g":                nil,
		"SELECT x| FROM":                                        nil,
		"SELECT x| FROM s.":                                     nil,
		"SELECT x| FROM where":                                  nil,
		"SELECT * FROM us|":                                     nil,
		"SELECT * FROM public.us|":                              nil,
		"SELECT * FROM public.|":                                nil,
		"SELECT * FROM public.| WHERE 1":                        nil,
		"SELECT * FROM pub|.users":                              nil,
		"UPDATE t SET x|":                                       {ref("t", "")},
		"INSERT INTO t (x|) VALUES (1)":                         {ref("t", "")},
		"INSERT INTO t(a) SELECT x| FROM u":                     {ref("t", ""), ref("u", "")},
		"DELETE FROM t WHERE x|":                                {ref("t", "")},
		"INSERT INTO t VALUES (1) ON CONFLICT DO UPDATE SET x|": {ref("t", "")},
		"SELECT 1; SELECT x| ; SELECT * FROM users u":           nil,
		// Comments do not separate a table from its clause, its alias or the next table.
		"SELECT * FROM users /* x */ u WHERE u.|":           {ref("users", "u")},
		"SELECT * FROM users u, -- x\norders o WHERE o.|":   {ref("users", "u"), ref("orders", "o")},
		"SELECT x| /* x */ FROM /* x */ s./* x */t -- x\na": {qualified("s", "t", "a")},
		// Nearest first, never from a sibling subquery.
		"SELECT * FROM a WHERE (SELECT x| FROM b) = (SELECT 1 FROM c)": {ref("b", ""), ref("a", "")},
		"SELECT x| FROM a WHERE id IN (SELECT id FROM b)":              {ref("a", "")},
		"SELECT lower(x|)) FROM a)":                                    {ref("a", "")},
		"SELECT * FROM a WHERE (SELECT (x|":                            {ref("a", "")},
	} {
		if got := at(t, marked, "sqlite").Refs; !reflect.DeepEqual(got, want) {
			t.Errorf("At(%q).Refs = %+v, want %+v", marked, got, want)
		}
	}
}

func TestAtCTEs(t *testing.T) {
	t.Parallel()
	for marked, want := range map[string][]string{
		"WITH recent AS (SELECT 1) SELECT * FROM re|":                                    {"recent"},
		"with recursive a(x, y) as (select 1), \"B\" AS (SELECT 2) se|":                  {"a", "B"},
		"WITH a AS MATERIALIZED (SELECT 1), b AS NOT MATERIALIZED (SELECT 2), c AS (se|": {"a", "b", "c"},
		"WITH a AS (SELECT 1) SELECT x, y AS (z|":                                        {"a"},
		"-- note\nWITH a AS (SELECT 1) SELECT * FROM a|":                                 {"a"},
		"WITH a /* x */ AS (SELECT 1), /* x */ b AS (se|":                                {"a", "b"},
		"WITH a b|":             nil,
		"WITH a AS x, b se|":    {"a"},
		"SELECT a AS (se|":      nil,
		"SELECT 1 WITH a AS x|": nil,
	} {
		if got := at(t, marked, "postgres").CTEs; !reflect.DeepEqual(got, want) {
			t.Errorf("At(%q).CTEs = %q, want %q", marked, got, want)
		}
	}
	c := at(t, "WITH Recent AS (SELECT 1) SELECT x| FROM recent r, s.recent", "postgres")
	want := []TableRef{{Ref: Ref{Name: "recent"}, Alias: "r", CTE: true}, {Ref: Ref{"s", "recent"}}}
	if !reflect.DeepEqual(c.Refs, want) {
		t.Errorf("Refs = %+v, want %+v", c.Refs, want)
	}
}
